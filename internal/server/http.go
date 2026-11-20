package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

type jobStore interface {
	Ping(context.Context) error
	Enqueue(context.Context, Job) (Job, error)
	Get(context.Context, string) (Job, error)
	Acknowledge(context.Context, string, string) (Job, error)
	List(context.Context, string, string, bool) ([]Job, error)
	EnqueueWebhook(context.Context, Job) (Job, error)
	Recovery(context.Context, Scope) (Recovery, error)
	AcknowledgeRecovery(context.Context, Scope, string) (Recovery, error)
}

type inspector interface {
	Inspect(context.Context, Scope) (Inspection, error)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func httpFailure(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func Handler(ctx context.Context, s Settings, store jobStore, engine inspector) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST /hooks/gitlab/{repository}/{composition}", webhookHandler(ctx, s, store))
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "live"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		check, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if ctx.Err() != nil || store.Ping(check) != nil {
			httpFailure(w, 503, "unavailable")
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ready"})
	})
	api := http.NewServeMux()
	api.HandleFunc("GET /v1/repositories/{repository}/compositions/{composition}/recovery", func(w http.ResponseWriter, r *http.Request) {
		scope, ok := s.scope(r.PathValue("repository"), r.PathValue("composition"))
		if !ok {
			httpFailure(w, 404, "scope_not_found")
			return
		}
		recovery, err := store.Recovery(r.Context(), scope)
		if errors.Is(err, ErrNotFound) {
			writeJSON(w, 200, map[string]bool{"required": false})
			return
		}
		if err != nil {
			httpFailure(w, 503, "database_unavailable")
			return
		}
		writeJSON(w, 200, recovery)
	})
	api.HandleFunc("POST /v1/repositories/{repository}/compositions/{composition}/recovery/acknowledge", func(w http.ResponseWriter, r *http.Request) {
		scope, ok := s.scope(r.PathValue("repository"), r.PathValue("composition"))
		if !ok {
			httpFailure(w, 404, "scope_not_found")
			return
		}
		contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if contentType != "application/json" {
			httpFailure(w, 415, "json_required")
			return
		}
		var body *struct {
			Expected string `json:"expected"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		var extra any
		if decoder.Decode(&body) != nil || body == nil || decoder.Decode(&extra) != io.EOF || !composition.ValidObjectID(body.Expected) {
			httpFailure(w, 400, "invalid_inspection")
			return
		}
		observed, err := engine.Inspect(r.Context(), scope)
		if err != nil {
			httpFailure(w, 503, "remote_unavailable_or_scope_changed")
			return
		}
		if observed.Version != body.Expected {
			httpFailure(w, 409, "stale_inspection")
			return
		}
		recovery, err := store.AcknowledgeRecovery(r.Context(), scope, observed.Version)
		if errors.Is(err, ErrBusy) {
			httpFailure(w, 409, "recovery_conflict")
			return
		}
		if err != nil {
			httpFailure(w, 503, "database_unavailable")
			return
		}
		writeJSON(w, 200, recovery)
	})
	api.HandleFunc("GET /v1/scopes", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.Scopes) })
	api.HandleFunc("GET /v1/repositories/{repository}/compositions/{composition}/jobs", func(w http.ResponseWriter, r *http.Request) {
		scope, ok := s.scope(r.PathValue("repository"), r.PathValue("composition"))
		if !ok {
			httpFailure(w, 404, "scope_not_found")
			return
		}
		state := r.URL.Query().Get("state")
		if state != "" && state != "needs_inspection" {
			httpFailure(w, 400, "invalid_job_filter")
			return
		}
		jobs, err := store.List(r.Context(), scope.Repository, scope.Composition, state != "")
		if err != nil {
			httpFailure(w, 503, "database_unavailable")
			return
		}
		writeJSON(w, 200, jobs)
	})
	api.HandleFunc("GET /v1/repositories/{repository}/compositions/{composition}", func(w http.ResponseWriter, r *http.Request) {
		scope, ok := s.scope(r.PathValue("repository"), r.PathValue("composition"))
		if !ok {
			httpFailure(w, 404, "scope_not_found")
			return
		}
		state, err := engine.Inspect(r.Context(), scope)
		if err != nil {
			httpFailure(w, 503, "remote_unavailable_or_scope_changed")
			return
		}
		writeJSON(w, 200, state)
	})
	api.HandleFunc("POST /v1/repositories/{repository}/compositions/{composition}/{action}", func(w http.ResponseWriter, r *http.Request) {
		scope, ok := s.scope(r.PathValue("repository"), r.PathValue("composition"))
		action := r.PathValue("action")
		if !ok || (action != "reconcile" && action != "promote") {
			httpFailure(w, 404, "scope_or_action_not_found")
			return
		}
		id := r.Header.Get("Idempotency-Key")
		if !composition.ValidID(id) || len(id) < 16 {
			httpFailure(w, 400, "invalid_idempotency_key")
			return
		}
		contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if contentType != "application/json" {
			httpFailure(w, 415, "json_required")
			return
		}
		var body *struct {
			Revision string `json:"revision"`
			Expected string `json:"expected"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		var extra any
		if decoder.Decode(&body) != nil || body == nil || decoder.Decode(&extra) != io.EOF {
			httpFailure(w, 400, "invalid_json")
			return
		}
		if (action == "promote" && (!composition.ValidID(body.Revision) || !composition.ValidObjectID(body.Expected))) || (action == "reconcile" && (body.Revision != "" || body.Expected != "")) {
			httpFailure(w, 400, "invalid_operation")
			return
		}
		job, err := store.Enqueue(r.Context(), Job{ID: id, Repository: scope.Repository, Composition: scope.Composition, Action: action, Revision: body.Revision, Expected: body.Expected})
		if errors.Is(err, ErrInspectionRequired) {
			httpFailure(w, 409, "inspection_required")
			return
		}
		if errors.Is(err, ErrCapacity) {
			httpFailure(w, 503, "capacity_exceeded")
			return
		}
		if errors.Is(err, ErrBusy) {
			httpFailure(w, 409, "active_operation_or_key_conflict")
			return
		}
		if err != nil {
			httpFailure(w, 503, "database_unavailable")
			return
		}
		w.Header().Set("Location", "/v1/jobs/"+job.ID)
		writeJSON(w, 202, job)
	})
	api.HandleFunc("GET /v1/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !composition.ValidID(id) {
			httpFailure(w, 404, "job_not_found")
			return
		}
		j, err := store.Get(r.Context(), id)
		if errors.Is(err, ErrNotFound) {
			httpFailure(w, 404, "job_not_found")
			return
		}
		if err != nil {
			httpFailure(w, 503, "database_unavailable")
			return
		}
		if _, ok := s.scope(j.Repository, j.Composition); !ok {
			httpFailure(w, 404, "job_not_found")
			return
		}
		writeJSON(w, 200, j)
	})
	api.HandleFunc("POST /v1/jobs/{id}/acknowledge", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !composition.ValidID(id) {
			httpFailure(w, 404, "job_not_found")
			return
		}
		contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if contentType != "application/json" {
			httpFailure(w, 415, "json_required")
			return
		}
		var body *struct {
			Expected string `json:"expected"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		var extra any
		if decoder.Decode(&body) != nil || body == nil || decoder.Decode(&extra) != io.EOF || !composition.ValidObjectID(body.Expected) {
			httpFailure(w, 400, "invalid_inspection")
			return
		}
		j, err := store.Get(r.Context(), id)
		if errors.Is(err, ErrNotFound) {
			httpFailure(w, 404, "job_not_found")
			return
		}
		if err != nil {
			httpFailure(w, 503, "database_unavailable")
			return
		}
		scope, ok := s.scope(j.Repository, j.Composition)
		if !ok {
			httpFailure(w, 404, "job_not_found")
			return
		}
		if j.State != "needs_inspection" {
			httpFailure(w, 409, "inspection_not_required")
			return
		}
		observed, err := engine.Inspect(r.Context(), scope)
		if err != nil {
			httpFailure(w, 503, "remote_unavailable_or_scope_changed")
			return
		}
		if observed.Version != body.Expected {
			httpFailure(w, 409, "inspection_version_changed")
			return
		}
		j, err = store.Acknowledge(r.Context(), id, body.Expected)
		if errors.Is(err, ErrBusy) {
			httpFailure(w, 409, "inspection_conflict")
			return
		}
		if err != nil {
			httpFailure(w, 503, "database_unavailable")
			return
		}
		writeJSON(w, 200, j)
	})
	expected := sha256.Sum256([]byte(s.Token))
	if s.Web != nil && s.Web.Enabled {
		mountWeb(mux, ctx, s, store, api)
	}
	mux.Handle("/v1/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Machine API: no cookies, browser sessions, or CORS. Origin-bearing
		// requests are refused even with a valid token.
		if r.Header.Get("Origin") != "" {
			httpFailure(w, 403, "origin_not_allowed")
			return
		}
		authorization := r.Header.Get("Authorization")
		supplied := sha256.Sum256([]byte(strings.TrimPrefix(authorization, "Bearer ")))
		if !strings.HasPrefix(authorization, "Bearer ") || subtle.ConstantTimeCompare(supplied[:], expected[:]) != 1 {
			httpFailure(w, 401, "unauthorized")
			return
		}
		if ctx.Err() != nil {
			httpFailure(w, 503, "unavailable")
			return
		}
		check, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if store.Ping(check) != nil {
			httpFailure(w, 503, "database_unavailable")
			return
		}
		api.ServeHTTP(w, r)
	}))
	return mux
}

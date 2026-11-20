package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type unavailableStore struct{}

func (unavailableStore) Recovery(context.Context, Scope) (Recovery, error) {
	panic("must not read recovery")
}
func (unavailableStore) AcknowledgeRecovery(context.Context, Scope, string) (Recovery, error) {
	panic("must not acknowledge recovery")
}

func (unavailableStore) Ping(context.Context) error                       { return fmt.Errorf("private-database-password") }
func (unavailableStore) Enqueue(context.Context, Job) (Job, error)        { panic("must not enqueue") }
func (unavailableStore) EnqueueWebhook(context.Context, Job) (Job, error) { panic("must not enqueue") }
func (unavailableStore) Get(context.Context, string) (Job, error)         { panic("must not read") }
func (unavailableStore) Acknowledge(context.Context, string, string) (Job, error) {
	panic("must not acknowledge")
}
func (unavailableStore) List(context.Context, string, string, bool) ([]Job, error) {
	panic("must not list")
}

func TestHTTPAuthenticationAndUnavailableDatabase(t *testing.T) {
	s := Settings{Token: strings.Repeat("t", 32)}
	handler := Handler(context.Background(), s, unavailableStore{}, Engine{})
	for _, test := range []struct {
		path, token, origin string
		status              int
	}{
		{"/livez", "", "", 200}, {"/readyz", "", "", 503},
		{"/v1/scopes", "", "", 401}, {"/v1/scopes", "wrong", "", 401},
		{"/v1/scopes", s.Token, "https://example.com", 403}, {"/v1/scopes", s.Token, "", 503},
		{"/v1/jobs/job-123456789012/acknowledge", "", "", 401},
		{"/v1/repositories/app/compositions/hml/recovery", "", "", 401},
		{"/v1/repositories/app/compositions/hml/recovery/acknowledge", "", "", 401},
	} {
		r := httptest.NewRequest("GET", test.path, nil)
		if test.token != "" {
			r.Header.Set("Authorization", "Bearer "+test.token)
		}
		r.Header.Set("Origin", test.origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != test.status || strings.Contains(w.Body.String(), "private-database-password") {
			t.Fatalf("%s: %d %s", test.path, w.Code, w.Body)
		}
	}
}

type rejectingStore struct{ unavailableStore }

func (rejectingStore) Ping(context.Context) error { return nil }

type capacityStore struct{ rejectingStore }

func (capacityStore) Enqueue(context.Context, Job) (Job, error)        { return Job{}, ErrCapacity }
func (capacityStore) EnqueueWebhook(context.Context, Job) (Job, error) { return Job{}, ErrCapacity }

func TestHTTPCapacityFailures(t *testing.T) {
	s := hookSettings()
	s.Token = strings.Repeat("t", 32)
	handler := Handler(context.Background(), s, capacityStore{}, Engine{})
	req := httptest.NewRequest("POST", "/v1/repositories/app/compositions/hml/reconcile", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+s.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "capacity-test-123456")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "capacity_exceeded") {
		t.Fatal(w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, hookRequest("/hooks/gitlab/app/hml", hookBody, hookUUID, "Push Hook", s.GitLabWebhooks[0].Token))
	if w.Code != 503 || !strings.Contains(w.Body.String(), "capacity_exceeded") {
		t.Fatal(w.Code, w.Body)
	}
}
func TestHTTPRejectsUnscopedAndInvalidMutations(t *testing.T) {
	s := Settings{Token: strings.Repeat("t", 32), Scopes: []Scope{{Repository: "app", Composition: "hml", Target: "compose/hml"}}}
	handler := Handler(context.Background(), s, rejectingStore{}, Engine{})
	for _, test := range []struct {
		path, body, key, contentType string
		status                       int
	}{
		{"/v1/repositories/other/compositions/hml/reconcile", "{}", "valid-key-12345678", "application/json", 404},
		{"/v1/repositories/app/compositions/hml/share", "{}", "valid-key-12345678", "application/json", 404},
		{"/v1/repositories/app/compositions/hml/reconcile", "{}", "short", "application/json", 400},
		{"/v1/repositories/app/compositions/hml/reconcile", "{}", "valid-key-12345678", "text/plain", 415},
		{"/v1/repositories/app/compositions/hml/reconcile", `{"remote":"https://example.com"}`, "valid-key-12345678", "application/json", 400},
		{"/v1/repositories/app/compositions/hml/reconcile", "{} {}", "valid-key-12345678", "application/json", 400},
		{"/v1/repositories/app/compositions/hml/promote", `{"revision":"x"}`, "valid-key-12345678", "application/json", 400},
		{"/v1/repositories/app/compositions/hml/reconcile", strings.Repeat(" ", 1025) + "{}", "valid-key-12345678", "application/json", 400},
		{"/v1/jobs/job-123456789012/acknowledge", "{}", "", "application/json", 400},
		{"/v1/jobs/job-123456789012/acknowledge", `{"expected":"bad","remote":"x"}`, "", "application/json", 400},
		{"/v1/jobs/job-123456789012/acknowledge", "{}", "", "text/plain", 415},
		{"/v1/repositories/other/compositions/hml/recovery/acknowledge", "{}", "", "application/json", 404},
		{"/v1/repositories/app/compositions/hml/recovery/acknowledge", "{}", "", "application/json", 400},
		{"/v1/repositories/app/compositions/hml/recovery/acknowledge", `{"expected":"bad","remote":"x"}`, "", "application/json", 400},
		{"/v1/repositories/app/compositions/hml/recovery/acknowledge", "{}", "", "text/plain", 415},
	} {
		req := httptest.NewRequest("POST", test.path, strings.NewReader(test.body))
		req.Header.Set("Authorization", "Bearer "+s.Token)
		req.Header.Set("Idempotency-Key", test.key)
		req.Header.Set("Content-Type", test.contentType)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != test.status {
			t.Fatalf("%s %s: %d %s", test.path, test.body, rec.Code, rec.Body)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/scopes", nil)
	req.Header.Set("Authorization", "Bearer "+s.Token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var scopes []Scope
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &scopes) != nil || len(scopes) != 1 {
		t.Fatal(rec.Body)
	}
}

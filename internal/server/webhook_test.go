package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/natanaelnascimento/git-compose/internal/config"
)

const hookUUID = "550e8400-e29b-41d4-a716-446655440000"
const hookBody = `{"object_kind":"push","ref":"refs/heads/feature/one","after":"untrusted-sha","project":{"id":42,"path_with_namespace":"team/app","web_url":"https://gitlab.example.com/team/app"}}`

func hookSettings() Settings {
	return Settings{
		Token:          strings.Repeat("o", 32),
		Scopes:         []Scope{{Repository: "app", Composition: "hml", Target: "compose/hml"}},
		GitLabWebhooks: []GitLabWebhook{{Repository: "app", ProjectID: 42, Token: strings.Repeat("h", 32)}},
		Installation:   config.Installation{Repositories: []config.Repository{{ID: "app", GitLab: &config.GitLab{URL: "https://gitlab.example.com", Project: "team/app"}}}},
	}
}

func hookRequest(path, body, uuid, event, token string) *http.Request {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Gitlab-Token", token)
	r.Header.Set("X-Gitlab-Event", event)
	r.Header.Set("X-Gitlab-Event-UUID", uuid)
	return r
}

type hookStore struct {
	rejectingStore
	jobs []Job
	err  error
}

func (s *hookStore) EnqueueWebhook(_ context.Context, j Job) (Job, error) {
	s.jobs = append(s.jobs, j)
	j.State = "queued"
	// Deliberately include private projection data: the response must omit it.
	j.Result = json.RawMessage(`{"private":"report-data"}`)
	return j, s.err
}

func TestWebhookBoundary(t *testing.T) {
	settings := hookSettings()
	for _, test := range []struct {
		name   string
		mutate func(*http.Request)
		status int
	}{
		{"accepted", func(*http.Request) {}, 202},
		{"operator token is not webhook secret", func(r *http.Request) { r.Header.Set("X-Gitlab-Token", settings.Token) }, 401},
		{"missing secret", func(r *http.Request) { r.Header.Del("X-Gitlab-Token") }, 401},
		{"browser", func(r *http.Request) { r.Header.Set("Origin", "https://example.com") }, 403},
		{"missing uuid", func(r *http.Request) { r.Header.Del("X-Gitlab-Event-UUID") }, 400},
		{"bad uuid", func(r *http.Request) { r.Header.Set("X-Gitlab-Event-UUID", "../../secret") }, 400},
		{"wrong content type", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
		{"unsupported event", func(r *http.Request) { r.Header.Set("X-Gitlab-Event", "Pipeline Hook") }, 400},
		{"mismatched event", func(r *http.Request) { r.Header.Set("X-Gitlab-Event", "Merge Request Hook") }, 400},
		{"unscoped composition", func(r *http.Request) { r.URL.Path = "/hooks/gitlab/app/other" }, 404},
		{"unscoped repository", func(r *http.Request) { r.URL.Path = "/hooks/gitlab/other/hml" }, 404},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &hookStore{}
			r := hookRequest("/hooks/gitlab/app/hml", hookBody, hookUUID, "Push Hook", settings.GitLabWebhooks[0].Token)
			test.mutate(r)
			w := httptest.NewRecorder()
			Handler(context.Background(), settings, store, Engine{}).ServeHTTP(w, r)
			if w.Code != test.status || (len(store.jobs) != 0) != (test.status == 202) || strings.Contains(w.Body.String(), "report-data") {
				t.Fatalf("status=%d jobs=%d body=%s", w.Code, len(store.jobs), w.Body)
			}
		})
	}
	for _, test := range []struct {
		body, event string
		status      int
	}{
		{`null`, "Push Hook", 400},
		{hookBody + `{}`, "Push Hook", 400},
		{strings.Repeat(" ", 1<<20) + hookBody, "Push Hook", 413},
		{strings.Replace(hookBody, `"id":42`, `"id":43`, 1), "Push Hook", 403},
		{strings.Replace(hookBody, "team/app", "fork/app", 1), "Push Hook", 403},
		{strings.Replace(hookBody, "https://gitlab.example.com", "https://attacker.example.com", 1), "Push Hook", 403},
		{strings.Replace(hookBody, "refs/heads/feature/one", "refs/tags/release", 1), "Push Hook", 400},
		{strings.Replace(hookBody, "refs/heads/feature/one", "refs/heads/--bad", 1), "Push Hook", 400},
		{strings.Replace(hookBody, "refs/heads/feature/one", "refs/heads/git-compose/control", 1), "Push Hook", 200},
		{strings.Replace(hookBody, "refs/heads/feature/one", "refs/heads/compose/hml", 1), "Push Hook", 200},
		{strings.Replace(hookBody, `"push"`, `"merge_request"`, 1), "Merge Request Hook", 202},
	} {
		store := &hookStore{}
		w := httptest.NewRecorder()
		Handler(context.Background(), settings, store, Engine{}).ServeHTTP(w, hookRequest("/hooks/gitlab/app/hml", test.body, hookUUID, test.event, settings.GitLabWebhooks[0].Token))
		if w.Code != test.status || (len(store.jobs) != 0) != (test.status == 202) {
			t.Fatalf("payload status=%d expected=%d jobs=%d: %s", w.Code, test.status, len(store.jobs), w.Body)
		}
	}
	for _, test := range []struct {
		err    error
		status int
	}{
		{ErrBusy, 503}, {ErrInspectionRequired, 409}, {ErrEventConflict, 409}, {fmt.Errorf("private-database-password"), 503},
	} {
		w := httptest.NewRecorder()
		Handler(context.Background(), settings, &hookStore{err: test.err}, Engine{}).ServeHTTP(w, hookRequest("/hooks/gitlab/app/hml", hookBody, hookUUID, "Push Hook", settings.GitLabWebhooks[0].Token))
		if w.Code != test.status || strings.Contains(w.Body.String(), "private-database-password") || (test.err == ErrBusy && w.Header().Get("Retry-After") != "5") {
			t.Fatalf("failure status=%d: %s", w.Code, w.Body)
		}
	}
	// A webhook credential never grants access to the operator API.
	r := httptest.NewRequest("GET", "/v1/scopes", nil)
	r.Header.Set("Authorization", "Bearer "+settings.GitLabWebhooks[0].Token)
	w := httptest.NewRecorder()
	Handler(context.Background(), settings, &hookStore{}, Engine{}).ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("webhook secret admitted to API: %d", w.Code)
	}
	settings.GitLabWebhooks = nil
	w = httptest.NewRecorder()
	Handler(context.Background(), settings, &hookStore{}, Engine{}).ServeHTTP(w, hookRequest("/hooks/gitlab/app/hml", hookBody, hookUUID, "Push Hook", ""))
	if w.Code != 404 {
		t.Fatalf("webhook not opt-in: %d", w.Code)
	}
}

func TestWebhookSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TEST_HOOK_DB", "postgres://localhost/test")
	t.Setenv("TEST_HOOK_OPERATOR", strings.Repeat("o", 32))
	t.Setenv("TEST_HOOK_SECRET", strings.Repeat("h", 32))
	installation := "schemaVersion: 1\nrepositories:\n  - id: app\n    remote: https://gitlab.example.com/team/app.git\n    gitlab:\n      url: https://gitlab.example.com\n      project: team/app\n"
	if err := os.WriteFile(filepath.Join(dir, "installation.yaml"), []byte(installation), 0600); err != nil {
		t.Fatal(err)
	}
	original := "schemaVersion: 1\ninstallation: installation.yaml\ndatabaseEnvironment: TEST_HOOK_DB\ntokenEnvironment: TEST_HOOK_OPERATOR\nscopes:\n  - repository: app\n    composition: hml\n    target: compose/hml\n"
	hooks := "gitlabWebhooks:\n  - repository: app\n    projectID: 42\n    tokenEnvironment: TEST_HOOK_SECRET\n"
	load := func(data string) (Settings, error) {
		t.Helper()
		path := filepath.Join(dir, "server.yaml")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return LoadSettings(path)
	}
	if s, err := load(original + hooks); err != nil || len(s.GitLabWebhooks) != 1 || s.GitLabWebhooks[0].Token != os.Getenv("TEST_HOOK_SECRET") {
		t.Fatalf("webhook configuration: %v", err)
	}
	for _, hook := range []string{
		strings.Replace(hooks, "projectID: 42", "projectID: 0", 1),
		strings.Replace(hooks, "repository: app", "repository: absent", 1),
		strings.Replace(hooks, "TEST_HOOK_SECRET", "UNKNOWN_HOOK_SECRET", 1),
		strings.Replace(hooks, "TEST_HOOK_SECRET", "invalid-name", 1),
		strings.Replace(hooks, "TEST_HOOK_SECRET", "TEST_HOOK_OPERATOR", 1),
		hooks + strings.TrimPrefix(hooks, "gitlabWebhooks:\n"),
		hooks + "    token: do-not-store-secrets\n",
	} {
		if _, err := load(original + hook); err == nil || strings.Contains(err.Error(), os.Getenv("TEST_HOOK_SECRET")) {
			t.Fatalf("invalid webhook configuration: %v", err)
		}
	}
	t.Setenv("TEST_HOOK_SECRET", "short")
	if _, err := load(original + hooks); err == nil {
		t.Fatal("accepted short secret")
	}
}

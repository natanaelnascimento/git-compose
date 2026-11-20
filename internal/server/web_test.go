package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

func TestBrowserSessionAbsoluteExpiration(t *testing.T) {
	now := time.Now()
	s := browserSessions{items: map[string]browserSession{"session": {CSRF: "csrf", Expires: now.Add(8 * time.Hour)}}, now: func() time.Time { return now }}
	if _, ok := s.lookup("session"); !ok {
		t.Fatal("new session rejected")
	}
	now = now.Add(8 * time.Hour)
	if _, ok := s.lookup("session"); ok || len(s.items) != 0 {
		t.Fatal("expired session retained")
	}
}

func browserSettings() Settings {
	return Settings{Token: strings.Repeat("m", 32), Web: &WebSettings{Enabled: true, PublicOrigin: "https://compose.example.com", TokenEnvironment: "TEST_WEB_TOKEN", Token: strings.Repeat("w", 32)}, Scopes: []Scope{{Repository: "app", Composition: "hml", Target: "compose/hml"}}}
}

type browserStore struct {
	rejectingStore
	jobs []Job
}

func (s *browserStore) Enqueue(_ context.Context, j Job) (Job, error) {
	if len(s.jobs) > 0 {
		if s.jobs[0].ID == j.ID {
			return s.jobs[0], nil
		}
		return Job{}, ErrBusy
	}
	j.State = "queued"
	s.jobs = append(s.jobs, j)
	return j, nil
}

func browserRequest(t *testing.T, handler http.Handler, method, path, body, origin, csrf string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "https://compose.example.com"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", origin)
	r.Header.Set("X-CSRF-Token", csrf)
	r.Header.Set("Idempotency-Key", "web-promotion-123456")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func browserLogin(t *testing.T, handler http.Handler, s Settings) (*http.Cookie, string) {
	t.Helper()
	w := browserRequest(t, handler, "POST", "/web/session", `{"token":"`+s.Web.Token+`"}`, s.Web.PublicOrigin, "", nil)
	var response struct {
		CSRF string `json:"csrf"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.CSRF == "" || strings.Contains(w.Body.String(), s.Web.Token) {
		t.Fatal(w.Code, w.Body)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/web/" || cookies[0].MaxAge != 28800 {
		t.Fatal("unsafe session cookie", cookies)
	}
	return cookies[0], response.CSRF
}

func TestBrowserSessionOriginsCSRFAndSharedQueue(t *testing.T) {
	s := browserSettings()
	store := &browserStore{}
	h := Handler(context.Background(), s, store, Engine{})
	const path = "/web/api/v1/repositories/app/compositions/hml/promote"
	const payload = `{"revision":"revision-01","expected":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`
	if w := browserRequest(t, h, "GET", "/web/api/v1/scopes", "", "", "", nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, origin := range []string{"", "null", "https://foreign.example.com"} {
		if w := browserRequest(t, h, "POST", "/web/session", `{}`, origin, "", nil); w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	cookie, csrf := browserLogin(t, h, s)
	for _, test := range []struct {
		origin, csrf string
		status       int
	}{
		{"", csrf, 403}, {"https://foreign.example.com", csrf, 403}, {s.Web.PublicOrigin, "", 403}, {s.Web.PublicOrigin, "wrong", 403},
	} {
		w := browserRequest(t, h, "POST", path, payload, test.origin, test.csrf, cookie)
		if w.Code != test.status || len(store.jobs) != 0 {
			t.Fatal(w.Code, w.Body, store.jobs)
		}
	}
	if w := browserRequest(t, h, "GET", "/web/api/v1/scopes", "", "", "", cookie); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := browserRequest(t, h, "GET", "/v1/scopes", "", "", "", cookie); w.Code != 401 {
		t.Fatal("cookie bypassed machine API", w.Code)
	}
	if w := browserRequest(t, h, "POST", "/web/api/v1/repositories/other/compositions/hml/promote", payload, s.Web.PublicOrigin, csrf, cookie); w.Code != 404 {
		t.Fatal(w.Code)
	}
	for range 2 {
		w := browserRequest(t, h, "POST", path, payload, s.Web.PublicOrigin, csrf, cookie)
		if w.Code != 202 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if len(store.jobs) != 1 || store.jobs[0].Expected != strings.Repeat("a", 40) || store.jobs[0].Revision != "revision-01" {
		t.Fatal("browser lost operation/CAS identity", store.jobs)
	}
	if w := browserRequest(t, h, "DELETE", "/web/session", "", s.Web.PublicOrigin, "", cookie); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := browserRequest(t, h, "DELETE", "/web/session", "", s.Web.PublicOrigin, csrf, cookie); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := browserRequest(t, h, "GET", "/web/api/v1/scopes", "", "", "", cookie); w.Code != 401 {
		t.Fatal("logout left session valid", w.Code)
	}
	cookie, _ = browserLogin(t, h, s)
	restarted := Handler(context.Background(), s, store, Engine{})
	if w := browserRequest(t, restarted, "GET", "/web/session", "", "", "", cookie); w.Code != 401 {
		t.Fatal("session survived restart", w.Code)
	}
}

func TestBrowserLoginLimitsPayloadAndHost(t *testing.T) {
	s := browserSettings()
	h := Handler(context.Background(), s, rejectingStore{}, Engine{})
	for _, body := range []string{`null`, `{} {}`, `{"token":"x","extra":1}`, strings.Repeat(" ", 1025) + `{}`} {
		if w := browserRequest(t, h, "POST", "/web/session", body, s.Web.PublicOrigin, "", nil); w.Code != 400 {
			t.Fatal(w.Code, w.Body)
		}
	}
	for range 6 {
		if w := browserRequest(t, h, "POST", "/web/session", `{"token":"wrong"}`, s.Web.PublicOrigin, "", nil); w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
	if w := browserRequest(t, h, "POST", "/web/session", `{}`, s.Web.PublicOrigin, "", nil); w.Code != 429 || w.Header().Get("Retry-After") != "60" {
		t.Fatal(w.Code)
	}
	r := httptest.NewRequest("GET", "https://foreign.example.com/web/session", nil)
	r.Header.Set("Origin", s.Web.PublicOrigin)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("foreign host accepted", w.Code)
	}
	h = Handler(context.Background(), Settings{}, rejectingStore{}, Engine{})
	if w := browserRequest(t, h, "GET", "/web/session", "", "", "", nil); w.Code != 404 {
		t.Fatal("web enabled by default", w.Code)
	}
}

func TestBrowserSettingsAndSecretFreeBackupYAML(t *testing.T) {
	t.Setenv("TEST_WEB_TOKEN", strings.Repeat("w", 32))
	for _, origin := range []string{"https://compose.example.com", "http://127.0.0.1:8080", "http://[::1]:8080", "http://localhost:8080"} {
		s := browserSettings()
		s.Web.PublicOrigin = origin
		if err := s.loadWeb(); err != nil {
			t.Fatal(origin, err)
		}
		data, err := yaml.Marshal(s)
		if err != nil || strings.Contains(string(data), s.Web.Token) || !strings.Contains(string(data), "TEST_WEB_TOKEN") {
			t.Fatal("secret in backup YAML")
		}
	}
	for _, origin := range []string{"", "http://compose.example.com", "https://user@compose.example.com", "https://compose.example.com/", "https://compose.example.com?x=1", "https://compose.example.com#x", "ftp://compose.example.com"} {
		s := browserSettings()
		s.Web.PublicOrigin = origin
		if s.loadWeb() == nil {
			t.Fatal("accepted origin", origin)
		}
	}
	s := browserSettings()
	s.Web.TokenEnvironment = "invalid-env"
	if s.loadWeb() == nil {
		t.Fatal("accepted invalid env")
	}
	t.Setenv("TEST_WEB_TOKEN", "short")
	s = browserSettings()
	if s.loadWeb() == nil {
		t.Fatal("accepted weak web secret")
	}
	t.Setenv("TEST_WEB_TOKEN", s.Token)
	if s.loadWeb() == nil {
		t.Fatal("reused machine secret")
	}
}

package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	webui "github.com/natanaelnascimento/git-compose/web"
)

// WebSettings is opt-in. Its operator secret is separate from machine/webhook
// credentials and never appears in serialized settings or browser storage.
type WebSettings struct {
	Enabled          bool   `yaml:"enabled"`
	PublicOrigin     string `yaml:"publicOrigin"`
	TokenEnvironment string `yaml:"tokenEnvironment"`
	Token            string `yaml:"-"`
}

func (s *Settings) loadWeb() error {
	if s.Web == nil || !s.Web.Enabled {
		return nil
	}
	w := s.Web
	u, err := url.Parse(w.PublicOrigin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || w.PublicOrigin != u.Scheme+"://"+u.Host {
		return fmt.Errorf("web.publicOrigin exige uma origem HTTP(S) sem caminho")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback()))) {
		return fmt.Errorf("web exige HTTPS; HTTP é permitido somente em loopback")
	}
	if !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(w.TokenEnvironment) {
		return fmt.Errorf("web.tokenEnvironment inválido")
	}
	w.Token = os.Getenv(w.TokenEnvironment)
	if len(w.Token) < 32 || strings.ContainsAny(w.Token, " \r\n\t") || w.Token == s.Token {
		return fmt.Errorf("forneça um segredo web próprio de pelo menos 32 caracteres")
	}
	for _, hook := range s.GitLabWebhooks {
		if w.Token == hook.Token {
			return fmt.Errorf("segredo web deve ser distinto dos webhooks")
		}
	}
	return nil
}

type browserSession struct {
	CSRF    string
	Expires time.Time
}

const browserCookie = "git-compose-session"

// Sessions are bounded and process-local: restart invalidates all browser access.
// SQL and canonical Git coordination are deliberately unaffected.
type browserSessions struct {
	sync.Mutex
	items    map[string]browserSession
	window   time.Time
	attempts int
	now      func() time.Time
}

func (s *browserSessions) lookup(id string) (browserSession, bool) {
	s.Lock()
	defer s.Unlock()
	value, ok := s.items[id]
	if !ok || !s.now().Before(value.Expires) {
		delete(s.items, id)
		return browserSession{}, false
	}
	return value, true
}

func mountWeb(mux *http.ServeMux, ctx context.Context, s Settings, store jobStore, api http.Handler) {
	w := s.Web
	origin, _ := url.Parse(w.PublicOrigin) // validated by LoadSettings
	sessions := &browserSessions{items: map[string]browserSession{}, now: time.Now}
	secure := origin.Scheme == "https"
	setCookie := func(rw http.ResponseWriter, id string, age int) {
		http.SetCookie(rw, &http.Cookie{Name: browserCookie, Value: id, Path: "/web/", MaxAge: age, HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
	}
	guard := func(rw http.ResponseWriter, r *http.Request) bool {
		rw.Header().Set("Cache-Control", "no-store")
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != origin.Host || r.Header.Get("Sec-Fetch-Site") == "cross-site" || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != w.PublicOrigin) {
			httpFailure(rw, 403, "origin_not_allowed")
			return false
		}
		if r.Method != "GET" && r.Header.Get("Origin") != w.PublicOrigin {
			httpFailure(rw, 403, "origin_required")
			return false
		}
		return true
	}
	session := func(r *http.Request) (string, browserSession, bool) {
		cookie, err := r.Cookie(browserCookie)
		if err != nil {
			return "", browserSession{}, false
		}
		value, ok := sessions.lookup(cookie.Value)
		return cookie.Value, value, ok
	}
	mux.HandleFunc("POST /web/session", func(rw http.ResponseWriter, r *http.Request) {
		if !guard(rw, r) {
			return
		}
		sessions.Lock()
		now := sessions.now()
		if !now.Before(sessions.window.Add(time.Minute)) {
			sessions.window, sessions.attempts = now, 0
		}
		if sessions.attempts >= 10 {
			sessions.Unlock()
			rw.Header().Set("Retry-After", "60")
			httpFailure(rw, 429, "login_limited")
			return
		}
		sessions.attempts++
		sessions.Unlock()
		contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		var body *struct {
			Token string `json:"token"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1024))
		decoder.DisallowUnknownFields()
		var extra any
		if contentType != "application/json" || decoder.Decode(&body) != nil || body == nil || decoder.Decode(&extra) != io.EOF {
			httpFailure(rw, 400, "invalid_login")
			return
		}
		expected, supplied := sha256.Sum256([]byte(w.Token)), sha256.Sum256([]byte(body.Token))
		if subtle.ConstantTimeCompare(expected[:], supplied[:]) != 1 {
			httpFailure(rw, 401, "unauthorized")
			return
		}
		sessions.Lock()
		defer sessions.Unlock()
		for id, value := range sessions.items {
			if !now.Before(value.Expires) {
				delete(sessions.items, id)
			}
		}
		if len(sessions.items) >= 128 {
			httpFailure(rw, 429, "session_limit")
			return
		}
		if old, err := r.Cookie(browserCookie); err == nil {
			delete(sessions.items, old.Value)
		}
		id := rand.Text()
		value := browserSession{CSRF: rand.Text(), Expires: now.Add(8 * time.Hour)}
		sessions.items[id] = value
		setCookie(rw, id, 8*60*60)
		writeJSON(rw, 200, map[string]any{"csrf": value.CSRF, "expiresAt": value.Expires})
	})
	mux.HandleFunc("GET /web/session", func(rw http.ResponseWriter, r *http.Request) {
		if !guard(rw, r) {
			return
		}
		_, value, ok := session(r)
		if !ok {
			httpFailure(rw, 401, "unauthorized")
			return
		}
		writeJSON(rw, 200, map[string]any{"csrf": value.CSRF, "expiresAt": value.Expires})
	})
	mux.HandleFunc("DELETE /web/session", func(rw http.ResponseWriter, r *http.Request) {
		if !guard(rw, r) {
			return
		}
		id, value, ok := session(r)
		if !ok {
			httpFailure(rw, 401, "unauthorized")
			return
		}
		if r.Header.Get("X-CSRF-Token") != value.CSRF {
			httpFailure(rw, 403, "csrf_required")
			return
		}
		sessions.Lock()
		delete(sessions.items, id)
		sessions.Unlock()
		setCookie(rw, "", -1)
		writeJSON(rw, 200, map[string]bool{"signedOut": true})
	})
	mux.Handle("/web/api/", http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !guard(rw, r) {
			return
		}
		_, value, ok := session(r)
		if !ok {
			httpFailure(rw, 401, "unauthorized")
			return
		}
		if r.Method != "GET" && r.Header.Get("X-CSRF-Token") != value.CSRF {
			httpFailure(rw, 403, "csrf_required")
			return
		}
		check, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if ctx.Err() != nil || store.Ping(check) != nil {
			httpFailure(rw, 503, "database_unavailable")
			return
		}
		// The browser reuses exactly the machine API's scope, queue, idempotency
		// and CAS validation. No bearer token is passed through the browser.
		http.StripPrefix("/web/api", api).ServeHTTP(rw, r)
	}))
	static := webui.Handler()
	mux.Handle("GET /{$}", static)
	mux.Handle("GET /assets/", static)
}

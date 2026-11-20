package webui

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStaticAssetsAndSecurityHeaders(t *testing.T) {
	h := Handler()
	for _, path := range []string{"/", "/assets/", "/src/main.tsx", "/package.json"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if path == "/" {
			if w.Code != 200 || !strings.Contains(w.Body.String(), "lang=\"pt-BR\"") || w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal(w.Code, w.Header())
			}
		} else if w.Code != 404 {
			t.Fatal("exposed non-asset", path, w.Code)
		}
	}
}

package gitlab

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func mergedRequest() map[string]any {
	return map[string]any{"iid": 7, "project_id": 42, "source_project_id": 42, "target_project_id": 42,
		"state": "merged", "merged_at": "2026-11-15T10:00:00Z", "source_branch": "feature/one & two", "target_branch": "release/main",
		"sha": strings.Repeat("a", 40), "squash_commit_sha": strings.Repeat("b", 40)}
}

func tlsClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	c := New(server.URL+"/gitlab", "group/sub/project", "TEST_GITLAB_TOKEN")
	c.http.Transport = server.Client().Transport
	t.Setenv("TEST_GITLAB_TOKEN", "PRIVATE-TEST-SECRET")
	return c
}

func TestMergedRequestsCorrelatesProjectAndBranchesAcrossPages(t *testing.T) {
	calls := 0
	c := tlsClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "GET" || r.Header.Get("PRIVATE-TOKEN") != "PRIVATE-TEST-SECRET" ||
			!strings.HasPrefix(r.RequestURI, "/gitlab/api/v4/projects/group%2Fsub%2Fproject") {
			t.Error("wrong method, authentication or project escaping")
		}
		if !strings.HasSuffix(r.URL.Path, "/merge_requests") {
			fmt.Fprint(w, `{"id":42,"path_with_namespace":"group/sub/project"}`)
			return
		}
		q := r.URL.Query()
		if q.Get("source_branch") != "feature/one & two" || q.Get("target_branch") != "release/main" ||
			q.Get("scope") != "all" || q.Get("state") != "merged" || q.Get("per_page") != "100" {
			t.Error("branch filters were not passed as data")
		}
		if q.Get("page") == "1" {
			w.Header().Set("X-Next-Page", "2")
			bad := mergedRequest()
			bad["source_project_id"] = 99 // same branch name in a fork
			json.NewEncoder(w).Encode([]any{bad})
		} else {
			json.NewEncoder(w).Encode([]any{mergedRequest()})
		}
	})
	requests, err := c.MergedRequests(context.Background(), "feature/one & two", "release/main")
	if err != nil || len(requests) != 1 || requests[0].Number != 7 || requests[0].Project != "group/sub/project" || calls != 3 {
		t.Fatalf("incorrect correlated requests: %+v, %v; calls=%d", requests, err, calls)
	}
}

func TestUnrelatedOrUnmergedMetadataIsIgnored(t *testing.T) {
	for _, field := range []string{"project_id", "source_project_id", "target_project_id", "state", "merged_at", "source_branch", "target_branch", "sha", "iid"} {
		t.Run(field, func(t *testing.T) {
			c := tlsClient(t, func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/merge_requests") {
					fmt.Fprint(w, `{"id":42,"path_with_namespace":"group/sub/project"}`)
					return
				}
				mr := mergedRequest()
				switch field {
				case "project_id", "source_project_id", "target_project_id", "iid":
					mr[field] = 0
				case "merged_at":
					mr[field] = nil
				default:
					mr[field] = "other"
				}
				json.NewEncoder(w).Encode([]any{mr})
			})
			requests, err := c.MergedRequests(context.Background(), "feature/one & two", "release/main")
			if err != nil || len(requests) != 0 {
				t.Fatalf("unrelated metadata accepted: %+v %v", requests, err)
			}
		})
	}
}

func TestUnavailableResponsesAreBoundedAndRedacted(t *testing.T) {
	for _, scenario := range []string{"unauthorized", "forbidden", "not_found", "rate_limit", "server_error", "redirect", "invalid_json", "oversize", "wrong_project", "null", "pagination", "page_limit", "missing_token"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			c := tlsClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if !strings.HasSuffix(r.URL.Path, "/merge_requests") {
					if scenario == "wrong_project" {
						fmt.Fprint(w, `{"id":42,"path_with_namespace":"other/project"}`)
						return
					}
					fmt.Fprint(w, `{"id":42,"path_with_namespace":"group/sub/project"}`)
					return
				}
				switch scenario {
				case "unauthorized":
					w.WriteHeader(401)
				case "forbidden":
					w.WriteHeader(403)
				case "not_found":
					w.WriteHeader(404)
				case "rate_limit":
					w.Header().Set("Retry-After", "3600")
					w.WriteHeader(429)
				case "server_error":
					w.WriteHeader(500)
				case "redirect":
					w.Header().Set("Location", "/steal?token=PRIVATE-TEST-SECRET")
					w.WriteHeader(302)
				case "invalid_json":
					fmt.Fprint(w, "PRIVATE-TEST-SECRET")
				case "oversize":
					fmt.Fprint(w, strings.Repeat(" ", maxResponse+1))
				case "null":
					fmt.Fprint(w, "null")
				case "pagination":
					w.Header().Set("X-Next-Page", "99")
					fmt.Fprint(w, "[]")
				case "page_limit":
					page := r.URL.Query().Get("page")
					w.Header().Set("X-Next-Page", string(page[0]+1))
					json.NewEncoder(w).Encode([]any{mergedRequest()})
				}
			})
			if scenario == "missing_token" {
				t.Setenv("TEST_GITLAB_TOKEN", "")
			}
			requests, err := c.MergedRequests(context.Background(), "feature/one & two", "release/main")
			if err == nil || len(requests) != 0 || strings.Contains(err.Error(), "PRIVATE-TEST-SECRET") {
				t.Fatalf("failure not conservative/redacted: %+v %v", requests, err)
			}
			if calls > 1+maxPages || scenario == "redirect" && calls != 2 || scenario == "missing_token" && calls != 0 {
				t.Fatalf("unbounded request or redirect followed: %d", calls)
			}
		})
	}
}

func TestCancellationAndAnonymousAccess(t *testing.T) {
	calls := 0
	c := tlsClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("PRIVATE-TOKEN") != "" {
			t.Error("anonymous request sent a token")
		}
		if strings.HasSuffix(r.URL.Path, "/merge_requests") {
			fmt.Fprint(w, "[]")
		} else {
			fmt.Fprint(w, `{"id":42,"path_with_namespace":"group/sub/project"}`)
		}
	})
	c.tokenEnvironment = ""
	if _, err := c.MergedRequests(context.Background(), "feature/one & two", "release/main"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.MergedRequests(ctx, "feature/one & two", "release/main"); err == nil || calls != 2 {
		t.Fatal("cancellation ignored")
	}
}

func TestInFlightTimeoutDoesNotExposeTransportErrors(t *testing.T) {
	c := tlsClient(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	c.http.Timeout = 20 * time.Millisecond
	started := time.Now()
	requests, err := c.MergedRequests(context.Background(), "feature/one", "main")
	if err != unavailable || len(requests) != 0 || time.Since(started) > time.Second {
		t.Fatalf("timeout did not bound or redact transport: %+v %v", requests, err)
	}
}

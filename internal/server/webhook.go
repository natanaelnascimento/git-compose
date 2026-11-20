package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

// One project secret authorizes hints only for existing scopes of this alias.
// It grants neither operator API access nor control over the Git remote.
type GitLabWebhook struct {
	Repository       string `yaml:"repository"`
	ProjectID        int64  `yaml:"projectID"`
	TokenEnvironment string `yaml:"tokenEnvironment"`
	Token            string `yaml:"-" json:"-"`
}

func (s *Settings) loadWebhooks() error {
	seen := map[string]bool{}
	for i := range s.GitLabWebhooks {
		h := &s.GitLabWebhooks[i]
		g := s.Installation.GitLab(h.Repository)
		authorized := false
		for _, scope := range s.Scopes {
			authorized = authorized || scope.Repository == h.Repository
		}
		if g == nil || !authorized || seen[h.Repository] || h.ProjectID < 1 || !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(h.TokenEnvironment) {
			return fmt.Errorf("webhook exige alias GitLab autorizado, projectID positivo e tokenEnvironment válido, sem duplicatas")
		}
		h.Token = os.Getenv(h.TokenEnvironment)
		if len(h.Token) < 32 || strings.ContainsAny(h.Token, " \r\n\t") || h.Token == s.Token || (g.TokenEnvironment != "" && h.Token == os.Getenv(g.TokenEnvironment)) {
			return fmt.Errorf("webhook exige segredo próprio de pelo menos 32 caracteres pela variável configurada")
		}
		for j := 0; j < i; j++ {
			if s.GitLabWebhooks[j].Token == h.Token {
				return fmt.Errorf("cada projeto de webhook exige segredo distinto")
			}
		}
		seen[h.Repository] = true
	}
	return nil
}

var eventUUID = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

func webhookJob(scope Scope, uuid, event string, body []byte) Job {
	key := sha256.Sum256([]byte(scope.Repository + "\x00" + scope.Composition + "\x00" + strings.ToLower(uuid)))
	digest := sha256.Sum256(append([]byte(event+"\x00"), body...))
	return Job{ID: "hook-" + hex.EncodeToString(key[:]), Repository: scope.Repository, Composition: scope.Composition, Action: "reconcile", RequestDigest: hex.EncodeToString(digest[:])}
}

func webhookHandler(ctx context.Context, s Settings, store jobStore) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope, ok := s.scope(r.PathValue("repository"), r.PathValue("composition"))
		var hook *GitLabWebhook
		for i := range s.GitLabWebhooks {
			if s.GitLabWebhooks[i].Repository == scope.Repository {
				hook = &s.GitLabWebhooks[i]
			}
		}
		if !ok || hook == nil {
			httpFailure(w, 404, "webhook_not_found")
			return
		}
		if r.Header.Get("Origin") != "" {
			httpFailure(w, 403, "origin_not_allowed")
			return
		}
		expected := sha256.Sum256([]byte(hook.Token))
		supplied := sha256.Sum256([]byte(r.Header.Get("X-Gitlab-Token")))
		if hook.Token == "" || subtle.ConstantTimeCompare(expected[:], supplied[:]) != 1 {
			httpFailure(w, 401, "unauthorized")
			return
		}
		if ctx.Err() != nil {
			httpFailure(w, 503, "unavailable")
			return
		}
		contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if contentType != "application/json" {
			httpFailure(w, 415, "json_required")
			return
		}
		uuid, event := r.Header.Get("X-Gitlab-Event-UUID"), r.Header.Get("X-Gitlab-Event")
		if !eventUUID.MatchString(uuid) {
			httpFailure(w, 400, "event_uuid_required")
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			httpFailure(w, 413, "payload_too_large_or_unreadable")
			return
		}
		// Ignore provider fields we do not consume, including commits/SHAs and
		// repository URLs. They never become execution inputs or credentials.
		var body struct {
			Kind    string `json:"object_kind"`
			Ref     string `json:"ref"`
			Project struct {
				ID   int64  `json:"id"`
				Path string `json:"path_with_namespace"`
				URL  string `json:"web_url"`
			} `json:"project"`
		}
		if json.Unmarshal(data, &body) != nil || body.Kind == "" {
			httpFailure(w, 400, "invalid_event")
			return
		}
		g := s.Installation.GitLab(scope.Repository)
		if g == nil || body.Project.ID != hook.ProjectID || body.Project.Path != g.Project || body.Project.URL != g.URL+"/"+g.Project {
			httpFailure(w, 403, "project_not_allowed")
			return
		}
		if (event != "Push Hook" || body.Kind != "push") && (event != "Merge Request Hook" || body.Kind != "merge_request") {
			httpFailure(w, 400, "unsupported_event")
			return
		}
		if body.Kind == "push" {
			branch := strings.TrimPrefix(body.Ref, "refs/heads/")
			if branch == body.Ref || !composition.ValidBranch(branch) {
				httpFailure(w, 400, "invalid_push_ref")
				return
			}
			managed := branch == "git-compose" || strings.HasPrefix(branch, "git-compose/")
			for _, authorized := range s.Scopes {
				managed = managed || (authorized.Repository == scope.Repository && branch == authorized.Target)
			}
			if managed {
				// Our own control/publication pushes must not feed an endless
				// webhook -> job -> control push cycle. Tags are unsupported.
				writeJSON(w, 200, map[string]string{"status": "ignored_managed_ref"})
				return
			}
		}
		j, err := store.EnqueueWebhook(r.Context(), webhookJob(scope, uuid, event, data))
		if errors.Is(err, ErrCapacity) {
			httpFailure(w, 503, "capacity_exceeded")
			return
		}
		if errors.Is(err, ErrInspectionRequired) {
			httpFailure(w, 409, "inspection_required")
			return
		}
		if errors.Is(err, ErrEventConflict) {
			httpFailure(w, 409, "event_uuid_conflict")
			return
		}
		if errors.Is(err, ErrBusy) {
			// Do not acknowledge an unrecorded hint while another operation is
			// active: the remote may have changed after its snapshot capture.
			w.Header().Set("Retry-After", "5")
			httpFailure(w, 503, "repository_busy")
			return
		}
		if err != nil {
			httpFailure(w, 503, "database_unavailable")
			return
		}
		// A webhook secret cannot retrieve reports, inspection or revisions.
		writeJSON(w, 202, map[string]string{"id": j.ID, "state": j.State})
	})
}

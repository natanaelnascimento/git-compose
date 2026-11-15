// Package gitlab adapts read-only GitLab metadata to the Core's optional port.
package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

const maxResponse = 2 << 20
const maxPages = 5

var unavailable = errors.New("metadados GitLab indisponíveis ou inconclusivos")

type Client struct {
	base, project, tokenEnvironment string
	http                            *http.Client
}

// New receives settings validated against the catalog's Git remote. Tokens are
// read only when needed and never become part of a report or error message.
func New(base, project, tokenEnvironment string) *Client {
	return &Client{base: base, project: project, tokenEnvironment: tokenEnvironment, http: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *Client) get(ctx context.Context, endpoint string, target any) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v4/projects/"+url.PathEscape(c.project)+endpoint, nil)
	if err != nil {
		return nil, unavailable
	}
	if c.tokenEnvironment != "" {
		token := os.Getenv(c.tokenEnvironment)
		if token == "" || strings.ContainsAny(token, "\r\n") {
			return nil, unavailable
		}
		req.Header.Set("PRIVATE-TOKEN", token)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, unavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, unavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse || json.Unmarshal(data, target) != nil {
		return nil, unavailable
	}
	return resp.Header, nil
}

func (c *Client) MergedRequests(ctx context.Context, source, target string) ([]composition.MergeRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var project struct {
		ID   int    `json:"id"`
		Path string `json:"path_with_namespace"`
	}
	if _, err := c.get(ctx, "", &project); err != nil || project.ID <= 0 || project.Path != c.project {
		return nil, unavailable
	}
	var requests []composition.MergeRequest
	for page := 1; page <= maxPages; page++ {
		var batch []struct {
			Number        int        `json:"iid"`
			Project       int        `json:"project_id"`
			SourceProject int        `json:"source_project_id"`
			TargetProject int        `json:"target_project_id"`
			State         string     `json:"state"`
			MergedAt      *time.Time `json:"merged_at"`
			Source        string     `json:"source_branch"`
			Target        string     `json:"target_branch"`
			SHA           string     `json:"sha"`
			Merge         string     `json:"merge_commit_sha"`
			Squash        string     `json:"squash_commit_sha"`
		}
		q := url.Values{"state": {"merged"}, "scope": {"all"}, "source_branch": {source}, "target_branch": {target}, "per_page": {"100"}, "page": {strconv.Itoa(page)}}
		headers, err := c.get(ctx, "/merge_requests?"+q.Encode(), &batch)
		if err != nil || batch == nil || len(batch) > 100 {
			return nil, unavailable
		}
		for _, mr := range batch {
			if mr.Project != project.ID || mr.SourceProject != project.ID || mr.TargetProject != project.ID ||
				mr.State != "merged" || mr.MergedAt == nil || mr.MergedAt.IsZero() || mr.Source != source || mr.Target != target ||
				mr.Number <= 0 || !composition.ValidObjectID(mr.SHA) {
				continue
			}
			// Invalid result SHAs are discarded rather than exposed as data.
			if !composition.ValidObjectID(mr.Merge) {
				mr.Merge = ""
			}
			if !composition.ValidObjectID(mr.Squash) {
				mr.Squash = ""
			}
			requests = append(requests, composition.MergeRequest{Project: c.project, Number: mr.Number, SourceSHA: mr.SHA, MergeCommit: mr.Merge, SquashCommit: mr.Squash})
		}
		next := headers.Get("X-Next-Page")
		if next == "" && len(batch) < 100 {
			return requests, nil
		}
		if next != "" && next != strconv.Itoa(page+1) {
			return nil, unavailable
		}
	}
	// Never present a partial search as complete or follow untrusted Link URLs.
	return nil, unavailable
}

package config

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Only a reference to an environment variable is persisted, never its value.
type GitLab struct {
	URL              string `yaml:"url"`
	Project          string `yaml:"project"`
	TokenEnvironment string `yaml:"tokenEnvironment,omitempty"`
}

var environmentName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var projectPath = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+$`)

func (g *GitLab) validate(remote string) error {
	invalid := fmt.Errorf("exige URL HTTPS sem credenciais/query/fragmento, project correspondente ao remoto e tokenEnvironment válido")
	u, err := url.Parse(g.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" ||
		(g.TokenEnvironment != "" && !environmentName.MatchString(g.TokenEnvironment)) || !projectPath.MatchString(g.Project) {
		return invalid
	}
	for _, part := range strings.Split(g.Project, "/") {
		if part == "." || part == ".." || strings.HasPrefix(part, ".") {
			return invalid
		}
	}
	prefix := strings.TrimSuffix(u.Path, "/")
	if prefix != "" && (path.Clean(prefix) != prefix || strings.ContainsAny(prefix, "\r\n\t ")) {
		return invalid
	}
	host, repoPath := "", ""
	if parts := scpRemote.FindStringSubmatch(remote); len(parts) > 0 {
		host, repoPath = parts[2], parts[3]
	} else if r, err := url.Parse(remote); err == nil {
		host, repoPath = r.Hostname(), strings.TrimPrefix(r.Path, "/")
		if r.Scheme == "https" || r.Scheme == "http" {
			if r.Scheme != u.Scheme || !strings.EqualFold(r.Host, u.Host) {
				return invalid
			}
			repoPath = strings.TrimPrefix(r.Path, prefix+"/")
		} else if r.Scheme != "ssh" {
			return invalid
		}
	}
	if !strings.EqualFold(host, u.Hostname()) || strings.TrimSuffix(repoPath, ".git") != g.Project {
		return invalid
	}
	g.URL = strings.TrimSuffix(g.URL, "/")
	return nil
}

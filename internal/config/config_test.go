package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

const installationYAML = "schemaVersion: 1\nrepositories:\n  - id: one\n    remote: ./one.git\n  - id: two\n    remote: ./two.git\n"
const definitionYAML = "schemaVersion: 1\nid: sample\nrepository: two\nbase: main\nsources: [feature/one, feature/two]\n"

func TestCatalogAndPaths(t *testing.T) {
	dir := t.TempDir()
	i, d, err := Load(writeConfig(t, dir, "installation.yaml", installationYAML), writeConfig(t, dir, "definition.yaml", definitionYAML))
	if err != nil {
		t.Fatal(err)
	}
	if i.Remote(d.Repository) != filepath.Join(dir, "two.git") || i.StateDirectory != filepath.Join(dir, ".git-compose") {
		t.Fatalf("wrong repository or paths: %+v", i)
	}
}

func TestStrictYAMLAndValidation(t *testing.T) {
	for _, test := range []struct{ name, installation, definition string }{
		{"unknown field", installationYAML + "polling: {}\n", definitionYAML},
		{"duplicate key", installationYAML + "schemaVersion: 1\n", definitionYAML},
		{"multiple documents", installationYAML + "---\n{}\n", definitionYAML},
		{"duplicate repo", strings.Replace(installationYAML, "id: two", "id: one", 1), definitionYAML},
		{"unknown repo", installationYAML, strings.Replace(definitionYAML, "repository: two", "repository: missing", 1)},
		{"invalid schema", installationYAML, strings.Replace(definitionYAML, "schemaVersion: 1", "schemaVersion: draft-1", 1)},
		{"unsupported policy", installationYAML, definitionYAML + "publication: {mode: automatic}\n"},
		{"missing base", installationYAML, strings.Replace(definitionYAML, "base: main\n", "", 1)},
		{"URL secret", strings.Replace(installationYAML, "./one.git", "https://user:PRIVATE-TOKEN@example.com/repo.git", 1), definitionYAML},
		{"option injection", installationYAML, strings.Replace(definitionYAML, "feature/one", "--upload-pack=PRIVATE-TOKEN", 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			_, _, err := Load(writeConfig(t, dir, "i.yaml", test.installation), writeConfig(t, dir, "d.yaml", test.definition))
			if err == nil {
				t.Fatal("accepted invalid input")
			}
			if strings.Contains(err.Error(), "PRIVATE-TOKEN") {
				t.Fatal("secret leaked in error")
			}
		})
	}
}

func TestRemoteTransports(t *testing.T) {
	for _, remote := range []string{"https://example.com/repo.git", "http://example.com/repo.git", "ssh://git@example.com/team/repo.git", "git@example.com:team/repo.git", "/tmp/repo.git", "./repo with spaces.git", "file:///tmp/repo.git"} {
		if _, err := ResolveRemote(remote, "/tmp"); err != nil {
			t.Errorf("rejected %q: %v", remote, err)
		}
	}
	for _, remote := range []string{"", "-oProxyCommand=evil", "ext::sh evil", "foo://host/repo", "ssh://git:secret@example.com/repo", "https://secret@example.com/repo", "https://example.com/repo?token=secret", "ssh://-host/repo", "file://host/tmp/repo", "git@example.com:-option", "repo\nname"} {
		if _, err := ResolveRemote(remote, "/tmp"); err == nil {
			t.Errorf("accepted %q", remote)
		}
	}
}

func TestOptionalGitLabSettingsMustMatchRemote(t *testing.T) {
	for _, remote := range []string{"https://gitlab.example.com/team/app.git", "git@gitlab.example.com:team/app.git", "ssh://git@gitlab.example.com:2222/team/app.git"} {
		dir := t.TempDir()
		yaml := "schemaVersion: 1\nrepositories:\n  - id: app\n    remote: " + remote + "\n    gitlab:\n      url: https://gitlab.example.com/\n      project: team/app\n      tokenEnvironment: GITLAB_READ_TOKEN\n"
		i, err := LoadInstallation(writeConfig(t, dir, "i.yaml", yaml))
		if err != nil || i.GitLab("app") == nil || i.GitLab("app").URL != "https://gitlab.example.com" {
			t.Fatalf("valid integration rejected: %+v %v", i, err)
		}
	}
	for _, change := range []struct{ url, project, env, remote string }{
		{"http://gitlab.example.com", "team/app", "TOKEN", "https://gitlab.example.com/team/app.git"},
		{"https://PRIVATE-TOKEN@gitlab.example.com", "team/app", "TOKEN", "https://gitlab.example.com/team/app.git"},
		{"https://gitlab.example.com?token=PRIVATE-TOKEN", "team/app", "TOKEN", "https://gitlab.example.com/team/app.git"},
		{"https://gitlab.example.com/#PRIVATE-TOKEN", "team/app", "TOKEN", "https://gitlab.example.com/team/app.git"},
		{"https://gitlab.example.com", "other/app", "TOKEN", "https://gitlab.example.com/team/app.git"},
		{"https://gitlab.example.com", "team/app", "TOKEN", "https://other.example.com/team/app.git"},
		{"https://gitlab.example.com", "team/app", "PRIVATE-TOKEN", "https://gitlab.example.com/team/app.git"},
		{"https://gitlab.example.com", "team/../app", "TOKEN", "https://gitlab.example.com/team/../app.git"},
		{"https://gitlab.example.com", "team/app", "TOKEN", "./app.git"},
		{"https://gitlab.example.com/../api", "team/app", "TOKEN", "https://gitlab.example.com/../api/team/app.git"},
	} {
		dir := t.TempDir()
		yaml := "schemaVersion: 1\nrepositories:\n  - id: app\n    remote: " + change.remote + "\n    gitlab:\n      url: '" + change.url + "'\n      project: " + change.project + "\n      tokenEnvironment: " + change.env + "\n"
		_, err := LoadInstallation(writeConfig(t, dir, "i.yaml", yaml))
		if err == nil || strings.Contains(err.Error(), "PRIVATE-TOKEN") {
			t.Fatalf("invalid integration accepted or secret exposed: %v", err)
		}
	}
	g := &GitLab{URL: "https://gitlab.example.com/gitlab", Project: "group/app"}
	if err := g.validate("https://gitlab.example.com/gitlab/group/app.git"); err != nil {
		t.Fatal(err)
	}
}

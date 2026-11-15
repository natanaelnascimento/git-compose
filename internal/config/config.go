// Package config reads the versioned local YAML contract. It never logs values
// from configuration files, which may contain mistakenly supplied credentials.
package config

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"go.yaml.in/yaml/v3"
)

type Repository struct {
	ID     string  `yaml:"id"`
	Remote string  `yaml:"remote"`
	GitLab *GitLab `yaml:"gitlab,omitempty"`
}

type Installation struct {
	SchemaVersion  int          `yaml:"schemaVersion"`
	Repositories   []Repository `yaml:"repositories"`
	StateDirectory string       `yaml:"stateDirectory"`
}

func decode(path, label string, target any) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("não foi possível abrir %s", label)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(b) > 1<<20 {
		return fmt.Errorf("%s excede 1 MiB ou não pôde ser lida", label)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(b))
	decoder.KnownFields(true)
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("%s: YAML inválido, campo desconhecido ou tipo incorreto", label)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("%s deve conter exatamente um documento YAML", label)
	}
	return nil
}

func Load(installationPath, definitionPath string) (Installation, composition.Definition, error) {
	installation, err := LoadInstallation(installationPath)
	var definition composition.Definition
	if err != nil {
		return installation, definition, err
	}
	if err := decode(definitionPath, "definição", &definition); err != nil {
		return installation, definition, err
	}
	if err := definition.Validate(); err != nil {
		return installation, definition, err
	}
	if installation.Remote(definition.Repository) == "" {
		return installation, definition, fmt.Errorf("repository da definição não pertence ao catálogo")
	}
	return installation, definition, nil
}

func LoadInstallation(installationPath string) (Installation, error) {
	var installation Installation
	if err := decode(installationPath, "configuração", &installation); err != nil {
		return installation, err
	}
	if installation.SchemaVersion != 1 || len(installation.Repositories) == 0 {
		return installation, fmt.Errorf("configuração exige schemaVersion: 1 e catálogo não vazio")
	}
	base, err := filepath.Abs(filepath.Dir(installationPath))
	if err != nil {
		return installation, fmt.Errorf("diretório de configuração inválido")
	}
	seen := map[string]bool{}
	for i := range installation.Repositories {
		repo := &installation.Repositories[i]
		if !composition.ValidID(repo.ID) || seen[repo.ID] {
			return installation, fmt.Errorf("catálogo contém id inválido ou duplicado")
		}
		seen[repo.ID] = true
		remote, err := ResolveRemote(repo.Remote, base)
		if err != nil {
			return installation, fmt.Errorf("repositories[%d].remote: %s", i, err)
		}
		repo.Remote = remote
		if repo.GitLab != nil {
			if err := repo.GitLab.validate(remote); err != nil {
				return installation, fmt.Errorf("repositories[%d].gitlab: %s", i, err)
			}
		}
	}
	if installation.StateDirectory == "" {
		installation.StateDirectory = ".git-compose"
	}
	if !filepath.IsAbs(installation.StateDirectory) {
		installation.StateDirectory = filepath.Join(base, installation.StateDirectory)
	}
	installation.StateDirectory = filepath.Clean(installation.StateDirectory)
	return installation, nil
}

func (i Installation) Remote(id string) string {
	for _, repo := range i.Repositories {
		if repo.ID == id {
			return repo.Remote
		}
	}
	return ""
}

func (i Installation) GitLab(id string) *GitLab {
	for _, repo := range i.Repositories {
		if repo.ID == id {
			return repo.GitLab
		}
	}
	return nil
}

var sshName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
var scpRemote = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9._-]*)@([a-zA-Z0-9][a-zA-Z0-9._-]*):(.+)$`)

// ResolveRemote deliberately excludes remote helpers, URL credentials, query
// strings and fragments. Local paths are relative to the installation file.
func ResolveRemote(remote, base string) (string, error) {
	invalid := fmt.Errorf("use caminho local, file://, https://, http://, ssh:// ou usuário@host:caminho; sem senhas, tokens, query ou fragmento")
	if remote == "" || strings.HasPrefix(remote, "-") || strings.IndexFunc(remote, unicode.IsControl) >= 0 {
		return "", invalid
	}
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return "", invalid
		}
		switch u.Scheme {
		case "http", "https":
			if u.User != nil || u.Hostname() == "" {
				return "", invalid
			}
		case "ssh":
			if !sshName.MatchString(u.Hostname()) || u.Path == "" {
				return "", invalid
			}
			if u.User != nil {
				if _, password := u.User.Password(); password || !sshName.MatchString(u.User.Username()) {
					return "", invalid
				}
			}
		case "file":
			if u.User != nil || (u.Host != "" && u.Host != "localhost") || !filepath.IsAbs(u.Path) {
				return "", invalid
			}
			return filepath.Clean(u.Path), nil
		default:
			return "", invalid
		}
		return remote, nil
	}
	if matches := scpRemote.FindStringSubmatch(remote); len(matches) > 0 && !strings.HasPrefix(matches[3], "-") {
		return remote, nil
	}
	if strings.Contains(remote, ":") {
		return "", invalid
	}
	if !filepath.IsAbs(remote) {
		remote = filepath.Join(base, remote)
	}
	return filepath.Clean(remote), nil
}

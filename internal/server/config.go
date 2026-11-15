// Package server adapts the existing composition use cases to an optional HTTP
// service. PostgreSQL stores operations, never canonical composition definitions.
package server

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"github.com/natanaelnascimento/git-compose/internal/config"
	"go.yaml.in/yaml/v3"
)

type Scope struct {
	Repository  string `yaml:"repository" json:"repository"`
	Composition string `yaml:"composition" json:"composition"`
	Target      string `yaml:"target" json:"target"`
}

type Settings struct {
	SchemaVersion       int                 `yaml:"schemaVersion"`
	InstallationPath    string              `yaml:"installation"`
	Listen              string              `yaml:"listen"`
	DatabaseEnvironment string              `yaml:"databaseEnvironment"`
	TokenEnvironment    string              `yaml:"tokenEnvironment"`
	TimeoutSeconds      int                 `yaml:"timeoutSeconds"`
	Scopes              []Scope             `yaml:"scopes"`
	Installation        config.Installation `yaml:"-"`
	DatabaseURL         string              `yaml:"-"`
	Token               string              `yaml:"-"`
}

func LoadSettings(path string) (Settings, error) {
	var s Settings
	f, err := os.Open(path)
	if err != nil {
		return s, fmt.Errorf("configuração do servidor indisponível")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return s, fmt.Errorf("configuração do servidor indisponível ou excede 1 MiB")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if decoder.Decode(&s) != nil {
		return s, fmt.Errorf("YAML do servidor inválido")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return s, fmt.Errorf("exige um documento YAML")
	}
	if s.Listen == "" {
		s.Listen = "127.0.0.1:8080"
	}
	if s.TimeoutSeconds == 0 {
		s.TimeoutSeconds = 300
	}
	envName := regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	if s.SchemaVersion != 1 || s.InstallationPath == "" || !envName.MatchString(s.DatabaseEnvironment) || !envName.MatchString(s.TokenEnvironment) || s.TimeoutSeconds < 1 || s.TimeoutSeconds > 3600 || len(s.Scopes) == 0 {
		return s, fmt.Errorf("configuração do servidor incompleta ou inválida")
	}
	host, port, err := net.SplitHostPort(s.Listen)
	portNumber, portErr := strconv.Atoi(port)
	if err != nil || net.ParseIP(host) == nil || portErr != nil || portNumber < 1 || portNumber > 65535 {
		return s, fmt.Errorf("listen exige IP e porta explícitos")
	}
	if !filepath.IsAbs(s.InstallationPath) {
		s.InstallationPath = filepath.Join(filepath.Dir(path), s.InstallationPath)
	}
	s.Installation, err = config.LoadInstallation(s.InstallationPath)
	if err != nil {
		return s, err
	}
	seen := map[string]bool{}
	for _, scope := range s.Scopes {
		key := scope.Repository + "/" + scope.Composition
		if s.Installation.Remote(scope.Repository) == "" || !composition.ValidID(scope.Composition) || !composition.ValidBranch(scope.Target) || scope.Target == "git-compose" || strings.HasPrefix(scope.Target, "git-compose/") || seen[key] {
			return s, fmt.Errorf("escopo inválido ou duplicado")
		}
		seen[key] = true
	}
	s.DatabaseURL, s.Token = os.Getenv(s.DatabaseEnvironment), os.Getenv(s.TokenEnvironment)
	if s.DatabaseURL == "" || len(s.Token) < 32 || strings.ContainsAny(s.Token, " \r\n\t") {
		return s, fmt.Errorf("forneça URL PostgreSQL e token de pelo menos 32 caracteres pelas variáveis configuradas")
	}
	return s, nil
}

func (s Settings) Timeout() time.Duration { return time.Duration(s.TimeoutSeconds) * time.Second }

func (s Settings) scope(repository, id string) (Scope, bool) {
	for _, scope := range s.Scopes {
		if scope.Repository == repository && scope.Composition == id {
			return scope, true
		}
	}
	return Scope{}, false
}

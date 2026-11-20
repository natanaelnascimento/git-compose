package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsSecretsScopesAndRelativePaths(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TEST_SERVER_DATABASE", "postgres://private-credential@localhost/test")
	t.Setenv("TEST_SERVER_TOKEN", strings.Repeat("secret", 8))
	installation := "schemaVersion: 1\nrepositories:\n  - id: app\n    remote: ./remote.git\n"
	if err := os.WriteFile(filepath.Join(dir, "installation.yaml"), []byte(installation), 0600); err != nil {
		t.Fatal(err)
	}
	original := "schemaVersion: 1\ninstallation: installation.yaml\ndatabaseEnvironment: TEST_SERVER_DATABASE\ntokenEnvironment: TEST_SERVER_TOKEN\nscopes:\n  - repository: app\n    composition: hml\n    target: compose/hml\n"
	path := filepath.Join(dir, "server.yaml")
	load := func(data string) (Settings, error) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return LoadSettings(path)
	}
	s, err := load(original)
	if err != nil || s.Listen != "127.0.0.1:8080" || s.Installation.Remote("app") != filepath.Join(dir, "remote.git") || s.TimeoutSeconds != 300 {
		t.Fatalf("%+v %v", s, err)
	}
	if s.Polling != nil {
		t.Fatal("polling enabled by default")
	}
	if s.Retention != nil || s.Capacity != (CapacitySettings{}) {
		t.Fatal("maintenance enabled by default")
	}
	s, err = load(original + "retention:\n  enabled: true\n  keepFor: 48h\n  interval: 5m\n  batchSize: 10\ncapacity:\n  maxStateBytes: 1048576\n  maxResultBytes: 1024\n")
	if err != nil || s.Retention == nil || !s.Retention.Enabled || s.Capacity.MaxStateBytes != 1048576 || s.Capacity.MaxResultBytes != 1024 {
		t.Fatal("maintenance settings", err)
	}
	s, err = load(original + "polling:\n  enabled: true\n  jitter: 0\n")
	if err != nil || s.Polling == nil || !s.Polling.Enabled {
		t.Fatalf("polling config: %+v %v", s, err)
	}
	options, err := s.Polling.Options()
	if err != nil || options.Interval.Seconds() != 30 || options.MaxBackoff.Seconds() != 300 || options.Jitter != 0 {
		t.Fatalf("polling defaults: %+v %v", options, err)
	}
	for _, data := range []string{
		original + "unknown: true\n", original + "---\n{}", original + "timeoutSeconds: -1\n",
		original + "listen: localhost:8080\n", strings.Replace(original, "repository: app", "repository: absent", 1),
		strings.Replace(original, "target: compose/hml", "target: git-compose/control", 1),
		original + "  - repository: app\n    composition: hml\n    target: compose/other\n",
		original + "polling:\n  enabled: true\n  interval: 0s\n",
		original + "polling:\n  interval: invalid\n",
		original + "polling:\n  interval: 1m\n  maxBackoff: 30s\n",
		original + "polling:\n  jitter: .nan\n",
		original + "polling:\n  jitter: 1\n",
		original + "retention:\n  keepFor: 0s\n",
		original + "retention:\n  interval: 10s\n",
		original + "retention:\n  batchSize: -1\n",
		original + "capacity:\n  maxStateBytes: -1\n",
		original + "capacity:\n  maxResultBytes: -1\n",
	} {
		_, err := load(data)
		if err == nil {
			t.Fatalf("accepted invalid settings: %s", data)
		}
		if strings.Contains(fmt.Sprint(err), "private-credential") {
			t.Fatal("secret leaked")
		}
	}
	t.Setenv("TEST_SERVER_TOKEN", "short")
	if _, err = load(original); err == nil {
		t.Fatal("accepted weak token")
	}
}

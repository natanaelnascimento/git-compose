// Package gitcli implements composition.Git using Git processes in a private
// repository. Shared operations write only validated coordination/revision/target
// refs with explicit CAS. No operation uses the user's checkout for composition.
package gitcli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

type setting struct{ key, value string }

type Client struct {
	directory    string
	runDirectory string
	executable   string
	auth         []setting
	version      string
	initialized  bool
	observedRefs map[string]string
}

func New(runDirectory string) *Client {
	return &Client{directory: filepath.Join(runDirectory, "repository"), runDirectory: runDirectory, executable: "git"}
}

func baseEnvironment() []string {
	var env []string
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if !strings.HasPrefix(key, "GIT_") && key != "LC_ALL" && key != "LANG" && key != "LANGUAGE" {
			env = append(env, item)
		}
	}
	return append(env, "LC_ALL=C", "LANG=C")
}

func (g *Client) environment(network bool) []string {
	env := append(baseEnvironment(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_CEILING_DIRECTORIES="+filepath.Dir(g.runDirectory),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=file:http:https:ssh",
		"GIT_AUTHOR_NAME=Git Compose", "GIT_AUTHOR_EMAIL=git-compose@localhost",
		"GIT_COMMITTER_NAME=Git Compose", "GIT_COMMITTER_EMAIL=git-compose@localhost",
	)
	settings := []setting{
		{"core.hooksPath", filepath.Join(g.runDirectory, "disabled-hooks")},
		{"core.attributesFile", os.DevNull}, {"core.fsmonitor", "false"},
		{"core.autocrlf", "false"}, {"core.eol", "lf"},
		{"commit.gpgsign", "false"}, {"tag.gpgsign", "false"},
		{"merge.autoStash", "false"}, {"merge.renormalize", "false"},
		{"gc.auto", "0"}, {"maintenance.auto", "false"},
		{"submodule.recurse", "false"}, {"fetch.recurseSubmodules", "false"},
		{"fetch.writeCommitGraph", "false"}, {"fetch.fsckObjects", "true"},
		{"transfer.fsckObjects", "true"}, {"protocol.ext.allow", "never"},
		{"init.defaultBranch", "git-compose"}, {"advice.detachedHead", "false"},
	}
	if network {
		settings = append(settings, g.auth...)
	}
	env = append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(len(settings)))
	for i, s := range settings {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, s.key), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, s.value))
	}
	return env
}

type boundedBuffer struct {
	bytes.Buffer
	overflow bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remaining := (8 << 20) - b.Len()
	if n > remaining {
		b.overflow = true
		p = p[:remaining]
	}
	_, _ = b.Buffer.Write(p)
	return n, nil
}

func (g *Client) command(ctx context.Context, dir string, env []string, args ...string) ([]byte, []byte, error) {
	return g.commandInput(ctx, dir, env, nil, args...)
}

func (g *Client) commandInput(ctx context.Context, dir string, env []string, input []byte, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, g.executable, args...)
	cmd.Dir, cmd.Env = dir, env
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	var stdout, stderr boundedBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	configureProcess(cmd)
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if stdout.overflow || stderr.overflow {
		return nil, nil, &composition.Failure{Code: "output_limit", Message: "saída do Git excedeu o limite de 8 MiB"}
	}
	return stdout.Bytes(), stderr.Bytes(), err
}

func (g *Client) run(ctx context.Context, network bool, args ...string) ([]byte, []byte, error) {
	dir := g.runDirectory
	if g.initialized {
		dir = g.directory
	}
	return g.command(ctx, dir, g.environment(network), args...)
}

func operationError(ctx context.Context, operation string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if failure, ok := err.(*composition.Failure); ok {
		return failure
	}
	// Git stderr may contain URLs, HTTP headers or credentials: never expose it.
	return &composition.Failure{Code: "git_failed", Message: "Git falhou ao " + operation + "; verifique acesso, conectividade, espaço em disco e versão do Git"}
}

var versionPattern = regexp.MustCompile(`^git version ([0-9]+)\.([0-9]+)\.`)

func (g *Client) prepare(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Join(g.runDirectory, "disabled-hooks"), 0700); err != nil {
		return operationError(ctx, "preparar workspace", err)
	}
	out, _, err := g.run(ctx, false, "--version")
	if err != nil {
		return operationError(ctx, "consultar versão", err)
	}
	match := versionPattern.FindSubmatch(out)
	if len(match) != 3 {
		return &composition.Failure{Code: "git_version", Message: "não foi possível identificar a versão do Git"}
	}
	major, _ := strconv.Atoi(string(match[1]))
	minor, _ := strconv.Atoi(string(match[2]))
	if major < 2 || (major == 2 && minor < 39) {
		return &composition.Failure{Code: "git_version", Message: "Git 2.39 ou superior é necessário"}
	}
	g.version = strings.TrimSpace(string(out))
	// Read only authentication/HTTP settings from the user's global config.
	// Other global settings (including executable filters/drivers) never enter
	// the managed repository. Credential helpers remain available for transport.
	// Reading outside a repository with an explicit discovery ceiling includes
	// both XDG and ~/.gitconfig, without importing a surrounding user checkout.
	env := append(baseEnvironment(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES="+g.runDirectory)
	out, _, err = g.command(ctx, filepath.Join(g.runDirectory, "disabled-hooks"), env, "config", "--includes", "--null", "--get-regexp", `^(credential\.|http\.)`)
	if err != nil {
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
			return operationError(ctx, "ler configuração de autenticação", err)
		}
	}
	g.auth = nil
	for _, entry := range bytes.Split(out, []byte{0}) {
		key, value, ok := strings.Cut(string(entry), "\n")
		if ok {
			g.auth = append(g.auth, setting{key, value})
		}
	}
	return nil
}

var hexSHA = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func (g *Client) observe(ctx context.Context, remote string, branches []string) ([]composition.Input, error) {
	args := []string{"ls-remote", "--refs", "--heads", "--", remote}
	for _, b := range branches {
		args = append(args, "refs/heads/"+b)
	}
	out, _, err := g.run(ctx, true, args...)
	if err != nil {
		return nil, operationError(ctx, "consultar refs remotas", err)
	}
	refs := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		sha, ref, ok := strings.Cut(line, "\t")
		if ok && hexSHA.MatchString(sha) {
			refs[ref] = sha
		}
	}
	inputs := make([]composition.Input, len(branches))
	for i, branch := range branches {
		sha, ok := refs["refs/heads/"+branch]
		if !ok {
			return nil, &composition.Failure{Code: "missing_branch", Message: fmt.Sprintf("branch %q na posição %d ausente após consulta remota bem-sucedida; nenhuma fonte foi removida", branch, i)}
		}
		inputs[i] = composition.Input{Name: branch, SHA: sha, Position: i}
	}
	return inputs, nil
}

func (g *Client) Capture(ctx context.Context, remote string, branches []string) (composition.Capture, error) {
	var capture composition.Capture
	if len(branches) == 0 {
		return capture, &composition.Failure{Code: "invalid_input", Message: "snapshot exige uma base"}
	}
	for _, b := range branches {
		if !composition.ValidBranch(b) {
			return capture, &composition.Failure{Code: "invalid_input", Message: "nome de branch inválido"}
		}
	}
	if err := g.prepare(ctx); err != nil {
		return capture, err
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		observedAt := time.Now().UTC()
		inputs, err := g.observe(ctx, remote, branches)
		if err != nil {
			return capture, err
		}
		format := "sha1"
		if len(inputs[0].SHA) == 64 {
			format = "sha256"
		}
		if !g.initialized {
			_, _, err := g.run(ctx, false, "init", "--quiet", "--object-format="+format, "--template="+filepath.Join(g.runDirectory, "disabled-hooks"), g.directory)
			if err != nil {
				return capture, operationError(ctx, "inicializar workspace", err)
			}
			g.initialized = true
		}
		args := []string{"fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--no-auto-maintenance", "--", remote}
		for i, input := range inputs {
			args = append(args, fmt.Sprintf("refs/heads/%s:refs/git-compose/capture/%d/%d", input.Name, attempt, i))
		}
		if _, _, err := g.run(ctx, true, args...); err != nil {
			if ctx.Err() != nil {
				return capture, ctx.Err()
			}
			lastErr = operationError(ctx, "buscar objetos do snapshot", err)
			continue
		}
		matches := true
		for i, input := range inputs {
			ref := fmt.Sprintf("refs/git-compose/capture/%d/%d", attempt, i)
			out, _, err := g.run(ctx, false, "rev-parse", "--verify", ref+"^{commit}")
			if err != nil || strings.TrimSpace(string(out)) != input.SHA {
				matches = false
				break
			}
		}
		if matches {
			return composition.Capture{Inputs: inputs, ObjectFormat: format, GitVersion: g.version, ObservedAt: observedAt}, nil
		}
		lastErr = &composition.Failure{Code: "snapshot_changed", Message: "refs mudaram entre consulta e fetch; limite de três capturas atingido"}
	}
	return capture, lastErr
}

func (g *Client) Checkout(ctx context.Context, sha string) error {
	if !hexSHA.MatchString(sha) {
		return &composition.Failure{Code: "invalid_input", Message: "SHA de checkout inválido"}
	}
	_, _, err := g.run(ctx, false, "checkout", "--quiet", "--detach", sha, "--")
	if err != nil {
		return operationError(ctx, "preparar base", err)
	}
	return nil
}

func (g *Client) Merge(ctx context.Context, sha string, date time.Time) (composition.MergeResult, error) {
	var result composition.MergeResult
	if !hexSHA.MatchString(sha) {
		return result, &composition.Failure{Code: "invalid_input", Message: "SHA de merge inválido"}
	}
	env := append(g.environment(false), "GIT_AUTHOR_DATE="+date.Format(time.RFC3339), "GIT_COMMITTER_DATE="+date.Format(time.RFC3339))
	_, stderr, err := g.command(ctx, g.directory, env, "merge", "--strategy=ort", "--no-ff", "--no-edit", "--no-gpg-sign", "--no-verify", "-m", "Git Compose: merge "+sha, "--", sha)
	if err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		out, _, diffErr := g.run(ctx, false, "diff", "--no-ext-diff", "--no-textconv", "--name-only", "--diff-filter=U", "-z", "--")
		if diffErr == nil && len(out) > 0 {
			for _, path := range bytes.Split(out, []byte{0}) {
				if len(path) > 0 {
					result.Conflicts = append(result.Conflicts, string(path))
				}
			}
			return result, nil
		}
		if bytes.Contains(stderr, []byte("refusing to merge unrelated histories")) {
			return result, &composition.Failure{Code: "unrelated_history", Message: "históricos não relacionados; fusão automática recusada"}
		}
		return result, operationError(ctx, "mesclar fonte", err)
	}
	result.Commit, _, err = g.Head(ctx)
	return result, err
}

func (g *Client) Head(ctx context.Context) (string, string, error) {
	out, _, err := g.run(ctx, false, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", "", operationError(ctx, "ler resultado", err)
	}
	commit := strings.TrimSpace(string(out))
	out, _, err = g.run(ctx, false, "rev-parse", "--verify", "HEAD^{tree}")
	if err != nil {
		return "", "", operationError(ctx, "ler árvore", err)
	}
	return commit, strings.TrimSpace(string(out)), nil
}

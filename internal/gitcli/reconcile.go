package gitcli

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

// Observe queries exact branch refs without fetching objects. An empty SHA
// means absent only after a successful query, never a transport failure.
func (g *Client) Observe(ctx context.Context, remote string, branches []string) (composition.Capture, error) {
	var capture composition.Capture
	if len(branches) == 0 {
		return capture, &composition.Failure{Code: "invalid_input", Message: "observação exige uma base"}
	}
	refs := make([]string, len(branches))
	for i, branch := range branches {
		if !composition.ValidBranch(branch) {
			return capture, &composition.Failure{Code: "invalid_input", Message: "nome de branch inválido"}
		}
		refs[i] = "refs/heads/" + branch
	}
	if err := g.prepare(ctx); err != nil {
		return capture, err
	}
	capture.ObservedAt, capture.GitVersion = time.Now().UTC(), g.version
	observed, err := g.remoteRefs(ctx, remote, refs...)
	if err != nil {
		return capture, err
	}
	capture.Inputs = make([]composition.Input, len(branches))
	for i, branch := range branches {
		sha := observed[refs[i]]
		capture.Inputs[i] = composition.Input{Name: branch, Position: i, SHA: sha}
		if sha != "" {
			capture.ObjectFormat = "sha1"
			if len(sha) == 64 {
				capture.ObjectFormat = "sha256"
			}
		}
	}
	return capture, nil
}

// Ancestry distinguishes unavailable objects from a proved non-ancestor.
// It never fetches an arbitrary SHA or treats an operational error as evidence.
func (g *Client) Ancestry(ctx context.Context, ancestor, descendant string) (string, error) {
	if !composition.ValidObjectID(ancestor) || !composition.ValidObjectID(descendant) {
		return "", &composition.Failure{Code: "invalid_input", Message: "SHAs de ancestralidade inválidos"}
	}
	out, _, err := g.commandInput(ctx, g.directory, g.environment(false), []byte(ancestor+"\n"+descendant+"\n"), "cat-file", "--batch-check=%(objecttype)")
	if err != nil {
		return "", operationError(ctx, "verificar objetos de ancestralidade", err)
	}
	types := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(types) != 2 {
		return "", &composition.Failure{Code: "invalid_object", Message: "resposta de objetos incompleta"}
	}
	for _, objectType := range types {
		if strings.HasSuffix(objectType, " missing") {
			return "unknown", nil
		}
		if objectType != "commit" {
			return "", &composition.Failure{Code: "invalid_object", Message: "análise de ancestralidade exige commits"}
		}
	}
	_, _, err = g.run(ctx, false, "merge-base", "--is-ancestor", ancestor, descendant)
	if err == nil {
		return "ancestor", nil
	}
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 && ctx.Err() == nil {
		return "not_ancestor", nil
	}
	return "", operationError(ctx, "verificar ancestralidade", err)
}

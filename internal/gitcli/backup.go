package gitcli

import (
	"context"
	"fmt"
	"maps"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

// BackupBundle captures canonical control, every preserved revision and managed
// destination. Only local refs are written. The caller owns a fresh workspace.
func (g *Client) BackupBundle(ctx context.Context, remote, output string) (composition.Control, map[string]string, error) {
	c, err := g.ReadControl(ctx, remote)
	if err != nil {
		return c, nil, err
	}
	if c.Version == "" {
		return c, nil, fmt.Errorf("controle compartilhado ausente")
	}
	refs := g.ObservedSharedRefs(c)
	for branch := range c.Targets {
		ref := "refs/heads/" + branch
		refs[ref] = g.observedRefs[ref]
	}
	refs[composition.ControlRef] = c.Version
	for id, revision := range c.Revisions {
		if refs[composition.RevisionPrefix+id] != revision.MetadataCommit {
			return c, nil, fmt.Errorf("revisão preservada diverge do controle")
		}
	}
	args := []string{"bundle", "create", output}
	for ref, sha := range refs {
		if sha == "" {
			if len(ref) >= len(composition.RevisionPrefix) && ref[:len(composition.RevisionPrefix)] == composition.RevisionPrefix {
				return c, nil, fmt.Errorf("revisão preservada ausente")
			}
			continue // A target can legitimately be unpublished.
		}
		if err = g.fetchRef(ctx, remote, ref, sha, ref); err != nil {
			return c, nil, err
		}
		args = append(args, ref)
	}
	observed, err := g.remoteRefs(ctx, remote)
	if err != nil {
		return c, nil, err
	}
	for ref, sha := range refs {
		if observed[ref] != sha {
			return c, nil, fmt.Errorf("remoto mudou durante backup; tente uma nova captura")
		}
	}
	if _, _, err = g.run(ctx, false, args...); err != nil {
		return c, nil, operationError(ctx, "preservar bundle", err)
	}
	return c, maps.Clone(refs), nil
}

// VerifyBundle proves that the bundle is self-contained for the recorded refs;
// it does not restore refs to a remote, or execute repository hooks/scripts.
func (g *Client) VerifyBundle(ctx context.Context, path string, refs map[string]string) error {
	if err := g.prepare(ctx); err != nil {
		return err
	}
	sha := refs[composition.ControlRef]
	if !composition.ValidObjectID(sha) {
		return fmt.Errorf("bundle sem controle válido")
	}
	format := "sha1"
	if len(sha) == 64 {
		format = "sha256"
	}
	if err := g.initRepository(ctx, format); err != nil {
		return err
	}
	if _, _, err := g.run(ctx, false, "bundle", "verify", path); err != nil {
		return operationError(ctx, "verificar bundle", err)
	}
	// Fetch validates objects and allows exact inspection, with no remote write.
	for ref, expected := range refs {
		if expected == "" {
			continue
		}
		if ref != composition.ControlRef && !validBackupRef(ref) {
			return fmt.Errorf("ref inválida no backup")
		}
		if !composition.ValidObjectID(expected) {
			return fmt.Errorf("objeto inválido no backup")
		}
		if err := g.fetchRef(ctx, path, ref, expected, ref); err != nil {
			return err
		}
	}
	return nil
}

func validBackupRef(ref string) bool {
	const heads = "refs/heads/"
	if len(ref) > len(heads) && ref[:len(heads)] == heads {
		return composition.ValidBranch(ref[len(heads):])
	}
	return len(ref) > len(composition.RevisionPrefix) && ref[:len(composition.RevisionPrefix)] == composition.RevisionPrefix && composition.ValidID(ref[len(composition.RevisionPrefix):])
}

package gitcli

import (
	"context"
	"encoding/json"
	"maps"
	"path/filepath"
	"strings"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

func (g *Client) initRepository(ctx context.Context, format string) error {
	if g.initialized {
		return nil
	}
	_, _, err := g.run(ctx, false, "init", "--quiet", "--object-format="+format, "--template="+filepath.Join(g.runDirectory, "disabled-hooks"), g.directory)
	if err != nil {
		return operationError(ctx, "inicializar coordenação", err)
	}
	g.initialized = true
	return nil
}

func (g *Client) remoteRefs(ctx context.Context, remote string, refs ...string) (map[string]string, error) {
	args := append([]string{"ls-remote", "--refs", "--", remote}, refs...)
	out, _, err := g.run(ctx, true, args...)
	if err != nil {
		return nil, operationError(ctx, "consultar coordenação remota", err)
	}
	result := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		sha, ref, ok := strings.Cut(line, "\t")
		if ok && composition.ValidObjectID(sha) {
			result[ref] = sha
		}
	}
	return result, nil
}

func (g *Client) fetchRef(ctx context.Context, remote, ref, expected, local string) error {
	_, _, err := g.run(ctx, true, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--no-auto-maintenance", "--", remote, ref+":"+local)
	if err != nil {
		return operationError(ctx, "buscar estado compartilhado", err)
	}
	out, _, err := g.run(ctx, false, "rev-parse", "--verify", local)
	if err != nil || strings.TrimSpace(string(out)) != expected {
		return &composition.Failure{Code: "concurrent_update", Message: "ref mudou durante leitura ou revisão foi alterada; inspecione o remoto novamente"}
	}
	return nil
}

func (g *Client) ReadControl(ctx context.Context, remote string) (composition.Control, error) {
	var c composition.Control
	if err := g.prepare(ctx); err != nil {
		return c, err
	}
	// The first read also discovers the repository's object format. No local
	// alias is treated as a shared repository identity.
	refs, err := g.remoteRefs(ctx, remote)
	if err != nil {
		return c, err
	}
	g.observedRefs = refs
	if len(refs) == 0 {
		return c, &composition.Failure{Code: "empty_remote", Message: "remoto não contém refs; uma base publicada é necessária"}
	}
	format := "sha1"
	for _, sha := range refs {
		if len(sha) == 64 {
			format = "sha256"
		}
		break
	}
	if err := g.initRepository(ctx, format); err != nil {
		return c, err
	}
	sha := refs[composition.ControlRef]
	if sha == "" {
		return c, nil
	}
	// Fresh clients use a unique run directory, so this ref is never shared.
	if err := g.fetchRef(ctx, remote, composition.ControlRef, sha, "refs/git-compose/read/control"); err != nil {
		return c, err
	}
	out, _, err := g.run(ctx, false, "show", sha+":state.json")
	if err != nil {
		return c, operationError(ctx, "ler estado de coordenação", err)
	}
	c, err = composition.DecodeControl(out)
	c.Version = sha
	return c, err
}

// ObservedSharedRefs reports the same ls-remote observation used to read control.
// Empty values explicitly identify absent refs; this never changes canonical state.
func (g *Client) ObservedSharedRefs(c composition.Control) map[string]string {
	result := map[string]string{}
	for _, d := range c.Definitions {
		ref := "refs/heads/" + d.Target
		result[ref] = g.observedRefs[ref]
	}
	for id := range c.Revisions {
		ref := composition.RevisionPrefix + id
		result[ref] = g.observedRefs[ref]
	}
	return result
}

func (g *Client) object(ctx context.Context, input []byte, args ...string) (string, error) {
	out, _, err := g.commandInput(ctx, g.directory, g.environment(false), input, args...)
	if err != nil {
		return "", operationError(ctx, "gravar objetos de coordenação", err)
	}
	sha := strings.TrimSpace(string(out))
	if !composition.ValidObjectID(sha) {
		return "", &composition.Failure{Code: "invalid_object", Message: "Git retornou objeto inválido"}
	}
	return sha, nil
}

func (g *Client) metadataCommit(ctx context.Context, filename string, value any, parents []string) (string, error) {
	data, err := json.Marshal(value)
	if err != nil || len(data) > 8<<20 {
		return "", &composition.Failure{Code: "metadata_limit", Message: "metadados excedem o limite de 8 MiB; nenhuma ref foi escrita"}
	}
	blob, err := g.object(ctx, data, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	tree, err := g.object(ctx, []byte("100644 blob "+blob+"\t"+filename+"\n"), "mktree")
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", tree}
	seen := map[string]bool{}
	for _, parent := range parents {
		if parent == "" || seen[parent] {
			continue
		}
		if !composition.ValidObjectID(parent) {
			return "", &composition.Failure{Code: "invalid_input", Message: "pai de metadados inválido"}
		}
		seen[parent] = true
		args = append(args, "-p", parent)
	}
	return g.object(ctx, []byte("Git Compose metadata [skip ci]\n"), args...)
}

func (g *Client) CommitControl(ctx context.Context, remote string, next composition.Control, revision *composition.Revision, target *composition.TargetUpdate) (composition.Control, error) {
	previous := next.Version
	if !g.initialized || (previous != "" && !composition.ValidObjectID(previous)) {
		return next, &composition.Failure{Code: "invalid_input", Message: "coordenação deve ser lida antes da escrita"}
	}
	refs := map[string]string{}
	if revision != nil {
		if !composition.ValidID(revision.ID) || revision.Report.Snapshot == nil {
			return next, &composition.Failure{Code: "invalid_input", Message: "revisão inválida"}
		}
		parents := []string{revision.Report.LastValidCommit}
		for _, input := range revision.Report.Snapshot.Inputs {
			parents = append(parents, input.SHA)
		}
		for _, step := range revision.Report.Steps {
			parents = append(parents, step.After)
		}
		sha, err := g.metadataCommit(ctx, "revision.json", revision, parents)
		if err != nil {
			return next, err
		}
		copy := *revision
		copy.MetadataCommit = sha
		next.Revisions = maps.Clone(next.Revisions)
		next.Revisions[copy.ID] = copy
		refs[composition.RevisionPrefix+copy.ID] = sha
	}
	if err := next.Validate(); err != nil {
		return next, err
	}
	if target != nil {
		p, owned := next.Targets[target.Branch]
		if !owned || !composition.ValidBranch(target.Branch) || target.Branch == "git-compose" || strings.HasPrefix(target.Branch, "git-compose/") || !composition.ValidObjectID(target.Commit) || p.Commit != target.Commit || (target.Expected != "" && !composition.ValidObjectID(target.Expected)) {
			return next, &composition.Failure{Code: "invalid_input", Message: "destino gravável inválido"}
		}
		observed, err := g.remoteRefs(ctx, remote, "refs/heads/"+target.Branch, composition.ControlRef)
		if err != nil {
			return next, err
		}
		if observed[composition.ControlRef] != previous {
			return next, &composition.Failure{Code: "concurrent_update", Message: "coordenação mudou; inspecione e reconcilie antes de promover"}
		}
		if observed["refs/heads/"+target.Branch] != target.Expected {
			return next, &composition.Failure{Code: "unmanaged_target", Message: "destino preexistente sem prova de gestão ou ponta divergente; reconciliação explícita necessária"}
		}
		// Git omits no-op ref updates. They cannot fence target changes in
		// an atomic push, so publication metadata must not advance either.
		if target.Commit == target.Expected {
			return next, &composition.Failure{Code: "same_result", Message: "destino já registra esse commit; publicação existente preservada, sem nova promoção"}
		}
		refs["refs/heads/"+target.Branch] = target.Commit
	}
	sha, err := g.metadataCommit(ctx, "state.json", next, []string{previous})
	if err != nil {
		return next, err
	}
	refs[composition.ControlRef] = sha
	args := []string{"push", "--porcelain", "--atomic", "--no-verify", "--no-follow-tags", "--force-with-lease=" + composition.ControlRef + ":" + previous}
	if revision != nil {
		args = append(args, "--force-with-lease="+composition.RevisionPrefix+revision.ID+":")
	}
	if target != nil {
		args = append(args, "--force-with-lease=refs/heads/"+target.Branch+":"+target.Expected)
	}
	args = append(args, "--", remote)
	// Only explicit validated refspecs are passed; no configured push refspec,
	// wildcard, '+' force or source branch can reach this command.
	args = append(args, sha+":"+composition.ControlRef)
	if revision != nil {
		args = append(args, refs[composition.RevisionPrefix+revision.ID]+":"+composition.RevisionPrefix+revision.ID)
	}
	if target != nil {
		args = append(args, target.Commit+":refs/heads/"+target.Branch)
	}
	_, stderr, pushErr := g.run(ctx, true, args...)
	if pushErr != nil {
		if ctx.Err() != nil {
			return next, &composition.Failure{Code: "outcome_unknown", Message: "push interrompido; consulte inspect antes de repetir a operação"}
		}
		if strings.Contains(string(stderr), "does not support --atomic") {
			return next, &composition.Failure{Code: "atomic_required", Message: "remoto precisa suportar push atômico; não há fallback para escrita parcial"}
		}
		// A lost response can follow a successful push. Read all affected refs
		// before deciding, never blindly retry the push.
		wanted := make([]string, 0, len(refs))
		for ref := range refs {
			wanted = append(wanted, ref)
		}
		observed, readErr := g.remoteRefs(ctx, remote, wanted...)
		if readErr != nil {
			return next, &composition.Failure{Code: "outcome_unknown", Message: "resposta de push inconclusiva; consulte inspect antes de repetir"}
		}
		matches := true
		for ref, value := range refs {
			if observed[ref] != value {
				matches = false
			}
		}
		if !matches {
			return next, &composition.Failure{Code: "concurrent_update", Message: "push recusado por concorrência, proteção ou permissão; inspecione e reconcilie sem forçar"}
		}
	}
	next.Version = sha
	return next, nil
}

func (g *Client) RestoreRevision(ctx context.Context, remote string, r composition.Revision) error {
	if !composition.ValidID(r.ID) || !composition.ValidObjectID(r.MetadataCommit) {
		return &composition.Failure{Code: "invalid_input", Message: "revisão inválida"}
	}
	if err := g.fetchRef(ctx, remote, composition.RevisionPrefix+r.ID, r.MetadataCommit, "refs/git-compose/read/revision/"+r.ID); err != nil {
		return err
	}
	out, _, err := g.run(ctx, false, "show", r.MetadataCommit+":revision.json")
	if err != nil {
		return operationError(ctx, "ler revisão preservada", err)
	}
	r.MetadataCommit = ""
	expected, _ := json.Marshal(r)
	if string(out) != string(expected) {
		return &composition.Failure{Code: "revision_mismatch", Message: "metadados da revisão divergem da coordenação; promoção bloqueada"}
	}
	return nil
}

func (g *Client) ImportResolution(ctx context.Context, directory, sha, first, second string) error {
	if !filepath.IsAbs(directory) || !composition.ValidObjectID(sha) || !composition.ValidObjectID(first) || !composition.ValidObjectID(second) {
		return &composition.Failure{Code: "invalid_resolution", Message: "caminho ou SHAs de resolução inválidos"}
	}
	// Local transport imports objects; no checkout, reset or cleanup occurs in
	// the resolver's repository. Git environment still disables project scripts.
	_, _, err := g.run(ctx, false, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--no-auto-maintenance", "--", directory, sha+":refs/git-compose/resolution")
	if err != nil {
		return operationError(ctx, "importar resolução local", err)
	}
	out, _, err := g.run(ctx, false, "show", "-s", "--format=%P", sha, "--")
	if err != nil {
		return operationError(ctx, "validar pais da resolução", err)
	}
	if strings.TrimSpace(string(out)) != first+" "+second {
		return &composition.Failure{Code: "invalid_resolution", Message: "resolução deve ter exatamente dois pais: último commit válido e SHA da fonte conflitante, nessa ordem"}
	}
	return nil
}

// Ensure these operations continue to use the same bounded, cancellable process
// adapter as local composition, without a second Git implementation.
var _ composition.Coordination = (*Client)(nil)

package report

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"github.com/natanaelnascimento/git-compose/internal/workspace"
)

func WriteJSON(w io.Writer, r composition.Report) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(r)
}

// Save refuses to follow symlinks or replace any existing report or user file.
func Save(path string, r composition.Report) error {
	if err := workspace.CheckPath(path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("não foi possível criar relatório; destino deve ser novo e seu diretório deve existir")
	}
	err = WriteJSON(f, r)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return fmt.Errorf("não foi possível concluir relatório")
	}
	return nil
}

func WriteText(w io.Writer, r composition.Report) error {
	text := fmt.Sprintf("Composição %s — %s\nExecução: %s\nRepositório: %s\n", r.Composition, r.State, r.RunID, r.Repository)
	if r.Snapshot != nil {
		text += fmt.Sprintf("Definição: %s\nGit: %s; estratégia: %s; objetos: %s\n", r.Snapshot.DefinitionDigest, r.GitVersion, r.Strategy, r.Snapshot.ObjectFormat)
		for _, input := range r.Snapshot.Inputs {
			text += fmt.Sprintf("  [%d] %q %s\n", input.Position, input.Name, input.SHA)
		}
	}
	for _, step := range r.Steps {
		text += fmt.Sprintf("Etapa %d %q: %s\n", step.Input.Position, step.Input.Name, step.State)
		for _, path := range step.Conflicts {
			text += fmt.Sprintf("  conflito: %q\n", path)
		}
	}
	if r.LastValidCommit != "" {
		text += "Último commit válido: " + r.LastValidCommit + "\n"
	}
	if r.ResultCommit != "" {
		text += "Resultado: " + r.ResultCommit + "\nÁrvore: " + r.ResultTree + "\n"
	}
	if r.Failure != nil {
		text += fmt.Sprintf("Erro [%s]: %s\n", r.Failure.Code, r.Failure.Message)
	}
	if r.WorkspaceRetained {
		text += fmt.Sprintf("Workspace preservado: %q\n", r.Workspace)
	} else {
		text += "Workspace removido ou não inicializado.\n"
	}
	if r.ReportPath != "" {
		text += fmt.Sprintf("Relatório local: %q\n", r.ReportPath)
	}
	if r.State == "awaiting_resolution" {
		if r.Preserved {
			text += "Checkpoint compartilhado; use resume com um merge de resolução válido.\n"
		} else {
			text += "Conflito local para inspeção; use prepare para criar um checkpoint compartilhado retomável.\n"
		}
	}
	if r.Preserved {
		text += fmt.Sprintf("Revisão preservada: %s\nCoordenação: %s\nConfira o modo e a publicação com inspect.\n", r.RevisionID, r.ControlVersion)
	}
	if r.Reconciliation != nil {
		if removal := r.Reconciliation.SourceRemoval; removal != nil {
			text += fmt.Sprintf("Remoção de fontes: %s; definição %s → %s\n", removal.State, removal.PreviousVersion, removal.Version)
			for _, proof := range removal.Evidence {
				text += fmt.Sprintf("  %q %s; revisão %s; integração=%s\n", proof.Change.Name, proof.Change.PreviousSHA, proof.Revision, proof.Change.Integration)
			}
		}
		if p := r.Reconciliation.Publication; p != nil {
			text += fmt.Sprintf("Promoção automática: %s; destino %q; revisão publicada %s\n", p.State, p.Target, p.Revision)
			if p.PreviousRevision != "" {
				text += "Referência da promoção automática: " + p.PreviousRevision + "\n"
			}
		}
		if r.Reconciliation.Reused {
			text += "Revisão existente reutilizada; nenhuma candidata nova. Workspace contém apenas objetos; restaure o checkpoint para resolver conflitos.\n"
		}
		for _, change := range r.Reconciliation.Changes {
			text += fmt.Sprintf("Entrada [%d] %q: %s; anterior=%s; atual=%s", change.Position, change.Name, change.State, change.PreviousSHA, change.CurrentSHA)
			if change.Integration != "" {
				text += "; integração=" + change.Integration
			}
			text += "\n"
			if evidence := change.MergeRequests; evidence != nil {
				text += fmt.Sprintf("  Evidência MR: %s; observada em %s\n", evidence.State, evidence.ObservedAt.Format("2006-01-02T15:04:05Z07:00"))
				for _, mr := range evidence.Requests {
					text += fmt.Sprintf("    %q !%d: fonte=%s; merge=%s; squash=%s\n", mr.Project, mr.Number, mr.SourceSHA, mr.MergeCommit, mr.SquashCommit)
				}
			}
		}
	}
	_, err := io.WriteString(w, text)
	return err
}

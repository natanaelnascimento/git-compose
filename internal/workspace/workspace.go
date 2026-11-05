// Package workspace owns local run directories and bounds all automatic cleanup
// to a freshly created repository directory. Reports are never garbage collected.
package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const markerName = ".git-compose-state-v1"

type Run struct {
	ID         string
	Directory  string
	Repository string
	root       string
}

// CheckPath refuses existing symlinks, including in parent directories.
func CheckPath(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	current := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(abs, current), string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("não foi possível verificar diretório gerenciado")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("diretórios gerenciados não podem atravessar symlinks")
		}
	}
	return nil
}

func Create(root string) (Run, error) {
	var run Run
	root, err := filepath.Abs(root)
	if err != nil {
		return run, err
	}
	if err := CheckPath(root); err != nil {
		return run, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return run, fmt.Errorf("não foi possível criar diretório de estado")
	}
	markerPath := filepath.Join(root, markerName)
	if err := CheckPath(markerPath); err != nil {
		return run, err
	}
	info, err := os.Lstat(markerPath)
	if os.IsNotExist(err) {
		entries, readErr := os.ReadDir(root)
		if readErr != nil {
			return run, fmt.Errorf("não foi possível inspecionar diretório de estado")
		}
		if len(entries) == 0 {
			// A directory is an atomic marker: another run never observes a
			// partially written ownership file during first-time initialization.
			if createErr := os.Mkdir(markerPath, 0700); createErr != nil && !os.IsExist(createErr) {
				return run, fmt.Errorf("não foi possível registrar diretório gerenciado")
			}
		}
		info, err = os.Lstat(markerPath)
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return run, fmt.Errorf("diretório de estado existente não é gerenciado; escolha um diretório vazio")
	}
	runs := filepath.Join(root, "runs")
	if err := CheckPath(runs); err != nil {
		return run, err
	}
	if err := os.MkdirAll(runs, 0700); err != nil {
		return run, fmt.Errorf("não foi possível criar diretório de execuções")
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return run, fmt.Errorf("não foi possível gerar id de execução")
	}
	run.ID = hex.EncodeToString(id[:])
	run.root = root
	run.Directory = filepath.Join(runs, run.ID)
	run.Repository = filepath.Join(run.Directory, "repository")
	if err := os.Mkdir(run.Directory, 0700); err != nil {
		return Run{}, fmt.Errorf("não foi possível criar workspace exclusivo")
	}
	return run, nil
}

func (r Run) RemoveRepository() error {
	if r.root == "" || r.Directory != filepath.Join(r.root, "runs", r.ID) || r.Repository != filepath.Join(r.Directory, "repository") {
		return fmt.Errorf("limpeza fora do workspace recusada")
	}
	if err := CheckPath(r.Repository); err != nil {
		return err
	}
	if err := os.RemoveAll(r.Repository); err != nil {
		return fmt.Errorf("não foi possível limpar workspace")
	}
	return nil
}

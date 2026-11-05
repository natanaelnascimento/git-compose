package report

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestHumanPathsAreQuotedAndWriteErrorsPropagate(t *testing.T) {
	r := composition.Report{Steps: []composition.Step{{Input: composition.Input{Name: "source", Position: 1}, State: "conflict", Conflicts: []string{"one\ntwo\x1b.txt"}}}}
	var out bytes.Buffer
	if err := WriteText(&out, r); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), `one\ntwo\x1b.txt`) {
		t.Fatalf("unsafe human output: %q", out.String())
	}
	if err := WriteText(brokenWriter{}, r); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("ignored text write error")
	}
	if err := WriteJSON(brokenWriter{}, r); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("ignored JSON write error")
	}
}

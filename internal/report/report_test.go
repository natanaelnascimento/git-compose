package report

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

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

func TestMergeRequestEvidenceIsVisibleInTextAndJSON(t *testing.T) {
	r := composition.Report{Reconciliation: &composition.Reconciliation{Changes: []composition.InputChange{{
		Name: "feature/one", State: "missing", Position: 1, Integration: "integrated",
		MergeRequests: &composition.MergeRequestEvidence{State: "integrated", ObservedAt: time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC),
			Requests: []composition.MergeRequest{{Project: "team/app", Number: 7, SourceSHA: strings.Repeat("a", 40), SquashCommit: strings.Repeat("b", 40)}}},
	}}}}
	var text, json bytes.Buffer
	if err := WriteText(&text, r); err != nil {
		t.Fatal(err)
	}
	if err := WriteJSON(&json, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), `"team/app" !7`) || !strings.Contains(text.String(), "Evidência MR: integrated") ||
		!strings.Contains(json.String(), `"mergeRequests"`) || !strings.Contains(json.String(), `"number": 7`) {
		t.Fatalf("evidence missing: %s %s", text.String(), json.String())
	}
}

package output

import (
	"bytes"
	"strings"
	"testing"
)

func TestRenderUsesSharedOpsLensPresentation(t *testing.T) {
	rendered := render(newModel(Config{
		Title: "opslens stats",
		Body:  "Documents: 5\nChunks: 12",
	}))
	for _, expected := range []string{
		"OpsLens",
		"opslens stats",
		"Documents: 5",
		"Chunks: 12",
	} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("rendered output missing %q:\n%s", expected, rendered)
		}
	}
}

func TestRunCompletesAndWritesFinalView(t *testing.T) {
	var rendered bytes.Buffer
	if err := Run(t.Context(), Config{
		Title:  "opslens doctor",
		Body:   "ok  sqlite",
		Output: &rendered,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered.String(), "ok  sqlite") {
		t.Fatalf("Bubble Tea output missing body:\n%q", rendered.String())
	}
}

func TestRenderErrorUsesErrorTitle(t *testing.T) {
	rendered := render(newModel(Config{
		Title: "Command failed",
		Body:  "configuration not found",
		Kind:  KindError,
	}))
	if !strings.Contains(rendered, "Command failed") ||
		!strings.Contains(rendered, "configuration not found") {
		t.Fatalf("unexpected error output:\n%s", rendered)
	}
}

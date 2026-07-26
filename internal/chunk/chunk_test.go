package chunk

import (
	"strings"
	"testing"
)

func TestLinesKeepsLineReferencesAndOverlap(t *testing.T) {
	content := strings.Join([]string{"one", "two", "three", "four", "five", "six"}, "\n")
	pieces := Lines(content, 11, 1)
	if len(pieces) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(pieces))
	}
	if pieces[0].StartLine != 1 || pieces[0].EndLine != 2 {
		t.Fatalf("unexpected first range: %+v", pieces[0])
	}
	if pieces[1].StartLine != 2 {
		t.Fatalf("expected one-line overlap, got start line %d", pieces[1].StartLine)
	}
}

func TestLinesHandlesSingleOversizedLine(t *testing.T) {
	pieces := Lines(strings.Repeat("x", 100), 10, 3)
	if len(pieces) != 1 || len(pieces[0].Content) != 100 {
		t.Fatalf("oversized line was not preserved: %+v", pieces)
	}
}

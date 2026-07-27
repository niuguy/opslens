package ingest

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type selectionHashStore map[string]string

func (store selectionHashStore) DocumentHash(
	_ context.Context,
	path string,
) (string, bool, error) {
	hash, exists := store[path]
	return hash, exists, nil
}

func TestSelectAppliesIgnoreRulesAndNonOverridableSafetyRules(t *testing.T) {
	root := t.TempDir()
	writeSelectionFile(t, root, ".opslensignore", strings.Join([]string{
		"# generated and local files",
		"generated/**",
		"*.secret.md",
		"!keep.secret.md",
		"/root-only.md",
		"cache/",
		"!.env",
	}, "\n"))
	writeSelectionFile(t, root, "README.md", "# Checkout\nPayment runbook.")
	writeSelectionFile(t, root, "generated/client.go", "package generated")
	writeSelectionFile(t, root, "private.secret.md", "not actually a secret")
	writeSelectionFile(t, root, "keep.secret.md", "explicitly included")
	writeSelectionFile(t, root, "root-only.md", "ignored only at the root")
	writeSelectionFile(t, root, "docs/root-only.md", "nested and included")
	writeSelectionFile(t, root, "cache/result.md", "cache output")
	writeSelectionFile(t, root, ".env", "TOKEN=must-not-be-indexed")
	writeSelectionFile(t, root, ".npmrc", "//registry/:_authToken=must-not-be-indexed")
	writeSelectionFile(t, root, "deploy/secrets.yaml", "password: must-not-be-indexed")
	writeSelectionFile(
		t,
		root,
		"notes.md",
		"temporary credential sk-12345678901234567890",
	)
	writeSelectionFile(t, root, "backup.db", "binary-ish database")

	selection, err := Select(t.Context(), selectionHashStore{}, Options{
		ProjectRoot:  root,
		Source:       root,
		MaxFileBytes: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	statuses := selectionStatuses(selection)
	for path, expected := range map[string]FileStatus{
		".env":                FileSensitive,
		".npmrc":              FileSensitive,
		".opslensignore":      FileSensitive,
		"README.md":           FileIncluded,
		"backup.db":           FileSensitive,
		"cache/":              FileIgnored,
		"docs/root-only.md":   FileIncluded,
		"generated/client.go": FileIgnored,
		"keep.secret.md":      FileIncluded,
		"notes.md":            FileSensitive,
		"private.secret.md":   FileIgnored,
		"root-only.md":        FileIgnored,
		"deploy/secrets.yaml": FileSensitive,
	} {
		if got := statuses[path]; got != expected {
			t.Errorf("%s: got %q, want %q; all=%v", path, got, expected, statuses)
		}
	}
	if selection.Report.Scanned != 3 ||
		selection.Report.Sensitive != 6 ||
		selection.Report.Ignored != 4 {
		t.Fatalf("unexpected report: %+v", selection.Report)
	}
	for _, decision := range selection.Files {
		if strings.Contains(decision.Reason, "12345678901234567890") ||
			strings.Contains(decision.Reason, "must-not-be-indexed") {
			t.Fatalf("decision exposed secret material: %+v", decision)
		}
	}
}

func TestSelectReportsUnchangedAndFileRejectionReasons(t *testing.T) {
	root := t.TempDir()
	readme := []byte("# Known\nAlready indexed.")
	writeSelectionFile(t, root, "README.md", string(readme))
	writeSelectionFile(t, root, "empty.md", "")
	writeSelectionFile(t, root, "large.md", strings.Repeat("x", 100))
	writeSelectionFile(t, root, "logo.png", "not a supported source file")
	if err := os.WriteFile(
		filepath.Join(root, "invalid.md"),
		[]byte{0xff, 0xfe, 0x00},
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	store := selectionHashStore{"README.md": digest(string(readme))}

	selection, err := Select(t.Context(), store, Options{
		ProjectRoot:  root,
		Source:       root,
		MaxFileBytes: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	statuses := selectionStatuses(selection)
	for path, expected := range map[string]FileStatus{
		"README.md":  FileUnchanged,
		"empty.md":   FileEmpty,
		"invalid.md": FileInvalid,
		"large.md":   FileOversized,
		"logo.png":   FileUnsupported,
	} {
		if got := statuses[path]; got != expected {
			t.Errorf("%s: got %q, want %q; all=%v", path, got, expected, statuses)
		}
	}
	if selection.Report.Unchanged != 1 ||
		selection.Report.Oversized != 1 ||
		selection.Report.Unsupported != 1 ||
		selection.Report.Skipped != 4 {
		t.Fatalf("unexpected report: %+v", selection.Report)
	}
}

func TestSelectRejectsSourcesOutsideProjectAndDoesNotFollowSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeSelectionFile(t, outside, "outside.md", "outside")
	if _, err := Select(t.Context(), selectionHashStore{}, Options{
		ProjectRoot: root,
		Source:      filepath.Join(outside, "outside.md"),
	}); err == nil || !strings.Contains(err.Error(), "outside project root") {
		t.Fatalf("expected outside-root error, got %v", err)
	}

	if runtime.GOOS == "windows" {
		return
	}
	writeSelectionFile(t, root, "README.md", "inside")
	if err := os.Symlink(
		filepath.Join(outside, "outside.md"),
		filepath.Join(root, "linked.md"),
	); err != nil {
		t.Fatal(err)
	}
	selection, err := Select(t.Context(), selectionHashStore{}, Options{
		ProjectRoot:  root,
		Source:       root,
		MaxFileBytes: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := selectionStatuses(selection)["linked.md"]; got != FileExcluded {
		t.Fatalf("symlink status = %q, want %q", got, FileExcluded)
	}
}

func TestCompileIgnoreRuleRejectsMalformedPatterns(t *testing.T) {
	for _, pattern := range []string{"!", "[missing"} {
		if _, _, err := compileIgnoreRule(pattern); err == nil {
			t.Errorf("compileIgnoreRule(%q) succeeded", pattern)
		}
	}
	rule, ok, err := compileIgnoreRule(`\!important.md`)
	if err != nil || !ok {
		t.Fatalf("compile escaped marker: ok=%v err=%v", ok, err)
	}
	if !rule.pattern.MatchString("!important.md") || rule.negated {
		t.Fatalf("escaped marker compiled incorrectly: %+v", rule)
	}
}

func selectionStatuses(selection Selection) map[string]FileStatus {
	statuses := make(map[string]FileStatus, len(selection.Files))
	for _, decision := range selection.Files {
		statuses[decision.Path] = decision.Status
	}
	return statuses
}

func writeSelectionFile(t *testing.T, root string, path string, content string) {
	t.Helper()
	fullPath := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

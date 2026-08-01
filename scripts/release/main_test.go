package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidateReleaseConfigRequiresExplicitIdentityAndLicense(t *testing.T) {
	root := t.TempDir()
	writeReleaseFixture(t, root, "go.mod", "module github.com/niuguy/opslens\n")
	writeReleaseFixture(t, root, "README.md", "# OpsLens\n")
	config := releaseConfig{
		version:      "v0.1.0",
		commit:       "abc1234",
		buildDate:    "2026-07-27T12:00:00Z",
		publicModule: "github.com/niuguy/opslens",
		outputDir:    filepath.Join(root, "release"),
		root:         root,
	}
	if err := validateReleaseConfig(&config); err == nil ||
		!strings.Contains(err.Error(), "LICENSE is required") {
		t.Fatalf("unexpected missing-license result: %v", err)
	}

	writeReleaseFixture(t, root, "LICENSE", "selected license\n")
	config.publicModule = "github.com/example/opslens"
	if err := validateReleaseConfig(&config); err == nil ||
		!strings.Contains(err.Error(), "does not match go.mod") {
		t.Fatalf("unexpected module-mismatch result: %v", err)
	}

	config.publicModule = "github.com/niuguy/opslens"
	if err := validateReleaseConfig(&config); err != nil {
		t.Fatalf("valid release config: %v", err)
	}
	if !config.timestamp.Equal(
		time.Date(2026, 7, 27, 12, 0, 0, 0, time.UTC),
	) {
		t.Fatalf("timestamp = %s", config.timestamp)
	}
}

func TestValidateReleaseConfigRejectsNonemptyOutput(t *testing.T) {
	root := t.TempDir()
	for path, content := range map[string]string{
		"go.mod":    "module github.com/niuguy/opslens\n",
		"README.md": "# OpsLens\n",
		"LICENSE":   "selected license\n",
	} {
		writeReleaseFixture(t, root, path, content)
	}
	output := filepath.Join(root, "release")
	writeReleaseFixture(t, output, "existing.txt", "do not overwrite\n")
	config := releaseConfig{
		version:      "v0.1.0",
		commit:       "abc1234",
		buildDate:    "2026-07-27T12:00:00Z",
		publicModule: "github.com/niuguy/opslens",
		outputDir:    output,
		root:         root,
	}
	if err := validateReleaseConfig(&config); err == nil ||
		!strings.Contains(err.Error(), "is not empty") {
		t.Fatalf("unexpected nonempty-output result: %v", err)
	}
}

func TestArchivesAreDeterministic(t *testing.T) {
	root := t.TempDir()
	writeReleaseFixture(t, root, "opslens", "binary bytes\n")
	writeReleaseFixture(t, root, "README.md", "readme\n")
	entries := []archiveEntry{
		{name: "opslens", path: filepath.Join(root, "opslens"), mode: 0o755},
		{name: "README.md", path: filepath.Join(root, "README.md"), mode: 0o644},
	}
	timestamp := time.Date(2026, 7, 27, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name  string
		write func(string, []archiveEntry, time.Time) error
	}{
		{name: "tar.gz", write: writeTarGzip},
		{name: "zip", write: writeZip},
	} {
		t.Run(test.name, func(t *testing.T) {
			first := filepath.Join(root, "first."+test.name)
			second := filepath.Join(root, "second."+test.name)
			if err := test.write(first, entries, timestamp); err != nil {
				t.Fatal(err)
			}
			if err := test.write(second, entries, timestamp); err != nil {
				t.Fatal(err)
			}
			firstHash, err := fileChecksum(first)
			if err != nil {
				t.Fatal(err)
			}
			secondHash, err := fileChecksum(second)
			if err != nil {
				t.Fatal(err)
			}
			if firstHash != secondHash {
				t.Fatalf("archive hashes differ: %s != %s", firstHash, secondHash)
			}
		})
	}
}

func TestTargetEnvironmentOverridesBuildTarget(t *testing.T) {
	environment := targetEnvironment(
		[]string{
			"PATH=/bin",
			"GOOS=old",
			"GOARCH=old",
			"CGO_ENABLED=1",
		},
		releaseTarget{goos: "linux", goarch: "arm64"},
	)
	got := strings.Join(environment, "\n")
	for _, expected := range []string{
		"PATH=/bin",
		"GOOS=linux",
		"GOARCH=arm64",
		"CGO_ENABLED=0",
	} {
		if strings.Count(got, expected) != 1 {
			t.Fatalf("environment missing one %q:\n%s", expected, got)
		}
	}
}

func TestWriteHomebrewFormulaUsesReleaseArchives(t *testing.T) {
	root := t.TempDir()
	version := "0.1.0"
	var artifacts []string
	for _, target := range []string{
		"darwin_amd64",
		"darwin_arm64",
		"linux_amd64",
		"linux_arm64",
	} {
		name := "opslens_" + version + "_" + target + ".tar.gz"
		path := filepath.Join(root, name)
		writeReleaseFixture(t, root, name, "archive "+target+"\n")
		artifacts = append(artifacts, path)
	}
	formulaPath := filepath.Join(root, "opslens.rb")
	config := releaseConfig{
		version:      "v" + version,
		publicModule: "github.com/niuguy/opslens",
	}
	if err := writeHomebrewFormula(formulaPath, config, artifacts); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(formulaPath)
	if err != nil {
		t.Fatal(err)
	}
	formula := string(data)
	for _, expected := range []string{
		`class Opslens < Formula`,
		`license "MIT"`,
		`on_macos do`,
		`on_linux do`,
		`on_arm do`,
		`on_intel do`,
		`opslens_0.1.0_darwin_arm64.tar.gz`,
		`opslens_0.1.0_linux_amd64.tar.gz`,
		`assert_match "opslens v#{version}"`,
	} {
		if !strings.Contains(formula, expected) {
			t.Fatalf("formula missing %q:\n%s", expected, formula)
		}
	}
	if strings.Contains(formula, `version "`) {
		t.Fatalf("formula contains a redundant explicit version:\n%s", formula)
	}
	for _, artifact := range artifacts {
		checksum, err := fileChecksum(artifact)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(formula, checksum) != 1 {
			t.Fatalf("formula does not contain one checksum %s:\n%s", checksum, formula)
		}
	}
}

func TestWriteHomebrewFormulaRequiresGitHubModule(t *testing.T) {
	err := writeHomebrewFormula(
		filepath.Join(t.TempDir(), "opslens.rb"),
		releaseConfig{version: "v0.1.0", publicModule: "example.com/opslens"},
		nil,
	)
	if err == nil || !strings.Contains(err.Error(), "github.com/owner/repository") {
		t.Fatalf("unexpected module validation result: %v", err)
	}
}

func writeReleaseFixture(
	t *testing.T,
	root string,
	path string,
	content string,
) {
	t.Helper()
	fullPath := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

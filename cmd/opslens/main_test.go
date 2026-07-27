package main

import "testing"

func TestBuildVersionIncludesReleaseMetadata(t *testing.T) {
	previousVersion := version
	previousCommit := commit
	previousBuildDate := buildDate
	t.Cleanup(func() {
		version = previousVersion
		commit = previousCommit
		buildDate = previousBuildDate
	})
	version = "v0.1.0"
	commit = "abc123"
	buildDate = "2026-07-27T12:00:00Z"

	got := buildVersion()
	want := "v0.1.0 (commit=abc123, built=2026-07-27T12:00:00Z)"
	if got != want {
		t.Fatalf("buildVersion() = %q, want %q", got, want)
	}
}

func TestBuildVersionUsesSafeDevelopmentDefaults(t *testing.T) {
	previousVersion := version
	previousCommit := commit
	previousBuildDate := buildDate
	t.Cleanup(func() {
		version = previousVersion
		commit = previousCommit
		buildDate = previousBuildDate
	})
	version = ""
	commit = ""
	buildDate = ""

	got := buildVersion()
	want := "dev (commit=unknown, built=unknown)"
	if got != want {
		t.Fatalf("buildVersion() = %q, want %q", got, want)
	}
}

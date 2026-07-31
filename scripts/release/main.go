package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

var releaseVersionPattern = regexp.MustCompile(
	`^v[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?$`,
)
var releaseCommitPattern = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

type releaseConfig struct {
	version      string
	commit       string
	buildDate    string
	publicModule string
	outputDir    string
	root         string
	timestamp    time.Time
}

type releaseTarget struct {
	goos   string
	goarch string
}

type archiveEntry struct {
	name string
	path string
	mode os.FileMode
}

var releaseTargets = []releaseTarget{
	{goos: "darwin", goarch: "amd64"},
	{goos: "darwin", goarch: "arm64"},
	{goos: "linux", goarch: "amd64"},
	{goos: "linux", goarch: "arm64"},
	{goos: "windows", goarch: "amd64"},
	{goos: "windows", goarch: "arm64"},
}

func main() {
	var config releaseConfig
	flag.StringVar(&config.version, "version", "", "release version such as v0.1.0")
	flag.StringVar(&config.commit, "commit", "", "full or abbreviated Git commit")
	flag.StringVar(
		&config.buildDate,
		"build-date",
		"",
		"RFC3339 build timestamp",
	)
	flag.StringVar(
		&config.publicModule,
		"module",
		"",
		"confirmed public Go module path",
	)
	flag.StringVar(
		&config.outputDir,
		"output",
		filepath.Join("dist", "release"),
		"empty release output directory",
	)
	flag.Parse()

	root, err := os.Getwd()
	if err != nil {
		fatal(err)
	}
	config.root = root
	if err := validateReleaseConfig(&config); err != nil {
		fatal(err)
	}
	if err := packageRelease(config); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "release packaging:", err)
	os.Exit(1)
}

func validateReleaseConfig(config *releaseConfig) error {
	config.version = strings.TrimSpace(config.version)
	config.commit = strings.TrimSpace(config.commit)
	config.buildDate = strings.TrimSpace(config.buildDate)
	config.publicModule = strings.TrimSpace(config.publicModule)
	if !releaseVersionPattern.MatchString(config.version) {
		return fmt.Errorf(
			"-version must be a v-prefixed semantic version, got %q",
			config.version,
		)
	}
	if !releaseCommitPattern.MatchString(config.commit) {
		return errors.New(
			"-commit must be a 7-64 character hexadecimal Git revision",
		)
	}
	timestamp, err := time.Parse(time.RFC3339, config.buildDate)
	if err != nil {
		return fmt.Errorf("-build-date must be RFC3339: %w", err)
	}
	config.timestamp = timestamp.UTC()
	if config.publicModule == "" {
		return errors.New(
			"-module is required so release packaging cannot assume the public repository identity",
		)
	}
	module, err := modulePath(filepath.Join(config.root, "go.mod"))
	if err != nil {
		return err
	}
	if module != config.publicModule {
		return fmt.Errorf(
			"confirmed public module %q does not match go.mod module %q",
			config.publicModule,
			module,
		)
	}
	for _, required := range []string{"README.md", "LICENSE"} {
		info, err := os.Stat(filepath.Join(config.root, required))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf(
					"%s is required before release packaging",
					required,
				)
			}
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s must be a regular file", required)
		}
	}
	if err := requireEmptyOutput(config.outputDir); err != nil {
		return err
	}
	return nil
}

func modulePath(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open go.mod: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && fields[0] == "module" {
			return fields[1], nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read go.mod: %w", err)
	}
	return "", errors.New("go.mod has no module directive")
}

func requireEmptyOutput(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("release output %q is not a directory", path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf(
			"release output %q is not empty; choose a new directory",
			path,
		)
	}
	return nil
}

func packageRelease(config releaseConfig) error {
	work, err := os.MkdirTemp("", "opslens-release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	var artifacts []string
	for _, target := range releaseTargets {
		artifact, err := buildTarget(config, target, work)
		if err != nil {
			return err
		}
		artifacts = append(artifacts, artifact)
	}
	sort.Strings(artifacts)
	checksums := filepath.Join(work, "checksums.txt")
	if err := writeChecksums(checksums, artifacts); err != nil {
		return err
	}
	formula := filepath.Join(work, "opslens.rb")
	if err := writeHomebrewFormula(formula, config, artifacts); err != nil {
		return err
	}
	artifacts = append(artifacts, checksums)
	artifacts = append(artifacts, formula)

	if err := os.MkdirAll(config.outputDir, 0o755); err != nil {
		return err
	}
	for _, artifact := range artifacts {
		target := filepath.Join(config.outputDir, filepath.Base(artifact))
		if err := copyFile(artifact, target, 0o644); err != nil {
			return err
		}
		fmt.Println(target)
	}
	return nil
}

func writeHomebrewFormula(
	path string,
	config releaseConfig,
	artifacts []string,
) error {
	moduleParts := strings.Split(config.publicModule, "/")
	if len(moduleParts) != 3 || moduleParts[0] != "github.com" {
		return fmt.Errorf(
			"Homebrew publication requires a github.com/owner/repository module, got %q",
			config.publicModule,
		)
	}
	version := strings.TrimPrefix(config.version, "v")
	checksums := make(map[string]string, len(artifacts))
	for _, artifact := range artifacts {
		name := filepath.Base(artifact)
		checksum, err := fileChecksum(artifact)
		if err != nil {
			return err
		}
		checksums[name] = checksum
	}
	archive := func(goos, goarch string) (string, string, error) {
		name := fmt.Sprintf(
			"opslens_%s_%s_%s.tar.gz",
			version,
			goos,
			goarch,
		)
		checksum, found := checksums[name]
		if !found {
			return "", "", fmt.Errorf(
				"Homebrew archive %q is missing from the release",
				name,
			)
		}
		url := fmt.Sprintf(
			"https://github.com/%s/%s/releases/download/%s/%s",
			moduleParts[1],
			moduleParts[2],
			config.version,
			name,
		)
		return url, checksum, nil
	}
	darwinArmURL, darwinArmSum, err := archive("darwin", "arm64")
	if err != nil {
		return err
	}
	darwinIntelURL, darwinIntelSum, err := archive("darwin", "amd64")
	if err != nil {
		return err
	}
	linuxArmURL, linuxArmSum, err := archive("linux", "arm64")
	if err != nil {
		return err
	}
	linuxIntelURL, linuxIntelSum, err := archive("linux", "amd64")
	if err != nil {
		return err
	}

	content := fmt.Sprintf(`class Opslens < Formula
  desc "Local-first operational incident investigation CLI"
  homepage "https://github.com/%s/%s"
  version "%s"
  license "MIT"

  on_macos do
    on_arm do
      url "%s"
      sha256 "%s"
    end
    on_intel do
      url "%s"
      sha256 "%s"
    end
  end

  on_linux do
    on_arm do
      url "%s"
      sha256 "%s"
    end
    on_intel do
      url "%s"
      sha256 "%s"
    end
  end

  def install
    bin.install "opslens"
  end

  test do
    assert_match "opslens v#{version}", shell_output("#{bin}/opslens --version")
  end
end
`,
		moduleParts[1],
		moduleParts[2],
		version,
		darwinArmURL,
		darwinArmSum,
		darwinIntelURL,
		darwinIntelSum,
		linuxArmURL,
		linuxArmSum,
		linuxIntelURL,
		linuxIntelSum,
	)
	return os.WriteFile(path, []byte(content), 0o644)
}

func buildTarget(
	config releaseConfig,
	target releaseTarget,
	work string,
) (string, error) {
	versionName := strings.TrimPrefix(config.version, "v")
	baseName := fmt.Sprintf(
		"opslens_%s_%s_%s",
		versionName,
		target.goos,
		target.goarch,
	)
	stage := filepath.Join(work, baseName)
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return "", err
	}
	binaryName := "opslens"
	if target.goos == "windows" {
		binaryName += ".exe"
	}
	binaryPath := filepath.Join(stage, binaryName)
	ldflags := strings.Join([]string{
		"-s",
		"-w",
		"-X", "main.version=" + config.version,
		"-X", "main.commit=" + config.commit,
		"-X", "main.buildDate=" + config.buildDate,
	}, " ")
	command := exec.Command(
		"go",
		"build",
		"-trimpath",
		"-buildvcs=false",
		"-ldflags",
		ldflags,
		"-o",
		binaryPath,
		"./cmd/opslens",
	)
	command.Dir = config.root
	command.Env = targetEnvironment(os.Environ(), target)
	if output, err := command.CombinedOutput(); err != nil {
		return "", fmt.Errorf(
			"build %s/%s: %w\n%s",
			target.goos,
			target.goarch,
			err,
			output,
		)
	}
	if target.goos != "windows" {
		if err := os.Chmod(binaryPath, 0o755); err != nil {
			return "", err
		}
	}
	if err := verifyNativeVersion(binaryPath, config, target); err != nil {
		return "", err
	}
	entries := []archiveEntry{
		{name: binaryName, path: binaryPath, mode: 0o755},
		{
			name: "README.md",
			path: filepath.Join(config.root, "README.md"),
			mode: 0o644,
		},
		{
			name: "LICENSE",
			path: filepath.Join(config.root, "LICENSE"),
			mode: 0o644,
		},
	}
	if target.goos == "windows" {
		archivePath := filepath.Join(work, baseName+".zip")
		return archivePath, writeZip(archivePath, entries, config.timestamp)
	}
	archivePath := filepath.Join(work, baseName+".tar.gz")
	return archivePath, writeTarGzip(archivePath, entries, config.timestamp)
}

func targetEnvironment(
	current []string,
	target releaseTarget,
) []string {
	values := map[string]string{
		"CGO_ENABLED": "0",
		"GOARCH":      target.goarch,
		"GOOS":        target.goos,
	}
	environment := make([]string, 0, len(current)+len(values))
	for _, entry := range current {
		name, _, found := strings.Cut(entry, "=")
		if _, replaced := values[name]; found && replaced {
			continue
		}
		environment = append(environment, entry)
	}
	for _, name := range []string{"CGO_ENABLED", "GOARCH", "GOOS"} {
		environment = append(environment, name+"="+values[name])
	}
	return environment
}

func writeTarGzip(
	path string,
	entries []archiveEntry,
	timestamp time.Time,
) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	gzipWriter := gzip.NewWriter(file)
	gzipWriter.Header.ModTime = time.Unix(0, 0).UTC()
	gzipWriter.Header.OS = 255
	tarWriter := tar.NewWriter(gzipWriter)
	writeErr := writeTarEntries(tarWriter, entries, timestamp)
	closeTarErr := tarWriter.Close()
	closeGzipErr := gzipWriter.Close()
	closeFileErr := file.Close()
	return errors.Join(writeErr, closeTarErr, closeGzipErr, closeFileErr)
}

func writeTarEntries(
	writer *tar.Writer,
	entries []archiveEntry,
	timestamp time.Time,
) error {
	for _, entry := range entries {
		info, err := os.Stat(entry.path)
		if err != nil {
			return err
		}
		header := &tar.Header{
			Name:       entry.name,
			Mode:       int64(entry.mode.Perm()),
			Size:       info.Size(),
			ModTime:    timestamp,
			AccessTime: time.Time{},
			ChangeTime: time.Time{},
			Typeflag:   tar.TypeReg,
			Format:     tar.FormatPAX,
		}
		if err := writer.WriteHeader(header); err != nil {
			return err
		}
		if err := appendFile(writer, entry.path); err != nil {
			return err
		}
	}
	return nil
}

func writeZip(
	path string,
	entries []archiveEntry,
	timestamp time.Time,
) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	writer := zip.NewWriter(file)
	var writeErr error
	for _, entry := range entries {
		header := &zip.FileHeader{
			Name:   entry.name,
			Method: zip.Deflate,
		}
		header.SetMode(entry.mode)
		header.SetModTime(timestamp)
		part, err := writer.CreateHeader(header)
		if err != nil {
			writeErr = err
			break
		}
		if err := appendFile(part, entry.path); err != nil {
			writeErr = err
			break
		}
	}
	closeZipErr := writer.Close()
	closeFileErr := file.Close()
	return errors.Join(writeErr, closeZipErr, closeFileErr)
}

func appendFile(writer io.Writer, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(writer, file)
	closeErr := file.Close()
	return errors.Join(copyErr, closeErr)
}

func writeChecksums(path string, artifacts []string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	var writeErr error
	for _, artifact := range artifacts {
		sum, err := fileChecksum(artifact)
		if err != nil {
			writeErr = err
			break
		}
		if _, err := fmt.Fprintf(
			file,
			"%s  %s\n",
			sum,
			filepath.Base(artifact),
		); err != nil {
			writeErr = err
			break
		}
	}
	closeErr := file.Close()
	return errors.Join(writeErr, closeErr)
}

func fileChecksum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, file)
	closeErr := file.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func copyFile(source string, target string, mode os.FileMode) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	output, err := os.OpenFile(
		target,
		os.O_CREATE|os.O_EXCL|os.O_WRONLY,
		mode,
	)
	if err != nil {
		input.Close()
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeOutputErr := output.Close()
	closeInputErr := input.Close()
	return errors.Join(copyErr, closeOutputErr, closeInputErr)
}

func verifyNativeVersion(
	binary string,
	config releaseConfig,
	target releaseTarget,
) error {
	if target.goos != runtime.GOOS || target.goarch != runtime.GOARCH {
		return nil
	}
	command := exec.Command(binary, "--version")
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("verify native release binary: %w\n%s", err, output)
	}
	for _, expected := range []string{
		config.version,
		"commit=" + config.commit,
		"built=" + config.buildDate,
	} {
		if !strings.Contains(string(output), expected) {
			return fmt.Errorf(
				"native release version output is missing %q: %s",
				expected,
				output,
			)
		}
	}
	return nil
}

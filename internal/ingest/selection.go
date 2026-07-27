package ingest

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const ignoreFileName = ".opslensignore"

type FileStatus string

const (
	FileIncluded    FileStatus = "included"
	FileUnchanged   FileStatus = "unchanged"
	FileSensitive   FileStatus = "sensitive"
	FileIgnored     FileStatus = "ignored"
	FileOversized   FileStatus = "oversized"
	FileUnsupported FileStatus = "unsupported"
	FileEmpty       FileStatus = "empty"
	FileInvalid     FileStatus = "invalid"
	FileExcluded    FileStatus = "excluded"
)

type FileDecision struct {
	Path   string     `json:"path"`
	Status FileStatus `json:"status"`
	Reason string     `json:"reason,omitempty"`
	Bytes  int64      `json:"bytes,omitempty"`
}

type Selection struct {
	Files  []FileDecision `json:"files"`
	Report Report         `json:"report"`

	includedPaths []string
}

type documentHashStore interface {
	DocumentHash(context.Context, string) (string, bool, error)
}

func Select(
	ctx context.Context,
	store documentHashStore,
	options Options,
) (Selection, error) {
	if store == nil {
		return Selection{}, errors.New("ingestion document store is required")
	}
	root, source, err := resolveSelectionPaths(options.ProjectRoot, options.Source)
	if err != nil {
		return Selection{}, err
	}
	matcher, err := loadIgnoreMatcher(filepath.Join(root, ignoreFileName))
	if err != nil {
		return Selection{}, err
	}
	excludedDirectories := make(map[string]struct{}, len(options.ExcludeDirs)+2)
	for _, name := range options.ExcludeDirs {
		if name = strings.TrimSpace(name); name != "" {
			excludedDirectories[name] = struct{}{}
		}
	}
	excludedDirectories[".git"] = struct{}{}
	excludedDirectories[".opslens"] = struct{}{}

	var selection Selection
	err = filepath.WalkDir(source, func(
		path string,
		entry fs.DirEntry,
		walkErr error,
	) error {
		if walkErr != nil {
			return walkErr
		}
		if path == source && entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if entry.Type()&os.ModeSymlink != 0 {
			selection.add(FileDecision{
				Path:   relative,
				Status: FileExcluded,
				Reason: "symbolic links are not ingested",
			})
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if _, excluded := excludedDirectories[entry.Name()]; excluded {
				selection.add(FileDecision{
					Path:   relative + "/",
					Status: FileExcluded,
					Reason: "excluded directory",
				})
				return filepath.SkipDir
			}
			if matcher.match(relative) {
				selection.add(FileDecision{
					Path:   relative + "/",
					Status: FileIgnored,
					Reason: ignoreFileName,
				})
				return filepath.SkipDir
			}
			return nil
		}
		decision, includePath, err := classifyFile(
			ctx,
			store,
			root,
			path,
			relative,
			entry,
			matcher,
			options.MaxFileBytes,
		)
		if err != nil {
			return err
		}
		selection.add(decision)
		if includePath != "" {
			selection.includedPaths = append(selection.includedPaths, includePath)
		}
		return nil
	})
	if err != nil {
		return Selection{}, err
	}
	sort.Slice(selection.Files, func(i, j int) bool {
		return selection.Files[i].Path < selection.Files[j].Path
	})
	sort.Strings(selection.includedPaths)
	return selection, nil
}

func (selection *Selection) add(decision FileDecision) {
	selection.Files = append(selection.Files, decision)
	switch decision.Status {
	case FileIncluded:
		selection.Report.Scanned++
	case FileUnchanged:
		selection.Report.Scanned++
		selection.Report.Unchanged++
	case FileSensitive:
		selection.Report.Skipped++
		selection.Report.Sensitive++
	case FileIgnored:
		selection.Report.Skipped++
		selection.Report.Ignored++
	case FileOversized:
		selection.Report.Skipped++
		selection.Report.Oversized++
	case FileUnsupported:
		selection.Report.Skipped++
		selection.Report.Unsupported++
	case FileEmpty, FileInvalid, FileExcluded:
		selection.Report.Skipped++
	}
}

func resolveSelectionPaths(projectRoot string, source string) (string, string, error) {
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(source) == "" {
		source = root
	} else if !filepath.IsAbs(source) {
		source = filepath.Join(root, source)
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return "", "", err
	}
	relative, err := filepath.Rel(root, source)
	if err != nil {
		return "", "", err
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf(
			"ingestion source %q is outside project root %q",
			source,
			root,
		)
	}
	return root, source, nil
}

func classifyFile(
	ctx context.Context,
	store documentHashStore,
	root string,
	path string,
	relative string,
	entry fs.DirEntry,
	matcher ignoreMatcher,
	maxFileBytes int64,
) (FileDecision, string, error) {
	if reason := sensitivePathReason(relative); reason != "" {
		return FileDecision{
			Path:   relative,
			Status: FileSensitive,
			Reason: reason,
		}, "", nil
	}
	if matcher.match(relative) {
		return FileDecision{
			Path:   relative,
			Status: FileIgnored,
			Reason: ignoreFileName,
		}, "", nil
	}
	if !supported(path) {
		return FileDecision{
			Path:   relative,
			Status: FileUnsupported,
			Reason: "unsupported file type",
		}, "", nil
	}
	info, err := entry.Info()
	if err != nil {
		return FileDecision{}, "", err
	}
	decision := FileDecision{Path: relative, Bytes: info.Size()}
	if info.Size() == 0 {
		decision.Status = FileEmpty
		decision.Reason = "empty file"
		return decision, "", nil
	}
	if maxFileBytes > 0 && info.Size() > maxFileBytes {
		decision.Status = FileOversized
		decision.Reason = fmt.Sprintf("exceeds %d-byte limit", maxFileBytes)
		return decision, "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return FileDecision{}, "", err
	}
	if !utf8.Valid(data) || strings.IndexByte(string(data), 0) >= 0 {
		decision.Status = FileInvalid
		decision.Reason = "not valid UTF-8 text"
		return decision, "", nil
	}
	if containsHighConfidenceSecret(data) {
		decision.Status = FileSensitive
		decision.Reason = "detected secret material"
		return decision, "", nil
	}
	hash := sha256.Sum256(data)
	contentHash := hex.EncodeToString(hash[:16])
	previous, exists, err := store.DocumentHash(ctx, relative)
	if err != nil {
		return FileDecision{}, "", err
	}
	if exists && previous == contentHash {
		decision.Status = FileUnchanged
		decision.Reason = "content hash unchanged"
		return decision, "", nil
	}
	decision.Status = FileIncluded
	return decision, filepath.Join(root, filepath.FromSlash(relative)), nil
}

var sensitiveExtensions = map[string]struct{}{
	".7z":       {},
	".a":        {},
	".archive":  {},
	".bak":      {},
	".bin":      {},
	".bz2":      {},
	".class":    {},
	".crt":      {},
	".db":       {},
	".der":      {},
	".dll":      {},
	".dylib":    {},
	".dmg":      {},
	".exe":      {},
	".gz":       {},
	".iso":      {},
	".jar":      {},
	".jks":      {},
	".key":      {},
	".keystore": {},
	".o":        {},
	".p12":      {},
	".pem":      {},
	".pfx":      {},
	".rar":      {},
	".sqlite":   {},
	".sqlite3":  {},
	".so":       {},
	".tar":      {},
	".tfstate":  {},
	".tgz":      {},
	".war":      {},
	".wasm":     {},
	".xz":       {},
	".zip":      {},
}

func sensitivePathReason(path string) string {
	normalized := strings.ToLower(filepath.ToSlash(path))
	base := strings.ToLower(filepath.Base(filepath.FromSlash(path)))
	if base == ignoreFileName {
		return "ingestion control file"
	}
	if base == ".env" ||
		base == ".envrc" ||
		strings.HasPrefix(base, ".env.") {
		return "environment file"
	}
	switch base {
	case ".dockerconfigjson", ".git-credentials", ".htpasswd", ".netrc",
		".npmrc", ".pgpass", ".pypirc", "application_default_credentials.json",
		"auth.json", "credentials", "credentials.json", "secrets.json",
		"id_dsa", "id_ecdsa", "id_ed25519", "id_rsa":
		return "credential or private-key file"
	}
	if strings.HasPrefix(base, "credentials.") ||
		strings.HasPrefix(base, "client_secret_") && strings.HasSuffix(base, ".json") {
		return "credential file"
	}
	if (strings.Contains(base, "service-account") ||
		strings.Contains(base, "service_account")) &&
		strings.HasSuffix(base, ".json") {
		return "service-account credential file"
	}
	if strings.HasSuffix(base, ".kubeconfig") ||
		normalized == ".kube/config" ||
		strings.HasSuffix(normalized, "/.kube/config") {
		return "cluster credential file"
	}
	if base == "config.json" &&
		(normalized == ".docker/config.json" ||
			strings.HasSuffix(normalized, "/.docker/config.json")) {
		return "container registry credential file"
	}
	if (strings.HasPrefix(base, "secret.") ||
		strings.HasPrefix(base, "secrets.")) &&
		isStructuredSecretExtension(filepath.Ext(base)) {
		return "structured secret file"
	}
	if _, sensitive := sensitiveExtensions[strings.ToLower(filepath.Ext(base))]; sensitive {
		return "sensitive or binary file type"
	}
	return ""
}

func isStructuredSecretExtension(extension string) bool {
	switch extension {
	case ".json", ".toml", ".yaml", ".yml":
		return true
	default:
		return false
	}
}

var highConfidenceSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |DSA )?PRIVATE KEY-----`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{30,}\b`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`),
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`),
}

func containsHighConfidenceSecret(data []byte) bool {
	for _, pattern := range highConfidenceSecretPatterns {
		if pattern.Match(data) {
			return true
		}
	}
	return false
}

type ignoreMatcher struct {
	rules []ignoreRule
}

type ignoreRule struct {
	negated bool
	pattern *regexp.Regexp
}

func loadIgnoreMatcher(path string) (ignoreMatcher, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return ignoreMatcher{}, nil
	}
	if err != nil {
		return ignoreMatcher{}, fmt.Errorf("open %s: %w", ignoreFileName, err)
	}
	defer file.Close()
	var matcher ignoreMatcher
	scanner := bufio.NewScanner(file)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		rule, ok, err := compileIgnoreRule(scanner.Text())
		if err != nil {
			return ignoreMatcher{}, fmt.Errorf(
				"parse %s line %d: %w",
				ignoreFileName,
				lineNumber,
				err,
			)
		}
		if ok {
			matcher.rules = append(matcher.rules, rule)
		}
	}
	if err := scanner.Err(); err != nil {
		return ignoreMatcher{}, fmt.Errorf("read %s: %w", ignoreFileName, err)
	}
	return matcher, nil
}

func (matcher ignoreMatcher) match(path string) bool {
	path = strings.TrimPrefix(filepath.ToSlash(path), "./")
	ignored := false
	for _, rule := range matcher.rules {
		if rule.pattern.MatchString(path) {
			ignored = !rule.negated
		}
	}
	return ignored
}

func compileIgnoreRule(line string) (ignoreRule, bool, error) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return ignoreRule{}, false, nil
	}
	escapedLeadingMarker := false
	if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
		line = line[1:]
		escapedLeadingMarker = true
	}
	negated := !escapedLeadingMarker && strings.HasPrefix(line, "!")
	if negated {
		line = strings.TrimPrefix(line, "!")
	}
	if line == "" {
		return ignoreRule{}, false, errors.New("empty negated pattern")
	}
	line = strings.ReplaceAll(line, `\`, "/")
	anchored := strings.HasPrefix(line, "/")
	line = strings.TrimPrefix(line, "/")
	directoryOnly := strings.HasSuffix(line, "/")
	line = strings.TrimSuffix(line, "/")
	if line == "" {
		return ignoreRule{}, false, errors.New("empty pattern")
	}
	hasSlash := strings.Contains(line, "/")
	expression, err := ignoreGlobExpression(line)
	if err != nil {
		return ignoreRule{}, false, err
	}
	prefix := `(?:^|.*/)`
	if anchored || hasSlash {
		prefix = `^`
	}
	suffix := `$`
	if directoryOnly {
		suffix = `(?:/.*)?$`
	}
	compiled, err := regexp.Compile(prefix + expression + suffix)
	if err != nil {
		return ignoreRule{}, false, err
	}
	return ignoreRule{
		negated: negated,
		pattern: compiled,
	}, true, nil
}

func ignoreGlobExpression(pattern string) (string, error) {
	var expression strings.Builder
	for index := 0; index < len(pattern); {
		switch pattern[index] {
		case '*':
			if index+1 < len(pattern) && pattern[index+1] == '*' {
				index += 2
				if index < len(pattern) && pattern[index] == '/' {
					expression.WriteString(`(?:.*/)?`)
					index++
				} else {
					expression.WriteString(`.*`)
				}
				continue
			}
			expression.WriteString(`[^/]*`)
		case '?':
			expression.WriteString(`[^/]`)
		case '[':
			end := strings.IndexByte(pattern[index+1:], ']')
			if end < 0 {
				return "", errors.New("unterminated character class")
			}
			end += index + 1
			class := pattern[index+1 : end]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			expression.WriteString("[" + class + "]")
			index = end
		default:
			expression.WriteString(regexp.QuoteMeta(string(pattern[index])))
		}
		index++
	}
	return expression.String(), nil
}

package investigation

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

const MaxIntakeBytes = 256 * 1024

type Intake struct {
	Text       string `json:"text"`
	Title      string `json:"title"`
	Redactions int    `json:"redactions"`
}

var intakeRedactors = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(bearer)\s+[A-Za-z0-9._~+/=-]+`),
	regexp.MustCompile(`(?i)\b(api[_-]?key|token|password|passwd|secret|authorization|cookie)\b(\s*[:=]\s*)("[^"\r\n]*"|'[^'\r\n]*'|[^\s,;]+)`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{12,}\b`),
	regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
}

func NormalizeIntake(raw string) (Intake, error) {
	if len(raw) > MaxIntakeBytes {
		return Intake{}, errors.New("investigation input exceeds 256 KiB")
	}
	if !utf8.ValidString(raw) {
		return Intake{}, errors.New("investigation input must be valid UTF-8")
	}
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return Intake{}, errors.New("investigation input is required")
	}
	redactions := 0
	for i, pattern := range intakeRedactors {
		text = pattern.ReplaceAllStringFunc(text, func(match string) string {
			redactions++
			if i == 0 {
				parts := strings.Fields(match)
				return parts[0] + " <redacted>"
			}
			if i == 1 {
				separator := strings.IndexAny(match, ":=")
				if separator >= 0 {
					return match[:separator+1] + " <redacted>"
				}
			}
			return "<redacted>"
		})
	}
	return Intake{
		Text:       text,
		Title:      intakeTitle(text),
		Redactions: redactions,
	}, nil
}

func intakeTitle(text string) string {
	line := text
	if newline := strings.IndexByte(line, '\n'); newline >= 0 {
		line = line[:newline]
	}
	line = strings.Join(strings.Fields(line), " ")
	const maxRunes = 120
	runes := []rune(line)
	if len(runes) > maxRunes {
		line = string(runes[:maxRunes-1]) + "…"
	}
	return line
}

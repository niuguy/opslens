package chunk

import "strings"

type Piece struct {
	Content   string
	StartLine int
	EndLine   int
}

func Lines(content string, maxChars, overlapLines int) []Piece {
	if maxChars <= 0 {
		maxChars = 3000
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var pieces []Piece
	for start := 0; start < len(lines); {
		end := start
		chars := 0
		for end < len(lines) {
			next := len(lines[end]) + 1
			if end > start && chars+next > maxChars {
				break
			}
			chars += next
			end++
		}
		text := strings.TrimSpace(strings.Join(lines[start:end], "\n"))
		if text != "" {
			pieces = append(pieces, Piece{Content: text, StartLine: start + 1, EndLine: end})
		}
		if end >= len(lines) {
			break
		}
		nextStart := end - overlapLines
		if nextStart <= start {
			nextStart = start + 1
		}
		start = nextStart
	}
	return pieces
}

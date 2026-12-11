package afspec

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
)

// intentHeadingPattern matches the "## Intent" heading line, with any trailing
// spaces or tabs and no text after them.
var intentHeadingPattern = regexp.MustCompile(`^## Intent[ \t]*$`)

// intentFence is an open fenced code block: the character of its fence and
// how many of it opened the block.
type intentFence struct {
	char byte
	n    int
}

// opensIntentFence is the fence a line opens, after its leading white space:
// three or more backticks or tildes, and for backticks an info string without
// one, since a line such as "```x``` is code" is inline code. It is nil for
// any other line. prddoc reads a PRD's fences by the same rule, so the two
// agree on where a section of one PRD ends.
func opensIntentFence(line string) *intentFence {
	t := strings.TrimLeft(line, " \t")
	if t == "" || t[0] != '`' && t[0] != '~' {
		return nil
	}
	info := strings.TrimLeft(t, t[:1])
	n := len(t) - len(info)
	if n < 3 || t[0] == '`' && strings.Contains(info, "`") {
		return nil
	}
	return &intentFence{char: t[0], n: n}
}

// closedBy reports whether line closes the block: after its leading white
// space, at least as many of the fence's character, and nothing after them
// but white space.
func (f *intentFence) closedBy(line string) bool {
	t := strings.TrimLeft(line, " \t")
	rest := strings.TrimLeft(t, string(f.char))
	return len(t)-len(rest) >= f.n && strings.TrimSpace(rest) == ""
}

// intentSection returns the text of the "## Intent" section: from the line
// after the heading to the next "## " heading outside a fenced code block, or
// to the end of the body. The heading may be the last line of the body. A
// "## " line inside a fence is text, the heading itself included, and a fence
// nothing closes runs to the end of the body.
func intentSection(body string) (string, bool) {
	lines := strings.SplitAfter(body, "\n")
	start := -1
	var open *intentFence
	for i, line := range lines {
		text := strings.TrimRight(line, "\r\n")
		switch {
		case open != nil:
			if open.closedBy(text) {
				open = nil
			}
		case opensIntentFence(text) != nil:
			open = opensIntentFence(text)
		case start < 0:
			if intentHeadingPattern.MatchString(text) {
				start = i + 1
			}
		case strings.HasPrefix(text, "## "):
			return strings.Join(lines[start:i], ""), true
		}
	}
	if start < 0 {
		return "", false
	}
	return strings.Join(lines[start:], ""), true
}

// ComputeIntentHash extracts the ## Intent section from a PRD body string,
// normalizes it, computes its SHA-256 hash, and returns the hex-encoded
// hash string. The hash is stable: identical intent text always produces
// the same hash.
//
// Returns an IntentError if the body does not contain a ## Intent section
// or if the body is empty.
func ComputeIntentHash(body string) (string, error) {
	if body == "" {
		return "", &IntentError{
			Msg: "no ## Intent section found in empty body",
			Err: &SpecError{Msg: "no ## Intent section found in empty body"},
		}
	}

	section, ok := intentSection(body)
	if !ok {
		return "", &IntentError{
			Msg: "no ## Intent section found in body",
			Err: &SpecError{Msg: "no ## Intent section found in body"},
		}
	}

	// Normalize: trim leading/trailing whitespace from the extracted section.
	intentText := strings.TrimSpace(section)

	hash := sha256.Sum256([]byte(intentText))
	return fmt.Sprintf("%x", hash), nil
}

// HasIntent reports whether body carries the intent section ComputeIntentHash
// hashes, by the same rule: a checker that accepted another spelling would
// pass a PRD that activation then refuses.
func HasIntent(body string) bool {
	_, ok := intentSection(body)
	return ok
}

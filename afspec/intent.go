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

// isFenceLine reports whether a line opens or closes a fenced code block, so a
// "## " line inside a fence is not a heading (agent-fox-dev/spec#197).
func isFenceLine(line string) bool {
	trimmed := strings.TrimLeft(line, " \t")
	return strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
}

// intentSection returns the text of the "## Intent" section: from the line
// after the heading to the next "## " heading outside a fenced code block, or
// to the end of the body. The heading may be the last line of the body.
func intentSection(body string) (string, bool) {
	lines := strings.SplitAfter(body, "\n")
	start := -1
	inFence := false
	for i, line := range lines {
		trimmed := strings.TrimRight(line, "\r\n")
		fenced := isFenceLine(trimmed)
		if start < 0 {
			if !inFence && intentHeadingPattern.MatchString(trimmed) {
				start = i + 1
				continue
			}
			if fenced {
				inFence = !inFence
			}
			continue
		}
		if fenced {
			inFence = !inFence
			continue
		}
		if !inFence && strings.HasPrefix(trimmed, "## ") {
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

package afspec

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
)

// prdFrontmatter is the internal representation used for YAML parsing.
// It uses go-yaml struct tags for parsing and maps to the Spec struct fields.
type prdFrontmatter struct {
	SpecID     string   `yaml:"spec_id"`
	SpecName   string   `yaml:"spec_name"`
	Title      string   `yaml:"title"`
	Status     string   `yaml:"status"`
	CreatedAt  string   `yaml:"created_at"`
	Source     string   `yaml:"source"`
	Supersedes []string `yaml:"supersedes"`
	IntentHash *string  `yaml:"intent_hash"`
	// ContractHash is read as a map, so that a key the schema does not allow
	// reaches the validation rather than being dropped by the decode.
	ContractHash  map[string]string `yaml:"contract_hash"`
	SchemaVersion int               `yaml:"schema_version"`
	// Profile is full or lite, or "" when the frontmatter names none, which
	// is full.
	Profile string `yaml:"profile"`
	// SteeringVersion is read as a plain string, so an empty value on disk is
	// the field being absent, as an empty source is.
	SteeringVersion string `yaml:"steering_version"`
	// Extensions are the frontmatter's extension keys (extensions.go), read
	// from a second decode into a map.
	Extensions map[string]any `yaml:"-"`
	// Raw is the whole frontmatter as a map, for a reader of another format
	// version (migrate.go) that needs the fields this version has no field
	// for.
	Raw map[string]any `yaml:"-"`
	// Unknown are the keys the frontmatter's schema does not allow, as JSON
	// pointers. The decode above drops them and a save renders the
	// frontmatter from the fields it knows, so Validate reports them.
	Unknown []string `yaml:"-"`
}

// parsePRD splits a prd.md file into its YAML frontmatter and Markdown body.
// The frontmatter is parsed into the prdFrontmatter struct using go-yaml.
// Returns a LoadError wrapping SpecError on any parsing failure.
func parsePRD(data []byte, filePath string) (*prdFrontmatter, string, error) {
	content := string(data)

	// Must start with ---
	if !strings.HasPrefix(content, "---") {
		return nil, "", &LoadError{
			Msg:  "prd.md missing opening --- delimiter",
			File: filePath,
			Err:  &SpecError{Msg: "prd.md missing opening --- delimiter"},
		}
	}

	// Find closing --- delimiter
	// Skip the first line (which is "---")
	rest := content[3:]
	if len(rest) > 0 && rest[0] == '\n' {
		rest = rest[1:]
	}

	closingIdx := strings.Index(rest, "\n---\n")
	var frontmatterStr string
	var body string

	if closingIdx < 0 {
		// Check for closing --- at end of file (no trailing newline)
		if strings.HasSuffix(rest, "\n---") {
			closingIdx = len(rest) - 4
			frontmatterStr = rest[:closingIdx]
			body = ""
		} else {
			// Missing closing delimiter — the frontmatter never ends
			return nil, "", &LoadError{
				Msg:  "prd.md missing closing --- delimiter",
				File: filePath,
				Err:  &SpecError{Msg: "prd.md missing closing --- delimiter"},
			}
		}
	} else {
		frontmatterStr = rest[:closingIdx]
		body = rest[closingIdx+5:] // skip "\n---\n"
	}

	// Parse YAML frontmatter
	var fm prdFrontmatter
	if err := yaml.Unmarshal([]byte(frontmatterStr), &fm); err != nil {
		return nil, "", &LoadError{
			Msg:  fmt.Sprintf("failed to parse YAML frontmatter: %s", err),
			File: filePath,
			Err:  &SpecError{Msg: fmt.Sprintf("failed to parse YAML frontmatter: %s", err)},
		}
	}

	// The struct decode drops the extension keys; a decode into a map keeps
	// them, for every save to write back.
	var all map[string]any
	if yaml.Unmarshal([]byte(frontmatterStr), &all) == nil {
		fm.Extensions = frontmatterExtensions(all)
		fm.Raw = all
		fm.Unknown = UnknownFields(all, &PrdFrontmatterV3Json{})
	}

	// Validate required fields
	if fm.SpecID == "" {
		return nil, "", &LoadError{
			Msg:  "prd.md frontmatter missing required field: spec_id",
			File: filePath,
			Err:  &SpecError{Msg: "prd.md frontmatter missing required field: spec_id"},
		}
	}
	if fm.SpecName == "" {
		return nil, "", &LoadError{
			Msg:  "prd.md frontmatter missing required field: spec_name",
			File: filePath,
			Err:  &SpecError{Msg: "prd.md frontmatter missing required field: spec_name"},
		}
	}
	if fm.Status == "" {
		return nil, "", &LoadError{
			Msg:  "prd.md frontmatter missing required field: status",
			File: filePath,
			Err:  &SpecError{Msg: "prd.md frontmatter missing required field: status"},
		}
	}

	// Ensure the slice is non-nil, so an absent list marshals as [] rather than null
	if fm.Supersedes == nil {
		fm.Supersedes = []string{}
	}

	return &fm, body, nil
}

// renderPRD renders a Spec back to prd.md format using a hand-written
// renderer with a fixed field order. It does not use yaml.Marshal, so the
// output is byte-stable across runs and across library versions.
//
// Format v3 §4.1 makes profile, steering_version, source and supersedes
// optional; they are omitted when empty so that a spec that never sets them
// round-trips without accumulating empty keys.
func renderPRD(s *Spec) []byte {
	var b strings.Builder

	b.WriteString("---\n")

	b.WriteString("spec_id: ")
	b.WriteString(renderYAMLString(s.SpecID))
	b.WriteByte('\n')

	b.WriteString("spec_name: ")
	b.WriteString(renderYAMLString(s.SpecName))
	b.WriteByte('\n')

	b.WriteString("title: ")
	b.WriteString(renderYAMLString(s.Title))
	b.WriteByte('\n')

	b.WriteString("status: ")
	b.WriteString(renderYAMLString(s.Status))
	b.WriteByte('\n')

	b.WriteString("created_at: ")
	b.WriteString(renderYAMLString(s.CreatedAt))
	b.WriteByte('\n')

	b.WriteString("intent_hash: ")
	b.WriteString(renderYAMLNullableString(s.IntentHash))
	b.WriteByte('\n')

	if s.ContractHash != nil {
		b.WriteString("contract_hash:")
		b.WriteString(renderYAMLMap(s.ContractHash))
		b.WriteByte('\n')
	}

	b.WriteString("schema_version: ")
	b.WriteString(fmt.Sprintf("%d", s.SchemaVersion))
	b.WriteByte('\n')

	if s.Profile != "" {
		b.WriteString("profile: ")
		b.WriteString(renderYAMLString(s.Profile))
		b.WriteByte('\n')
	}

	if s.SteeringVersion != "" {
		b.WriteString("steering_version: ")
		b.WriteString(renderYAMLString(s.SteeringVersion))
		b.WriteByte('\n')
	}

	if s.Source != "" {
		b.WriteString("source: ")
		b.WriteString(renderYAMLString(s.Source))
		b.WriteByte('\n')
	}

	if len(s.Supersedes) > 0 {
		b.WriteString("supersedes: ")
		b.WriteString(renderYAMLList(s.Supersedes))
		b.WriteByte('\n')
	}

	if set := s.extensions["prd.md"]; set != nil {
		renderFrontmatterExtensions(&b, set[""])
	}

	b.WriteString("---\n")
	b.WriteString(s.PRDBody)

	return []byte(b.String())
}

// renderYAMLString renders a Go string as a double-quoted YAML value.
func renderYAMLString(s string) string {
	return fmt.Sprintf("%q", s)
}

// renderYAMLList renders a Go string slice as an inline YAML list.
// Empty slices are rendered as []. Non-empty slices are rendered as
// ["item1", "item2"].
func renderYAMLList(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = fmt.Sprintf("%q", item)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// plainYAMLKey matches a mapping key YAML reads as itself without quotes.
var plainYAMLKey = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// renderYAMLMap renders a map of strings as a block mapping, one key per
// indented line in key order, each value double-quoted and a key quoted
// where YAML would not read it as itself; an empty map is rendered inline as {}. The result starts with the
// newline that follows the mapping's own key.
func renderYAMLMap(m map[string]string) string {
	if len(m) == 0 {
		return " {}"
	}
	keys := slices.Sorted(maps.Keys(m))
	var b strings.Builder
	for _, k := range keys {
		b.WriteString("\n  ")
		if plainYAMLKey.MatchString(k) {
			b.WriteString(k)
		} else {
			b.WriteString(renderYAMLString(k))
		}
		b.WriteString(": ")
		b.WriteString(renderYAMLString(m[k]))
	}
	return b.String()
}

// renderYAMLNullableString renders a nullable string. nil is rendered as "null",
// non-nil is rendered as a double-quoted string.
func renderYAMLNullableString(s *string) string {
	if s == nil {
		return "null"
	}
	return fmt.Sprintf("%q", *s)
}

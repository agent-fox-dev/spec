package specgen

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/agent-fox-dev/agentkit-go/core"
	"github.com/agent-fox-dev/agentkit-go/schema"
	"github.com/agent-fox-dev/agentkit-go/workspace"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
)

// ToolSubmitPRD is the terminating tool of the PRD phase.
const ToolSubmitPRD = "submit_prd"

// validName is the format's spec-name rule, afspec's own: exactly what may
// follow the number in a spec directory name. It is checked in the tool
// handler as well as by afspec afterwards, because a name the model can
// correct on the next turn is better than a spec that fails to validate after
// three more phases have been paid for.
func validName(s string) bool { return afspec.IsSpecName(s) }

// RelevantFile is one file the PRD phase identified as important for later
// generation phases. It is defined in package envelope, because the result
// reports it.
type RelevantFile = envelope.RelevantFile

// PRD is the first phase's result.
type PRD struct {
	// SpecName is the snake_case half of the directory name.
	SpecName string `json:"spec_name"`
	// Title is the human-readable name, which becomes the PRD frontmatter's
	// title. The schema requires it to be non-empty, and a spec whose title
	// is blank fails validation — which is why it is asked for here rather
	// than derived from the directory name.
	Title string `json:"title"`
	// Body is the finished PRD in Markdown, without frontmatter.
	Body string `json:"body"`
	// OpenQuestions are the decisions the model would most like checked.
	OpenQuestions []OpenQuestion `json:"open_questions,omitempty"`
	// RecommendedSplit is set when the input describes more than one spec's
	// worth of work. The PRD then covers the first scope only.
	RecommendedSplit []SplitScope `json:"recommended_split,omitempty"`
	// RelevantFiles lists the files the PRD phase found important for later
	// generation phases.
	RelevantFiles []RelevantFile `json:"relevant_files,omitempty"`
	// CodebaseNotes is what the phase learned reading the code, for the
	// phases after it. It is bounded by maxCodebaseNotes.
	CodebaseNotes string `json:"codebase_notes,omitempty"`
	// Profile is the package's profile: afspec.ProfileLite when the phase
	// judged the work small enough (format v3 §12.4), "" for a full package.
	Profile string `json:"profile,omitempty"`
}

// maxCodebaseNotes bounds the notes a PRD phase hands on, in bytes. Every
// later phase of the package reads them, so past this they cost more than
// the reads they save.
const maxCodebaseNotes = 12000

// OpenQuestion is one decision made under uncertainty. It is defined in
// package envelope, because the result reports it.
type OpenQuestion = envelope.OpenQuestion

// SplitScope is one spec's worth of the work, when the input held several.
type SplitScope struct {
	Name  string `json:"name"`
	Scope string `json:"scope"`
	// Parts are the ids of the PRD document's parts the scope delivers, and
	// Reason why it changes one; both are asked for only on a run with parts.
	Parts  []string `json:"parts,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

// prdSchema is the PRD phase's contract. On a run that starts its split from
// a PRD document's parts, each scope of the split also names the parts it
// delivers and may give the reason it changes one. The reason is optional,
// and every optional property is a union parameter of a strict request, of
// which a request may carry 16 (ADR 04); so a run without parts is not asked
// for either.
func prdSchema(parts bool) *schema.Schema {
	scope := []schema.Field{
		schema.Prop("name", schema.String("snake_case name for this scope")),
		schema.Prop("scope", schema.String("What this spec would cover, in one or two sentences")),
	}
	splitDesc := "Set ONLY when the input is more than one spec's worth of work. List every scope, " +
		"first one first — the PRD you submit covers that first scope alone."
	if parts {
		scope = append(scope,
			schema.Prop("parts", schema.Array(schema.String(),
				"The ids of the PRD document's parts this scope delivers. Every part is in at least one scope.")),
			schema.Opt("reason", schema.String(
				"Why this scope changes a part it delivers: merges it with another, divides it over several "+
					"scopes or moves it out of the document's order. Required for a changed part.")))
		splitDesc = "The scopes the work is written as, first one first — the PRD you submit covers that first " +
			"scope alone. Start from the PRD document's parts and account for every one; omit it only when the " +
			"document has one part and you keep it as one package."
	}
	return schema.Object(
		schema.Prop("spec_name", schema.String(
			"snake_case name for this spec, matching [a-z][a-z0-9]*(_[a-z0-9]+)*. Short and descriptive: "+
				"widget_counter, not the_new_widget_counting_feature.")),
		schema.Prop("title", schema.String(
			"Human-readable title for the PRD frontmatter. Non-empty.")),
		schema.Prop("body", schema.String(
			"The complete PRD in Markdown, WITHOUT YAML frontmatter. It must contain a "+
				"'## Intent' section — the spec cannot be activated without one — plus "+
				"'## Goals', '## Non-goals', '## Background', '## Requirements' and "+
				"'## Design Decisions'.")),
		schema.Opt("open_questions", openQuestionsSchema()),
		schema.Opt("recommended_split", schema.Array(schema.Object(scope...), splitDesc)),
		schema.Opt("relevant_files", relevantFilesArraySchema()),
		schema.Opt("profile", schema.Enum(
			"The package's profile. Set it to lite ONLY when the work is at most three requirements and has no "+
				"flow across components worth a smoke check: a lite package has no execution path and no integration "+
				"task. Omit it for a full package, which is the default and the usual case.", "full", "lite")),
		schema.Opt("codebase_notes", schema.String(
			"What you learned reading the code that the later phases need and the PRD does not say: "+
				"the files and modules involved and what each does, the real names and signatures of the "+
				"types and functions the work touches, the conventions to follow (errors, tests, naming), "+
				"and what you checked and ruled out. Facts with file paths, in Markdown, at most about "+
				"1500 words. The phases that write the requirements, tests and tasks read this instead "+
				"of reading the same code again.")),
	)
}

// openQuestionsSchema returns the schema for the open_questions array.
func openQuestionsSchema() *schema.Schema {
	return schema.Array(schema.Object(
		schema.Prop("question", schema.String("The question the input left open")),
		schema.Prop("decision", schema.String("The answer you went with, as it appears in the PRD")),
		schema.Prop("why_unsure", schema.String("Why a reviewer should check this one")),
	), "Decisions you made where a different answer would change the shape of the work. "+
		"Omit when the input and the codebase settled everything.")
}

// relevantFilesArraySchema returns the schema for the relevant_files array.
func relevantFilesArraySchema() *schema.Schema {
	maxItems := 30
	s := schema.Array(schema.Object(
		schema.Prop("path", schema.String("Repository-relative file path")),
		schema.Prop("why", schema.String("Why a later phase should read this file first")),
	), "The files a later phase should read first to write requirements, tests and tasks for this PRD")
	s.MaxItems = &maxItems
	return s
}

// prdSink is the guarded destination the tool handler writes into.
type prdSink = sink[PRD]

// submitPRDTool is the terminator of the PRD phase. doc is what the PRD
// document the run reads says, nil for any other input.
//
// The checks it makes are the ones that would otherwise fail later and more
// expensively: an unusable spec name fails afspec's C1 rule after three more
// phases, an empty title fails the frontmatter schema, a body with no
// `## Intent` section cannot be activated at all, and on a document an
// Intent that is not the document's is a package that does not keep what its
// author wrote, and a split that does not account for its parts is advice
// changed without a word. Each is repairable on the next turn, so each is an error
// result rather than a Go error.
func submitPRDTool(sink *prdSink, ws *workspace.Workspace, doc *documentInput) core.Tool {
	description := "Submit the finished PRD and end this phase. Call this once, after you " +
		"have read the code and resolved every open question."
	guidelines := []string{
		"Submit the PRD by calling " + ToolSubmitPRD + "; do not write it as prose.",
		"The body must contain a '## Intent' section, or the spec cannot be activated.",
	}
	if doc.hasParts() {
		description += " Account in recommended_split for every part of the PRD document's split, with the " +
			"reason for each part you change."
		guidelines = append(guidelines, "Every part of the PRD document's split is in a scope of recommended_split, "+
			"and a changed part has a reason.")
	}
	return core.Tool{
		Name:             ToolSubmitPRD,
		Description:      description,
		InputSchema:      prdSchema(doc.hasParts()),
		Terminating:      true,
		PromptGuidelines: guidelines,
		Execute: func(_ context.Context, in json.RawMessage) core.ToolResult {
			var prd PRD
			if err := json.Unmarshal(in, &prd); err != nil {
				return core.ErrResult("invalid_arguments", err.Error())
			}
			prd.SpecName = strings.TrimSpace(prd.SpecName)
			prd.Title = strings.TrimSpace(prd.Title)
			prd.CodebaseNotes = boundNotes(prd.CodebaseNotes)
			prd.Profile = normalizeProfile(prd.Profile)

			if !validName(prd.SpecName) {
				return core.ErrResult("invalid_spec_name", fmt.Sprintf(
					"spec_name %q must match [a-z][a-z0-9]*(_[a-z0-9]+)*: lowercase words of letters and "+
						"digits, starting with a letter, joined by single underscores (no doubled or trailing "+
						"underscore).", prd.SpecName))
			}
			if prd.Title == "" {
				return core.ErrResult("empty_title",
					"title is empty, and the PRD frontmatter schema requires a non-empty one.")
			}
			if bad, ok := checkPRDBody(prd.Body, doc); !ok {
				return bad
			}
			if err := checkSplit(prd.SpecName, prd.RecommendedSplit); err != nil {
				return core.ErrResult("invalid_split", err.Error())
			}
			if bad, ok := checkParts(prd, doc); !ok {
				return bad
			}
			if bad, ok := checkRelevantFiles(ws, prd.RelevantFiles); !ok {
				return bad
			}

			sink.set(prd)
			res := core.OKResult(map[string]any{"accepted": true, "spec_name": prd.SpecName})
			res.Terminate = true
			return res
		},
	}
}

// normalizeProfile is the profile as the package records it: afspec.ProfileLite
// for lite, and "" for full or for none, since a full package names none.
func normalizeProfile(profile string) string {
	if strings.TrimSpace(strings.ToLower(profile)) == afspec.ProfileLite {
		return afspec.ProfileLite
	}
	return ""
}

// checkPRDBody is the PRD tool's rejection of a body that cannot be written
// as prd.md, or on a run on a PRD document (doc, nil for any other input)
// whose Intent is not the document's, and ok when there is none. The
// revision tool returns the same rejection for the same body, so a revised
// PRD keeps what the PRD phase was held to.
func checkPRDBody(body string, doc *documentInput) (core.ToolResult, bool) {
	if !HasIntent(body) {
		return core.ErrResult("missing_intent",
			"the body has no '## Intent' section, spelled exactly so on a line of its own. It is "+
				"required: the spec's intent hash is computed from it, and a spec without one cannot be "+
				"activated. Add it as the first section, one short paragraph stating what this spec is for."), false
	}
	if strings.Contains(body, "---\n") && strings.HasPrefix(strings.TrimSpace(body), "---") {
		return core.ErrResult("frontmatter_in_body",
			"the body starts with YAML frontmatter. Submit the Markdown body only — the "+
				"frontmatter is written by the tool."), false
	}
	return checkDocumentIntent(body, doc)
}

// checkRelevantFiles is the PRD tool's rejection of relevant files that are
// not regular files in the workspace, and ok when there is none or no
// workspace to check them in.
func checkRelevantFiles(ws *workspace.Workspace, files []RelevantFile) (core.ToolResult, bool) {
	if len(files) == 0 || ws == nil {
		return core.ToolResult{}, true
	}
	if bad := validateRelevantFiles(ws, files); len(bad) > 0 {
		return core.ErrResult("invalid_relevant_files",
			fmt.Sprintf("these paths are not regular files in the workspace: %s", strings.Join(bad, ", "))), false
	}
	return core.ToolResult{}, true
}

// boundNotes trims notes to maxCodebaseNotes, at a line boundary where there
// is one, and says that it did. Long notes are not worth a rejection: the
// PRD is the result, and the notes are a saving on the phases after it.
func boundNotes(notes string) string {
	notes = strings.TrimSpace(notes)
	if len(notes) <= maxCodebaseNotes {
		return notes
	}
	cut := notes[:maxCodebaseNotes]
	if i := strings.LastIndexByte(cut, '\n'); i > maxCodebaseNotes/2 {
		cut = cut[:i]
	}
	for !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut + "\n[…the rest of the notes was cut]"
}

// checkSplit is the split's own contract, checked where the model can still
// correct it.
//
// The pipeline writes every scope of a split, naming each package after its
// scope, so a scope name the format cannot use would fail three phases later
// at the scaffold; a split of one scope is a claim that the work is too big
// with no smaller pieces to write; and a first scope named differently from
// the PRD being submitted leaves the pipeline to guess which name the
// package gets. Each is one turn to fix here.
func checkSplit(specName string, split []SplitScope) error {
	if len(split) == 0 {
		return nil
	}
	if len(split) == 1 {
		return fmt.Errorf("recommended_split has one scope. A split lists EVERY scope the work " +
			"divides into, first one first, so it has at least two entries; omit it when the " +
			"input is one spec's worth of work.")
	}
	seen := map[string]bool{}
	for i, s := range split {
		name := strings.TrimSpace(s.Name)
		if !validName(name) {
			return fmt.Errorf("recommended_split[%d].name %q must match [a-z][a-z0-9]*(_[a-z0-9]+)*: it becomes "+
				"that spec's directory name.", i, s.Name)
		}
		if seen[name] {
			return fmt.Errorf("recommended_split names %q twice; every scope needs its own name.", name)
		}
		seen[name] = true
		if strings.TrimSpace(s.Scope) == "" {
			return fmt.Errorf("recommended_split[%d] (%s) has an empty scope; say in one or two "+
				"sentences what that spec covers.", i, name)
		}
	}
	if first := strings.TrimSpace(split[0].Name); first != specName {
		return fmt.Errorf("recommended_split[0].name is %q and spec_name is %q. The PRD you submit "+
			"covers the first scope, so the two must be the same name.", first, specName)
	}
	return nil
}

// validateRelevantFiles checks that every path in the list is a regular file
// in the workspace. It returns the paths that are not.
func validateRelevantFiles(ws *workspace.Workspace, files []RelevantFile) []string {
	var bad []string
	for _, rf := range files {
		abs, err := ws.Resolve(rf.Path)
		if err != nil {
			bad = append(bad, rf.Path)
			continue
		}
		info, err := os.Stat(abs)
		if err != nil || !info.Mode().IsRegular() {
			bad = append(bad, rf.Path)
		}
	}
	return bad
}

// HasIntent reports whether a PRD body carries the section afspec hashes, by
// afspec's own rule and on the body as it will be written: a looser check
// would pass a PRD whose activation then fails (#223).
func HasIntent(body string) bool { return afspec.HasIntent(normalizeBody(body)) }

// ValidSpecName reports whether s is a usable spec name. It is exported so a
// command can refuse a bad --name before anything is fetched.
func ValidSpecName(s string) bool { return validName(s) }

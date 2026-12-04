package specgen

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/agent-fox-dev/agentkit-go/workspace"
)

// submitPRD drives the real tool handler with the arguments a model would
// have produced, in a workspace holding a.go and b.go and a directory d, for
// a run on doc, nil for an input that is no PRD document.
func submitPRD(t *testing.T, ws *workspace.Workspace, doc *documentInput, args map[string]any) (*prdSink, string, bool) {
	t.Helper()
	var sink prdSink
	res := submitPRDTool(&sink, ws, doc).Execute(context.Background(), mustJSON(t, args))
	return &sink, res.Error + " " + res.Detail, res.OK && res.Terminate
}

func prdWorkspace(t *testing.T) *workspace.Workspace {
	t.Helper()
	ws := newWorkspace(t)
	writeFiles(t, ws.Root(), map[string]string{"a.go": "package a\n", "b.go": "package a\n"})
	if err := os.Mkdir(filepath.Join(ws.Root(), "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	return ws
}

func scopes(names ...string) []map[string]any {
	var out []map[string]any
	for _, n := range names {
		out = append(out, map[string]any{"name": n, "scope": "Covers " + n + "."})
	}
	return out
}

func relevant(paths ...string) []map[string]any {
	var out []map[string]any
	for _, p := range paths {
		out = append(out, map[string]any{"path": p, "why": "relevant for testing"})
	}
	return out
}

func TestSubmitPRD_AcceptsAFinishedPRD(t *testing.T) {
	ws := prdWorkspace(t)
	for _, tc := range []struct {
		name  string
		set   func(map[string]any)
		check func(*testing.T, PRD)
	}{
		{"a plain PRD, its name and title trimmed", func(a map[string]any) {
			a["spec_name"], a["title"] = " widget_counter ", " Widget Counter "
		}, func(t *testing.T, p PRD) {
			if p.SpecName != "widget_counter" || p.Title != "Widget Counter" || len(p.RelevantFiles) != 0 {
				t.Errorf("got %+v", p)
			}
		}},
		{"relevant files that are regular files", func(a map[string]any) { a["relevant_files"] = relevant("a.go", "b.go") },
			func(t *testing.T, p PRD) {
				if len(p.RelevantFiles) != 2 {
					t.Errorf("RelevantFiles = %+v", p.RelevantFiles)
				}
			}},
		{"an empty list of relevant files", func(a map[string]any) { a["relevant_files"] = []any{} }, func(*testing.T, PRD) {}},
		{"a well-formed split", func(a map[string]any) {
			a["recommended_split"] = scopes("widget_counter", "widget_store", "widget_report")
		}, func(t *testing.T, p PRD) {
			if len(p.RecommendedSplit) != 3 {
				t.Errorf("RecommendedSplit = %+v", p.RecommendedSplit)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := validPRDArgs()
			tc.set(args)
			sink, msg, ok := submitPRD(t, ws, nil, args)
			if !ok {
				t.Fatalf("rejected: %s", msg)
			}
			got, recorded := sink.get()
			if !recorded {
				t.Fatal("nothing was recorded")
			}
			tc.check(t, got)
		})
	}
}

// Each check is one that would otherwise fail later and more expensively — a
// name the directory rule refuses fails after three more paid phases, a body
// without the hashed Intent section fails at activation, an Intent that is
// not the PRD document's is a package that does not keep what its author
// wrote — and each is repairable on the next turn, so each is a tool error
// naming what to fix. A run on a document holds the Intent to the
// document's text, the empty lines around it aside.
func TestSubmitPRD_RejectsWhatWouldFailLater(t *testing.T) {
	ws := prdWorkspace(t)
	const intent = "Count widgets once per request."
	withIntent := func(text string) func(map[string]any) {
		return func(a map[string]any) {
			a["body"] = "# Widget Counter\n\n## Intent\n\n" + text + "\n\n## Goals\n\n- Count accurately.\n"
		}
	}
	// A document's three parts, a-b, c-d and e-f, are delivered by the
	// scopes that name them.
	deliver := func(name, reason string, parts ...string) map[string]any {
		s := map[string]any{"name": name, "scope": "Covers " + name + ".", "parts": parts}
		if reason != "" {
			s["reason"] = reason
		}
		return s
	}
	withSplit := func(split ...map[string]any) func(map[string]any) {
		return func(a map[string]any) { a["recommended_split"] = split }
	}
	for _, tc := range []struct {
		name     string
		set      func(map[string]any)
		code     string
		mentions []string
		// intent is the PRD document's intent text, "" for a run on no
		// document; accepted says the submission is taken; parts gives the
		// document the three parts a-b, c-d and e-f.
		intent   string
		accepted bool
		parts    bool
	}{
		{"a spec name the format cannot use", func(a map[string]any) { a["spec_name"] = "Widget Counter" },
			"invalid_spec_name", []string{"[a-z][a-z0-9]*(_[a-z0-9]+)*"}, "", false, false},
		{"a spec name with a trailing underscore", func(a map[string]any) { a["spec_name"] = "issuex_" },
			"invalid_spec_name", []string{"issuex_"}, "", false, false},
		{"an empty title", func(a map[string]any) { a["title"] = "  " }, "empty_title", []string{"title is empty"}, "", false, false},
		{"no Intent section", func(a map[string]any) { a["body"] = "# Widget Counter\n\n## Goals\n\n- Count.\n" },
			"missing_intent", []string{"## Intent"}, "", false, false},
		{"an Intent heading activation cannot hash", func(a map[string]any) { a["body"] = "## intent\n\nWhy.\n" },
			"missing_intent", []string{"## Intent"}, "", false, false},
		{"frontmatter the model added anyway", func(a map[string]any) {
			a["body"] = "---\ntitle: x\n---\n\n## Intent\n\nCount widgets.\n"
		}, "frontmatter_in_body", []string{"frontmatter"}, "", false, false},
		{"a split of one scope", func(a map[string]any) { a["recommended_split"] = scopes("widget_counter") },
			"invalid_split", []string{"at least two"}, "", false, false},
		{"a scope name the format cannot use", func(a map[string]any) {
			a["recommended_split"] = scopes("widget_counter", "Widget Store")
		}, "invalid_split", []string{"recommended_split[1].name", "[a-z][a-z0-9]*(_[a-z0-9]+)*"}, "", false, false},
		{"a scope name used twice", func(a map[string]any) {
			a["recommended_split"] = scopes("widget_counter", "widget_counter")
		}, "invalid_split", []string{"twice"}, "", false, false},
		{"a first scope that is not the PRD submitted", func(a map[string]any) {
			a["recommended_split"] = scopes("widget_store", "widget_counter")
		}, "invalid_split", []string{"must be the same name"}, "", false, false},
		{"an empty scope", func(a map[string]any) {
			a["recommended_split"] = []map[string]any{{"name": "widget_counter", "scope": "Counting."}, {"name": "widget_store", "scope": " "}}
		}, "invalid_split", []string{"empty scope"}, "", false, false},
		{"a relevant file that does not exist", func(a map[string]any) { a["relevant_files"] = relevant("a.go", "nonexistent.go") },
			"invalid_relevant_files", []string{"nonexistent.go"}, "", false, false},
		{"a relevant file that is a directory", func(a map[string]any) { a["relevant_files"] = relevant("d") },
			"invalid_relevant_files", []string{": d"}, "", false, false},
		{"a relevant file outside the workspace", func(a map[string]any) { a["relevant_files"] = relevant("../outside.go") },
			"invalid_relevant_files", []string{"../outside.go"}, "", false, false},
		{"arguments that are not a PRD", func(a map[string]any) { a["title"] = 7 }, "invalid_arguments", nil, "", false, false},
		{"an Intent reworded from the document", withIntent("Count each widget once per request."),
			"intent_not_verbatim", []string{"Intent", "verbatim", intent}, intent, false, false},
		{"an Intent with one more sentence than the document", withIntent(intent + " Report the count."),
			"intent_not_verbatim", []string{"Intent", "verbatim"}, intent, false, false},
		{"the document Intent between other empty lines", withIntent("\n\n" + intent + "\n\n"),
			"", nil, "\n" + intent + "\n\n", true, false},
		{"a part of the document in no scope", withSplit(deliver("widget_counter", "", "a-b"), deliver("widget_store", "", "c-d")),
			"invalid_parts", []string{"e-f"}, intent, false, true},
		{"a part the document does not have", withSplit(deliver("widget_counter", "", "a-b", "zz"),
			deliver("widget_store", "", "c-d"), deliver("widget_report", "", "e-f")),
			"invalid_parts", []string{"zz"}, intent, false, true},
		{"a merge without a reason", withSplit(deliver("widget_counter", "", "a-b", "c-d"), deliver("widget_store", "", "e-f")),
			"invalid_parts", []string{"a-b", "c-d", "reason"}, intent, false, true},
		{"a merge with a reason", withSplit(deliver("widget_counter", "one store serves both", "a-b", "c-d"),
			deliver("widget_store", "", "e-f")), "", nil, intent, true, true},
		{"no split for a document with three parts", func(map[string]any) {},
			"invalid_parts", []string{"recommended_split"}, intent, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := validPRDArgs()
			tc.set(args)
			var doc *documentInput
			if tc.intent != "" {
				doc = &documentInput{intent: tc.intent}
			}
			if tc.parts {
				doc.parts = threeParts()
			}
			sink, msg, ok := submitPRD(t, ws, doc, args)
			_, recorded := sink.get()
			if tc.accepted {
				if !ok || !recorded {
					t.Fatalf("rejected (recorded %v): %s", recorded, msg)
				}
				return
			}
			if ok {
				t.Fatal("accepted")
			}
			if recorded {
				t.Error("a rejected submission was recorded")
			}
			for _, want := range append([]string{tc.code}, tc.mentions...) {
				if !strings.Contains(msg, want) {
					t.Errorf("the rejection lacks %q: %s", want, msg)
				}
			}
		})
	}
}

// threeParts are the parts a-b, c-d and e-f of a document's split.
func threeParts() []documentPart {
	return []documentPart{{id: "a-b", name: "a_b"}, {id: "c-d", name: "c_d", after: []string{"a-b"}}, {id: "e-f", name: "e_f"}}
}

// The PRD tool asks each scope of a split for the parts it delivers and why
// it changes one only on a run with parts: every optional property is a
// union parameter of a strict request, and a request has few of them.
func TestPRDSchema_AsksForPartsOnlyWhenTheRunHasThem(t *testing.T) {
	for _, parts := range []bool{false, true} {
		scope := prdSchema(parts).Properties["recommended_split"].Items
		_, hasParts := scope.Properties["parts"]
		_, hasReason := scope.Properties["reason"]
		if hasParts != parts || hasReason != parts {
			t.Errorf("with parts %v the scopes have parts %v and reason %v", parts, hasParts, hasReason)
		}
		if parts && !slices.Contains(scope.Required, "parts") {
			t.Errorf("parts is optional: %v", scope.Required)
		}
	}
}

// The intent check is afspec's own, on the body as it will be written: a
// looser one would pass a PRD whose activation then fails.
func TestHasIntent(t *testing.T) {
	for body, want := range map[string]bool{
		"## Intent\n\nx\n":                      true,
		"# Title\n\n## Intent  \n\nx\n":         true,
		"---\na: b\n---\n\n## Intent\n\nx\n":    true,
		"# Title\n\n##  Intent  \n\nx\n":        false,
		"# Title\n\n## intent\n\nx\n":           false,
		"# Intent\n\nx\n":                       false,
		"## Intentional design\n\nx\n":          false,
		"Intent: count widgets\n":               false,
		"# Title\n\n## Goals\n\n- the Intent\n": false,
	} {
		if got := HasIntent(body); got != want {
			t.Errorf("HasIntent(%q) = %v, want %v", body, got, want)
		}
	}
}

func TestValidSpecName(t *testing.T) {
	for _, s := range []string{"a", "widget_counter", "spec2", "a_1_b"} {
		if !ValidSpecName(s) {
			t.Errorf("ValidSpecName(%q) = false", s)
		}
	}
	for _, s := range []string{"", "Widget", "1st", "widget-counter", "widget counter", "_x", "widget__counter", "widget_"} {
		if ValidSpecName(s) {
			t.Errorf("ValidSpecName(%q) = true", s)
		}
	}
}

// The notes a PRD phase hands on are bounded, because every later phase reads
// them: cut at a line where there is one, never inside a character, and
// saying that they were cut.
func TestBoundNotes(t *testing.T) {
	if got := boundNotes("  short notes \n"); got != "short notes" {
		t.Errorf("short notes = %q", got)
	}
	const marker = "\n[…the rest of the notes was cut]"
	long := strings.Repeat("a line of notes about model.go é\n", maxCodebaseNotes/20)
	got := boundNotes(long)
	if len(got) > maxCodebaseNotes+len(marker) || !strings.HasSuffix(got, marker) || !strings.Contains(got, "é"+marker) {
		t.Errorf("long notes: %d bytes, ending %q", len(got), got[len(got)-60:])
	}
	// One long line has no line to cut at, so the cut falls where it falls,
	// backed off to a whole character.
	oneLine := strings.Repeat("é", maxCodebaseNotes)
	if got := boundNotes(oneLine); !utf8.ValidString(got) || !strings.HasSuffix(got, marker) || len(got) > maxCodebaseNotes+len(marker) {
		t.Errorf("one long line: %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}

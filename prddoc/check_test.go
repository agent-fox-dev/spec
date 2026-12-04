package prddoc

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// complete is a document that lacks nothing the checklist asks for: an
// intent, goals, non-goals, background, a requirement area with a flow, and
// decisions that are all settled.
func complete() *Document {
	return document(
		Section{ID: "intent", Kind: "intent", Text: "Why the work is worth doing."},
		Section{ID: "goals", Kind: "goals", Items: []Item{{ID: "one-call", Text: "One call."}}},
		Section{ID: "non-goals", Kind: "non_goals", Items: []Item{{ID: "no-app", Text: "No app."}}},
		Section{ID: "background", Kind: "background", Text: "What is there today."},
		Section{ID: "requirements", Kind: "requirements", Items: []Item{
			{ID: "check", Title: "Check", Text: "It checks.", Tag: "flow"},
		}},
		Section{ID: "decisions", Kind: "decisions", Items: []Item{
			{ID: "json", Title: "JSON is the source", State: "settled"},
		}},
	)
}

// lineOf is the line id of cl; the test fails when cl has none.
func lineOf(t *testing.T, cl Checklist, id string) Line {
	t.Helper()
	for _, l := range cl.Lines {
		if l.ID == id {
			return l
		}
	}
	t.Fatalf("the checklist has no line %s: %+v", id, cl.Lines)
	return Line{}
}

// assertLine checks the outcome of one line: passed with no about, or failed
// with exactly about.
func assertLine(t *testing.T, l Line, passed bool, about []string) {
	t.Helper()
	if l.Passed != passed {
		t.Errorf("%s: passed %v; want %v (about %q)", l.ID, l.Passed, passed, l.About)
	}
	if !slices.Equal(l.About, about) {
		t.Errorf("%s: about %q; want %q", l.ID, l.About, about)
	}
}

// Ready says whether the document can be handed to the spec step: exactly
// when the three must lines passed, whatever the should lines say.
func TestCheck_ReadyExactlyWhenTheMustLinesPass(t *testing.T) {
	onlyShouldFail := complete()
	onlyShouldFail.Sections = slices.DeleteFunc(onlyShouldFail.Sections, func(s Section) bool { return s.Kind == "goals" })
	onlyShouldFail.Sections[3].Items[0].Suggested = true // the requirement item

	noIntent := complete()
	noIntent.Sections = noIntent.Sections[1:]

	openDecision := complete()
	openDecision.Sections[5].Items[0].State = "open"

	duplicate := complete()
	duplicate.Sections[1].Items[0].ID = "no-app"

	allThree := complete()
	allThree.Sections = allThree.Sections[1:]
	allThree.Sections[4].Items[0].State = "open"
	allThree.Sections[0].Items[0].ID = "no-app"

	for _, tc := range []struct {
		name  string
		doc   *Document
		ready bool
	}{
		{"a complete document", complete(), true},
		{"only should lines fail: no goals, something suggested, no render", onlyShouldFail, true},
		{"no intent", noIntent, false},
		{"an open decision", openDecision, false},
		{"a duplicated id", duplicate, false},
		{"all three must lines fail", allThree, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cl := Check(tc.doc, repository(t, nil))
			if cl.Ready != tc.ready {
				t.Errorf("ready %v; want %v (lines %+v)", cl.Ready, tc.ready, cl.Lines)
			}
			must := lineOf(t, cl, "intent").Passed && lineOf(t, cl, "no_open_decisions").Passed && lineOf(t, cl, "ids_resolve").Passed
			if cl.Ready != must {
				t.Errorf("ready %v, but the must lines passed: %v", cl.Ready, must)
			}
		})
	}
}

// The intent line passes exactly when a section of kind intent has a text
// with a character that is not white space; items do not count.
func TestCheck_PassesIntentOnlyForNonBlankText(t *testing.T) {
	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
	}{
		{"an intent section with a paragraph", document(Section{ID: "intent", Kind: "intent", Text: "Why."}), true},
		{"no intent section", document(Section{ID: "goals", Kind: "goals", Text: "Goals."}), false},
		{"an intent section without text", document(Section{ID: "intent", Kind: "intent"}), false},
		{"an intent text of white space", document(Section{ID: "intent", Kind: "intent", Text: " \n\t"}), false},
		{"an intent section with items and no text", document(Section{ID: "intent", Kind: "intent",
			Items: []Item{{ID: "why", Text: "Why."}}}), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var about []string
			if !tc.passed {
				about = []string{"intent"}
			}
			l := lineOf(t, Check(tc.doc, repository(t, nil)), "intent")
			assertLine(t, l, tc.passed, about)
			if l.Level != LevelMust {
				t.Errorf("level %q; want %q", l.Level, LevelMust)
			}
		})
	}
}

// The no_open_decisions line fails on every decision whose state is open,
// naming each in list order; settled, provisional and stateless ones pass.
func TestCheck_ReportsTheOpenDecisionsInListOrder(t *testing.T) {
	decisions := func(states ...string) *Document {
		items := make([]Item, len(states))
		for i, s := range states {
			items[i] = Item{ID: string(rune('a' + i)), Title: "A decision", State: s}
		}
		return document(Section{ID: "intent", Kind: "intent", Text: "Why."},
			Section{ID: "decisions", Kind: "decisions", Items: items})
	}
	example := exampleDoc(t)

	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
		about  []string
	}{
		{"no decisions section", document(Section{ID: "intent", Kind: "intent", Text: "Why."}), true, nil},
		{"settled, provisional or without state", decisions("settled", "provisional", ""), true, nil},
		{"one open among three", decisions("settled", "open", "provisional"), false, []string{"b"}},
		{"two open", decisions("open", "settled", "open"), false, []string{"a", "c"}},
		{"the example document", example, false, []string{"deadline", "event-outcomes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := lineOf(t, Check(tc.doc, repository(t, nil)), "no_open_decisions")
			assertLine(t, l, tc.passed, tc.about)
			if l.Level != LevelMust {
				t.Errorf("level %q; want %q", l.Level, LevelMust)
			}
		})
	}
}

// Section ids and item ids, nested ones included, are one id space: the
// ids_resolve line fails on an id that occurs twice and on a ref to an item,
// a covers entry or an after entry that names no id, naming each fault once,
// the duplicates first, each group in document order. A ref to a file is no
// id lookup.
func TestCheck_ResolvesIDsInOneIDSpace(t *testing.T) {
	intent := Section{ID: "intent", Kind: "intent", Text: "Why."}

	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
		about  []string
	}{
		{"unique ids, and refs, covers and after that resolve", document(intent,
			requirementsOf(Item{ID: "read", Text: "Read.", Items: []Item{{ID: "parse", Text: "Parse."}},
				Refs: []Ref{{To: "item", Target: "parse"}, {To: "item", Target: "intent"}}}),
			splitOf(Item{ID: "first", Text: "First.", Covers: []string{"read"}},
				Item{ID: "second", Text: "Second.", After: []string{"first"}})), true, nil},
		{"two items with one id in different sections", document(intent,
			Section{ID: "goals", Kind: "goals", Items: []Item{{ID: "cli", Text: "A goal."}}},
			requirementsOf(Item{ID: "cli", Text: "The command."})), false, []string{"cli"}},
		{"an id three times is named once", document(intent,
			requirementsOf(Item{ID: "cli", Text: "One."}, Item{ID: "cli", Text: "Two."}, Item{ID: "cli", Text: "Three."})),
			false, []string{"cli"}},
		{"a nested item with its parent's id", document(intent,
			requirementsOf(Item{ID: "read", Text: "Read.", Items: []Item{{ID: "read", Text: "Again."}}})),
			false, []string{"read"}},
		{"an item with a section's id", document(intent,
			requirementsOf(Item{ID: "intent", Text: "Read."})), false, []string{"intent"}},
		{"a ref to an item that is gone", document(intent,
			requirementsOf(Item{ID: "read", Text: "Read.", Refs: []Ref{{To: "item", Target: "gone"}}})),
			false, []string{"gone"}},
		{"covers naming an item that is gone", document(intent,
			requirementsOf(Item{ID: "read", Text: "Read."}),
			splitOf(Item{ID: "first", Text: "First.", Covers: []string{"read", "gone"}})), false, []string{"gone"}},
		{"after naming a part that is gone", document(intent,
			splitOf(Item{ID: "first", Text: "First.", After: []string{"gone"}})), false, []string{"gone"}},
		{"a ref to a file whose target is no id", document(intent,
			requirementsOf(Item{ID: "read", Text: "Read.", Refs: []Ref{{To: "file", Target: "afspec/load.go"}}})),
			true, nil},
		{"each fault once, the duplicates first, each group in document order", document(intent,
			requirementsOf(
				Item{ID: "x", Text: "X.", Refs: []Ref{{To: "item", Target: "late"}}},
				Item{ID: "y", Text: "Y.", Items: []Item{{ID: "x", Text: "X again.", Refs: []Ref{{To: "item", Target: "early"}}}}},
				Item{ID: "y", Text: "Y again.", Refs: []Ref{{To: "item", Target: "late"}}}),
			splitOf(Item{ID: "first", Text: "First.", Covers: []string{"early", "x"}, After: []string{"never"}})),
			false, []string{"x", "y", "late", "early", "never"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := lineOf(t, Check(tc.doc, repository(t, nil)), "ids_resolve")
			assertLine(t, l, tc.passed, tc.about)
			if l.Level != LevelMust {
				t.Errorf("level %q; want %q", l.Level, LevelMust)
			}
		})
	}
}

// shouldLine is the should line id of the checklist of doc.
func shouldLine(t *testing.T, doc *Document, id string) Line {
	t.Helper()
	l := lineOf(t, Check(doc, repository(t, nil)), id)
	if l.Level != LevelShould {
		t.Errorf("%s: level %q; want %q", id, l.Level, LevelShould)
	}
	return l
}

// requirementsOf is a requirements section of the items.
func requirementsOf(items ...Item) Section {
	return Section{ID: "requirements", Kind: "requirements", Items: items}
}

// splitOf is a split section of the parts.
func splitOf(parts ...Item) Section {
	return Section{ID: "split", Kind: "split", Items: parts}
}

// areas are n top-level requirement items a1 to an.
func areas(n int) []Item {
	items := make([]Item, n)
	for i := range items {
		items[i] = Item{ID: fmt.Sprintf("a%d", i+1), Title: "An area", Text: "It does."}
	}
	return items
}

// The goals, non_goals and background lines each pass exactly when the
// section of that kind is there and has a text that is not white space or at
// least one item, and fail naming the line otherwise.
func TestCheck_PassesAContentSectionWithTextOrAnItem(t *testing.T) {
	for _, kind := range []string{"goals", "non_goals", "background"} {
		for _, tc := range []struct {
			name    string
			section *Section
			passed  bool
		}{
			{"section missing", nil, false},
			{"section with one item", &Section{Items: []Item{{ID: "one", Text: "One."}}}, true},
			{"section with text only", &Section{Text: "What there is."}, true},
			{"section with white-space text and no items", &Section{Text: " \n\t"}, false},
			{"section with an empty items list", &Section{Items: []Item{}}, false},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				doc := document(Section{ID: "intent", Kind: "intent", Text: "Why."})
				if tc.section != nil {
					s := *tc.section
					s.ID, s.Kind = "the-"+kind, kind
					doc.Sections = append(doc.Sections, s)
				}
				var about []string
				if !tc.passed {
					about = []string{kind}
				}
				assertLine(t, shouldLine(t, doc, kind), tc.passed, about)
			})
		}
	}
}

// The requirement_area line passes exactly when the requirements section has
// an item, and fails naming the requirements otherwise.
func TestCheck_PassesRequirementAreaOnARequirementItem(t *testing.T) {
	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
	}{
		{"no requirements section", document(Section{ID: "intent", Kind: "intent", Text: "Why."}), false},
		{"a requirements section with text only", document(Section{ID: "requirements", Kind: "requirements", Text: "It does."}), false},
		{"a requirements section with one item", document(requirementsOf(Item{ID: "read", Text: "Read."})), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var about []string
			if !tc.passed {
				about = []string{"requirements"}
			}
			assertLine(t, shouldLine(t, tc.doc, "requirement_area"), tc.passed, about)
		})
	}
}

// The flow line passes exactly when a requirement item at either level is
// tagged flow; under the lite profile it does not apply, and passes with a
// note that names the profile.
func TestCheck_PassesFlowOnAFlowItemOrUnderTheLiteProfile(t *testing.T) {
	withProfile := func(profile string, items ...Item) *Document {
		doc := document(requirementsOf(items...))
		doc.Profile = profile
		return doc
	}
	constraint := Item{ID: "fast", Text: "Fast.", Tag: "constraint"}

	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
		note   bool
	}{
		{"a top-level item tagged flow", withProfile("", Item{ID: "land", Text: "Land.", Tag: "flow"}), true, false},
		{"only a nested item tagged flow", withProfile("", Item{ID: "read", Text: "Read.",
			Items: []Item{{ID: "land", Text: "Land.", Tag: "flow"}}}), true, false},
		{"only constraint tags", withProfile("", constraint, Item{ID: "read", Text: "Read.",
			Items: []Item{{ID: "small", Text: "Small.", Tag: "constraint"}}}), false, false},
		{"no profile and no flow", withProfile("", Item{ID: "read", Text: "Read."}), false, false},
		{"profile full and no flow", withProfile("full", Item{ID: "read", Text: "Read."}), false, false},
		{"profile lite and no flow", withProfile("lite", constraint), true, true},
		{"profile lite and a flow", withProfile("lite", Item{ID: "land", Text: "Land.", Tag: "flow"}), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var about []string
			if !tc.passed {
				about = []string{"requirements"}
			}
			l := shouldLine(t, tc.doc, "flow")
			assertLine(t, l, tc.passed, about)
			if tc.note && !strings.Contains(l.Note, "lite") {
				t.Errorf("note %q; want one that names the profile lite", l.Note)
			}
			if !tc.note && l.Note != "" {
				t.Errorf("note %q; want none", l.Note)
			}
		})
	}
}

// The size line passes exactly when the requirements have at most six
// top-level items, or the document has a split with at least one part;
// nested items do not count.
func TestCheck_PassesSizeUpToSixAreasOrWithASplit(t *testing.T) {
	nested := areas(6)
	for i := range nested {
		nested[i].Items = make([]Item, 9)
		for j := range nested[i].Items {
			nested[i].Items[j] = Item{ID: fmt.Sprintf("%s-%d", nested[i].ID, j+1), Text: "A piece."}
		}
	}

	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
	}{
		{"0 areas", document(requirementsOf()), true},
		{"6 areas", document(requirementsOf(areas(6)...)), true},
		{"7 areas and no split", document(requirementsOf(areas(7)...)), false},
		{"7 areas and a split with one part", document(requirementsOf(areas(7)...),
			splitOf(Item{ID: "all", Text: "All.", Covers: []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7"}})), true},
		{"7 areas and a split section with no items", document(requirementsOf(areas(7)...), splitOf()), false},
		{"6 areas each with 9 nested items", document(requirementsOf(nested...)), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var about []string
			if !tc.passed {
				about = []string{"requirements"}
			}
			assertLine(t, shouldLine(t, tc.doc, "size"), tc.passed, about)
		})
	}
}

// The nothing_suggested line fails on every item that carries suggested, at
// either level and in any section, parts included, naming each in document
// order.
func TestCheck_NamesEverySuggestedItemInDocumentOrder(t *testing.T) {
	example := exampleDoc(t)

	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
		about  []string
	}{
		{"nothing suggested", complete(), true, nil},
		{"a suggested goal", document(Section{ID: "goals", Kind: "goals", Items: []Item{
			{ID: "one-call", Text: "One call."}, {ID: "no-write", Text: "No write.", Suggested: true}}}),
			false, []string{"no-write"}},
		{"a suggested nested requirement item and a suggested part", document(
			requirementsOf(Item{ID: "read", Text: "Read.", Items: []Item{{ID: "parse", Text: "Parse.", Suggested: true}}}),
			splitOf(Item{ID: "first", Text: "First.", Covers: []string{"read"}, Suggested: true})),
			false, []string{"parse", "first"}},
		{"the example document", example, false, []string{"deadline"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertLine(t, shouldLine(t, tc.doc, "nothing_suggested"), tc.passed, tc.about)
		})
	}
}

// The split_covers line passes exactly when every top-level requirement item
// is covered by exactly one part, every covers entry names a top-level
// requirement item, no part covers more than six, and every after entry names
// a part listed before it. Otherwise it names, once each and in document
// order, the areas not covered once, the covers targets that are no area and
// the parts that cover too much or build on a part not before them.
func TestCheck_PassesSplitCoversWhenTheSplitHoldsTogether(t *testing.T) {
	// The proposal's split of hub's PRD 02: five areas in four parts.
	forge := func(suggested bool) *Document {
		return document(
			requirementsOf(
				Item{ID: "forge-client", Text: "The client."},
				Item{ID: "api-reads", Text: "The reads."},
				Item{ID: "api-writes", Text: "The writes."},
				Item{ID: "webhook-ingress", Text: "The ingress."},
				Item{ID: "upstream-targets", Text: "Upstream targets."}),
			splitOf(
				Item{ID: "forge-client-reads", Text: "The client and the reads.", Covers: []string{"forge-client", "api-reads"}, Suggested: suggested},
				Item{ID: "forge-writes", Text: "The writes.", Covers: []string{"api-writes"}, After: []string{"forge-client-reads"}, Suggested: suggested},
				Item{ID: "forge-webhook-ingress", Text: "The ingress.", Covers: []string{"webhook-ingress"}, After: []string{"forge-writes"}, Suggested: suggested},
				Item{ID: "forge-upstream-targets", Text: "Upstream.", Covers: []string{"upstream-targets"}, After: []string{"forge-writes"}, Suggested: true}))
	}
	part := func(id string, covers []string, after ...string) Item {
		return Item{ID: id, Text: "A part.", Covers: covers, After: after}
	}
	three := requirementsOf(areas(3)...)

	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
		about  []string
	}{
		{"the proposal's four-part split over its five areas", forge(false), true, nil},
		{"one area in no part", document(three,
			splitOf(part("p1", []string{"a1"}), part("p2", []string{"a3"}))), false, []string{"a2"}},
		{"one area in two parts", document(three,
			splitOf(part("p1", []string{"a1", "a2"}), part("p2", []string{"a2", "a3"}))), false, []string{"a2"}},
		{"a part covering 7 areas", document(requirementsOf(areas(8)...),
			splitOf(part("big", []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7"}), part("rest", []string{"a8"}))),
			false, []string{"big"}},
		{"a part whose after names a later part", document(three,
			splitOf(part("p1", []string{"a1"}, "p2"), part("p2", []string{"a2", "a3"}))), false, []string{"p1"}},
		{"a part whose after names itself", document(three,
			splitOf(part("p1", []string{"a1"}), part("p2", []string{"a2", "a3"}, "p2"))), false, []string{"p2"}},
		{"covers naming a goal", document(
			Section{ID: "goals", Kind: "goals", Items: []Item{{ID: "fast", Text: "Fast."}}}, three,
			splitOf(part("p1", []string{"a1", "a2", "a3", "fast"}))), false, []string{"fast"}},
		{"covers naming a nested requirement item", document(
			requirementsOf(Item{ID: "read", Text: "Read.", Items: []Item{{ID: "parse", Text: "Parse."}}}),
			splitOf(part("p1", []string{"read"}), part("p2", []string{"parse"}))), false, []string{"parse"}},
		{"all parts suggested but otherwise sound", forge(true), true, nil},
		// Each id is placed where it first occurs in the document, as an
		// item's id or a covers entry: the goal before the areas, the area
		// covered twice before the one covered by none, a target that names
		// nothing at its covers entry, then the part.
		{"each fault once, in document order", document(
			Section{ID: "goals", Kind: "goals", Items: []Item{{ID: "g", Text: "A goal."}}}, three,
			splitOf(part("p1", []string{"a1", "g", "gone"}), part("p2", []string{"a1", "a3", "g"}, "p3"), part("p3", nil))),
			false, []string{"g", "a1", "a2", "gone", "p2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := shouldLine(t, tc.doc, "split_covers")
			assertLine(t, l, tc.passed, tc.about)
			if l.Note != "" {
				t.Errorf("note %q; want none for a document with a split", l.Note)
			}
		})
	}
}

// A document without a split, or with a split section that has no parts,
// passes split_covers with a note that says there is no split.
func TestCheck_PassesSplitCoversWithANoteWithoutASplit(t *testing.T) {
	for _, tc := range []struct {
		name string
		doc  *Document
	}{
		{"no split section", document(requirementsOf(areas(3)...))},
		{"a split section with an empty items list", document(requirementsOf(areas(3)...),
			Section{ID: "split", Kind: "split", Items: []Item{}})},
		{"a split section with text only", document(requirementsOf(areas(3)...),
			Section{ID: "split", Kind: "split", Text: "One package will do."})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := shouldLine(t, tc.doc, "split_covers")
			assertLine(t, l, true, nil)
			if strings.TrimSpace(l.Note) == "" {
				t.Error("the line has no note")
			}
		})
	}
}

// pointing is a document with one requirement item per list of refs, the
// items in order.
func pointing(refs ...[]Ref) *Document {
	items := make([]Item, len(refs))
	for i, r := range refs {
		items[i] = Item{ID: fmt.Sprintf("item-%d", i+1), Text: "An item.", Refs: r}
	}
	return document(Section{ID: "intent", Kind: "intent", Text: "Why."}, requirementsOf(items...))
}

// The refs_exist line passes exactly when every file, prd and adr ref names
// a file or directory in the repository and every spec ref names a package of
// the spec root or its archive, by number or directory name. A url, package
// or item ref never affects it.
func TestCheck_PassesRefsExistWhenEveryTargetIsThere(t *testing.T) {
	for _, tc := range []struct {
		name   string
		files  map[string]string
		refs   []Ref
		passed bool
		about  []string
	}{
		{"file, prd and adr refs to files that exist",
			map[string]string{"afspec/load.go": "package afspec\n", "docs/prd/10-doc.md": "# PRD\n", "docs/adr/14-render.md": "# ADR\n"},
			[]Ref{{To: "file", Target: "afspec/load.go"}, {To: "prd", Target: "docs/prd/10-doc.md"}, {To: "adr", Target: "docs/adr/14-render.md"}},
			true, nil},
		{"a file ref to a directory that exists", map[string]string{"internal/wslock/": ""},
			[]Ref{{To: "file", Target: "internal/wslock"}}, true, nil},
		{"a file ref through .. that stays in the repository", map[string]string{"README.md": "# Read me\n"},
			[]Ref{{To: "file", Target: "docs/../README.md"}}, true, nil},
		{"a spec ref by number to a package of the spec root", map[string]string{".specs/32_x/": ""},
			[]Ref{{To: "spec", Target: "32"}}, true, nil},
		{"a spec ref by number to an archived package", map[string]string{".specs/archive/09_x/": ""},
			[]Ref{{To: "spec", Target: "09"}}, true, nil},
		{"a spec ref by number without its leading zero", map[string]string{".specs/09_x/": ""},
			[]Ref{{To: "spec", Target: "9"}}, true, nil},
		{"a spec ref by directory name", map[string]string{".specs/32_x/": ""},
			[]Ref{{To: "spec", Target: "32_x"}}, true, nil},
		{"only url, package and item refs", nil,
			[]Ref{{To: "url", Target: "http://127.0.0.1:1/never"}, {To: "package", Target: "example.com/gone", Version: "v1.0.0"},
				{To: "item", Target: "intent"}}, true, nil},
		{"no refs at all", nil, nil, true, nil},
		{"a file ref to a missing path", nil, []Ref{{To: "file", Target: "afspec/gone.go"}}, false, []string{"afspec/gone.go"}},
		{"a spec ref to no package", map[string]string{".specs/32_x/": "", ".specs/archive/09_x/": ""},
			[]Ref{{To: "spec", Target: "77"}}, false, []string{"77"}},
		{"a spec ref to a directory name that differs from the package's", map[string]string{".specs/32_x/": ""},
			[]Ref{{To: "spec", Target: "32_y"}}, false, []string{"32_y"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := lineOf(t, Check(pointing(tc.refs), repository(t, tc.files)), "refs_exist")
			assertLine(t, l, tc.passed, tc.about)
			if l.Level != LevelShould {
				t.Errorf("level %q; want %q", l.Level, LevelShould)
			}
		})
	}
}

// A file, prd or adr ref that names a missing path, an absolute path or one
// that leaves the repository through .., and a spec ref that names no
// package, fail refs_exist; about names each such target once, as the
// document writes it, in document order.
func TestCheck_NamesEachMissingTargetOnceInDocumentOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		doc   *Document
		about []string
	}{
		{"two items pointing at the same missing file", nil,
			pointing([]Ref{{To: "file", Target: "afspec/gone.go"}}, []Ref{{To: "file", Target: "afspec/gone.go"}}),
			[]string{"afspec/gone.go"}},
		{"an absolute path that exists", nil, pointing([]Ref{{To: "file", Target: "/etc/hosts"}}), []string{"/etc/hosts"}},
		{"a path that leaves the repository to a file beside it", map[string]string{"../outside.md": "# Outside\n"},
			pointing([]Ref{{To: "prd", Target: "../outside.md"}}), []string{"../outside.md"}},
		{"a missing prd, a missing adr and a spec that names no package", map[string]string{"docs/prd/": "", ".specs/32_x/": ""},
			pointing([]Ref{{To: "prd", Target: "docs/prd/02-gone.md"}, {To: "spec", Target: "32"}},
				[]Ref{{To: "adr", Target: "docs/adr/99-gone.md"}},
				[]Ref{{To: "spec", Target: "77"}, {To: "prd", Target: "docs/prd/02-gone.md"}}),
			[]string{"docs/prd/02-gone.md", "docs/adr/99-gone.md", "77"}},
		{"the example document in an empty repository", nil, exampleDoc(t), []string{
			"docs/prd/02-serve-the-forge-for-a-workspace.md",
			"internal/workspace/clone.go",
			"internal/wslock",
			"internal/carrypatch/push_control.go",
			"internal/carrypatch/push_mirror.go",
			"internal/gitcmd/branch.go",
			"internal/gitcmd/refname.go",
			"internal/audit/emitter.go",
			"docs/prd/03-bind-a-personal-access-token-to-a-workspace.md",
			"docs/prd/04-let-org-members-read-org-workspaces.md",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertLine(t, lineOf(t, Check(tc.doc, repository(t, tc.files)), "refs_exist"), false, tc.about)
		})
	}
}

// goMod is a go.mod with a single-line require, a require block with an
// indirect module, and replace lines that are not requires.
const goMod = `module example.com/repo

go 1.27

require example.com/single v1.0.0

require (
	example.com/block v1.2.3
	example.com/indirect v0.4.0 // indirect
)

replace example.com/replaced v1.0.0 => ../replaced

replace (
	example.com/block v0.9.0 => example.com/fork v0.9.0
)
`

// The packages_in_manifest line passes exactly when every package ref with a
// version names a module that go.mod requires, directly or indirectly, at
// that version, compared as strings; otherwise about names
// {target}@{version} of each ref that does not. A replace is not followed,
// and a package ref without a version is not checked.
func TestCheck_PassesPackagesInManifestOnTheRequiredVersion(t *testing.T) {
	pkg := func(target, version string) Ref { return Ref{To: "package", Target: target, Version: version} }

	for _, tc := range []struct {
		name   string
		refs   []Ref
		passed bool
		about  []string
	}{
		{"a module of the require block at its version", []Ref{pkg("example.com/block", "v1.2.3")}, true, nil},
		{"a module of a single-line require at its version", []Ref{pkg("example.com/single", "v1.0.0")}, true, nil},
		{"the indirect module at its version", []Ref{pkg("example.com/indirect", "v0.4.0")}, true, nil},
		{"a module at another version", []Ref{pkg("example.com/block", "v9.9.9")}, false, []string{"example.com/block@v9.9.9"}},
		{"a module that is not required", []Ref{pkg("example.com/none", "v1.0.0")}, false, []string{"example.com/none@v1.0.0"}},
		{"a ref without a version to a module that is not required",
			[]Ref{pkg("example.com/block", "v1.2.3"), pkg("example.com/none", "")}, true, nil},
		{"a module named only on a replace line", []Ref{pkg("example.com/replaced", "v1.0.0")}, false,
			[]string{"example.com/replaced@v1.0.0"}},
		{"a version named only on the left of a replace", []Ref{pkg("example.com/block", "v0.9.0")}, false,
			[]string{"example.com/block@v0.9.0"}},
		{"each failing ref once, in document order",
			[]Ref{pkg("example.com/none", "v1.0.0"), pkg("example.com/single", "v1.0.0"), pkg("example.com/block", "v2.0.0"), pkg("example.com/none", "v1.0.0")},
			false, []string{"example.com/none@v1.0.0", "example.com/block@v2.0.0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := lineOf(t, Check(pointing(tc.refs), repository(t, map[string]string{"go.mod": goMod})), "packages_in_manifest")
			assertLine(t, l, tc.passed, tc.about)
			if l.Level != LevelShould || l.Note != "" {
				t.Errorf("level %q, note %q; want %q and no note", l.Level, l.Note, LevelShould)
			}
		})
	}
}

// Without a go.mod, or without a package ref that has a version, there is
// nothing to compare: packages_in_manifest passes with a note that says the
// packages were not checked.
func TestCheck_PassesPackagesInManifestWithANoteWhenNothingIsChecked(t *testing.T) {
	versioned := []Ref{{To: "package", Target: "github.com/go-git/go-git/v5", Version: "v5.19.3"}}
	for _, tc := range []struct {
		name  string
		files map[string]string
		refs  []Ref
	}{
		{"no go.mod and a versioned package ref", nil, versioned},
		{"a go.mod and no package refs", map[string]string{"go.mod": goMod}, []Ref{{To: "file", Target: "go.mod"}}},
		{"a go.mod and a package ref without a version", map[string]string{"go.mod": goMod},
			[]Ref{{To: "package", Target: "example.com/none"}}},
		{"no go.mod and no refs", nil, nil},
		{"a go.mod that is a directory and no versioned package ref", map[string]string{"go.mod/": ""}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := lineOf(t, Check(pointing(tc.refs), repository(t, tc.files)), "packages_in_manifest")
			assertLine(t, l, true, nil)
			if !strings.Contains(l.Note, "not checked") {
				t.Errorf("note %q; want one that says the packages were not checked", l.Note)
			}
		})
	}
}

// A go.mod that cannot be read, here a directory, fails packages_in_manifest
// naming go.mod when the document has a versioned package ref; the other
// thirteen lines are reported all the same.
func TestCheck_FailsPackagesInManifestOnAGoModThatCannotBeRead(t *testing.T) {
	doc := pointing([]Ref{{To: "package", Target: "github.com/go-git/go-git/v5", Version: "v5.19.3"}})
	cl := Check(doc, repository(t, map[string]string{"go.mod/": ""}))
	assertLine(t, lineOf(t, cl, "packages_in_manifest"), false, []string{"go.mod"})
	if len(cl.Lines) != 14 {
		t.Errorf("%d lines; want 14: %+v", len(cl.Lines), cl.Lines)
	}
	if l := lineOf(t, cl, "intent"); !l.Passed {
		t.Errorf("intent did not pass beside an unreadable go.mod: %+v", l)
	}
}

// The render_current line passes exactly when the file beside the document,
// its name ending in .md in place of .prd.json, holds the bytes of the
// render; a missing or different file fails it, naming that file's path.
func TestCheck_PassesRenderCurrentOnlyWhenTheRenderBesideItIsTheRender(t *testing.T) {
	doc := complete()
	render := Render(doc, "10-doc.prd.json")

	for _, tc := range []struct {
		name   string
		md     *string
		passed bool
	}{
		{"the render beside the document", &render, true},
		{"no file beside the document", nil, false},
		{"a render of an older text", new(strings.Replace(render, "Why the work is worth doing.", "Why.", 1)), false},
		{"the render with one more line", new(render + "\n"), false},
		{"an empty file", new(""), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{}
			if tc.md != nil {
				files[".specs/prd/10-doc.md"] = *tc.md
			}
			opts := repository(t, files)
			var about []string
			if !tc.passed {
				about = []string{filepath.Join(opts.Root, ".specs", "prd", "10-doc.md")}
			}
			l := lineOf(t, Check(doc, opts), "render_current")
			assertLine(t, l, tc.passed, about)
			if l.Level != LevelShould {
				t.Errorf("level %q; want %q", l.Level, LevelShould)
			}
		})
	}
}

// A spec ref names a package of the spec root or of its archive by its whole
// directory name or by its number, leading zeros aside, and the package is
// found by the same rule the refs_exist line uses.
func TestFindPackage_ByNameOrNumberInTheRootOrItsArchive(t *testing.T) {
	opts := repository(t, map[string]string{".specs/32_x/": "", ".specs/archive/09_y/": ""})
	for _, tc := range []struct {
		target, dir string
		found       bool
	}{
		{"32", "32_x", true},
		{"032", "32_x", true},
		{"32_x", "32_x", true},
		{"9", "09_y", true},
		{"09_y", "09_y", true},
		{"77", "", false},
		{"32_y", "", false},
		{"x", "", false},
	} {
		t.Run(tc.target, func(t *testing.T) {
			dir, found := FindPackage(opts.SpecsDir, tc.target)
			if dir != tc.dir || found != tc.found {
				t.Errorf("FindPackage(%q) = %q, %v; want %q, %v", tc.target, dir, found, tc.dir, tc.found)
			}
		})
	}
}

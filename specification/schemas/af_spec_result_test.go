package schemas

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// resultCase is one result document: the written base with a change.
type resultCase struct {
	name   string
	change func(doc map[string]any)
}

// writtenResult is the result of a run that wrote a package that validates
// and activated it; every case starts from a fresh copy.
func writtenResult() map[string]any {
	return map[string]any{
		"skill":   "af-spec",
		"mode":    "unattended",
		"outcome": "written",
		"package": map[string]any{
			"spec_dir":  ".specs/62_retry_budget",
			"spec_id":   "62",
			"spec_name": "retry_budget",
			"title":     "Bound the retries of a failed delivery",
			"status":    "active",
			"profile":   "full",
		},
		"branch":           "plan/62",
		"head":             "0123456789abcdef0123456789abcdef01234567",
		"pushed":           true,
		"decisions":        []any{},
		"escalated":        []any{},
		"remaining_scopes": []any{},
	}
}

func pkg(doc map[string]any) map[string]any { return doc["package"].(map[string]any) }

func set(kv ...any) func(map[string]any) {
	return func(doc map[string]any) {
		for i := 0; i < len(kv); i += 2 {
			doc[kv[i].(string)] = kv[i+1]
		}
	}
}

func without(keys ...string) func(map[string]any) {
	return func(doc map[string]any) {
		for _, k := range keys {
			delete(doc, k)
		}
	}
}

func withPackage(key string, value any) func(map[string]any) {
	return func(doc map[string]any) { pkg(doc)[key] = value }
}

func withoutPackage(key string) func(map[string]any) {
	return func(doc map[string]any) { delete(pkg(doc), key) }
}

func all(changes ...func(map[string]any)) func(map[string]any) {
	return func(doc map[string]any) {
		for _, c := range changes {
			c(doc)
		}
	}
}

// refusal is a run that refused before it changed anything: a reason, and
// none of what a written package carries.
func refusal(outcome string) func(map[string]any) {
	return all(set("outcome", outcome, "reason", "the input is not usable"),
		without("package", "decisions", "escalated", "remaining_scopes"))
}

func decision(number any) map[string]any {
	return map[string]any{"number": number, "decision": "retry budget is per delivery", "reason": "the PRD counts per delivery"}
}

func scope(name, summary, text any) map[string]any {
	return map[string]any{"name": name, "summary": summary, "text": text}
}

func reply(id, action, text any) map[string]any {
	return map[string]any{"id": id, "action": action, "text": text}
}

// withEntry sets the list member to one entry, changed as given.
func withEntry(member string, entry map[string]any, change func(map[string]any)) func(map[string]any) {
	return func(doc map[string]any) {
		if change != nil {
			change(entry)
		}
		doc[member] = []any{entry}
	}
}

// validateResult validates the case's document, as JSON bytes, against the
// published schema; a schema that does not compile fails the case.
func validateResult(t *testing.T, schema *jsonschema.Schema, compileErr error, c resultCase) error {
	t.Helper()
	doc := writtenResult()
	if c.change != nil {
		c.change(doc)
	}
	return validateDocument(t, schema, compileErr, doc)
}

// validateDocument validates a document, as JSON bytes, against a published
// schema; a schema that does not compile fails the case.
func validateDocument(t *testing.T, schema *jsonschema.Schema, compileErr error, doc any) error {
	t.Helper()
	if compileErr != nil {
		t.Fatalf("the published schema does not compile: %v", compileErr)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return schema.Validate(v)
}

// names reports whether a validation error names the member, as a quoted
// property name or as the last token of an instance location.
func names(err error, member string) bool {
	text := err.Error()
	return strings.Contains(text, "'"+member+"'") || strings.Contains(text, "/"+member+"'")
}

func TestResultSchema_AcceptsEveryResultARunWrites(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-spec-result.v1.json")
	for _, c := range []resultCase{
		{"a written package", nil},
		{"decisions numbered from one", set("decisions", []any{decision(1), decision(2)})},
		{"an escalated finding with its decision", set("escalated", []any{
			map[string]any{"finding": "the retry budget is not bounded", "decision": "bounded at five, as the PRD says"},
		})},
		{"an invalid draft with its failing rules", all(set("outcome", "invalid", "failing_rules", []any{"C5", "json_schema"}),
			withPackage("status", "draft"))},
		{"a push that failed", set("outcome", "push_failed", "pushed", false, "reason", "remote rejected: protected branch")},
		{"a push that failed after an invalid draft was committed", all(
			set("outcome", "push_failed", "pushed", false, "reason", "remote rejected", "failing_rules", []any{"C5"}),
			withPackage("status", "draft"))},
		{"refused_input with a reason only", refusal("refused_input")},
		{"refused_dirty with a reason only", refusal("refused_dirty")},
		{"refused_already_specified with a reason only", refusal("refused_already_specified")},
		{"refused_spec_root with a reason only", refusal("refused_spec_root")},
		{"a refusal that pushed nothing", all(refusal("refused_dirty"), set("pushed", false))},
		{"a refusal naming a sealed package", all(set("outcome", "refused_input", "reason", "the package is sealed"),
			withPackage("status", "sealed"))},
		{"a refusal naming a superseded package", all(set("outcome", "refused_input", "reason", "the package is superseded"),
			withPackage("status", "superseded"))},
		{"a refusal naming an archived package", all(set("outcome", "refused_already_specified", "reason", "the intent is archived"),
			withPackage("status", "archived"))},
		{"refused_number for a value that is not a number", all(refusal("refused_number"),
			set("reason", `not a package number: "6x"`))},
		{"refused_number naming a draft of another number", all(set("outcome", "refused_number", "reason", "package is 61, not 62"),
			without("decisions", "escalated", "remaining_scopes"), withPackage("status", "draft"))},
		{"a draft left for the caller to activate", all(withPackage("status", "draft"),
			set("activate_with", "speca 62 --status active"))},
		{"a draft numbered past 99", all(withPackage("spec_id", "104"), withPackage("status", "draft"),
			set("activate_with", "speca 104 --status active"))},
		{"a lite package whose fault was located", all(withPackage("profile", "lite"), set("fault_located", true))},
		{"a lite draft whose fault was not located", all(withPackage("profile", "lite"), withPackage("status", "draft"),
			set("activate_with", "speca 62 --status active", "fault_located", false))},
		{"the scopes a split left over", set("remaining_scopes", []any{
			scope("af_impl_no_merge", "Stop af-impl at the push", "Implement a package on the checked-out branch and push it."),
			scope("af_impl_rework", "Fix findings on finished work", "Rework a pushed branch from the findings of its review."),
		})},
		{"a reply to each finding of a revision", all(withPackage("status", "draft"),
			set("activate_with", "speca 62 --status active", "replies", []any{
				reply("f1", "changed", "the budget is now bounded at five"),
				reply("f2", "unchanged", "the PRD counts per delivery, not per attempt"),
			}))},
		{"refused_findings naming its draft", all(set("outcome", "refused_findings", "reason", "no findings"),
			without("decisions", "escalated", "remaining_scopes"), withPackage("status", "draft"))},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := validateResult(t, schema, compileErr, c); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

func TestResultSchema_RefusesADocumentThatBreaksARule(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-spec-result.v1.json")
	invalidDraft := all(set("outcome", "invalid", "failing_rules", []any{"C5"}), withPackage("status", "draft"))
	draft := withPackage("status", "draft")
	for _, c := range []struct {
		resultCase
		member string
	}{
		{resultCase{"without skill", without("skill")}, "skill"},
		{resultCase{"without mode", without("mode")}, "mode"},
		{resultCase{"without outcome", without("outcome")}, "outcome"},
		{resultCase{"without branch", without("branch")}, "branch"},
		{resultCase{"without head", without("head")}, "head"},
		{resultCase{"without pushed", without("pushed")}, "pushed"},
		{resultCase{"another skill", set("skill", "af-impl")}, "skill"},
		{resultCase{"another mode", set("mode", "watched")}, "mode"},
		{resultCase{"an unknown outcome", set("outcome", "done")}, "outcome"},
		{resultCase{"an empty branch", set("branch", "")}, "branch"},
		{resultCase{"an empty head", set("head", "")}, "head"},
		{resultCase{"pushed as a string", set("pushed", "yes")}, "pushed"},
		{resultCase{"an unknown member", set("notes", "none")}, "notes"},
		{resultCase{"a refusal without a reason", set("outcome", "refused_dirty")}, "reason"},
		{resultCase{"a refusal with an empty reason", set("outcome", "refused_input", "reason", "")}, "reason"},
		{resultCase{"a failed push without a reason", set("outcome", "push_failed", "pushed", false)}, "reason"},
		{resultCase{"a written result without its package", without("package")}, "package"},
		{resultCase{"a package without spec_dir", withoutPackage("spec_dir")}, "spec_dir"},
		{resultCase{"a package without spec_id", withoutPackage("spec_id")}, "spec_id"},
		{resultCase{"a package without spec_name", withoutPackage("spec_name")}, "spec_name"},
		{resultCase{"a package without title", withoutPackage("title")}, "title"},
		{resultCase{"a package without status", withoutPackage("status")}, "status"},
		{resultCase{"a package without profile", withoutPackage("profile")}, "profile"},
		{resultCase{"a written package that is sealed", withPackage("status", "sealed")}, "status"},
		{resultCase{"an unknown profile", withPackage("profile", "small")}, "profile"},
		{resultCase{"a written result without decisions", without("decisions")}, "decisions"},
		{resultCase{"a written result without escalated", without("escalated")}, "escalated"},
		{resultCase{"a written result without remaining_scopes", without("remaining_scopes")}, "remaining_scopes"},
		{resultCase{"an invalid draft without failing rules", all(invalidDraft, without("failing_rules"))}, "failing_rules"},
		{resultCase{"an invalid draft with no failing rules", all(invalidDraft, set("failing_rules", []any{}))}, "failing_rules"},
		{resultCase{"an invalid package that is active", all(invalidDraft, withPackage("status", "active"))}, "status"},
		{resultCase{"a written result with failing rules", set("failing_rules", []any{"C5"})}, "failing_rules"},
		{resultCase{"a failing rule named twice", all(invalidDraft, set("failing_rules", []any{"C5", "C5"}))}, "failing_rules"},
		{resultCase{"a failed push of an invalid package that is active", all(invalidDraft,
			set("outcome", "push_failed", "pushed", false, "reason", "remote rejected"), withPackage("status", "active"))}, "status"},
		{resultCase{"a failed push of an invalid draft with activate_with", all(invalidDraft,
			set("outcome", "push_failed", "pushed", false, "reason", "remote rejected", "activate_with", "speca 62 --status active"))}, "activate_with"},
		{resultCase{"a written result not pushed", set("pushed", false)}, "pushed"},
		{resultCase{"an invalid draft not pushed", all(invalidDraft, set("pushed", false))}, "pushed"},
		{resultCase{"a failed push that pushed", set("outcome", "push_failed", "reason", "remote rejected")}, "pushed"},
		{resultCase{"a decision numbered zero", set("decisions", []any{decision(0)})}, "number"},
		{resultCase{"a decision without number", set("decisions", []any{
			map[string]any{"decision": "per delivery", "reason": "the PRD says so"}})}, "number"},
		{resultCase{"a decision without decision", set("decisions", []any{
			map[string]any{"number": 1, "reason": "the PRD says so"}})}, "decision"},
		{resultCase{"a decision without reason", set("decisions", []any{
			map[string]any{"number": 1, "decision": "per delivery"}})}, "reason"},
		{resultCase{"an escalated finding without its decision", set("escalated", []any{
			map[string]any{"finding": "the budget is not bounded"}})}, "decision"},
		{resultCase{"an escalated decision without its finding", set("escalated", []any{
			map[string]any{"decision": "bounded at five"}})}, "finding"},
		{resultCase{"a written draft without activate_with", draft}, "activate_with"},
		{resultCase{"an active package with activate_with", set("activate_with", "speca 62 --status active")}, "activate_with"},
		{resultCase{"activate_with to another status", all(draft, set("activate_with", "speca 62 --status sealed"))}, "activate_with"},
		{resultCase{"activate_with that is not a speca call", all(draft, set("activate_with", "activate it"))}, "activate_with"},
		{resultCase{"an invalid draft with activate_with", all(invalidDraft,
			set("activate_with", "speca 62 --status active"))}, "activate_with"},
		{resultCase{"fault_located as a string", all(withPackage("profile", "lite"), set("fault_located", "no"))}, "fault_located"},
		{resultCase{"fault_located on a full package", set("fault_located", true)}, "profile"},
		{resultCase{"a remaining scope without name", withEntry("remaining_scopes", scope("a", "b", "c"), without("name"))}, "name"},
		{resultCase{"a remaining scope without summary", withEntry("remaining_scopes", scope("a", "b", "c"), without("summary"))}, "summary"},
		{resultCase{"a remaining scope without text", withEntry("remaining_scopes", scope("a", "b", "c"), without("text"))}, "text"},
		{resultCase{"a remaining scope named in capitals and hyphens", withEntry("remaining_scopes", scope("Af-Impl", "b", "c"), nil)}, "name"},
		{resultCase{"a remaining scope named with a double underscore", withEntry("remaining_scopes", scope("af__impl", "b", "c"), nil)}, "name"},
		{resultCase{"a remaining scope with an empty name", withEntry("remaining_scopes", scope("", "b", "c"), nil)}, "name"},
		{resultCase{"a remaining scope with an empty summary", withEntry("remaining_scopes", scope("a", "", "c"), nil)}, "summary"},
		{resultCase{"a remaining scope with an empty text", withEntry("remaining_scopes", scope("a", "b", ""), nil)}, "text"},
		{resultCase{"a reply without id", withEntry("replies", reply("f1", "changed", "c"), without("id"))}, "id"},
		{resultCase{"a reply without action", withEntry("replies", reply("f1", "changed", "c"), without("action"))}, "action"},
		{resultCase{"a reply without text", withEntry("replies", reply("f1", "changed", "c"), without("text"))}, "text"},
		{resultCase{"a reply whose action is neither changed nor unchanged", withEntry("replies", reply("f1", "fixed", "c"), nil)}, "action"},
		{resultCase{"a reply with an empty id", withEntry("replies", reply("", "changed", "c"), nil)}, "id"},
		{resultCase{"replies given as an object", set("replies", reply("f1", "changed", "c"))}, "replies"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := validateResult(t, schema, compileErr, c.resultCase)
			if err == nil {
				t.Fatal("accepted")
			}
			if !names(err, c.member) {
				t.Errorf("the error does not name %s: %v", c.member, err)
			}
		})
	}
}

package afspec

import (
	"path/filepath"
	"testing"
)

// An entry runs where the check that covers it runs: its criterion's own
// check, the check a same_as names, or for the integration task its path's
// smoke check.
func TestEntryEnvironment_IsTheEnvironmentOfTheCheckThatCoversTheEntry(t *testing.T) {
	dir := copyFixture(t, fixtureValidSpec)
	environments(t, dir)
	s := loadFixture(t, dir)
	integration := len(s.Tasks.Tasks) + 1
	for _, tc := range []struct {
		task   int
		covers string
		want   string
	}{
		{1, "REQ-1.1", "cluster"},
		{1, "REQ-1.2", "cluster"},
		{1, "REQ-1.3", "device"},
		{2, "REQ-2.1", ""},
		{integration, "PATH-1", "device"},
		{integration, "PATH-2", ""},
		{1, "REQ-9.9", ""},
		{99, "REQ-1.1", ""},
	} {
		if got := s.EntryEnvironment(tc.task, tc.covers); got != tc.want {
			t.Errorf("EntryEnvironment(%d, %s) = %q; want %q", tc.task, tc.covers, got, tc.want)
		}
	}
}

// environments has REQ-1.1's check name cluster, REQ-1.2 share it, REQ-1.3
// share PATH-1's smoke check, which names device, and adds PATH-2, whose
// smoke check names none.
func environments(t *testing.T, dir string) {
	t.Helper()
	editRaw(t, filepath.Join(dir, RequirementsFileName), func(m map[string]any) {
		criteria := m["requirements"].([]any)[0].(map[string]any)["criteria"].([]any)
		criteria[0].(map[string]any)["check"].(map[string]any)["environment"] = "cluster"
		criteria[1].(map[string]any)["check"] = map[string]any{"same_as": "REQ-1.1"}
		criteria[2].(map[string]any)["check"] = map[string]any{"same_as": "PATH-1"}
		paths := m["execution_paths"].([]any)
		first := paths[0].(map[string]any)
		second := map[string]any{"id": "PATH-2", "title": "Another path", "steps": first["steps"],
			"smoke": map[string]any{"real_components": []any{"afspec library"}, "end_state": []any{"it loads"}}}
		first["smoke"].(map[string]any)["environment"] = "device"
		m["execution_paths"] = append(paths, second)
	})
}

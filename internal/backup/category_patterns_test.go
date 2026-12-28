package backup

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/andresbott/etna/internal/csvimport"
)

// patternsByCategory returns the stored patterns by the name of their expense category.
func (s scheduleTestStores) patternsByCategory(t *testing.T) map[string][]csvimport.CategoryPattern {
	t.Helper()
	patterns, err := s.csvimport.ListCategoryPatterns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	named := map[string][]csvimport.CategoryPattern{}
	for id, list := range patterns {
		category, err := s.accounting.GetCategory(t.Context(), id)
		if err != nil {
			t.Fatalf("category %d of the patterns %+v: %v", id, list, err)
		}
		named[category.Name] = list
	}
	return named
}

// restoreLogged runs Import and returns its log.
func (s scheduleTestStores) restoreLogged(t *testing.T, path string) (string, error) {
	t.Helper()
	var logs bytes.Buffer
	err := Import(t.Context(), s.stores(), path, slog.New(slog.NewJSONHandler(&logs, nil)))
	return logs.String(), err
}

// An older backup can have several rule groups for one category, and groups whose category is gone.
func TestImportOldRuleGroups(t *testing.T) {
	var category uint
	content := editJSON(t, oldBackup, categoryRulesFile, func(list []map[string]any) []map[string]any {
		id, ok := list[0]["categoryId"].(float64)
		if !ok {
			t.Fatalf("got the rule group %v, want a category", list[0])
		}
		category = uint(id)
		group := func(id, position int, category uint, patterns ...string) map[string]any {
			var items []map[string]any
			for _, p := range patterns {
				items = append(items, map[string]any{"id": 1, "pattern": p, "isRegex": false})
			}
			return map[string]any{"id": id, "name": "g", "categoryId": category, "position": position, "patterns": items}
		}
		return []map[string]any{group(1, 2, category, "b"), group(2, 1, category, "a", "b"), group(3, 0, 9999, "c"), group(4, 2, category, "d")}
	})

	path := writeTestZip(t, content)
	s := newRestoreTarget(t)

	// A restore that fails after the patterns drops nothing, so it logs nothing
	s.mustExec(t, "CREATE TRIGGER test_fail BEFORE INSERT ON task_schedules BEGIN SELECT RAISE(ABORT, 'forced failure'); END")
	logs, err := s.restoreLogged(t, path)
	if err == nil || !strings.Contains(err.Error(), "forced failure") {
		t.Fatalf("got error %v, want the forced failure", err)
	}
	if logs != "" {
		t.Errorf("got the log %q of a failed restore, want none", logs)
	}
	s.mustExec(t, "DROP TRIGGER test_fail")

	logs, err = s.restoreLogged(t, path)
	if err != nil {
		t.Fatal(err)
	}
	var line struct {
		Level    string
		Patterns []string
	}
	if err := json.Unmarshal([]byte(logs), &line); err != nil { // it also fails for a second line
		t.Fatalf("got the log %q, want one line: %v", logs, err)
	}
	if diff := cmp.Diff([]string{"category 9999: c"}, line.Patterns); diff != "" || line.Level != "WARN" {
		t.Errorf("got the level %q, want WARN; unexpected patterns in the log (-want +got):\n%s", line.Level, diff)
	}

	got := s.patternsByCategory(t)
	if len(got) != 1 {
		t.Fatalf("got the patterns %+v, want the ones of one category", got)
	}
	for _, list := range got {
		if diff := cmp.Diff([]csvimport.CategoryPattern{{Pattern: "a"}, {Pattern: "b"}, {Pattern: "d"}}, list); diff != "" {
			t.Errorf("unexpected patterns (-want +got):\n%s", diff)
		}
	}
}

func TestImportOldBackup_Patterns(t *testing.T) {
	s := newRestoreTarget(t)
	logs, err := s.restoreLogged(t, oldBackup)
	if err != nil {
		t.Fatal(err)
	}
	if logs != "" {
		t.Errorf("got the log %q of a restore that drops no patterns, want none", logs)
	}
	want := []csvimport.CategoryPattern{{Pattern: "ewz"}, {Pattern: "^power.*", IsRegex: true}}
	got := s.patternsByCategory(t)
	if len(got) != 1 {
		t.Fatalf("got the patterns %+v, want the ones of one category", got)
	}
	for _, list := range got {
		if diff := cmp.Diff(want, list); diff != "" {
			t.Errorf("unexpected patterns (-want +got):\n%s", diff)
		}
	}
}

// The file has one entry per category, and no fields of the old rule groups. A restore drops patterns without a category.
func TestBackupRoundTrip_CategoryPatterns(t *testing.T) {
	b := newBook(t)
	ctx := t.Context()
	want := []csvimport.CategoryPattern{{Pattern: "x"}, {Pattern: "^y", IsRegex: true}}
	b.ok(b.s.csvimport.SetCategoryPatterns(ctx, b.category, want))
	b.ok(b.s.csvimport.SetCategoryPatterns(ctx, 9999, []csvimport.CategoryPattern{{Pattern: "lost"}}))

	path := filepath.Join(t.TempDir(), "backup.zip")
	b.ok(ExportToFile(ctx, b.s.stores(), path))
	for _, e := range readZipEntries(t, path) {
		if e.name != categoryRulesFile {
			continue
		}
		for _, field := range []string{`"id"`, `"name"`, `"position"`} {
			if strings.Contains(string(e.content), field) {
				t.Errorf("the file has the field %s:\n%s", field, e.content)
			}
		}
	}

	target := newRestoreTarget(t)
	if err := target.restoreFile(t, path); err != nil {
		t.Fatal(err)
	}
	category, err := b.s.accounting.GetCategory(ctx, b.category)
	b.ok(err)
	if diff := cmp.Diff(map[string][]csvimport.CategoryPattern{category.Name: want}, target.patternsByCategory(t)); diff != "" {
		t.Errorf("unexpected patterns (-want +got):\n%s", diff)
	}
}

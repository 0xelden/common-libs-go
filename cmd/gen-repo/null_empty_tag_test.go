package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func generatedModel(t *testing.T, table *Table, dtoTags map[string]map[string]string) string {
	t.Helper()
	files, err := generateFiles(table, "gitlab.com/example/project", dtoTags, false)
	if err != nil {
		t.Fatalf("generateFiles returned error: %v", err)
	}
	name := moduleNameForTable(table.Name)
	for _, file := range files {
		if file.Path == filepath.Join("modules", name, "model", name+"_model.go") {
			return file.Content
		}
	}
	t.Fatal("no model file generated")
	return ""
}

// Nullable string columns get null:"empty", so a form's "" is stored as NULL;
// NOT NULL, key and non-string columns do not.
func TestGenerateFilesNullEmptyTag(t *testing.T) {
	table := &Table{
		Name: "demo_contact",
		Columns: []Column{
			{Name: "id", RawType: "uuid", IsPrimary: true, NotNull: true},
			{Name: "name", RawType: "varchar(50)", NotNull: true},
			{Name: "phone_number", RawType: "varchar(30)"},
			{Name: "parent_id", RawType: "uuid"},
			{Name: "sort_order", RawType: "integer"},
			{Name: "starts_at", RawType: "timestamptz"},
		},
	}
	model := generatedModel(t, table, nil)

	for _, want := range []string{
		"PhoneNumber *string `form:\"phone_number\" json:\"phone_number\" db:\"phone_number\" null:\"empty\"`",
		"ParentId *string `form:\"parent_id\" json:\"parent_id\" db:\"parent_id\" null:\"empty\"`",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("model missing %s:\n%s", want, model)
		}
	}
	dto := model[:strings.Index(model, "type DemoContact struct")]
	for _, field := range []string{"Id ", "Name ", "SortOrder ", "StartsAt "} {
		for _, line := range strings.Split(dto, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), field) && strings.Contains(line, `null:"empty"`) {
				t.Errorf("%s must not get null:\"empty\": %s", strings.TrimSpace(field), line)
			}
		}
	}
}

// An existing null tag is kept, so null:"-" opts a column out across runs.
func TestGenerateFilesNullEmptyOptOut(t *testing.T) {
	table := &Table{
		Name:    "demo_contact",
		Columns: []Column{{Name: "id", RawType: "uuid", IsPrimary: true}, {Name: "note", RawType: "text"}},
	}
	model := generatedModel(t, table, map[string]map[string]string{"Note": {"null": "-"}})
	if want := "Note *string `form:\"note\" json:\"note\" db:\"note\" null:\"-\"`"; !strings.Contains(model, want) {
		t.Fatalf("model missing %s:\n%s", want, model)
	}
}

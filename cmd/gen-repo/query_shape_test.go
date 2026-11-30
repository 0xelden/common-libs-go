package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func generatedQuery(t *testing.T, table *Table, dtoTags map[string]map[string]string) GeneratedFile {
	t.Helper()
	files, err := generateFiles(table, "gitlab.com/example/project", dtoTags, false)
	if err != nil {
		t.Fatalf("generateFiles returned error: %v", err)
	}
	name := moduleNameForTable(table.Name)
	for _, file := range files {
		if file.Path == filepath.Join("modules", name, name+".query.pg.go") {
			return file
		}
	}
	t.Fatal("no query file generated")
	return GeneratedFile{}
}

// The count and index queries share one CTE that lists its columns, and the
// filter runs on that CTE's output.
func TestGenerateFilesQueryShape(t *testing.T) {
	table := &Table{
		Schema: "app",
		Name:   "demo_table",
		Columns: []Column{
			{Name: "id", RawType: "uuid", IsPrimary: true},
			{Name: "name", RawType: "varchar(50)"},
			{Name: "created_at", RawType: "timestamp"},
		},
	}
	query := generatedQuery(t, table, nil)
	content := query.Content

	for _, want := range []string{
		"rowsDemoTableCTE = `\n\t\tWITH rows AS (\n\t\t\tSELECT result.id,\n\t\t\t       result.name,\n\t\t\t       result.created_at\n\t\t\t  FROM app.demo_table result\n\t\t)`",
		"CountDemoTableQuery = rowsDemoTableCTE + `\n\t\tSELECT COUNT(result.id) AS total\n\t\t  FROM \"rows\" result\n\t\t---%s -- filter handle\n\t;`",
		"IndexDemoTableQuery = rowsDemoTableCTE + `\n\t\tSELECT result.id,\n\t\t       result.name,\n\t\t       result.created_at\n\t\t  FROM \"rows\" result\n\t\t---%s -- filter handle\n\t\t---%s -- sorter handle\n\t\tLIMIT $1 OFFSET $2\n\t;`",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("query file missing:\n%s\n\ngot:\n%s", want, content)
		}
	}
	if m := regexp.MustCompile(`(?i)SELECT\s+\*|\w\.\*|COUNT\(\s*\*\s*\)`).FindString(content); m != "" {
		t.Fatalf("query file uses %q:\n%s", m, content)
	}
	// The filter handle must come after the CTE, never inside it.
	cteEnd := strings.Index(content, ")`")
	if first := strings.Index(content, "filter handle"); first < cteEnd {
		t.Fatalf("filter handle sits inside the CTE:\n%s", content)
	}

	targets := map[string]bool{}
	for _, target := range query.Targets {
		targets[target.Name] = true
	}
	if !targets["rowsDemoTableCTE"] {
		t.Fatalf("query file targets missing rowsDemoTableCTE: %+v", query.Targets)
	}
}

// Credential columns are never selected; mixed-case names are quoted.
func TestGenerateFilesQuerySkipsSensitiveAndQuotesIdentifiers(t *testing.T) {
	table := &Table{
		Name: "demo_user",
		Columns: []Column{
			{Name: "id", RawType: "uuid", IsPrimary: true},
			{Name: "DisplayName", RawType: "varchar(50)"},
			{Name: "password_hash", RawType: "text"},
		},
	}
	content := generatedQuery(t, table, nil).Content
	if strings.Contains(content, "password_hash") {
		t.Fatalf("query file selects a credential column:\n%s", content)
	}
	if !strings.Contains(content, `result."DisplayName"`) {
		t.Fatalf("mixed-case column must be quoted:\n%s", content)
	}
}

// A table without a primary key still counts every row.
func TestGenerateFilesQueryWithoutPrimaryKey(t *testing.T) {
	table := &Table{
		Name:    "demo_log",
		Columns: []Column{{Name: "message", RawType: "text"}},
	}
	content := generatedQuery(t, table, nil).Content
	if !strings.Contains(content, "SELECT COUNT(1) AS total") {
		t.Fatalf("count without a primary key must use COUNT(1):\n%s", content)
	}
}

package api

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
)

var errFakeDB = errors.New("fake driver: no database")

// recordingDriver records every query that reaches it and fails it.
type recordingDriver struct{ queries []string }

type failingConnector struct{}

func (failingConnector) Connect(context.Context) (driver.Conn, error) { return nil, errFakeDB }
func (failingConnector) Driver() driver.Driver                        { return failingSQLDriver{} }

type failingSQLDriver struct{}

func (failingSQLDriver) Open(string) (driver.Conn, error) { return nil, errFakeDB }

func (d *recordingDriver) PingContext(context.Context) error { return errFakeDB }
func (d *recordingDriver) ExecContext(_ context.Context, q string, _ ...any) (sql.Result, error) {
	d.queries = append(d.queries, q)
	return nil, errFakeDB
}
func (d *recordingDriver) QueryContext(_ context.Context, q string, _ ...any) (*sql.Rows, error) {
	d.queries = append(d.queries, q)
	return nil, errFakeDB
}
func (d *recordingDriver) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	d.queries = append(d.queries, q)
	db := sql.OpenDB(failingConnector{})
	defer db.Close()
	return db.QueryRowContext(ctx, q, args...)
}

const (
	testCountQuery = `SELECT COUNT(result.id) AS total FROM "rows" result ---%s`
	testIndexQuery = `SELECT result.id, result.name FROM "rows" result ---%s ---%s LIMIT $1 OFFSET $2`
)

func TestListChecksColumnAllowList(t *testing.T) {
	filterable := []string{"id", "name"}
	sortable := []string{"name"}

	tests := []struct {
		name      string
		filter    string
		sort      []string
		addFilter string // server-side scope, outside the allow list
		wantErr   string
		wantQuery bool
	}{
		{name: "allowed filter and sort reach the driver", filter: "name~'a%'", sort: []string{"name:asc"}, wantErr: errFakeDB.Error(), wantQuery: true},
		{name: "server-side filter is not checked", addFilter: "result.tenant_id = ?", wantErr: errFakeDB.Error(), wantQuery: true},
		{name: "filter outside the allow list", filter: "password_hash~'$2a%'", wantErr: "not allowed"},
		{name: "column on the right side", filter: "name=password_hash", wantErr: "not allowed"},
		{name: "sort outside the allow list", sort: []string{"id:asc"}, wantErr: "not allowed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			param, err := NewIndexParamWithContext(context.Background(), &IndexParam{Page: 1, Size: 10, Filter: tt.filter, Sort: tt.sort})
			if err != nil {
				t.Fatalf("NewIndexParamWithContext: %v", err)
			}
			if tt.addFilter != "" {
				if err := param.AddFilter(tt.addFilter, "t1"); err != nil {
					t.Fatal(err)
				}
			}
			d := &recordingDriver{}
			var rows RowIndex[map[string]any]
			serr := rows.List(context.Background(), d, *param, filterable, sortable, testCountQuery, testIndexQuery)
			if serr == nil || !strings.Contains(serr.Error(), tt.wantErr) {
				t.Fatalf("List() err = %v, want it to contain %q", serr, tt.wantErr)
			}
			if reached := len(d.queries) > 0; reached != tt.wantQuery {
				t.Fatalf("query reached the driver = %v, want %v (queries: %q)", reached, tt.wantQuery, d.queries)
			}
		})
	}
}

// A nil allow list permits no client filter or sort at all.
func TestListNilAllowListRejectsEverything(t *testing.T) {
	param, err := NewIndexParamWithContext(context.Background(), &IndexParam{Page: 1, Size: 10, Filter: "id='x'"})
	if err != nil {
		t.Fatal(err)
	}
	d := &recordingDriver{}
	var rows RowIndex[map[string]any]
	if serr := rows.List(context.Background(), d, *param, nil, nil, testCountQuery, testIndexQuery); serr == nil {
		t.Fatal("List() with a nil allow list accepted a filter")
	}
	if len(d.queries) != 0 {
		t.Fatalf("query reached the driver: %q", d.queries)
	}
}

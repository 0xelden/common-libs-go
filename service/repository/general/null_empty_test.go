package general

import (
	"context"
	"strings"
	"testing"

	sq "github.com/Masterminds/squirrel"

	"github.com/0xelden/common-libs-go/serror"
	"github.com/0xelden/common-libs-go/service"
)

// nullEmptyDto is a flat table DTO, like a generated <X>Dto.
type nullEmptyDto struct {
	Id           string  `db:"id"`
	Name         *string `db:"name"`
	PhoneNumber  *string `db:"phone_number" null:"empty"`
	ProfileImage *string `db:"profile_image" null:"empty"`
}

// NullEmptyDto/nullEmptyModel mirror a generated model embedding its DTO
// (User{UserDto}): the tags on the embedded DTO must still be honoured.
type NullEmptyDto = nullEmptyDto

type nullEmptyModel struct {
	NullEmptyDto
	PermissionType string `db:"permission_type"`
}

const nullEmptyId = "6f1e4c9a-1b3d-4f2e-8a7c-5d9e0b1a2c3d"

func strp(s string) *string { return &s }

// captureRepo records the UPDATE statements a DTO builds.
type captureRepo struct {
	service.GeneralRepo
	sql  []string
	args [][]any
}

func (c *captureRepo) record(stmt sq.UpdateBuilder) {
	q, args, err := stmt.ToSql()
	if err != nil {
		panic(err)
	}
	c.sql = append(c.sql, q)
	c.args = append(c.args, args)
}

func (c *captureRepo) UpdateScanRow(_ context.Context, _ interface{}, stmt sq.UpdateBuilder) serror.SError {
	c.record(stmt)
	return nil
}

func (c *captureRepo) UpdateRows(_ context.Context, stmt sq.UpdateBuilder) (int64, serror.SError) {
	c.record(stmt)
	return 1, nil
}

func TestNullEmptyColumns(t *testing.T) {
	cols := nullEmptyColumns(&nullEmptyDto{})
	if len(cols) != 2 {
		t.Fatalf("nullEmptyColumns = %v, want phone_number and profile_image", cols)
	}
	for _, c := range []string{"phone_number", "profile_image"} {
		if _, ok := cols[c]; !ok {
			t.Errorf("column %s is tagged null:\"empty\" but was not found", c)
		}
	}
	if got := nullEmptyColumns(&nullEmptyModel{}); len(got) != 2 {
		t.Errorf("tags on an embedded DTO must be found, got %v", got)
	}
	if nullEmptyColumns(nil) != nil || nullEmptyColumns(42) != nil {
		t.Error("non-struct input must yield no columns")
	}
}

// Insert leaves an empty tagged column out so its DEFAULT applies; an empty
// untagged column and a real value are kept as sent.
func TestPrepStructInsertNullEmpty(t *testing.T) {
	d := &DTO[nullEmptyDto]{}
	form := nullEmptyDto{Name: strp(""), PhoneNumber: strp(""), ProfileImage: strp("  ")}
	maps, serr := d.PrepStructInsert(context.Background(), &form)
	if serr != nil {
		t.Fatal(serr)
	}
	for _, col := range []string{"phone_number", "profile_image"} {
		if _, ok := maps[col]; ok {
			t.Errorf("empty %s must be left out of the insert, got %v", col, maps[col])
		}
	}
	if v, ok := maps["name"].(*string); !ok || v == nil || *v != "" {
		t.Errorf("untagged name must keep \"\", got %#v", maps["name"])
	}

	form = nullEmptyDto{PhoneNumber: strp("+62 812")}
	maps, _ = d.PrepStructInsert(context.Background(), &form)
	if v, ok := maps["phone_number"].(*string); !ok || *v != "+62 812" {
		t.Errorf("a real phone_number must be inserted, got %#v", maps["phone_number"])
	}
}

// Edit writes NULL for an empty tagged column.
func TestPrepStructEditNullEmpty(t *testing.T) {
	d := &DTO[nullEmptyDto]{}
	form := nullEmptyDto{Id: nullEmptyId, PhoneNumber: strp("")}
	maps, serr := d.PrepStructEdit(context.Background(), &form, nil)
	if serr != nil {
		t.Fatal(serr)
	}
	if v, ok := maps["phone_number"]; !ok || v != nil {
		t.Errorf("empty phone_number must be written as NULL, got %#v (present=%v)", v, ok)
	}
}

// PatchRow clears an empty tagged column, skips an omitted one, and keeps an
// empty untagged one as "".
func TestPatchRowNullEmpty(t *testing.T) {
	repo := &captureRepo{}
	d := &DTO[nullEmptyDto]{table: "t", repo: repo}
	form := nullEmptyDto{
		Id:          nullEmptyId,
		Name:        strp(""),
		PhoneNumber: strp(""),
		// ProfileImage omitted (nil): must stay unchanged
	}
	if _, serr := d.PatchRow(context.Background(), form, nil); serr != nil {
		t.Fatal(serr)
	}
	if len(repo.sql) != 1 {
		t.Fatalf("expected one UPDATE, got %d", len(repo.sql))
	}
	q, args := repo.sql[0], repo.args[0]
	if strings.Contains(q, "profile_image") {
		t.Errorf("omitted profile_image must not be updated: %s", q)
	}
	if !strings.Contains(q, "phone_number = ?") || !strings.Contains(q, "name = ?") {
		t.Fatalf("UPDATE must set phone_number and name: %s", q)
	}
	var sawNull, sawEmptyName bool
	for _, a := range args {
		if a == nil {
			sawNull = true
		}
		if s, ok := a.(*string); ok && s != nil && *s == "" {
			sawEmptyName = true
		}
	}
	if !sawNull {
		t.Errorf("empty phone_number must be written as NULL, args=%#v", args)
	}
	if !sawEmptyName {
		t.Errorf("untagged empty name must stay \"\", args=%#v", args)
	}
}

// PatchRows (bulk) clears an empty tagged column too.
func TestPatchRowsNullEmpty(t *testing.T) {
	repo := &captureRepo{}
	d := &DTO[nullEmptyDto]{table: "t", repo: repo}
	form := []nullEmptyDto{{Id: nullEmptyId, PhoneNumber: strp("")}}
	if _, serr := d.patchRows(context.Background(), form, nil); serr != nil {
		t.Fatal(serr)
	}
	if len(repo.sql) != 1 || !strings.Contains(repo.sql[0], "phone_number") {
		t.Fatalf("bulk patch must set phone_number: %v", repo.sql)
	}
	var sawNull bool
	for _, a := range repo.args[0] {
		if a == nil {
			sawNull = true
		}
	}
	if !sawNull {
		t.Errorf("empty phone_number must be written as NULL, args=%#v", repo.args[0])
	}
}

// A model embedding its DTO is mapped through the DTO's fields, tags included.
func TestPatchRowNullEmptyEmbeddedModel(t *testing.T) {
	repo := &captureRepo{}
	d := &DTO[nullEmptyModel]{table: "t", repo: repo}
	form := nullEmptyModel{NullEmptyDto: NullEmptyDto{Id: nullEmptyId, PhoneNumber: strp("")}}
	if _, serr := d.PatchRow(context.Background(), form, nil); serr != nil {
		t.Fatal(serr)
	}
	if len(repo.sql) != 1 || !strings.Contains(repo.sql[0], "phone_number = ?") {
		t.Fatalf("UPDATE must set phone_number: %v", repo.sql)
	}
	for _, a := range repo.args[0] {
		if a == nil {
			return
		}
	}
	t.Errorf("empty phone_number on an embedded DTO must be written as NULL, args=%#v", repo.args[0])
}

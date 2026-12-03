package general

import (
	"reflect"
	"strings"
	"sync"
)

// NullEmptyTag marks a string field whose empty value means "no value":
//
//	PhoneNumber *string `db:"phone_number" null:"empty"`
//
// A multipart form posts "" for an input the user left empty, and storing ""
// would either break a CHECK (a phone number needs at least one character) or
// keep an empty string where the column means "not set". For a tagged column
// holding "" (or only spaces):
//
//   - Insert and InsertRows leave the column out, so its DEFAULT (or NULL)
//     applies;
//   - Edit writes NULL;
//   - PatchRow and PatchRows write NULL, so "" clears the column, while an
//     omitted field (nil) is still left unchanged.
//
// The option lives in its own tag, not in `db`, because the row scanner reads
// the whole `db` tag as the column name.
const NullEmptyTag = "null"

const nullEmptyValue = "empty"

// explicitNull is a column a patch sets to NULL. Unlike nil it survives the
// patch's "skip nil fields" filter; patchValue turns it back into nil.
type explicitNull struct{}

var nullEmptyCache sync.Map // reflect.Type -> map[string]struct{}

// nullEmptyColumns returns the db column names tagged null:"empty" on form's
// struct type, embedded structs included.
func nullEmptyColumns(form any) map[string]struct{} {
	t := reflect.TypeOf(form)
	for t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}
	if cached, ok := nullEmptyCache.Load(t); ok {
		return cached.(map[string]struct{})
	}
	cols := map[string]struct{}{}
	collectNullEmpty(t, cols)
	nullEmptyCache.Store(t, cols)
	return cols
}

func collectNullEmpty(t reflect.Type, cols map[string]struct{}) {
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if field.Anonymous {
			ft := field.Type
			if ft.Kind() == reflect.Ptr {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				collectNullEmpty(ft, cols)
			}
			continue
		}
		if field.Tag.Get(NullEmptyTag) != nullEmptyValue {
			continue
		}
		name := field.Tag.Get("db")
		if comma := strings.IndexByte(name, ','); comma != -1 {
			name = name[:comma]
		}
		if name == "" || name == "-" {
			continue
		}
		cols[name] = struct{}{}
	}
}

func isEmptyString(v any) bool {
	switch s := v.(type) {
	case *string:
		return s != nil && strings.TrimSpace(*s) == ""
	case string:
		return strings.TrimSpace(s) == ""
	}
	return false
}

// nullEmptyOnInsert leaves out tagged columns holding "", so the column
// default applies.
func nullEmptyOnInsert(row map[string]any, form any) {
	for col := range nullEmptyColumns(form) {
		if isEmptyString(row[col]) {
			delete(row, col)
		}
	}
}

// nullEmptyOnEdit writes NULL for tagged columns holding "".
func nullEmptyOnEdit(row map[string]any, form any) {
	for col := range nullEmptyColumns(form) {
		if isEmptyString(row[col]) {
			row[col] = nil
		}
	}
}

// nullEmptyOnPatch marks tagged columns holding "" as explicit NULLs, which
// the patch keeps while it drops nil (omitted) fields.
func nullEmptyOnPatch(row map[string]any, form any) {
	for col := range nullEmptyColumns(form) {
		if isEmptyString(row[col]) {
			row[col] = explicitNull{}
		}
	}
}

// patchValue is the value a patch writes for v.
func patchValue(v any) any {
	if _, ok := v.(explicitNull); ok {
		return nil
	}
	return v
}

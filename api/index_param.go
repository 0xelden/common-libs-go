package api

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/0xelden/common-libs-go/helper"
	"github.com/0xelden/common-libs-go/shared"
	"github.com/ganigeorgiev/fexpr"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-errors/errors"
)

const (
	maxPageSize        = 5_000
	maxPageSizeExport  = 100_000
	maxRequestPageSize = 100
)

//goland:noinspection GoVetStructTag
type IndexParam struct {
	Page     int      `query:"page" form:"page" json:"page"`
	Size     int      `query:"size" form:"size" json:"size"`
	Filter   string   `query:"filter" form:"filter" json:"filter"`
	Sort     []string `query:"sort" form:"sort" json:"sort"`
	SortStmt string   `query:"-" form:"-" json:"-"`

	// FilterB64 is Filter in base64url
	FilterB64 string `query:"filter_b64" form:"filter_b64" json:"-"`

	// Filters holds raw SQL fragments spliced into the WHERE clause. It is not
	// bindable from the request; build entries with AddFilter rather than
	// fmt.Sprintf, which would make user input part of the statement.
	Filters  []string `query:"-" form:"-" json:"-"`
	FileName string   `query:"-" form:"-" json:"-"`

	// used on tabular output filename
	FileType    string   `query:"file_type" form:"file_type" json:"-"`
	ColumnLabel []string `query:"-" form:"-" json:"-"`

	FilterMap map[string]string `query:"-" form:"-" json:"-"`

	filterColumns []string
	sortColumns   []string
}

func NewIndexParam(ctx *gin.Context, binding binding.Binding) (*IndexParam, error) {
	param := &IndexParam{
		Page:      1,
		Size:      0,
		Sort:      []string{},
		Filters:   []string{},
		FileType:  "xlsx",
		FilterMap: map[string]string{},
	}
	if err := ctx.ShouldBindWith(param, binding); err != nil {
		return nil, err
	}
	if err := param.decodeFilterB64(); err != nil {
		return nil, err
	}
	// omit_total dibaca langsung dari query (fallback ke context): handler umumnya baru memanggil
	// SetContext SETELAH NewIndexParam (lihat template cmd/gen-repo), sehingga nilai di context
	// belum terisi di titik ini dan pembesaran size ke maxPageSize tidak pernah aktif.
	omitTotal := ctx.Query(shared.OmitTotal) == "1" ||
		helper.ContextGetString(ctx.Request.Context(), shared.OmitTotal) == "1"
	if omitTotal {
		param.Page = 1
		param.Size = helper.If(param.Size > 0, param.Size, maxPageSize)
	}
	// set default size
	if param.Size < 1 {
		param.Size = 10
	}
	param.Size = min(param.Size, helper.If(omitTotal, maxPageSize, maxRequestPageSize))
	if param.Page < 1 {
		param.Page = 1
	}
	if err := shared.Validate.Struct(param); err != nil {
		return nil, err
	}
	// handle larger data for export
	allData := helper.ContextGetString(ctx.Request.Context(), shared.AllData) == "1"
	if allData {
		param.Page = 1
		param.Size = maxPageSizeExport
	}
	if len(param.Filter) > 0 {
		filter, err := param.parseFilter(param.Filter)
		if err != nil {
			return nil, err
		}
		// Routed through AddFilter so every fragment, whatever its origin,
		// passes the same check before it can reach a query template.
		if err := param.AddFilter(filter); err != nil {
			return nil, err
		}
	}
	if len(param.Sort) > 0 {
		sortStmt, err := param.generateSortStmt()
		if err != nil {
			return nil, err
		}
		param.SortStmt = sortStmt
	}
	return param, nil
}

// NewIndexParamWithContext constructor digunakan untuk internal use di dalam service
func NewIndexParamWithContext(ctx context.Context, param *IndexParam) (*IndexParam, error) {
	param.FilterMap = map[string]string{}
	if err := param.decodeFilterB64(); err != nil {
		return nil, err
	}
	omitTotal := helper.ContextGetString(ctx, shared.OmitTotal) == "1"
	if omitTotal {
		param.Page = 1
		param.Size = helper.If(param.Size > 0, param.Size, maxPageSize)
	}
	// set default size
	if param.Size < 1 {
		param.Size = 10
	}
	if param.FileType == "" {
		param.FileType = "xlsx"
	}
	if err := shared.Validate.Struct(param); err != nil {
		return nil, err
	}
	// handle larger data for export
	allData := helper.ContextGetString(ctx, shared.AllData) == "1"
	if allData {
		param.Page = 1
		param.Size = maxPageSizeExport
	}

	if len(param.Filter) > 0 {
		filter, err := param.parseFilter(param.Filter)
		if err != nil {
			return nil, err
		}
		// Routed through AddFilter so every fragment, whatever its origin,
		// passes the same check before it can reach a query template.
		if err := param.AddFilter(filter); err != nil {
			return nil, err
		}
	}
	if len(param.Sort) > 0 {
		sortStmt, err := param.generateSortStmt()
		if err != nil {
			return nil, err
		}
		param.SortStmt = sortStmt
	}
	return param, nil
}

func (i *IndexParam) decodeFilterB64() error {
	if i.FilterB64 == "" {
		return nil
	}
	if i.Filter != "" {
		return errors.New("invalid filter: send filter or filter_b64, not both")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(i.FilterB64, "="))
	if err != nil {
		return errors.New("invalid filter_b64: not base64url")
	}
	if !utf8.Valid(raw) {
		return errors.New("invalid filter_b64: not UTF-8")
	}
	i.Filter = string(raw)
	i.FilterB64 = ""
	return nil
}

func (i *IndexParam) generateSortStmt() (string, error) {
	parts := make([]string, 0, len(i.Sort))
	for _, val := range i.Sort {
		split := strings.Split(val, ":")
		if len(split) != 2 {
			return "", errors.New("invalid sort parameter")
		}
		col := strings.TrimSpace(split[0])
		if len(col) == 0 {
			return "", errors.New("invalid sort column name")
		}
		i.sortColumns = append(i.sortColumns, identColumn(col, 1))
		order := "ASC"
		if strings.ToLower(strings.TrimSpace(split[1])) == "desc" {
			order = "DESC"
		}
		// jsonb path support: sort runs on the outer rows CTE (no table
		// aliases there), so a dotted name means column.key[...], e.g.
		// "content.name:desc" -> content->>'name' DESC. Segments are
		// whitelisted by jsonbSegRe, so nothing unescaped reaches the SQL.
		jsonbCol, isJsonb, err := buildJsonbPath(col, 1, false)
		if err != nil {
			return "", err
		}
		if isJsonb {
			col = jsonbCol
		} else {
			// quote the column name as a SQL identifier -- strconv.Quote would
			// emit Go escaping (\"), which PostgreSQL does not honour inside a
			// quoted identifier, letting a crafted sort value escape it
			col = helper.QuoteIdent(col)
		}
		parts = append(parts, fmt.Sprintf(`%s %s`, col, order))
	}
	if len(parts) == 0 {
		return "", nil
	}
	return "ORDER BY " + strings.Join(parts, ", "), nil
}

func (i *IndexParam) GenerateSortStmt() string {
	if i.SortStmt != "" {
		return i.SortStmt
	}
	stmt, _ := i.generateSortStmt()
	return stmt
}

// jsonbSegRe validates every dot-segment of a jsonb path identifier before
// it is single-quoted into SQL. Strict identifier shape (no quotes, spaces,
// or operators) is the injection barrier here: identifiers are the only part
// of a filter that reach the SQL string without going through EscapeSQL, so
// a segment that fails this whitelist is rejected instead of being emitted.
var jsonbSegRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// buildJsonbPath translates a dotted identifier into a jsonb access
// expression, treating the first rootSegs segments as the SQL column
// reference and the rest as JSON keys:
//
//	rootSegs=2 (filter): "result.content.name" -> "result.content->>'name'"
//	rootSegs=1 (sort):   "content.name"        -> "content->>'name'"
//	nested:              "result.content.a.b"  -> "result.content->'a'->>'b'"
//
// Identifiers with <= rootSegs segments are returned unchanged (ok=false),
// preserving the existing alias.column / column::cast behavior. The final
// key uses ->> (text); castNumeric wraps the whole path in (...)::numeric so
// comparisons against number literals aren't lexicographic ("9" > "100").
func buildJsonbPath(ident string, rootSegs int, castNumeric bool) (string, bool, error) {
	parts := strings.Split(ident, ".")
	if len(parts) <= rootSegs {
		return ident, false, nil
	}
	for _, part := range parts {
		if !jsonbSegRe.MatchString(part) {
			return "", false, errors.New("invalid filter identifier: " + ident)
		}
	}
	var b strings.Builder
	b.WriteString(strings.Join(parts[:rootSegs], "."))
	last := len(parts) - 1
	for idx := rootSegs; idx <= last; idx++ {
		b.WriteString(helper.If(idx == last, "->>", "->"))
		b.WriteString("'")
		b.WriteString(parts[idx])
		b.WriteString("'")
	}
	expr := b.String()
	if castNumeric {
		expr = "(" + expr + ")::numeric"
	}
	return expr, true, nil
}

func (i *IndexParam) parseFilterAst(exp any) (res []string, err error) {
	switch exp := exp.(type) {
	case []fexpr.ExprGroup:
		part := []string{}
		for idx, x := range exp {
			if idx > 0 && idx <= len(exp)-1 {
				part = append(part, helper.If(x.Join == fexpr.JoinOr, " OR ", " AND "))
			}
			filter, err := i.parseFilterAst(x)
			if err != nil {
				return nil, err
			}
			part = append(part, strings.Join(filter, ""))
		}
		return append(res, strings.Join(part, "")), nil

	case fexpr.ExprGroup:
		switch item := exp.Item.(type) {
		case []fexpr.ExprGroup:
			filter, err := i.parseFilterAst(item)
			if err != nil {
				return nil, err
			}
			return append(res, "(", strings.Join(filter, ""), ")"), nil

		default:
			filter, err := i.parseFilterAst(item)
			if err != nil {
				return nil, err
			}
			return append(res, strings.Join(filter, "")), nil
		}

	case fexpr.Expr:
		if !isFilterOperand(exp.Left) || !isFilterOperand(exp.Right) {
			return nil, errors.New("invalid filter")
		}
		i.trackFilterColumn(exp.Left)
		i.trackFilterColumn(exp.Right)
		left := helper.If(exp.Left.Type == fexpr.TokenText, helper.QuoteLiteral(exp.Left.Literal), exp.Left.Literal)
		if exp.Left.Type == fexpr.TokenIdentifier {
			// jsonb path support: alias.column.key[...]: cast to numeric only
			// when compared against a number literal (null stays text/IS NULL)
			castNumeric := exp.Right.Type == fexpr.TokenNumber
			jsonbLeft, isJsonb, err := buildJsonbPath(left, 2, castNumeric)
			if err != nil {
				return nil, err
			}
			if isJsonb {
				left = jsonbLeft
			}
		}
		if strings.ToLower(exp.Right.Literal) == "null" {
			return append(res, fmt.Sprintf("%s %s", left, helper.If(exp.Op == fexpr.SignEq, "IS NULL", "IS NOT NULL"))), nil
		}

		op := string(exp.Op)
		if op == "~" {
			op = " ILIKE " // case-insensitive like
		}

		right := helper.If(exp.Right.Type == fexpr.TokenText, helper.QuoteLiteral(exp.Right.Literal), exp.Right.Literal)

		// detect malicious filter like 1=1 or 99=99
		if strings.TrimSpace(strings.ToLower(left)) == strings.TrimSpace(strings.ToLower(right)) {
			return nil, errors.New("invalid filter")
		}

		join := fmt.Sprintf("%s%s%s", left, op, right)

		i.FilterMap[left] = op + right
		i.FilterMap[right] = op + left
		return append(res, join), nil
	}

	return res, nil
}

// isFilterOperand accepts columns and literals only. Functions would reach the
// SQL without passing the column allow-list.
func isFilterOperand(token fexpr.Token) bool {
	switch token.Type {
	case fexpr.TokenIdentifier, fexpr.TokenText, fexpr.TokenNumber:
		return true
	}
	return false
}

func (i *IndexParam) trackFilterColumn(token fexpr.Token) {
	if token.Type != fexpr.TokenIdentifier {
		return
	}
	switch strings.ToLower(token.Literal) {
	case "null", "true", "false":
		return
	}
	i.filterColumns = append(i.filterColumns, identColumn(token.Literal, 2))
}

func identColumn(ident string, rootSegs int) string {
	ident, _, _ = strings.Cut(ident, "::")
	parts := strings.Split(ident, ".")
	if len(parts) >= rootSegs {
		return strings.ToLower(parts[rootSegs-1])
	}
	return strings.ToLower(parts[len(parts)-1])
}

// ValidateColumns rejects filters or sorts on columns outside the allow-lists.
// A nil list allows nothing for that kind.
func (i *IndexParam) ValidateColumns(filterable, sortable []string) error {
	if col, ok := firstNotAllowed(i.filterColumns, filterable); !ok {
		return fmt.Errorf("filter on column %q is not allowed", col)
	}
	if col, ok := firstNotAllowed(i.sortColumns, sortable); !ok {
		return fmt.Errorf("sort on column %q is not allowed", col)
	}
	return nil
}

func firstNotAllowed(used, allowed []string) (string, bool) {
	for _, col := range used {
		found := false
		for _, a := range allowed {
			if strings.EqualFold(col, a) {
				found = true
				break
			}
		}
		if !found {
			return col, false
		}
	}
	return "", true
}

func (i *IndexParam) parseFilter(str string) (res string, err error) {
	exp, err := fexpr.Parse(str)
	if err != nil {
		return "", err
	}
	filter, err := i.parseFilterAst(exp)
	if err != nil {
		return "", err
	}
	return strings.Join(filter, " "), nil
}

// buildFilterFragment renders a trusted SQL template with escaped arguments
// and refuses anything that would escape the clause it is destined for. It
// backs both IndexParam.AddFilter and ViewParam.AddFilter.
func buildFilterFragment(stmt string, args ...any) (string, error) {
	if strings.TrimSpace(stmt) == "" {
		return "", errors.New("empty filter statement")
	}
	fragment := helper.FormatSQL(stmt, args...)
	if helper.SQLFragmentHasStatementBreak(fragment) {
		return "", errors.New("invalid filter: statement terminator or comment not allowed")
	}
	return fragment, nil
}

// AddFilter appends a WHERE fragment built from a developer-written template
// and user-supplied values, e.g.
//
//	param.AddFilter("result.company_id = ?", companyID)
//
// The template is trusted, every arg is escaped by helper.FormatSQL, and the
// result is rejected if it would break out of the clause. Prefer this over
// appending to Filters directly, that field is raw SQL, so a value pasted in
// with fmt.Sprintf is an injection point.
func (i *IndexParam) AddFilter(stmt string, args ...any) error {
	fragment, err := buildFilterFragment(stmt, args...)
	if err != nil {
		return err
	}
	i.Filters = append(i.Filters, fragment)
	return nil
}

func (i *IndexParam) GenerateFilterStmt(useAndClause ...bool) string {
	if len(i.Filters) == 0 {
		return ""
	}

	prefix := "WHERE "
	if len(useAndClause) > 0 && useAndClause[0] {
		prefix = "AND "
	}

	filters := make([]string, len(i.Filters))
	for i, v := range i.Filters {
		filters[i] = "(" + v + ")"
	}

	return prefix + strings.Join(filters, " AND ")
}

package api

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/0xelden/common-libs-go/helper"
	"github.com/go-errors/errors"
)

const (
	maxFilterConds = 100
	maxFilterDepth = 4
)

// search[col][op]=v, or search[o1.a2][col][op]=v inside nested or/and groups.
var filterKeyRe = regexp.MustCompile(
	`^search(?:\[([ao][0-9]{1,3}(?:\.[ao][0-9]{1,3})*)\])?` +
		`\[([A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*)\]` +
		`\[([a-z]+)\]$`)

var filterNumberRe = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]+)?$`)

var filterCmpOps = map[string]string{
	"eq": "=", "ne": "!=", "gt": ">", "gte": ">=", "lt": "<", "lte": "<=",
}

type filterGroup struct {
	or     bool
	conds  []string
	groups map[string]*filterGroup
}

func (g *filterGroup) child(seg string) *filterGroup {
	if g.groups == nil {
		g.groups = map[string]*filterGroup{}
	}
	if c, ok := g.groups[seg]; ok {
		return c
	}
	c := &filterGroup{or: seg[0] == 'o'}
	g.groups[seg] = c
	return c
}

func (g *filterGroup) render() (string, int) {
	parts := append([]string{}, g.conds...)
	segs := make([]string, 0, len(g.groups))
	for seg := range g.groups {
		segs = append(segs, seg)
	}
	sort.Strings(segs)
	for _, seg := range segs {
		sql, n := g.groups[seg].render()
		switch {
		case n == 0:
		case n == 1:
			parts = append(parts, sql)
		default:
			parts = append(parts, "("+sql+")")
		}
	}
	return strings.Join(parts, helper.If(g.or, " OR ", " AND ")), len(parts)
}

// AddFilterQuery turns the search[...] query parameters into one WHERE fragment.
func (i *IndexParam) AddFilterQuery(query url.Values) error {
	keys := make([]string, 0, len(query))
	for key := range query {
		if strings.HasPrefix(key, "search[") {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	sort.Strings(keys)
	if i.FilterMap == nil {
		i.FilterMap = map[string]string{}
	}

	root := &filterGroup{}
	total := 0
	for _, key := range keys {
		m := filterKeyRe.FindStringSubmatch(key)
		if m == nil {
			return errors.New("invalid filter key: " + key)
		}
		path, col, op := m[1], m[2], m[3]

		group := root
		if path != "" {
			segs := strings.Split(path, ".")
			if len(segs) > maxFilterDepth {
				return errors.New("invalid filter key: groups nested too deep")
			}
			for _, seg := range segs {
				group = group.child(seg)
			}
		}

		total += len(query[key])
		if total > maxFilterConds {
			return errors.New("invalid filter: too many conditions")
		}
		conds, err := i.filterConds(col, op, query[key])
		if err != nil {
			return err
		}
		group.conds = append(group.conds, conds...)
	}

	if sql, n := root.render(); n > 0 {
		return i.AddFilter(sql)
	}
	return nil
}

func (i *IndexParam) filterConds(col, op string, values []string) ([]string, error) {
	switch strings.ToLower(col) {
	case "null", "true", "false":
		return nil, errors.New("invalid filter column: " + col)
	}
	for _, v := range values {
		if !utf8.ValidString(v) {
			return nil, errors.New("invalid filter value: not UTF-8")
		}
	}

	numeric := op != "contains" && op != "null" && len(values) > 0
	for _, v := range values {
		numeric = numeric && filterNumberRe.MatchString(v)
	}
	left, isJsonb, err := buildJsonbPath(col, 2, numeric)
	if err != nil {
		return nil, err
	}
	if !isJsonb {
		left = col
	}
	i.filterColumns = append(i.filterColumns, identColumn(col, 2))

	conds := make([]string, 0, len(values))
	switch op {
	case "in":
		quoted := make([]string, len(values))
		for idx, v := range values {
			quoted[idx] = helper.QuoteLiteral(v)
		}
		conds = append(conds, left+" IN ("+strings.Join(quoted, ", ")+")")

	case "contains":
		for _, v := range values {
			conds = append(conds, left+" ILIKE "+helper.QuoteLiteral("%"+escapeLike(v)+"%"))
		}

	case "null":
		for _, v := range values {
			switch v {
			case "true":
				conds = append(conds, left+" IS NULL")
			case "false":
				conds = append(conds, left+" IS NOT NULL")
			default:
				return nil, errors.New("invalid filter value: null expects true or false")
			}
		}

	default:
		sqlOp, ok := filterCmpOps[op]
		if !ok {
			return nil, errors.New("invalid filter operator: " + op)
		}
		for _, v := range values {
			right := helper.QuoteLiteral(v)
			i.FilterMap[left] = sqlOp + right
			conds = append(conds, left+sqlOp+right)
		}
	}
	return conds, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

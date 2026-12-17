package api

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

func indexParamFromValues(t *testing.T, q url.Values) (*IndexParam, error) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/?"+q.Encode(), nil)
	return NewIndexParam(c, binding.Query)
}

func TestFilterQuery(t *testing.T) {
	tests := []struct {
		name string
		q    url.Values
		want string
	}{
		{
			name: "root and",
			q: url.Values{
				"search[status][in]":        {"1", "2"},
				"search[created_at][gte]":   {"2026-01-01T00:00:00.000Z"},
				"search[category_slug][eq]": {"truck"},
			},
			want: `WHERE (category_slug='truck' AND created_at>='2026-01-01T00:00:00.000Z' AND status IN ('1', '2'))`,
		},
		{
			name: "or group per word",
			q: url.Values{
				"search[o1][series_name][contains]":  {"canter"},
				"search[o1][variant_name][contains]": {"canter"},
				"search[o2][series_name][contains]":  {"50%_off"},
				"search[status][ne]":                 {"0"},
			},
			want: `WHERE (status!='0' AND (series_name ILIKE '%canter%' OR variant_name ILIKE '%canter%') AND series_name ILIKE '%50\%\_off%')`,
		},
		{
			name: "nested groups",
			q: url.Values{
				"search[o1.a1][status][eq]":        {"1"},
				"search[o1.a1][start_at][gt]":      {"now"},
				"search[o1.a2][status][eq]":        {"1"},
				"search[o1.a2][end_at][lt]":        {"now"},
				"search[o1.a2.o1][start_at][null]": {"true"},
				"search[o1.a2.o1][start_at][lte]":  {"now"},
			},
			want: `WHERE (((start_at>'now' AND status='1') OR (end_at<'now' AND status='1' AND (start_at<='now' OR start_at IS NULL))))`,
		},
		{
			name: "not null",
			q:    url.Values{"search[deleted_at][null]": {"false"}},
			want: `WHERE (deleted_at IS NOT NULL)`,
		},
		{
			name: "jsonb path",
			q: url.Values{
				"search[result.content.price][gte]": {"100"},
				"search[result.content.name][eq]":   {"x"},
			},
			want: `WHERE (result.content->>'name'='x' AND (result.content->>'price')::numeric>='100')`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := indexParamFromValues(t, tt.q)
			if err != nil {
				t.Fatal(err)
			}
			if got := p.GenerateFilterStmt(); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestFilterQueryRefused(t *testing.T) {
	for name, q := range map[string]url.Values{
		"missing op":          {"search[status]": {"1"}},
		"unknown op":          {"search[status][like]": {"1"}},
		"bad column":          {"search[status;drop][eq]": {"1"}},
		"cast in column":      {"search[status::text][eq]": {"1"}},
		"bad group":           {"search[x1][status][eq]": {"1"}},
		"too deep":            {"search[o1.a1.o1.a1.o1][status][eq]": {"1"}},
		"tautology column":    {"search[true][eq]": {"true"}},
		"bad null value":      {"search[status][null]": {"yes"}},
		"not utf-8":           {"search[name][eq]": {"\xff"}},
		"bad jsonb segment":   {"search[result.content.na-me][eq]": {"1"}},
		"too many conditions": {"search[id][in]": make([]string, maxFilterConds+1)},
	} {
		if p, err := indexParamFromValues(t, q); err == nil {
			t.Errorf("%s: accepted, Filters = %v", name, p.Filters)
		}
	}
}

func TestFilterQueryValueStaysInsideLiteral(t *testing.T) {
	value := `x'; DROP TABLE cms.product; --`
	p, err := indexParamFromValues(t, url.Values{"search[name][eq]": {value}})
	if err != nil {
		t.Fatal(err)
	}
	literal, ok := strings.CutPrefix(p.Filters[0], "name=")
	if !ok {
		t.Fatalf("unexpected filter %q", p.Filters[0])
	}
	if decoded, rest, ok := readStandardLiteral(literal); !ok || rest != "" || decoded != value {
		t.Fatalf("value escaped the literal: %q", p.Filters[0])
	}
}

func TestFilterQueryColumnsAllowList(t *testing.T) {
	p, err := indexParamFromValues(t, url.Values{
		"search[o1][name][contains]":       {"a"},
		"search[result.content.title][eq]": {"b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.ValidateColumns([]string{"name", "content"}, nil); err != nil {
		t.Fatalf("allowed columns rejected: %v", err)
	}
	if err := p.ValidateColumns([]string{"name"}, nil); err == nil {
		t.Fatal("column outside the allow-list accepted")
	}
}

func TestFilterQueryWithPlainFilter(t *testing.T) {
	p, err := indexParamFromValues(t, url.Values{
		"filter":           {`status = 1`},
		"search[name][eq]": {"a"},
		"other[x][eq]":     {"ignored"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := p.GenerateFilterStmt(), `WHERE (status=1) AND (name='a')`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

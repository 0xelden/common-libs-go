package api

import (
	"context"
	"encoding/base64"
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

func b64url(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

func TestFilterB64MatchesPlainFilter(t *testing.T) {
	filter := `(series_name ~ "%tést%" || variant_name ~ "%test%") && status = 1`

	plain, err := indexParamFromValues(t, url.Values{"filter": {filter}})
	if err != nil {
		t.Fatalf("plain filter: %v", err)
	}
	for name, enc := range map[string]string{
		"unpadded": b64url(filter),
		"padded":   base64.URLEncoding.EncodeToString([]byte(filter)),
	} {
		got, err := indexParamFromValues(t, url.Values{"filter_b64": {enc}})
		if err != nil {
			t.Fatalf("%s filter_b64: %v", name, err)
		}
		if got.GenerateFilterStmt() != plain.GenerateFilterStmt() {
			t.Errorf("%s: filter_b64 gave %q, plain filter gave %q", name, got.GenerateFilterStmt(), plain.GenerateFilterStmt())
		}
		if got.Filter != filter || got.FilterB64 != "" {
			t.Errorf("%s: Filter = %q, FilterB64 = %q", name, got.Filter, got.FilterB64)
		}
	}
}

func TestFilterB64Refused(t *testing.T) {
	tests := map[string]url.Values{
		"both filter and filter_b64": {"filter": {`status = 1`}, "filter_b64": {b64url(`status = 2`)}},
		"not base64url":              {"filter_b64": {"c3RhdHVz+IDEx/"}},
		"not utf-8":                  {"filter_b64": {base64.RawURLEncoding.EncodeToString([]byte{0xff, 0xfe})}},
	}
	for name, q := range tests {
		if p, err := indexParamFromValues(t, q); err == nil {
			t.Errorf("%s: accepted, Filters = %v", name, p.Filters)
		}
	}
}

func TestFilterB64KeepsInjectionChecks(t *testing.T) {
	for _, filter := range []string{
		`status = 1; DROP TABLE cms.product`,
		`status = 1 /* */`,
		`pg_sleep(10) = 1`,
		`1 = 1`,
	} {
		if p, err := indexParamFromValues(t, url.Values{"filter_b64": {b64url(filter)}}); err == nil {
			t.Errorf("filter_b64 of %q accepted: %v", filter, p.Filters)
		}
	}

	value := `x'; DROP TABLE cms.product; --`
	p, err := indexParamFromValues(t, url.Values{"filter_b64": {b64url(`name = "` + value + `"`)}})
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

func TestFilterB64WithContext(t *testing.T) {
	p, err := NewIndexParamWithContext(context.Background(), &IndexParam{FilterB64: b64url(`status = 1`)})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Filters) != 1 || p.Filters[0] != "status=1" {
		t.Fatalf("Filters = %v", p.Filters)
	}
}

package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/gin-gonic/gin"
)

type formListEntry struct {
	Title string `form:"title"`
}

type formListForm struct {
	Id      string          `form:"id"`
	Feature []formListEntry `form:"feature"`
	Tags    []string        `form:"tags"`
}

// bindForm runs the real FormUnmarshal on values, then FormList on both lists.
func bindForm(t *testing.T, values url.Values) formListForm {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for key, vs := range values {
		for _, v := range vs {
			if err := mw.WriteField(key, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	c.Request = httptest.NewRequest(http.MethodPut, "/", &body)
	c.Request.Header.Set("Content-Type", mw.FormDataContentType())
	var form formListForm
	if err := FormUnmarshal(c, &form); err != nil {
		t.Fatalf("FormUnmarshal: %v", err)
	}
	form.Feature = FormList(c, "feature", form.Feature)
	form.Tags = FormList(c, "tags", form.Tags)
	return form
}

func TestFormList(t *testing.T) {
	tests := []struct {
		name       string
		values     url.Values
		featureNil bool
		featureLen int
		tagsNil    bool
		tagsLen    int
		firstTitle string
	}{
		{name: "not sent: keep the stored rows", values: url.Values{"id": {"x"}}, featureNil: true, tagsNil: true},
		{name: "sent empty: clear", values: url.Values{"id": {"x"}, "feature": {""}, "tags": {""}}},
		{name: "sent empty with brackets: clear", values: url.Values{"feature[]": {""}, "tags[]": {""}}},
		{name: "entries", values: url.Values{"feature[0].title": {"a"}, "feature[1].title": {"b"}, "tags": {"x", "y"}}, featureLen: 2, tagsLen: 2, firstTitle: "a"},
		{name: "other field with the same prefix", values: url.Values{"feature_title": {"x"}, "tagsline": {"y"}}, featureNil: true, tagsNil: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := bindForm(t, tt.values)
			if (got.Feature == nil) != tt.featureNil || len(got.Feature) != tt.featureLen {
				t.Fatalf("feature nil=%v len=%d, want nil=%v len=%d", got.Feature == nil, len(got.Feature), tt.featureNil, tt.featureLen)
			}
			if (got.Tags == nil) != tt.tagsNil || len(got.Tags) != tt.tagsLen {
				t.Fatalf("tags nil=%v len=%d, want nil=%v len=%d", got.Tags == nil, len(got.Tags), tt.tagsNil, tt.tagsLen)
			}
			if tt.firstTitle != "" && got.Feature[0].Title != tt.firstTitle {
				t.Fatalf("feature[0].title = %q, want %q", got.Feature[0].Title, tt.firstTitle)
			}
		})
	}
}

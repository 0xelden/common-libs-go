package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xelden/common-libs-go/serror"
	"github.com/0xelden/common-libs-go/shared"
	"github.com/gin-gonic/gin"
)

func TestErrorAnswersNotFoundWith404(t *testing.T) {
	gin.SetMode(gin.TestMode)
	missing := serror.NewFromError(fmt.Errorf("row %w, id: filter:[result.slug = 'x']", ErrNotFound))
	for _, verbose := range []bool{false, true} {
		t.Run(fmt.Sprintf("verbose=%v", verbose), func(t *testing.T) {
			old := shared.Staging
			shared.Staging = verbose
			t.Cleanup(func() { shared.Staging = old })

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
			Error(c, missing) // the handler's default 400

			var body struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode response: %v\n%s", err, w.Body.String())
			}
			if w.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", w.Code)
			}
			leaks := strings.Contains(body.Error, "result.slug")
			if !verbose && (leaks || body.Error != "Not Found") {
				t.Fatalf("error = %q, want the plain status text", body.Error)
			}
			if verbose && !leaks {
				t.Fatalf("error = %q, want the full message in verbose mode", body.Error)
			}
		})
	}
}

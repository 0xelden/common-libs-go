package api

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// FormList tells "list not sent" from "list sent empty" in a request bound by
// BindValidate/FormUnmarshal. The form decoder can't (both bind as nil), so
// without this an edit that leaves a list out would wipe its stored rows.
//
// Call it after binding, with the list's form name:
//
//	form.Features = api.FormList(c, "feature", form.Features)
//
// It returns:
//   - nil when the request has no field for name: leave the stored rows alone;
//   - an empty, non-nil slice when name is sent only with empty values
//     ("feature=" or "feature[]="): the client cleared the list;
//   - list otherwise (the entries as bound).
//
// Clients clear a list by sending its name with an empty value, since an
// empty array has no form encoding. Only send that marker for a top-level list:
// for a nested one ("groups[0].rows=") the decoder binds one empty entry.
func FormList[T any](c *gin.Context, name string, list []T) []T {
	sent, entries := false, false
	for key, values := range c.Request.Form {
		switch {
		case key == name || key == name+"[]":
			sent = true
			for _, v := range values {
				if v != "" {
					entries = true
				}
			}
		case strings.HasPrefix(key, name+"[") || strings.HasPrefix(key, name+"."):
			sent, entries = true, true
		}
	}
	switch {
	case !sent:
		return nil
	case !entries || list == nil:
		return []T{}
	}
	return list
}

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// Every save gives the saved cookie a new value, which the pages rendered
// after it carry; a refused form, a choice of how pages look and a GET
// don't (saved.go).
func TestSavedCookie(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemPath(itemID(t, a.store, "Silkolene"))
	saved := func(path string, form url.Values, headers ...string) string {
		t.Helper()
		for _, c := range a.post(path, form, headers...).Result().Cookies() {
			if c.Name == savedCookie {
				if !savedValue.MatchString(c.Value) || c.Path != "/" || c.HttpOnly {
					t.Errorf("%s: %+v", path, c)
				}
				return c.Value
			}
		}
		return ""
	}
	use := url.Values{"kind": {"used"}, "amount": {"100"}, "amount_unit": {"ml"}}
	first := saved(oil+"/movements", use)
	if first == "" || saved(oil+"/adjust", url.Values{"dir": {"up"}}, "HX-Request", "true") == "" {
		t.Error("a save leaves the cookie as it was")
	}
	if saved(oil+"/movements", url.Values{"kind": {"used"}, "amount": {"lots"}}) != "" {
		t.Error("a refused form counts as a save")
	}
	if saved("/working-on", url.Values{"vehicle": {itoa(k390)}}) != "" || saved("/theme", url.Values{"theme": {"dark"}}) != "" {
		t.Error("a choice counts as a save")
	}
	stock := func(value string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/stock", nil)
		req.Header.Set("Cookie", savedCookie+"="+value)
		return a.do(req)
	}
	expect(t, stock(first), http.StatusOK, ` data-saved="`+first+`"`)
	expect(t, stock(`"`+first+`"`), http.StatusOK, ` data-saved="`+first+`"`) // Go drops the quotes, and so does app.js
	for _, foreign := range []string{"", "A B", "%22x"} {
		expectNot(t, stock(foreign), " data-saved=")
	}
}

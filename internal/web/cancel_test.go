package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// from is a GET of path by a link on the page ref.
func (a *testApp) from(ref, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Referer", "http://"+req.Host+ref)
	return a.do(req)
}

// Cancel on the form for something new goes back to the page that opened it:
// it went to Stock from a vehicle's Add item and from Duplicate.
func TestCancelGoesBack(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	v, oil := vehiclePath(k390), itemPath(itemID(t, a.store, "Silkolene"))
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Chain"}})
	expect(t, rec, http.StatusSeeOther)
	kit := rec.Header().Get("Location")
	kitID := strings.TrimPrefix(kit, "/kits/")
	cancel := func(to string) string { return `href="` + to + `">Cancel</a>` }

	for _, tt := range []struct{ from, form, want string }{
		{v, "/items/new?vehicle=" + itoa(k390), v},
		{v, "/kits/new?vehicle=" + itoa(k390), v},
		{v, "/services/new?vehicle=" + itoa(k390), v},
		{oil, "/items/new?from=" + strings.TrimPrefix(oil, "/items/"), oil},
		{kit, "/kits/new?from=" + kitID, kit},
		{kit, "/services/new?kit=" + kitID, kit},
		{"/stock?low=1", "/items/new", "/stock?low=1"},
		{"/", "/services/new", "/"},
		// Opened by itself (the theme or the vehicle worked on changed on it).
		{"/items/new?vehicle=" + itoa(k390), "/items/new?vehicle=" + itoa(k390), v},
		{"/items/new", "/items/new", "/stock"},
		// From another form whose Cancel goes back: each led to the other.
		{"/items/new", "/services/new", "/services"},
		{"/services/new?vehicle=" + itoa(k390), "/items/new", "/stock"},
		{"/settings", "/items/new", "/stock"},
		// A POST-only address isn't a page.
		{"/items/1/movements", "/items/new", "/stock"},
	} {
		rec := a.from(tt.from, tt.form)
		expect(t, rec, http.StatusOK, cancel(tt.want), `<input type="hidden" name="back" value="`+tt.want+`">`)
	}
	// Without a page before it, what it is about.
	for form, want := range map[string]string{
		"/items/new": "/stock", "/items/new?vehicle=" + itoa(k390): v, "/kits/new": "/services", "/services/new": "/services",
		"/items/new?from=" + strings.TrimPrefix(oil, "/items/"): oil, "/kits/new?from=" + kitID: kit, "/services/new?kit=" + kitID: kit,
		"/kits/new?vehicle=" + itoa(k390): v, "/services/new?vehicle=" + itoa(k390): v,
		// Another site's address is never one.
		"/items/new?back=//evil.example/": "/stock", "/items/new?back=https://evil.example/": "/stock", "/services/new?back=/\\evil.example": "/services",
	} {
		expect(t, a.get(form), http.StatusOK, cancel(want))
	}

	// It stays when the form comes back with an error.
	for form, fallback := range map[string]string{"/items": "/stock", "/kits": "/services", "/services": "/services"} {
		expect(t, a.post(form, url.Values{"back": {v}}), http.StatusUnprocessableEntity, cancel(v))
		expect(t, a.post(form, url.Values{"back": {"https://evil.example/"}}), http.StatusUnprocessableEntity, cancel(fallback))
	}
	// And through Save & add another, and Start from a kit.
	rec = a.post("/items", url.Values{"name": {"Rags"}, "unit": {"piece"}, "next": {"new"}, "back": {v}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.from("/items/new", rec.Header().Get("Location")), http.StatusOK, cancel(v))
	expect(t, a.from("/services/new", "/services/new?kit="+kitID+"&back="+url.QueryEscape(v)), http.StatusOK, cancel(v))

	// And when Work on opens the form again, for the vehicle picked or, on
	// stopping, for none.
	for _, form := range []string{"/items/new", "/kits/new", "/services/new"} {
		expect(t, a.from("/stock?q=oil", form), http.StatusOK, `action="/working-on"`, `<input type="hidden" name="back" value="/stock?q=oil">`)
		for _, on := range []string{itoa(k390), ""} {
			req := httptest.NewRequest(http.MethodPost, "/working-on", strings.NewReader(url.Values{"vehicle": {on}, "back": {"/stock?q=oil"}}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Referer", "http://"+req.Host+form)
			rec := a.do(req)
			expect(t, rec, http.StatusSeeOther)
			expect(t, a.from(form, rec.Header().Get("Location")), http.StatusOK, cancel("/stock?q=oil"))
		}
	}
}

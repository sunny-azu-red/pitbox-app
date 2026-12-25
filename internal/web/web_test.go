package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
	"github.com/sunny-azu-red/pitbox-app/internal/testdb"
)

type testApp struct {
	t     *testing.T
	store *store.Store
	pool  *pgxpool.Pool
	h     http.Handler
}

func newApp(t *testing.T) *testApp {
	t.Helper()
	return newAppAt(t, func() time.Time { return time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC) })
}

// newAppAt is newApp with the given clock.
func newAppAt(t *testing.T, now func() time.Time) *testApp {
	t.Helper()
	pool := testdb.New(t)
	st := store.New(pool)
	srv, err := New(st, Options{
		Version: "test",
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:     now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &testApp{t: t, store: st, pool: pool, h: srv.Handler()}
}

// useSettings puts settings in use until the test ends: the defaults, as
// edit changes them. It sets the app's copy in memory (stock.Use), as a
// save does; the row in the test's schema keeps its defaults. Tests here
// don't run in parallel, so one test's settings never reach another's.
func useSettings(t *testing.T, edit func(*stock.Settings)) {
	t.Helper()
	old := stock.Current()
	set := stock.DefaultSettings()
	edit(&set)
	stock.Use(set)
	t.Cleanup(func() { stock.Use(old) })
}

func (a *testApp) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	return rec
}

func (a *testApp) get(path string) *httptest.ResponseRecorder {
	return a.do(httptest.NewRequest(http.MethodGet, path, nil))
}

// getList is get on a device that shows the stock as a list; working is the
// vehicle it works on, if any.
func (a *testApp) getList(path string, working ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(&http.Cookie{Name: stockView.cookie, Value: stockView.other})
	for _, w := range working {
		req.AddCookie(&http.Cookie{Name: workingCookie, Value: w})
	}
	return a.do(req)
}

// post sends form as a page opened just now would: with a new one-time
// form key, unless form has one (an empty one to send none).
func (a *testApp) post(path string, form url.Values, headers ...string) *httptest.ResponseRecorder {
	if !form.Has("form_key") {
		sent := url.Values{"form_key": {newFormKey()}}
		for k, v := range form {
			sent[k] = v
		}
		form = sent
	}
	form = vehicleFormDefaults(path, form)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return a.do(req)
}

func expect(t *testing.T, rec *httptest.ResponseRecorder, status int, contains ...string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d\n%s", rec.Code, status, truncate(rec.Body.String()))
	}
	body := rec.Body.String()
	for _, c := range contains {
		if !strings.Contains(body, c) {
			t.Errorf("response does not contain %q\n%s", c, truncate(body))
		}
	}
}

func truncate(s string) string {
	if i := strings.Index(s, `<main`); i >= 0 {
		s = s[i:]
	}
	if len(s) > 3000 {
		return s[:3000] + "…"
	}
	return s
}

// seed creates the example inventory from the original request.
func (a *testApp) seed() (k390, k1290 int64) {
	a.t.Helper()
	ctx := context.Background()
	mk := func(name string) int64 {
		in := stock.VehicleInput{Name: name, Odometer: ptr(10000)}
		in.Normalize()
		id, err := a.store.CreateVehicle(ctx, anchored(in))
		if err != nil {
			a.t.Fatal(err)
		}
		return id
	}
	k390, k1290 = mk("KTM 390"), mk("KTM 1290")
	item := func(brand, name string, unit stock.Unit, qty float64, vids ...int64) {
		in := stock.ItemInput{Brand: brand, Name: name, Unit: unit, Quantity: qty, VehicleIDs: vids}
		in.Normalize()
		if _, err := a.store.CreateItem(ctx, in); err != nil {
			a.t.Fatal(err)
		}
	}
	item("OEM", "Rear Brake Pads", stock.UnitPiece, 1, k390)
	item("Silkolene", "15W50 PRO 4 XP", stock.UnitML, 525, k390)
	item("Hiflofiltro", "Oil Filter", stock.UnitPiece, 1, k1290)
	item("Motorex", "10W50 Power Synt 4T", stock.UnitML, 1500, k1290)
	item("OEM", "Oil Filter O-Ring", stock.UnitPiece, 6, k390, k1290)
	item("Motorex", "M3.0 Ready To Use", stock.UnitML, 640, k390, k1290)
	return k390, k1290
}

func ptr[T any](v T) *T { return &v }

// vehicleFormPath matches the vehicle form's actions (add and edit), and
// vehicleDefaults are its required fields with values a test doesn't care
// about (stock.VehicleInput.ValidateNew): bought new on 1 Jan 2020. The
// edit form ignores the odometer.
var (
	vehicleFormPath = regexp.MustCompile(`^/vehicles(/\d+)?$`)
	vehicleDefaults = url.Values{"kind": {"motorcycle"}, "distance_unit": {"km"}, "odometer": {"0"}, "purchased_on": {"2020-01-01"}, "odometer_at_purchase": {"0"}}
)

// vehicleFormDefaults adds the vehicle form's required fields a test
// doesn't name to a form posted to path (other forms are left as they
// are). A test that leaves one out on purpose sends it empty. Bought, when
// not named, is Used or demo for a vehicle bought above 0 (or given a
// first registration), first registered when bought unless it says, as its
// schedules counted before there was a date; New otherwise.
func vehicleFormDefaults(path string, form url.Values) url.Values {
	if !vehicleFormPath.MatchString(path) {
		return form
	}
	sent := url.Values{}
	for k, v := range vehicleDefaults {
		if !form.Has(k) {
			sent[k] = v
		}
	}
	for k, v := range form {
		sent[k] = v
	}
	if !form.Has("bought") {
		if at := sent.Get("odometer_at_purchase"); (at != "" && at != "0") || form.Has("first_registered_on") {
			sent.Set("bought", "used")
			if !form.Has("first_registered_on") {
				sent.Set("first_registered_on", sent.Get("purchased_on"))
			}
		} else {
			sent.Set("bought", "new")
		}
	}
	return sent
}

// anchored fills in what every vehicle has (the database requires them)
// for a test that doesn't care: bought on 1 Jan 2020,
// before anything a test logs, at its current reading. So a kit never
// done is overdue by months and on track by distance, whatever the day.
func anchored(in stock.VehicleInput) stock.VehicleInput {
	// A type is required (no default since Add vehicle picks none).
	if in.Kind == "" {
		in.Kind = stock.KindMotorcycle
	}
	if in.DistanceUnit == "" {
		in.DistanceUnit = stock.UnitKm
	}
	if in.Odometer == nil {
		in.Odometer = ptr(0)
	}
	if in.OdometerAtPurchase == nil {
		in.OdometerAtPurchase = ptr(*in.Odometer)
	}
	if in.PurchasedOn == nil {
		in.PurchasedOn = ptr(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	}
	// Bought above 0: used, first registered (as its schedules counted
	// before there was a date) when bought.
	if *in.OdometerAtPurchase > 0 && in.FirstRegisteredOn == nil {
		in.FirstRegisteredOn = in.PurchasedOn
	}
	in.Bought = stock.BoughtNew
	if in.FirstRegisteredOn != nil {
		in.Bought = stock.BoughtUsed
	}
	return in
}

// vehicleChecked reports whether a kit or service form's Vehicle chips have
// the vehicle with id picked.
func vehicleChecked(body string, id int64) bool {
	re := regexp.MustCompile(`<input type="radio" name="vehicle_id" value="` + strconv.FormatInt(id, 10) + `"[^>]*\schecked[\s>]`)
	return re.MatchString(body)
}

// cur reads a record's current version, for changes made "in another
// tab" straight through the store (0 when the record is gone).
func cur(t *testing.T, s *store.Store, what string, id int64) int {
	t.Helper()
	ctx := context.Background()
	var v int
	var err error
	switch what {
	case store.WhatItem:
		var it stock.Item
		it, err = s.GetItem(ctx, id)
		v = it.Version
	case store.WhatVehicle:
		var x stock.Vehicle
		x, err = s.GetVehicle(ctx, id)
		v = x.Version
	case store.WhatShopping:
		var e stock.ShoppingEntry
		e, err = s.GetShopping(ctx, id)
		v = e.Version
	default:
		t.Fatalf("cur: %s", what)
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	return v
}

// postV posts form the way the page showing it does: with the version
// that page's form carries (see formVersion). Use post to send a form
// without one, or with a version taken earlier (a stale tab).
func (a *testApp) postV(path string, form url.Values, headers ...string) *httptest.ResponseRecorder {
	a.t.Helper()
	if form == nil {
		form = url.Values{}
	}
	form.Set("version", a.versionOf(path))
	return a.post(path, form, headers...)
}

// versionOf opens the page with the form that posts to action, as a user
// would, and returns the version that form carries.
func (a *testApp) versionOf(action string) string {
	a.t.Helper()
	page := formPage(action)
	rec := a.get(page)
	if rec.Code != http.StatusOK {
		a.t.Fatalf("GET %s (for the form posting to %s) = %d", page, action, rec.Code)
	}
	return formVersion(a.t, rec.Body.String(), action)
}

// formsPosting returns the inside of each form in body that posts to
// action, in page order; it fails when there is none.
func formsPosting(t *testing.T, body, action string) []string {
	t.Helper()
	var forms []string
	for _, m := range regexp.MustCompile(`(?s)<form[^>]*action="`+regexp.QuoteMeta(action)+`"[^>]*>(.*?)</form>`).FindAllStringSubmatch(body, -1) {
		forms = append(forms, m[1])
	}
	if forms == nil {
		t.Fatalf("no form posts to %s", action)
	}
	return forms
}

var versionField = regexp.MustCompile(`name="version" value="([0-9]+)"`)

// formVersion finds the form posting to action in a page and returns its
// version field.
func formVersion(t *testing.T, body, action string) string {
	t.Helper()
	v := versionField.FindStringSubmatch(formsPosting(t, body, action)[0])
	if v == nil {
		t.Fatalf("the form posting to %s carries no version", action)
	}
	return v[1]
}

// formPage is the page that shows the form posting to action: an edit
// form (/items/5 → /items/5/edit), a record's buttons (/items/5/delete →
// /items/5), a shopping list entry's Bought page, or the shopping list.
func formPage(action string) string {
	parts := strings.Split(strings.Trim(action, "/"), "/")
	switch {
	case len(parts) == 2, parts[0] == "movements":
		return "/" + parts[0] + "/" + parts[1] + "/edit"
	case parts[0] == "shopping" && parts[2] == "delete":
		return "/shopping"
	case parts[0] == "shopping":
		return "/shopping/" + parts[1] + "/bought"
	}
	return "/" + parts[0] + "/" + parts[1]
}

func itemID(t *testing.T, s *store.Store, query string) int64 {
	t.Helper()
	items, err := s.ListItems(context.Background(), store.ItemFilter{Query: query})
	if err != nil || len(items) != 1 {
		t.Fatalf("find %q: %v (%d results)", query, err, len(items))
	}
	return items[0].ID
}

func TestEmptyPagesRender(t *testing.T) {
	a := newApp(t)
	for _, p := range []string{"/", "/stock", "/vehicles", "/vehicles/new", "/items/new",
		"/services", "/services/new", "/kits/new", "/shopping", "/activity"} {
		t.Run(p, func(t *testing.T) { expect(t, a.get(p), http.StatusOK, "</html>") })
	}
	expect(t, a.getList("/stock"), http.StatusOK, "</html>")
	expect(t, a.get("/"), http.StatusOK, "Welcome to Pitbox")
}

// Bytes that aren't text, which Postgres refuses, are the sender's mistake,
// not Pitbox's.
func TestBytesThatArentText(t *testing.T) {
	a := newApp(t)
	for _, q := range []string{"%00", "%ff", "oil%00"} {
		expect(t, a.get("/stock?q="+q), http.StatusBadRequest, "That address could not be read.")
	}
	for _, name := range []string{"Oil\x00", "\xff"} {
		expect(t, a.post("/items", url.Values{"name": {name}, "unit": {"piece"}}), http.StatusBadRequest, "nothing was saved")
	}
	expect(t, a.get("/stock?q=%C8%99urub"), http.StatusOK)
}

func TestPagesRenderWithData(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")

	expect(t, a.get("/"), http.StatusOK, "KTM 390", "Dashboard")
	// Copy as text is a link to the text, so it works without JS too.
	expect(t, a.get("/stock"), http.StatusOK, "Rear Brake Pads", "Shared", `href="/stock/export.txt" data-copy-url="/stock/export.txt"`)
	expect(t, a.getList("/stock?sort=quantity"), http.StatusOK, "Hiflofiltro")
	expect(t, a.get("/vehicles"), http.StatusOK, "KTM 1290")
	expect(t, a.get("/vehicles/"+itoa(k390)), http.StatusOK, "Service kits", "Silkolene")
	expect(t, a.get("/vehicles/"+itoa(k390)+"/edit"), http.StatusOK, `value="KTM 390"`)
	expect(t, a.get("/items/"+itoa(oil)), http.StatusOK, "525 ml", "Starting stock")
	expect(t, a.get("/items/"+itoa(oil)+"/edit"), http.StatusOK, `value="525"`)
	// The part rows' list: each item with its vehicles and section (app.js
	// heads them "For KTM 390", then "General", while KTM 390 is picked).
	expect(t, a.get("/kits/new?vehicle="+itoa(k390)), http.StatusOK, `data-vehicles="`+itoa(k390)+`" data-group="Only KTM 390"`)
	expect(t, a.get("/services/new?vehicle="+itoa(k390)), http.StatusOK, `name="odometer" value=""`, "Last reading 10\u202f000 km")
}

func TestErrorsAndInfrastructure(t *testing.T) {
	a := newApp(t)
	expect(t, a.get("/items/999999"), http.StatusNotFound, "Not found")
	expect(t, a.get("/items/abc"), http.StatusNotFound)
	expect(t, a.get("/does-not-exist"), http.StatusNotFound)
	expect(t, a.get("/healthz"), http.StatusOK, `"status":"ok"`, `"version":"test"`)
	// The build is a hover on the logo, not a line under the sidebar.
	rec := a.get("/")
	expect(t, rec, http.StatusOK, `<a class="app-brand" href="/" interestfor="hint-`, `">Pitbox test</span>`)
	expectNot(t, rec, "sidebar-version")
	// Each keyboard shortcut shows on what it does; there is no list.
	expect(t, rec, http.StatusOK, `href="/stock" class="tab-dup" aria-keyshortcuts="/"`, `<span class="kbd" aria-hidden="true">/</span></a>`,
		`aria-keyshortcuts="a">`, `Add item<span class="kbd" aria-hidden="true">a</span>`, `aria-keyshortcuts="l">`)
	expectNot(t, rec, "Keyboard shortcuts")

	rec = a.get("/static/app.css?v=x")
	expect(t, rec, http.StatusOK, "--accent")
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("Cache-Control = %q", cc)
	}
	// The security headers: scripts only from our own files (so htmx never
	// evaluates text as script nor runs one it swaps in), inline styles only
	// as style="" attributes; htmx asks only this site and never swaps an
	// error page in.
	rec = a.get("/")
	for name, want := range map[string]string{
		"Content-Security-Policy": "default-src 'self'; img-src 'self' data:; style-src 'self'; style-src-attr 'unsafe-inline'; " +
			"script-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"X-Content-Type-Options":       "nosniff",
		"X-Frame-Options":              "DENY",
		"Referrer-Policy":              "same-origin",
		"Permissions-Policy":           "geolocation=(), microphone=(), camera=(self)",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	expect(t, rec, http.StatusOK, `"noSwap": [204, 304, "4xx", "5xx"], "mode": "same-origin"`)
	expectNot(t, rec, "<style")

	// Cross-site form posts are rejected.
	rec = a.post("/vehicles", url.Values{"name": {"Evil"}}, "Sec-Fetch-Site", "cross-site", "Origin", "https://evil.example")
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site POST status = %d, want 403", rec.Code)
	}
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

func TestTheme(t *testing.T) {
	a := newApp(t)
	expect(t, a.get("/"), http.StatusOK, `<html lang="en">`, `content="light dark"`, `value="dark"`, `value="light"`)

	// A plain form post stores the cookie and goes back.
	req := httptest.NewRequest(http.MethodPost, "/theme", strings.NewReader("theme=dark"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", "http://example.com/stock?low=1")
	rec := a.do(req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/stock?low=1" {
		t.Fatalf("theme redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != themeCookie || cookies[0].Value != "dark" || cookies[0].MaxAge <= 0 {
		t.Fatalf("theme cookie = %+v", cookies)
	}
	if cookies[0].HttpOnly {
		t.Error("theme cookie is HttpOnly: app.js can't re-apply it on a page Back restores")
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookies[0])
	expect(t, a.do(req), http.StatusOK, `<html lang="en" data-theme="dark">`, `name="color-scheme" content="dark"`)

	// app.js posts "system" to forget the choice; it gets a bare 204.
	rec = a.post("/theme", url.Values{"theme": {"system"}}, "HX-Request", "true")
	expect(t, rec, http.StatusNoContent)
	if c := rec.Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
		t.Errorf("theme cookie not cleared: %+v", c)
	}

	// Unknown cookie values are ignored.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: themeCookie, Value: `"><script>`})
	expect(t, a.do(req), http.StatusOK, `<html lang="en">`)

	// The Appearance panel says which theme is in use.
	expect(t, a.get("/"), http.StatusOK, `value="system" aria-pressed="true"`, `value="dark" aria-pressed="false"`)
}

// The accent colour: a cookie, like the theme, rendered on <html> as the
// two numbers app.css works every accent tone out from.
func TestAccent(t *testing.T) {
	a := newApp(t)
	// The default (Violet) needs nothing on <html>; its preset is pressed,
	// the heading says so, Custom is closed and there is nothing to reset.
	rec := a.get("/")
	expect(t, rec, http.StatusOK, `<html lang="en">`, `aria-label="Violet" data-name="Violet" aria-pressed="true"`,
		`<span class="accent-name">Violet <span class="accent-default">· default</span></span>`,
		`name="reset" value="1" hidden>`, `aria-label="Custom colour"></div>`, `name="hue" min="0" max="359" value="295"`, `name="intensity" min="0" max="100" value="75"`)
	expectNot(t, rec, "--accent-h")

	// The sliders' plain form post stores "hue-intensity" and goes back.
	req := httptest.NewRequest(http.MethodPost, "/accent", strings.NewReader("hue=332&intensity=74"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", "http://example.com/stock?low=1")
	rec = a.do(req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/stock?low=1" {
		t.Fatalf("accent redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != accentCookie || cookies[0].Value != "332-74" || cookies[0].MaxAge <= 0 {
		t.Fatalf("accent cookie = %+v", cookies)
	}
	if cookies[0].HttpOnly {
		t.Error("accent cookie is HttpOnly: app.js can't re-apply it on a page Back restores")
	}
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookies[0])
	// No preset is that colour: it is Custom, open, with Reset.
	rec = a.do(req)
	expect(t, rec, http.StatusOK, `<html lang="en" style="--accent-h: 332; --accent-i: 74">`,
		`<span class="accent-name">Custom</span>`, `aria-label="Custom colour" checked>`, `name="reset" value="1">`, `name="intensity" min="0" max="100" value="74"`)
	expectNot(t, rec, `aria-pressed="true"></button>`)

	// A preset's colour is that preset, Custom closed.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: accentCookie, Value: "318-80"})
	rec = a.do(req)
	expect(t, rec, http.StatusOK, `aria-label="Orchid" data-name="Orchid" aria-pressed="true"`, `<span class="accent-name">Orchid</span>`,
		`name="reset" value="1">`, `aria-label="Custom colour"></div>`)

	// A preset posts one value; app.js gets a bare 204. Leading zeros are
	// dropped, so the cookie and the page agree.
	rec = a.post("/accent", url.Values{"accent": {"058-087"}}, "HX-Request", "true")
	expect(t, rec, http.StatusNoContent)
	if c := rec.Result().Cookies(); len(c) != 1 || c[0].Value != "58-87" {
		t.Errorf("preset cookie = %+v", c)
	}

	// Reset to default, the default itself, and values out of range forget
	// the choice.
	for _, v := range []url.Values{{"reset": {"1"}, "hue": {"10"}, "intensity": {"50"}}, {"hue": {"295"}, "intensity": {"75"}}, {"accent": {"295-75"}},
		{"hue": {"360"}, "intensity": {"50"}}, {"hue": {"10"}, "intensity": {"101"}}, {"hue": {"-1"}, "intensity": {"5"}}, {"accent": {"red"}}} {
		rec = a.post("/accent", v, "HX-Request", "true")
		if c := rec.Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
			t.Errorf("accent %v: cookie not cleared: %+v", v, c)
		}
	}

	// A cookie that isn't the plain "hue-intensity" the server writes is
	// ignored, never written into the page.
	for _, v := range []string{`"><script>`, "280-100; color: red", "400-50", "12-300", "1-2-3"} {
		req = httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: accentCookie, Value: v})
		rec = a.do(req)
		expect(t, rec, http.StatusOK, `<html lang="en">`)
		expectNot(t, rec, "--accent-h:")
	}
}

// TestAccentPresets keeps the preset accents clear of the app's own colours
// (accentPresets): the status colours (red, amber in light and dark, green)
// and the info badge (app.css). A muted preset may come nearer; Graphite has
// no colour at all. The first preset is the default, and names don't repeat.
func TestAccentPresets(t *testing.T) {
	taken := []float64{20, 22, 60, 75, 155, 235}
	apart := func(a, b float64) float64 { d := math.Mod(math.Abs(a-b), 360); return math.Min(d, 360-d) }
	names := map[string]bool{}
	for _, p := range accentPresets() {
		if names[p.Name] {
			t.Errorf("two presets are called %s", p.Name)
		}
		names[p.Name] = true
		if p.Intensity == 0 {
			continue
		}
		least := 30.0
		if p.Intensity < 60 {
			least = 15
		}
		for _, o := range taken {
			if d := apart(float64(p.Hue), o); d < least {
				t.Errorf("%s (%d°) is %.0f° from the app's colour at %.0f°; keep %.0f° apart", p.Name, p.Hue, d, o, least)
			}
		}
	}
	if accentPresets()[0].Accent != defaultAccent {
		t.Error("the first preset must be the default")
	}
}

// TestHostileInput posts values people (or scripts) might send by accident
// or on purpose. None of them may end in a 500 or store nonsense.
func TestHostileInput(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	pads := itemID(t, a.store, "Rear Brake")
	item := "/items/" + itoa(oil)

	cases := []struct {
		name   string
		path   string
		form   url.Values
		status int
	}{
		{"NaN price", item + "/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "total_price": {"NaN"}}, 422},
		{"Inf price", item + "/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "total_price": {"Inf"}}, 422},
		{"huge price", item + "/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "total_price": {"1e20"}}, 422},
		{"grouped price", item + "/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "total_price": {"1.500"}}, 422},
		{"grouped amount", item + "/movements", url.Values{"kind": {"bought"}, "amount": {"1,500"}, "amount_unit": {"ml"}}, 422},
		{"huge amount", item + "/movements", url.Values{"kind": {"bought"}, "amount": {"99999999999"}}, 422},
		{"forged kind", item + "/movements", url.Values{"kind": {"starting"}, "amount": {"1"}}, 422},
		{"huge item quantity", "/items", url.Values{"name": {"X"}, "unit": {"piece"}, "quantity": {"1"}, "min_quantity": {"9999999999"}}, 422},
		{"huge odometer", "/vehicles", url.Values{"name": {"Big"}, "odometer": {"9999999999"}}, 422},
		{"huge odometer update", "/vehicles/" + itoa(k390) + "/odometer", url.Values{"odometer": {"9999999999"}}, 422},
		{"huge interval", "/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"K"}, "interval_distance": {"99999999999"}}, 422},
		{"huge labour", "/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"S"}, "performed_on": {"2026-10-01"}, "labor_cost": {"1e15"}}, 422},
		{"NaN suggestion", "/shopping/suggestions", url.Values{"item_id": {itoa(pads)}, "qty": {"NaN"}}, 303},
		{"huge suggestion", "/shopping/suggestions", url.Values{"item_id": {itoa(pads)}, "qty": {"1e20"}}, 303},
		{"gone suggestion", "/shopping/suggestions", url.Values{"item_id": {"999999"}, "qty": {"1"}}, 303},
		{"huge shopping qty", "/shopping", url.Values{"item": {"Lube"}, "quantity": {"1e12"}}, 422},
		{"tiny suggestion", "/shopping/suggestions", url.Values{"item_id": {itoa(pads)}, "qty": {"0.0001"}}, 303},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := a.post(c.path, c.form)
			if rec.Code != c.status {
				t.Fatalf("status = %d, want %d\n%s", rec.Code, c.status, truncate(rec.Body.String()))
			}
		})
	}
	list, err := a.store.ListShopping(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Errorf("bad suggestions were stored: %+v", list)
	}
	if it, _ := a.store.GetItem(context.Background(), oil); it.Quantity != 525 {
		t.Errorf("oil quantity = %v, want 525", it.Quantity)
	}

	// A zero quantity falls back to "no quantity" instead of failing.
	expect(t, a.post("/items/"+itoa(pads)+"/shopping", url.Values{"quantity": {"0"}}), http.StatusSeeOther)

	// Quick + on an item that is already at the maximum.
	full := itemAtMax(t, a)
	rec := a.post("/items/"+itoa(full)+"/adjust", url.Values{"dir": {"up"}}, "HX-Request", "true")
	expect(t, rec, http.StatusOK)
	if !strings.Contains(rec.Header().Get("HX-Trigger"), "error") {
		t.Errorf("want an error toast, got %q", rec.Header().Get("HX-Trigger"))
	}
}

func TestSafeBackRejectsOffSiteTargets(t *testing.T) {
	for ref, want := range map[string]string{
		"http://example.com/stock?low=1":         "/stock?low=1",
		"http://example.com/%5Cevil.example":     "/%5Cevil.example", // stays escaped: a path, not a host
		"http://example.com/%09/evil.example":    "/%09/evil.example",
		"http://example.com//evil.example":       "/fallback",
		"http://evil.example/stock":              "/fallback",
		"http://example.com/items/1%2F2?x=a%20b": "/items/1%2F2?x=a%20b",
	} {
		r := httptest.NewRequest(http.MethodPost, "/theme", nil)
		r.Header.Set("Referer", ref)
		if got := safeBack(r, "/fallback"); got != want {
			t.Errorf("safeBack(%q) = %q, want %q", ref, got, want)
		}
	}
}

func TestParseOptInt(t *testing.T) {
	for in, want := range map[string]int{"12 345": 12345, "12\u202f345": 12345, "12,345": 12345, "12.345": 12345, "1_000_000": 1000000, "7500": 7500, "-5": -5,
		"20k": 20000, "20 K": 20000, "7.5k": 7500, "7,5k": 7500, "12.500k": 12500, "0k": 0, "20k.": 20000} {
		got, err := parseOptInt(in)
		if err != nil || *got != want {
			t.Errorf("parseOptInt(%q) = %v, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"1.5", "12,34", "1 2", "abc", "99999999999", "1.2345k", "0.001234k", "k", "20kk", "20k km", "9999999k", "20."} {
		if got, err := parseOptInt(in); err == nil {
			t.Errorf("parseOptInt(%q) = %d, want an error", in, *got)
		}
	}
}

func TestParseOptMoney(t *testing.T) {
	for in, want := range map[string]float64{"12,50": 12.5, "12.5": 12.5, "1500": 1500, "1500,00": 1500, ".5": 0.5, "0,500": 0.5, "1.5000": 1.5, "1.2k": 1200, "1,25 K": 1250, "1.2k.": 1200} {
		got, err := parseOptMoney(in)
		if err != nil || *got != want {
			t.Errorf("parseOptMoney(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	// "1.500" from a shop that groups thousands with a point is not 1.50.
	for _, in := range []string{"1.500", "1,500", "12.000", "1.234,56", "NaN", "1e3", "-5", "k", "2kg"} {
		if got, err := parseOptMoney(in); err == nil {
			t.Errorf("parseOptMoney(%q) = %v, want an error", in, *got)
		}
	}
	if got, err := parseOptMoney("  "); got != nil || err != nil {
		t.Errorf("blank: %v, %v", got, err)
	}
}

func TestOversizedFormIs413(t *testing.T) {
	a := newApp(t)
	rec := a.post("/vehicles", url.Values{"name": {"Big"}, "notes": {strings.Repeat("x", maxFormBytes)}})
	expect(t, rec, http.StatusRequestEntityTooLarge, "too large")
}

func expectNot(t *testing.T, rec *httptest.ResponseRecorder, absent ...string) {
	t.Helper()
	for _, s := range absent {
		if strings.Contains(rec.Body.String(), s) {
			t.Errorf("response should not contain %q", s)
		}
	}
}

func mustID(t *testing.T, path string) int64 {
	t.Helper()
	id, err := strconv.ParseInt(path[strings.LastIndex(path, "/")+1:], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// flashOf decodes the flash message a response sets.
func flashOf(t *testing.T, rec *httptest.ResponseRecorder) Flash {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name != flashCookie || c.MaxAge < 0 {
			continue
		}
		b, err := base64.RawURLEncoding.DecodeString(c.Value)
		var f Flash
		if err == nil {
			err = json.Unmarshal(b, &f)
		}
		if err != nil {
			t.Fatalf("flash cookie %q: %v", c.Value, err)
		}
		return f
	}
	return Flash{}
}

func TestBackSkipsPostOnlyPages(t *testing.T) {
	a := newApp(t)
	a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	item := "/items/" + itoa(pads)
	// A failed form re-renders at /items/{id}/movements; going back there would 404.
	for _, ref := range []string{"http://example.com" + item + "/movements", "http://example.com/items"} {
		rec := a.post(item+"/shopping", nil, "Referer", ref)
		expect(t, rec, http.StatusSeeOther)
		if l := rec.Header().Get("Location"); l != item {
			t.Errorf("from %s: location = %q, want %q", ref, l, item)
		}
		rec = a.post("/theme", url.Values{"theme": {"dark"}}, "Referer", ref)
		if l := rec.Header().Get("Location"); l != "/" {
			t.Errorf("theme from %s: location = %q, want /", ref, l)
		}
	}
	rec := a.post(item+"/shopping", nil, "Referer", "http://example.com/stock?low=1")
	if l := rec.Header().Get("Location"); l != "/stock?low=1" {
		t.Errorf("location = %q, want /stock?low=1", l)
	}
}

func TestFlashesCountRealChanges(t *testing.T) {
	a := newApp(t)
	a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	add := url.Values{"item_id": {itoa(pads)}, "qty": {"2"}}
	if f := flashOf(t, a.post("/shopping/suggestions", add)); f.Message != "Added OEM Rear Brake Pads to the shopping list" {
		t.Errorf("first add: %+v", f)
	}
	if f := flashOf(t, a.post("/shopping/suggestions", add)); f.Kind != "info" || f.Message != "Everything suggested is already on the shopping list" {
		t.Errorf("second add: %+v", f)
	}
}

func TestPolish(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	item := "/items/" + itoa(oil)

	for _, path := range []string{"/stock/export.csv", "/activity/export.csv"} {
		if cc := a.get(path).Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s Cache-Control = %q", path, cc)
		}
	}
	if f := flashOf(t, a.post(item+"/photo/delete", nil)); f.Kind != "info" || f.Message != "There was no photo to remove" {
		t.Errorf("photo delete flash = %+v", f)
	}
	// An item that is gone: a message, not a Not found page.
	gone := a.post("/items/424242/photo/delete", nil)
	expect(t, gone, http.StatusSeeOther)
	if f := flashOf(t, gone); f.Kind != "error" || !strings.Contains(f.Message, "deleted") {
		t.Errorf("photo delete of a gone item: flash = %+v", f)
	}

	expect(t, a.get("/stock"), http.StatusOK, `aria-label="Use 100 ml of Silkolene 15W50 PRO 4 XP"`, `aria-label="Add 1 pcs of OEM Rear Brake Pads (Adjusted)"`)

	// A bad date typed in one tab doesn't show up in the others.
	page := a.post(item+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "occurred_on": {"2062-01-01"}})
	expect(t, page, http.StatusUnprocessableEntity, `id="date-bought" name="occurred_on" value="2062-01-01"`, `id="date-used" name="occurred_on" value="2026-10-29"`)

	rec := a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Top up"}, "performed_on": {"2026-10-29"},
		"part_item": {itoa(oil)}, "part_qty": {"25"}})
	expect(t, a.get(rec.Header().Get("Location")), http.StatusOK, ">Item</th>")
}

// Posts about things that changed meanwhile, say in another tab, end in
// a message where the user was, not an error page.
func TestRacesEndInMessages(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	pads := itemID(t, a.store, "Rear Brake")
	path := "/items/" + itoa(pads)

	// Put on the list after it was archived in another tab.
	if _, err := a.store.ArchiveItem(ctx, pads, cur(t, a.store, store.WhatItem, pads)); err != nil {
		t.Fatal(err)
	}
	rec := a.post(path+"/shopping", nil)
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, rec); f.Kind != "error" || f.Message != "OEM Rear Brake Pads is archived; restore it first." {
		t.Errorf("flash = %+v", f)
	}
	if err := a.store.RestoreItem(ctx, pads, cur(t, a.store, store.WhatItem, pads)); err != nil {
		t.Fatal(err)
	}

	// Bought, ticked off or removed twice.
	entry, _ := a.store.AddShopping(ctx, stock.ShoppingInput{FreeText: "Zip ties"})
	expect(t, a.postV("/shopping/"+itoa(entry)+"/delete", nil), http.StatusSeeOther)
	// Nothing is lost, unless a purchase or a link was to be saved.
	const gone = "That entry is no longer on the shopping list"
	for _, tt := range []struct {
		to   string
		form url.Values
		want Flash
	}{
		{"/delete", nil, Flash{Kind: "info", Message: gone}},
		{"/bought", nil, Flash{Kind: "info", Message: gone}},
		{"/bought", url.Values{"amount": {"1"}}, Flash{Kind: "error", Message: gone + ", so the purchase wasn't saved."}},
		{"/link", url.Values{"item_id": {itoa(pads)}}, Flash{Kind: "error", Message: gone + ", so nothing was linked."}},
	} {
		rec = a.post("/shopping/"+itoa(entry)+tt.to, tt.form)
		expect(t, rec, http.StatusSeeOther)
		if f := flashOf(t, rec); f != tt.want {
			t.Errorf("%s %v: flash = %+v, want %+v", tt.to, tt.form, f, tt.want)
		}
	}

	// A store conflict no handler expects: deleting a service would give
	// back more than the maximum.
	rec = a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Pads"}, "performed_on": {"2026-10-29"},
		"part_item": {itoa(pads)}, "part_qty": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")
	if err := a.store.AddMovement(ctx, stock.MovementInput{ItemID: pads, Kind: stock.MoveAdjusted, Delta: stock.MaxQuantity}); err != nil {
		t.Fatal(err)
	}
	rec = a.postV(svc+"/delete", nil, "Referer", "http://example.com"+svc)
	expect(t, rec, http.StatusSeeOther)
	if l := rec.Header().Get("Location"); l != svc {
		t.Errorf("went to %q, want back to %q", l, svc)
	}
	if f := flashOf(t, rec); f.Kind != "error" || !strings.Contains(f.Message, "would have more than") {
		t.Errorf("flash = %+v", f)
	}
}

// An empty list under a filter or past the last page says so, rather
// than that nothing was ever logged.
func TestEmptyStatesFollowFilters(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	expect(t, a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain"}, "performed_on": {"2026-10-29"}}),
		http.StatusSeeOther)
	expect(t, a.get("/services?page=9"), http.StatusOK, "Nothing on this page", `href="/services"`)
	v1290, err := a.store.GetVehicle(context.Background(), k1290)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, a.get("/services?v="+itoa(k1290)), http.StatusOK, "No services logged for "+v1290.Name+" yet",
		`href="/services/new?vehicle=`+itoa(k1290)+`"`)
	expect(t, a.get("/activity?page=9"), http.StatusOK, "Nothing on this page", `href="/activity"`)
	expect(t, a.get("/activity?kind=adjusted"), http.StatusOK, "Nothing matches<", "Try another type or year, or clear the filters.", "Clear filters")
	expectNot(t, a.get("/activity?kind=adjusted"), "No activity yet")
}

func TestAccessibilityDetails(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	expect(t, a.get("/items/new"), http.StatusOK, `name="total_price" value="" inputmode="decimal" placeholder="e.g. 24.90" data-example-short="e.g. 24.90 or 2*9.50" aria-invalid="false" aria-describedby="price-tip"`)
	// Only the selected tab is in the tab order; the price label names the currency.
	expect(t, a.get("/items/"+itoa(pads)), http.StatusOK, `id="tab-bought" aria-controls="panel-bought" aria-selected="true">`,
		`id="tab-used" aria-controls="panel-used" aria-selected="false" tabindex="-1">`, "Total price (EUR)")
	// A fixed vehicle is carried as a hidden input and has no vehicle picker or label.
	rec := a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-29"}})
	expect(t, rec, http.StatusSeeOther)
	edit := a.get(rec.Header().Get("Location") + "/edit")
	expect(t, edit, http.StatusOK, `<input type="hidden" name="vehicle_id" value="`+itoa(k390)+`" data-name="KTM 390" data-unit="km">`)
	expectNot(t, edit, `for="vehicle_id"`, `id="vehicle_id"`)
	// The item field is marked when it is what's wrong.
	expect(t, a.post("/shopping", url.Values{"item_id": {"999999"}}), http.StatusUnprocessableEntity,
		`<div class="field span-2 has-error">
            <div class="label-row"><label for="item">`, `aria-invalid="true" aria-describedby="item-err item-tip item-status"`)
	// A field's error is tied to it: the field says it is invalid and points
	// at the message, beside its hint; a field without one says it is valid.
	rec = a.post("/items", url.Values{"name": {""}, "unit": {"piece"}, "min_quantity": {"x"}})
	expect(t, rec, http.StatusUnprocessableEntity,
		`required maxlength="200" placeholder="e.g. Oil Filter" autofocus aria-invalid="true" aria-describedby="name-err">`,
		`<p class="field-error" id="name-err">`,
		`aria-invalid="true" aria-describedby="min_quantity-err min-tip">`, `<p class="field-error" id="min_quantity-err">`,
		`id="quantity" name="quantity" value="" inputmode="decimal" placeholder="e.g. 4"`,
		"Fix the fields marked below.")
	expectNot(t, rec, "Please")
	// Required fields say so natively; forms validate on the server only.
	expect(t, a.get("/items/new"), http.StatusOK, `name="name" value="" required`, `novalidate`)
	// A "?" is named after its field, and its hint is a popover it shows on
	// hover or focus (interestfor) and opens on a click.
	expect(t, a.get("/items/new"), http.StatusOK, `aria-label="More about Keep at least" aria-describedby="min-tip" interestfor="min-tip" popovertarget="min-tip" popovertargetaction="show"`,
		`<span class="float" role="tooltip" id="min-tip" popover="hint"><span class="float-box tip-text" data-anchor="--min-tip">`)
	// The keyboard can skip the sidebar; the stock's filters are a search.
	stockPage := a.get("/stock")
	expect(t, stockPage, http.StatusOK, `<a class="skip-link" href="#main">Skip to content</a>`, `<main class="main" id="main" tabindex="-1">`,
		"<search>\n<form id=\"filters\"", `<nav class="tabbar" aria-label="Tabs">`, `<div id="toasts" class="toasts" role="status">`)
	expectNot(t, stockPage, "<aside")
	// A filter that is a link says which one is shown; clicking it again
	// takes it off, as on Stock, and keeps the other filters.
	one := itoa(k390)
	expect(t, a.get("/services?v="+one+"&archived=1"), http.StatusOK, `class="chip chip-toggle active" href="/services?archived=1" aria-current="page"`)
	expect(t, a.get("/shopping?v="+one), http.StatusOK, `class="chip chip-toggle active" href="/shopping" aria-current="page"`)
	expect(t, a.get("/activity?v="+one+"&general=1&kind=bought"), http.StatusOK,
		`class="chip chip-toggle active" href="/activity?general=1&amp;kind=bought" aria-current="page"`, // the vehicle
		`class="chip chip-toggle active" href="/activity?kind=bought&amp;v=`+one+`" aria-current="page"`, // General
		`class="chip chip-toggle active" href="/activity?general=1&amp;v=`+one+`" aria-current="page"`,   // Bought
		"Nothing matches")
	expect(t, a.get("/services"), http.StatusOK, `class="chip chip-toggle active" href="/services" aria-current="page"`, `class="chip chip-toggle" href="/services?v=`+one+`"`)

	// An error is announced at once; one that nothing was done (blue, with
	// its own icon) waits its turn, as a success does.
	k390Page := vehiclePath(k390)
	expect(t, a.post(k390Page+"/odometer", nil), http.StatusUnprocessableEntity,
		`class="flash flash-error" role="alert"><svg class="icon" aria-hidden="true"><use href="#i-triangle-alert"></use></svg><span>Enter the odometer`)
	for path, want := range map[string]string{
		"/trash/999/restore": `class="flash flash-info" role="status"><svg class="icon" aria-hidden="true"><use href="#i-info"></use></svg><span>That was restored or permanently deleted already</span>`,
	} {
		page := httptest.NewRequest(http.MethodGet, "/trash", nil)
		for _, c := range a.post(path, nil).Result().Cookies() {
			page.AddCookie(c)
		}
		expect(t, a.do(page), http.StatusOK, want, `<symbol id="i-info"`)
	}
}

// Nothing was done, and nothing needs doing: neither a tick nor an error.
// The others are in the tests of their flows.
func TestNothingDoneIsInfo(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	pads := itemPath(itemID(t, a.store, "Rear Brake"))
	set := func(amount string) Flash {
		return flashOf(t, a.post(pads+"/movements", url.Values{"kind": {"adjusted"}, "amount": {amount}}))
	}
	if f := set("7"); f.Kind != "success" || !strings.Contains(f.Message, "7 pcs in stock") {
		t.Fatalf("adjusted: %+v", f)
	}
	if f := set("7"); f != (Flash{Kind: "info", Message: "Stock already matches that amount"}) {
		t.Errorf("the amount it has: %+v", f)
	}
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Pads"}, "line_item": {itoa(mustID(t, pads))}, "line_qty": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, a.post(rec.Header().Get("Location")+"/shortfall", nil)); f != (Flash{Kind: "info", Message: "Nothing is missing for this kit"}) {
		t.Errorf("nothing missing: %+v", f)
	}
	// Deleted for good twice.
	undo := flashOf(t, a.postV(rec.Header().Get("Location")+"/delete", nil)).Undo
	purge := "/trash/" + itoa(undo) + "/purge"
	if f := flashOf(t, a.post(purge, nil)); f.Kind != "success" {
		t.Errorf("purged: %+v", f)
	}
	if f := flashOf(t, a.post(purge, nil)); f != (Flash{Kind: "info", Message: "That was restored or permanently deleted already"}) {
		t.Errorf("purged again: %+v", f)
	}
}

// Nothing done is blue for the odometer saved as it was, and for a trash
// another tab emptied already.
func TestUnchangedOdometerAndEmptyTrash(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	flash := func(path string, form url.Values, kind, msg string) {
		t.Helper()
		if f := flashOf(t, a.post(path, form)); f.Kind != kind || f.Message != msg {
			t.Errorf("%s: flash = %+v, want %s %q", path, f, kind, msg)
		}
	}
	odo := "/vehicles/" + itoa(k390) + "/odometer"
	flash(odo, url.Values{"odometer": {"10k"}}, "info", "KTM 390's odometer already reads 10\u202f000 km")
	flash(odo, url.Values{"odometer": {"10001"}}, "success", "Set KTM 390's odometer to 10\u202f001 km")
	flash("/trash/empty", nil, "info", "The trash was already empty")
}

// What was ticked off the shopping list is named after the list in the
// trash, with Undo, apart from a purchase that was deleted: undoing one
// takes stock out, restoring the other puts it in.
func TestTrashTellsTickedOffFromDeleted(t *testing.T) {
	a := newApp(t)
	a.seed()
	ctx := context.Background()
	pads := itemID(t, a.store, "Rear Brake") // 1 pcs
	entry, err := a.store.AddShopping(ctx, stock.ShoppingInput{ItemID: &pads, Quantity: ptr(2.0), Unit: stock.UnitPiece})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, a.postV("/shopping/"+itoa(entry)+"/bought", url.Values{"amount": {"2"}, "amount_unit": {"pcs"}}), http.StatusSeeOther)
	moves, err := a.store.ListMovements(ctx, store.MovementFilter{ItemID: pads, Limit: 1})
	if err != nil || len(moves) != 1 {
		t.Fatalf("movements = %v, %v", moves, err)
	}
	page := a.get("/trash")
	expect(t, page, http.StatusOK, `<span class="title">Shopping list: OEM Rear Brake Pads</span>`, `<span class="meta">Bought `, "</svg> Undo</button>")
	expectNot(t, page, "Restore</button>", "Bought: ")
	action := regexp.MustCompile(`/trash/\d+/restore`).FindString(page.Body.String())
	// Refused, it is the undo that can't be done; used since, there is too
	// little to take back.
	if err := a.store.AddMovement(ctx, stock.MovementInput{ItemID: pads, Kind: stock.MoveUsed, Delta: -2}); err != nil {
		t.Fatal(err)
	}
	if f := flashOf(t, a.post(action, nil)); f.Kind != "error" || f.Message != "Can't undo: only 1 pcs of OEM Rear Brake Pads in stock, and it needs 2 pcs." {
		t.Errorf("undo with too little left: flash = %+v", f)
	}
	expect(t, a.get("/trash"), http.StatusOK, "You can&#39;t undo the purchase after that.")
	if err := a.store.AddMovement(ctx, stock.MovementInput{ItemID: pads, Kind: stock.MoveAdjusted, Delta: 2}); err != nil {
		t.Fatal(err)
	}
	if f := flashOf(t, a.post(action, nil)); f.Message != "Undid buying OEM Rear Brake Pads. It's back on the shopping list." {
		t.Errorf("undo: flash = %+v", f)
	}
	expect(t, a.get(itemPath(pads)), http.StatusOK, `id="item-qty">1 pcs</div>`)

	rec := a.post(itemPath(pads)+"/movements", url.Values{"kind": {"bought"}, "amount": {"3"}, "amount_unit": {"pcs"}, "occurred_on": {"2026-10-28"}})
	expect(t, rec, http.StatusSeeOther)
	if moves, err = a.store.ListMovements(ctx, store.MovementFilter{ItemID: pads, Kind: stock.MoveBought, Limit: 1}); err != nil || len(moves) != 1 {
		t.Fatalf("movements = %v, %v", moves, err)
	}
	expect(t, a.postV("/movements/"+itoa(moves[0].ID)+"/delete", nil), http.StatusSeeOther)
	page = a.get("/trash")
	expect(t, page, http.StatusOK, `<span class="title">Bought: OEM Rear Brake Pads (&#43;3 pcs, 28 Oct 2026)</span>`, `<span class="meta">Deleted `, "</svg> Restore</button>")
}

// A part several kits need says so once, in a suggestion and in the note
// saved with the entry, whichever button added it.
func TestShortForSeveralKitsIsSaidOnce(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	pads := itemID(t, a.store, "Rear Brake") // 1 pcs
	var kits []string
	for i, name := range []string{"Brakes", "Pads and Discs", "Track Day"} {
		rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {name}, "line_item": {itoa(pads)}, "line_qty": {itoa(int64(i + 2))}})
		expect(t, rec, http.StatusSeeOther)
		kits = append(kits, rec.Header().Get("Location"))
	}
	const all = "Short for the Brakes, Pads and Discs and Track Day kits"
	expect(t, a.get("/shopping"), http.StatusOK, `<span class="meta">`+all+`</span>`)
	// From the kits' own pages, one after the other, each needing more.
	for i, want := range []string{"Short for the Brakes kit", "Short for the Brakes and Pads and Discs kits", all} {
		expect(t, a.post(kits[i]+"/shortfall", nil), http.StatusSeeOther)
		list, err := a.store.ListShopping(context.Background())
		if err != nil || len(list) != 1 || list[0].Note != want {
			t.Fatalf("after %s: %+v, %v; want the note %q", kits[i], list, err, want)
		}
	}
}

// Stock says what it shows: one item matches, List isn't grouped, and an
// item with none left is worth nothing to mention.
func TestStockPageWords(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	expect(t, a.get("/stock?q=pads"), http.StatusOK, `</svg> <span>All stock <span class="muted small">· 1 item matches</span></span></h2>`, "<span>Only what matches your filters.</span>")
	expect(t, a.get("/stock?q=filter"), http.StatusOK, "· 2 items match</span></span></h2>")
	expect(t, a.get("/stock"), http.StatusOK, "<span>Everything on the shelf, grouped by vehicle.</span>")
	for query, line := range map[string]string{
		"?v=" + itoa(k390):                                 "Everything that fits it.",
		"?general=1&v=" + itoa(k390):                       "Everything that fits it, and General.",
		"?v=" + itoa(k390) + "&v=" + itoa(k1290):           "What fits any of the vehicles chosen.",
		"?match=all&v=" + itoa(k390) + "&v=" + itoa(k1290): "What fits all of the vehicles chosen.",
		"?general=1&v=" + itoa(k390) + "&v=" + itoa(k1290): "What fits any of the vehicles chosen, and General.",
		"?low=1&v=" + itoa(k390):                           "Only what matches your filters.",
		"?general=1":                                       "Everything that fits no vehicle.",
	} {
		expect(t, a.get("/stock"+query), http.StatusOK, "<span>"+line+"</span>")
	}
	expect(t, a.getWorking("/stock?v="+itoa(k390)+"&general=1", itoa(k390)), http.StatusOK, "<span>What fits the vehicle you work on, and General.</span>")
	expect(t, a.getList("/stock"), http.StatusOK, "<span>Everything on the shelf.</span>", "· 6 items</span></span></h2>")

	pads := itemID(t, a.store, "Rear Brake")
	page := itemPath(pads)
	expect(t, a.post(page+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"pcs"}, "total_price": {"20"}}), http.StatusSeeOther)
	expect(t, a.get(page), http.StatusOK, "worth about 40.00 EUR", "<span>2 changes</span>")
	expect(t, a.post(page+"/movements", url.Values{"kind": {"used"}, "amount": {"2"}, "amount_unit": {"pcs"}}), http.StatusSeeOther)
	expectNot(t, a.get(page), "worth about")

	// An item's cards count what they are, with an icon of their own, and
	// General has its dot on a chip too.
	rec := a.post("/items", url.Values{"name": {"Rags"}, "unit": {"piece"}, "quantity": {"1"}, "sku_code": {"RG-1", "RG-2"},
		"sku_kind": {"manufacturer", "manufacturer"}, "sku_brand": {"", ""}, "sku_pack": {"", ""}, "sku_pack_unit": {"", ""}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.get(rec.Header().Get("Location")), http.StatusOK, `#i-barcode"></use></svg> SKUs</h2><span class="meta">2 units</span>`,
		`#i-sliders-horizontal"></use></svg> Adjust</button>`, `<span class="chip"><span class="dot"></span>General</span>`, "<span>1 change</span>")
	expect(t, a.get("/stock"), http.StatusOK, `<span class="dot"></span>General</label>`)
}

// A service's page names its kit once: the kind is in the title, or beside
// the kit when the title typed leaves it out.
func TestServicePageNamesTheKindOnce(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil Service"}, "interval_months": {"12"}, "between": {"halfway"}})
	expect(t, rec, http.StatusSeeOther)
	kit := itoa(mustID(t, rec.Header().Get("Location")))
	for _, tt := range []struct{ tier, title, badge string }{
		{"full", "Oil Service", "Oil Service"},
		{"halfway", "Oil Service (Halfway)", "Oil Service"},
		{"halfway", "Before the season", "Oil Service (Halfway)"},
	} {
		rec := a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "kit_id": {kit}, "kit_tier": {tt.tier}, "title": {tt.title},
			"performed_on": {"2026-10-20"}, "odometer": {"10000"}})
		expect(t, rec, http.StatusSeeOther)
		// The form's names for its fields, on the page too.
		expect(t, a.get(rec.Header().Get("Location")), http.StatusOK, "</svg> "+tt.badge+"</a>", "<dt>Done on</dt>", "<dt>Labour cost</dt>")
	}
	// The kind's word in the kit's own name doesn't say which kind it was.
	of := func(title string) string {
		return stock.ServiceRecord{KitName: "Annual inspection", KitTier: stock.TierInspection, Title: title}.KitLabel()
	}
	if got, want := of("Annual inspection"), "Annual inspection (Inspection)"; got != want {
		t.Errorf("KitLabel = %q, want %q", got, want)
	}
	if got, want := of("Annual inspection (Inspection)"), "Annual inspection"; got != want {
		t.Errorf("KitLabel = %q, want %q", got, want)
	}
}

func TestKitHalfwayWebFlow(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) })
	_, k1290 := a.seed()
	hiflo := itemID(t, a.store, "Hiflofiltro")
	oring := itemID(t, a.store, "O-Ring")
	oil := itemID(t, a.store, "10W50")

	// Top up oil so we have enough for multiple services.
	if err := a.store.AddMovement(context.Background(), stock.MovementInput{ItemID: oil, Kind: stock.MoveAdjusted, Delta: 10000}); err != nil {
		t.Fatal(err)
	}

	// The 1290 is under warranty: the full service keeps its own deadline.
	if _, err := a.pool.Exec(context.Background(), `UPDATE vehicles SET warranty_ends_on = '2028-03-01' WHERE id = $1`, k1290); err != nil {
		t.Fatal(err)
	}

	// Create a kit with Full (4000 km / 12 months) and 1 halfway service (every 2000 km, at the 12 months).
	rec := a.post("/kits", url.Values{
		"vehicle_id":        {itoa(k1290)},
		"name":              {"Oil service"},
		"interval_distance": {"4000"},
		"interval_months":   {"12"},
		"line_item":         {itoa(oil)},
		"line_qty":          {"3.6 L"},
		"between":           {"halfway"},
		"halfway_line_item": {itoa(hiflo), itoa(oring), itoa(oil)},
		"halfway_line_qty":  {"1", "2", "3.6 L"},
	})
	expect(t, rec, http.StatusSeeOther)
	kitPath := rec.Header().Get("Location")
	kitID := strings.TrimPrefix(kitPath, "/kits/")

	// The edit page has its 1 halfway service chosen; a new kit has none.
	expect(t, a.get(kitPath+"/edit"), http.StatusOK, `name="between" value="halfway" autocomplete="off" checked`, "Between full services")
	expect(t, a.get("/kits/new"), http.StatusOK, `name="between" value="" autocomplete="off" checked`)

	// The kit page has a row for each schedule and shows both Full parts and Halfway parts with package icon.
	expect(t, a.get(kitPath), http.StatusOK,
		`<h2><svg class="icon" aria-hidden="true"><use href="#i-package"></use></svg> Full parts</h2>`,
		`<h2><svg class="icon" aria-hidden="true"><use href="#i-package"></use></svg> Halfway parts</h2>`,
		// Each part's stock against what the kit needs is a <meter>.
		`<meter class="meter" min="0" max="3600" value="`,
	)

	kitSays(t, a.get(kitPath), "| Full (next) 1 year 4 000 km Not done yet", "| Halfway 1 year 2 000 km Not done yet —")

	// New service from kit pre-selects Full schedule and pre-fills Full parts.
	expect(t, a.get("/services/new?kit="+kitID), http.StatusOK,
		`<span class="badge badge-muted"><svg class="icon" aria-hidden="true"><use href="#i-list-checks"></use></svg> Oil service</span>`,
		`<input type="hidden" name="vehicle_id" value="`+itoa(k1290)+`" data-name="KTM 1290" data-unit="km">`,
		`name="kit_tier" value="full" autocomplete="off" data-kit-tier="full" data-kit-title="Oil service" checked`,
		`id="title" name="title" value="Oil service"`,
		`id="kit-full-parts"`, `id="kit-halfway-parts"`)

	// Log the Full service at 10,000 km on 2026-01-10.
	rec = a.post("/services", url.Values{
		"vehicle_id":   {itoa(k1290)},
		"kit_id":       {kitID},
		"kit_name":     {"Oil service"},
		"kit_tier":     {"full"},
		"title":        {"Oil service"},
		"performed_on": {"2026-01-10"},
		"odometer":     {"10000"},
		"part_item":    {itoa(oil)},
		"part_qty":     {"3.6 L"},
	})
	expect(t, rec, http.StatusSeeOther)

	// Now the kit page automatically advances to the halfway service (due at 12,000 km) and still shows Full due (14,000 km or 10 Jan 2027).
	kitNext(t, a.get(kitPath), "Halfway", "10 Jan 2027 12 000 km")
	kitSays(t, a.get(kitPath), "| Full 1 year 4 000 km 10 Jan 2026 10 000 km 10 Jan 2027 14 000 km")

	// New service from kit now pre-selects Halfway and pre-fills Halfway parts & title.
	expect(t, a.get("/services/new?kit="+kitID), http.StatusOK,
		`name="kit_tier" value="halfway" autocomplete="off" data-kit-tier="halfway" data-kit-title="Oil service (Halfway)" checked`,
		`id="title" name="title" value="Oil service (Halfway)"`)

	// Log the Halfway service at 12,000 km on 2026-06-10.
	rec = a.post("/services", url.Values{
		"vehicle_id":   {itoa(k1290)},
		"kit_id":       {kitID},
		"kit_name":     {"Oil service"},
		"kit_tier":     {"halfway"},
		"title":        {"Oil service (Halfway)"},
		"performed_on": {"2026-06-10"},
		"odometer":     {"12000"},
		"part_item":    {itoa(hiflo), itoa(oring), itoa(oil)},
		"part_qty":     {"1", "2", "3.6 L"},
	})
	expect(t, rec, http.StatusSeeOther)
	halfwaySvcPath := rec.Header().Get("Location")

	// Service page badges it as Halfway.
	expect(t, a.get(halfwaySvcPath), http.StatusOK, `</svg> Oil service</a>`)

	// The kit page now switches back to the full service, due at 14,000 km or 10 Jan 2027, from the last full service.
	// (Done on time, the halfway service would give the same without the warranty: see
	// TestWarrantyDecidesKitSchedule for one that moves it.)
	kitNext(t, a.get(kitPath), "Full", "10 Jan 2027 14 000 km")
	kitSays(t, a.get(kitPath), "| Halfway 1 year 2 000 km 10 Jun 2026 12 000 km —")
}

// Stock's heading says what the list under it holds, as a vehicle's page
// does, and the count says "match" only when more than the vehicles narrows
// it.
func TestStockHeading(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	one, two := itoa(k390), itoa(k1290)
	third, err := a.store.CreateVehicle(context.Background(), anchored(stock.VehicleInput{Name: "Moped", Kind: stock.KindMotorcycle, Color: "#336699"}))
	if err != nil {
		t.Fatal(err)
	}
	heading := regexp.MustCompile(`(?s)<h2><svg.*?</svg> <span>([^<]*) <span class="muted small">([^<]*)</span></span></h2>`)
	for query, want := range map[string]string{
		"":                                       "All stock · 6 items",
		"?general=1":                             "General stock · 0 items",
		"?v=" + one:                              "Stock for KTM 390 · ",
		"?v=" + one + "&general=1":               "Stock for KTM 390 and General · ",
		"?v=" + one + "&v=" + two:                "Stock for KTM 390 and KTM 1290 · ",
		"?v=" + one + "&v=" + two + "&general=1": "Stock for KTM 390, KTM 1290 and General · ",
		"?v=" + one + "&v=" + two + "&v=" + itoa(third): "Stock for 3 vehicles · ",
		"?q=filter": "All stock · 2 items match",
	} {
		rec := a.get("/stock" + query)
		m := heading.FindStringSubmatch(rec.Body.String())
		if m == nil {
			t.Errorf("%q: no heading", query)
			continue
		}
		got := m[1] + " " + m[2]
		if !strings.HasPrefix(got, want) || strings.Contains(got, "match") != strings.Contains(query, "q=") {
			t.Errorf("%q: %q, want %q", query, got, want)
		}
		// Its sections are under it, as on a vehicle's page.
		if body := rec.Body.String(); strings.Contains(body, `<div class="section-head">`) && !strings.Contains(body, "<h3 id=") {
			t.Errorf("%q: the sections' headings aren't under it", query)
		}
	}
	// The vehicle's page says the same of the same items.
	vehicle := heading.FindStringSubmatch(a.get(vehiclePath(k390)).Body.String())
	page := heading.FindStringSubmatch(a.get("/stock?v=" + one).Body.String())
	if vehicle == nil || page == nil || vehicle[1]+vehicle[2] != page[1]+page[2] {
		t.Errorf("the vehicle's page %q, Stock %q", vehicle, page)
	}
}

// Without a kit, the dashboard, Services and a vehicle's page say so in the
// same words.
func TestNoKitsYetIsSaidOneWay(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	const what = "A kit lists the parts of a recurring job (oil service, brake pads…). It shows what you have and what is missing, and can remind you when the job is due."
	for _, page := range []string{"/", "/services", vehiclePath(k390)} {
		expect(t, a.get(page), http.StatusOK, "No kits yet", what)
	}
}

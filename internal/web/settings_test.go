package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// keepSettings puts back the settings in use when the test ends: a save on
// the Settings page puts its own in use (stock.Use).
func keepSettings(t *testing.T) {
	t.Helper()
	old := stock.Current()
	t.Cleanup(func() { stock.Use(old) })
}

// settingsForm is the Settings page's form holding set, as its fields
// name them.
func settingsForm(set stock.Settings) url.Values {
	f := url.Values{}
	for name, v := range settingValues(set) {
		f.Set(name, v)
	}
	return f
}

// saveSettings opens the Settings page, as another tab would, and saves
// the defaults as edit changes them.
func saveSettings(t *testing.T, a *testApp, edit func(*stock.Settings)) {
	t.Helper()
	set := stock.DefaultSettings()
	edit(&set)
	rec := submit(a, "/settings", openForm(t, a, "/settings", "/settings"), settingsForm(set))
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, rec); f.Kind == "error" || rec.Header().Get("Location") != "/settings" {
		t.Fatalf("saving the settings: %+v, to %s", f, rec.Header().Get("Location"))
	}
}

// settingsVersion is the settings row's version as the test starts: the
// migrations bump it when they change a default the row still holds.
func settingsVersion(t *testing.T, a *testApp) int {
	t.Helper()
	got, err := a.store.GetSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got.Version
}

// Every column of the settings table is a field of the Settings page, in
// the table's order, with its "?" and its default for the changed marker:
// a setting added without its field (AGENTS.md, "Preferences and
// thresholds live in settings") fails here.
func TestSettingsComplete(t *testing.T) {
	var names []string
	for _, sec := range settingSections {
		names = append(names, sec.Names...)
	}
	if !slices.Equal(names, store.SettingsColumns) {
		t.Errorf("the page's fields =\n%q\nwant the table's columns, in order\n%q", names, store.SettingsColumns)
	}
	if len(settingDefs) != len(store.SettingsColumns) {
		t.Errorf("%d setting fields, want one a column (%d)", len(settingDefs), len(store.SettingsColumns))
	}
	a := newApp(t)
	rec := a.get("/settings")
	expect(t, rec, http.StatusOK, "<h1>Settings</h1>", "Every setting is at its default", "Save settings")
	body := rec.Body.String()
	for _, d := range settingDefs {
		field := regexp.MustCompile(`(?s)<div class="field[^"]*" data-setting data-kind="` + string(d.Kind) +
			`" data-default="[^"]*">.*?name="` + d.Name + `"`).FindString(body)
		if field == "" {
			t.Errorf("%s: no field with its kind and default", d.Name)
			continue
		}
		if !strings.Contains(field, `id="`+d.Name+`-tip"`) || d.Tip == "" || !strings.HasSuffix(d.Tip, ".") {
			t.Errorf("%s: no \"?\", or its text isn't a sentence", d.Name)
		}
	}
	// At the defaults: nothing marked, and Reset all hidden. It asks
	// nothing: it only fills the boxes (app.js), for Save settings.
	expect(t, rec, http.StatusOK, `<button class="btn" type="button" data-reset-all hidden>`)
	expectNot(t, rec, `class="field changed`, ` changed" data-setting`, `show-modal`)
	if strings.Count(body, `data-changed-count hidden`) != len(settingSections)-1 {
		t.Errorf("section counts not all hidden")
	}
}

// The gear beside Appearance leads to Settings, and the main menu doesn't.
func TestSettingsInTheShell(t *testing.T) {
	a := newApp(t)
	expect(t, a.get("/"), http.StatusOK, `<a class="icon-btn appearance-btn" href="/settings" interestfor="hint-`, `aria-label="Settings" aria-keyshortcuts=",">`,
		`">Settings<span class="kbd">,</span></span>`)
	rec := a.get("/settings")
	expect(t, rec, http.StatusOK, `aria-label="Settings" aria-keyshortcuts="," aria-current="page"`,
		`popovertarget="more" class="current" aria-current="page"`)
	expectNot(t, rec, `<nav class="nav" aria-label="Main">`+"\n"+`      <a href="/settings"`)
}

// Saved settings show on every page at once; the Settings page marks what
// differs from its default, with the default on its ↺, and shows Reset
// all; the defaults saved (what Reset all and Save settings do) put them
// all back.
func TestSaveSettings(t *testing.T) {
	keepSettings(t)
	a := newApp(t)
	v := settingsVersion(t, a)
	saveSettings(t, a, func(s *stock.Settings) {
		s.Currency, s.NumberFormat, s.DateFormat = "LEI", stock.NumberDotComma, "02.01.2006"
		s.SKUSearchPrefix = "site:ro"
		s.Categories = []string{"Lubricants", "Fasteners"}
	})
	if got := stock.Current(); got.Currency != "LEI" || got.Version != v+1 {
		t.Errorf("in use: %+v", got)
	}

	rec := a.get("/settings")
	expect(t, rec, http.StatusOK, `value="LEI"`, `">Reset to EUR</span>`, `">Reset to none</span>`, `">Reset to 30 days</span>`,
		`">Reset to the 15 built-in categories</span>`, `">Reset to 1`+" "+`500.50</span>`,
		"5 settings differ from their defaults", `data-changed-count>2 changed</span>`,
		`<option value="dot_comma" selected>1.500,50</option>`, `<option value="space_dot">1`+" "+`500.50 (default)</option>`,
		`<button class="btn" type="button" data-reset-all>`, `<input type="hidden" name="version" value="`+itoa(int64(v+1))+`">`)
	if n := strings.Count(rec.Body.String(), ` changed" data-setting`); n != 5 {
		t.Errorf("%d fields marked changed, want 5", n)
	}

	// An item with a part number and a purchase.
	rec = a.post("/items", url.Values{"name": {"Chain lube"}, "unit": {"piece"}, "quantity": {"0"},
		"sku_code": {"CL1"}, "sku_kind": {"manufacturer"}, "sku_brand": {""}, "sku_pack": {""}, "sku_pack_unit": {"pcs"}})
	expect(t, rec, http.StatusSeeOther)
	item := rec.Header().Get("Location")
	expect(t, a.post(item+"/movements", url.Values{"kind": {"bought"}, "amount": {"1500"}, "total_price": {"2469"},
		"occurred_on": {"2026-10-20"}}), http.StatusSeeOther)
	expect(t, a.get(item), http.StatusOK, "<dt>Last price</dt><dd>1,65 <span class=\"nowrap\">LEI / piece</span></dd>", "20.10.2026", "1.500 pcs", "q=CL1&#43;site%3Aro")
	expect(t, a.get("/items/new"), http.StatusOK, `<option value="Lubricants">`)
	expectNot(t, a.get("/items/new"), `<option value="Filters">`)

	// Reset all, then Save settings: the defaults' boxes saved.
	saveSettings(t, a, func(*stock.Settings) {})
	got := stock.Current()
	want := stock.DefaultSettings()
	want.Version = v + 2
	if !reflect.DeepEqual(got, want) {
		t.Errorf("after Reset all: %+v", got)
	}
	expect(t, a.get("/settings"), http.StatusOK, "Every setting is at its default")
}

// A form with mistakes comes back with what was typed and the errors under
// the boxes; a stale one says so; a repeat says it was saved already.
func TestSettingsFormErrors(t *testing.T) {
	keepSettings(t)
	a := newApp(t)
	v := settingsVersion(t, a)
	form := settingsForm(stock.DefaultSettings())
	form.Set("sku_search_url", "https://www.google.com/search")
	form.Set("activity_page_size", "lots")
	form.Set("currency", "Romanian lei")
	rec := submit(a, "/settings", itoa(int64(v)), form)
	expect(t, rec, http.StatusUnprocessableEntity, "Mark where the part number goes with {q}", "Enter a whole number",
		"At most 10 characters", `value="https://www.google.com/search"`, `value="lots"`, `value="Romanian lei"`,
		`id="sku_search_url-err"`)
	if stock.Current().Currency != "EUR" {
		t.Error("a refused form changed the settings in use")
	}

	// Stale: saved in another tab since this one was opened.
	opened := openForm(t, a, "/settings", "/settings")
	saveSettings(t, a, func(s *stock.Settings) { s.Currency = "LEI" })
	form = settingsForm(stock.DefaultSettings())
	form.Set("currency", "USD")
	rec = submit(a, "/settings", opened, form)
	expect(t, rec, http.StatusUnprocessableEntity, "The settings were changed since you opened them", `value="USD"`)
	if stock.Current().Currency != "LEI" {
		t.Error("a stale form changed the settings")
	}

	// The same form twice: saved once.
	key := formKey(t, a, "/settings", "/settings")
	form.Set("currency", "RON")
	first := a.post("/settings", with(form, key, itoa(int64(v+1))))
	expect(t, first, http.StatusSeeOther)
	again := a.post("/settings", with(form, key, itoa(int64(v+1))))
	expect(t, again, http.StatusSeeOther)
	if f := flashOf(t, again); !strings.Contains(f.Message, "saved already") {
		t.Errorf("a repeat: %+v, want saved already", f)
	}
	if got := stock.Current().Version; got != v+2 {
		t.Errorf("version %d after a repeat, want %d", got, v+2)
	}
	// Without a key: refused.
	form.Set("form_key", "")
	expect(t, submit(a, "/settings", itoa(int64(v+2)), form), http.StatusUnprocessableEntity)
}

// The grace settings decide the warranty over HTTP: a break-in at 1 150 km
// is on time with a 20% grace, and loses the warranty at 10%.
func TestGraceSettingOverHTTP(t *testing.T) {
	keepSettings(t)
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"Falcon"}, "kind": {"motorcycle"}, "color": {"#d65151"}, "odometer": {"3000"},
		"purchased_on": {"2026-01-01"}, "odometer_at_purchase": {"0"}, "has_warranty": {"1"}, "warranty_ends_on": {"2029-12-31"}})
	expect(t, rec, http.StatusSeeOther)
	path := rec.Header().Get("Location")
	id := itoa(mustID(t, path))
	rec = a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Oil Service"}, "interval_distance": {"10000"}, "interval_months": {"12"},
		"break_in_at": {"1000"}, "warranty_required": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	kitID := itoa(mustID(t, rec.Header().Get("Location")))
	service := url.Values{"vehicle_id": {id}, "kit_id": {kitID}, "kit_tier": {"break_in"}, "title": {"Oil Service (Break-in)"},
		"performed_on": {"2026-03-01"}, "odometer": {"1150"}}
	expect(t, a.post("/services", service), http.StatusUnprocessableEntity, "150 km overdue: log it as Full")

	saveSettings(t, a, func(s *stock.Settings) { s.GracePercent = 20 })
	expect(t, a.post("/services", service), http.StatusSeeOther)
	expect(t, a.get(path), http.StatusOK, "Under warranty")

	saveSettings(t, a, func(s *stock.Settings) {})
	expect(t, a.get(path), http.StatusOK, "Warranty lost", "Was due by 1\u202f000 km")
}

// The Settings form posted twice at once saves once: the second waits for
// the first's claim of the key, then says saved already. After a failed
// save the same key saves.
func TestSettingsFormKeys(t *testing.T) {
	keepSettings(t)
	a := newApp(t)
	ctx := context.Background()
	v := settingsVersion(t, a)
	key := formKey(t, a, "/settings", "/settings")
	form := settingsForm(stock.DefaultSettings())
	form.Set("currency", "LEI")
	form = with(form, key, itoa(int64(v)))

	// Hold the settings row, which a save locks after claiming the key.
	tx, err := a.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM settings WHERE id = 1 FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	var held string
	if err := tx.QueryRow(ctx, `SELECT transactionid::text FROM pg_locks WHERE pid = pg_backend_pid() AND locktype = 'transactionid'`).
		Scan(&held); err != nil {
		t.Fatal(err)
	}
	recs := make([]*httptest.ResponseRecorder, 2)
	var wg sync.WaitGroup
	send := func(i int) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			recs[i] = a.post("/settings", form)
		}()
	}
	send(0)
	first := a.waiter(t, held)
	send(1)
	a.waiting(t, 2, "settings", held, first)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	expect(t, recs[0], http.StatusSeeOther)
	if f := flashOf(t, recs[0]); f.Message != "Saved settings" {
		t.Errorf("first flash = %+v", f)
	}
	expectSavedAlready(t, recs[1], "/settings")
	if got, _ := a.store.GetSettings(ctx); got.Version != v+1 || got.Currency != "LEI" {
		t.Errorf("row = version %d, %s; want saved once", got.Version, got.Currency)
	}

	// A failed save keeps its key; fixed, the same key saves.
	key = formKey(t, a, "/settings", "/settings")
	bad := settingsForm(stock.DefaultSettings())
	bad.Set("dashboard_recent", "0")
	rec := a.post("/settings", with(bad, key, itoa(int64(v+1))))
	expect(t, rec, http.StatusUnprocessableEntity, "Enter a number from 1 to 50", key)
	bad.Set("dashboard_recent", "12")
	expect(t, a.post("/settings", with(bad, key, itoa(int64(v+1)))), http.StatusSeeOther)
	if got := stock.Current(); got.DashboardRecent != 12 || got.Version != v+2 {
		t.Errorf("in use: %+v", got)
	}
}

// "Days ago" counts up to and with its setting: today and yesterday as
// words, then "N days ago", then the date; 0 always the date.
func TestDaysAgo(t *testing.T) {
	now := time.Date(2026, 11, 27, 15, 0, 0, 0, time.UTC)
	ago := func(d int) string { return relativeDate(now.AddDate(0, 0, -d), now) }
	tests := []struct {
		limit int
		want  map[int]string
	}{
		{30, map[int]string{0: "today", 1: "yesterday", 2: "2 days ago", 30: "30 days ago", 31: "27 Oct 2026", -1: "28 Nov 2026"}},
		{5, map[int]string{4: "4 days ago", 5: "5 days ago", 6: "21 Nov 2026"}},
		{1, map[int]string{0: "today", 1: "yesterday", 2: "25 Nov 2026"}},
		{0, map[int]string{0: "27 Nov 2026", 1: "26 Nov 2026"}},
	}
	for _, tt := range tests {
		useSettings(t, func(s *stock.Settings) { s.DaysAgo = tt.limit })
		for d, want := range tt.want {
			if got := ago(d); got != want {
				t.Errorf("DaysAgo %d, %d days back: %q, want %q", tt.limit, d, got, want)
			}
		}
	}
}

// How long a time reads in months is a setting (stock.FormatMonths): saved
// over HTTP, the kit's page, its lists and the kit form's inspection steps
// follow it, while the form keeps the months typed. Without a warranty its
// halfway and full services take turns, so a full one comes every two years.
func TestMonthsUpTo(t *testing.T) {
	a := newApp(t) // today 29 Oct 2026
	keepSettings(t)
	a.seed()
	k390 := itoa(a.vehicle(t, "KTM 390"))
	add := func(name, distance, months, between string) string {
		rec := a.post("/kits", url.Values{"vehicle_id": {k390}, "name": {name}, "interval_months": {months}, "interval_distance": {distance},
			"between": {between}, "inspections": {"1"}})
		expect(t, rec, http.StatusSeeOther)
		kit := rec.Header().Get("Location")
		expect(t, a.post("/services", url.Values{"vehicle_id": {k390}, "kit_id": {itoa(mustID(t, kit))}, "kit_tier": {"full"},
			"title": {name}, "performed_on": {"2026-10-29"}, "odometer": {"10000"}}), http.StatusSeeOther)
		return kit
	}
	oil, belt := add("Oil Service", "20000", "18", "halfway"), add("Belt", "20000", "36", "inspections")
	fluid := add("Brake Fluid", "", "18", "")
	for _, tt := range []struct {
		upTo int
		half string
	}{
		{23, "18 months"},
		{12, "1.5 years"},
	} {
		saveSettings(t, a, func(s *stock.Settings) { s.MonthsUpTo = tt.upTo })
		kitSays(t, a.get(oil), "| Full 3 years 20 000 km", "| Halfway (next) "+tt.half+" 10 000 km", tt.half+" to go")
		kitSays(t, a.get(belt), "| Full 3 years", "| Inspection (next) 1 between fulls "+tt.half)
		if row := kitRow(t, a.get("/vehicles/"+k390), fluid); !strings.Contains(row, "Due in "+tt.half) {
			t.Errorf("up to %d: the vehicle's row %q, want in %s", tt.upTo, row, tt.half)
		}
		expect(t, a.get(belt+"/edit"), http.StatusOK, `data-months-up-to="`+itoa(int64(tt.upTo))+`"`, `<span class="step-time">`+tt.half+`</span>`,
			`name="interval_months" value="36"`)
	}
	expect(t, a.get("/settings"), http.StatusOK, `name="months_up_to" value="12"`, "23 months")
}

// The quick + and − steps are settings, one for each base unit: saved over
// HTTP, a stock row's buttons say and do the new step, US items theirs.
func TestQuickStepSettings(t *testing.T) {
	keepSettings(t)
	a := newApp(t)
	rec := a.post("/items", url.Values{"name": {"Motor oil"}, "unit": {"ml"}, "quantity": {"5"}, "quantity_unit": {"qt"}})
	expect(t, rec, http.StatusSeeOther)
	oil := rec.Header().Get("Location")
	rec = a.post("/items", url.Values{"name": {"Fork oil"}, "unit": {"ml"}, "quantity": {"1"}, "quantity_unit": {"l"}})
	expect(t, rec, http.StatusSeeOther)
	fork := rec.Header().Get("Location")
	qty := func(path string) float64 {
		it, err := a.store.GetItem(context.Background(), mustID(t, path))
		if err != nil {
			t.Fatal(err)
		}
		return it.Quantity
	}

	// The defaults: 8 fl oz (a quarter of a qt) and 100 ml.
	expect(t, a.get("/stock"), http.StatusOK, `">Use 8 fl oz</span>`, `">Use 100 ml</span>`)
	expect(t, a.post(oil+"/adjust", url.Values{"dir": {"down"}}), http.StatusSeeOther)
	if q := qty(oil); q != 152 {
		t.Errorf("after −: %v fl oz, want 152", q)
	}

	saveSettings(t, a, func(s *stock.Settings) { s.StepFlOz = 16; s.StepML = 250 })
	expect(t, a.get("/stock"), http.StatusOK, `">Use 16 fl oz</span>`, `">Use 250 ml</span>`)
	expect(t, a.post(oil+"/adjust", url.Values{"dir": {"up"}}), http.StatusSeeOther)
	if q := qty(oil); q != 168 {
		t.Errorf("after + of 16: %v fl oz, want 168", q)
	}
	expect(t, a.post(fork+"/adjust", url.Values{"dir": {"down"}}), http.StatusSeeOther)
	if q := qty(fork); q != 750 {
		t.Errorf("after − of 250: %v ml, want 750", q)
	}
	// Out of range is refused at its field.
	form := settingsForm(stock.Current())
	form.Set("quick_step_fl_oz", "0")
	expect(t, submit(a, "/settings", openForm(t, a, "/settings", "/settings"), form), http.StatusUnprocessableEntity,
		`id="quick_step_fl_oz-err"`, "Enter a number from 1 to 1")
}

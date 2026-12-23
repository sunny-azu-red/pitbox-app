package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

var (
	anyTag  = regexp.MustCompile(`<[^>]*>`)
	anyRing = regexp.MustCompile(`role="img" aria-label="([^"]*)"`)
)

// wordsOf is a piece of a page as read: its text, a circle's or a disc's
// label where it is, with single spaces.
func wordsOf(s string) string {
	s = anyRing.ReplaceAllString(s, `>[$1]<`)
	return strings.Join(strings.Fields(html.UnescapeString(anyTag.ReplaceAllString(s, " "))), " ")
}

// part is the piece of the page from open to the next end, or "".
func part(rec *httptest.ResponseRecorder, open, end string) string {
	_, s, ok := strings.Cut(rec.Body.String(), open)
	if !ok {
		return ""
	}
	s, _, _ = strings.Cut(s, end)
	return open + s
}

// kitSays checks what a kit's page says is next (its top card, then the
// schedule's rows) in words: "Halfway in 2 000 km".
func kitSays(t *testing.T, rec *httptest.ResponseRecorder, want ...string) {
	t.Helper()
	expect(t, rec, http.StatusOK)
	says := kitWords(rec)
	for _, w := range want {
		if w = wordsOf(w); !strings.Contains(says, w) {
			t.Errorf("the kit page doesn't say %q:\n%s", w, says)
		}
	}
}

func kitSaysNot(t *testing.T, rec *httptest.ResponseRecorder, not ...string) {
	t.Helper()
	expect(t, rec, http.StatusOK, `<table class="schedule">`)
	says := kitWords(rec)
	for _, w := range not {
		if strings.Contains(says, wordsOf(w)) {
			t.Errorf("the kit page says %q:\n%s", w, says)
		}
	}
}

// kitNext checks which kind of service a kit's page says is next, and the
// day and reading it is due, on the schedule's row (the only one, or the one
// marked next).
func kitNext(t *testing.T, rec *httptest.ResponseRecorder, kind, due string) {
	t.Helper()
	expect(t, rec, http.StatusOK)
	_, rows, _ := strings.Cut(kitWords(rec), "Due | ")
	all := strings.Split(rows, " | ")
	for _, row := range all {
		if !strings.Contains(row, "(next)") && len(all) > 1 {
			continue
		}
		if !strings.HasPrefix(row, wordsOf(kind)) || !strings.HasSuffix(row+" ", " "+wordsOf(due)+" ") {
			t.Errorf("next is %q, want %s due %s", row, kind, due)
		}
		return
	}
	t.Errorf("nothing is next, want %s due %s: %s", kind, due, rows)
}

func kitWords(rec *httptest.ResponseRecorder) string {
	return wordsOf(part(rec, `<section class="card kit-hero">`, "</section>")) + " # " +
		wordsOf(strings.ReplaceAll(part(rec, `<table class="schedule">`, "</table>"), "<tr", " | <tr"))
}

// graphWords is a kit's History graph in words: each mark's name and what is
// under it, then its card.
func graphWords(rec *httptest.ResponseRecorder) string {
	return wordsOf(besideMark.ReplaceAllString(part(rec, `<div class="graph-plot"`, "</section>"), ""))
}

// besideMark is what now's and the next one's cards say only while they
// cover the mark's own name (app.css, .beside).
var besideMark = regexp.MustCompile(`<b class="beside">[^<]*</b><span class="beside( unnamed)?">[^<]*</span>`)

// kitRow is a kit's row in a list, in words.
func kitRow(t *testing.T, rec *httptest.ResponseRecorder, kitURL string) string {
	t.Helper()
	row := part(rec, `href="`+kitURL+`">`, "</a>")
	if row == "" {
		t.Fatalf("no row for %s", kitURL)
	}
	_, row, _ = strings.Cut(row, ">")
	return wordsOf(row)
}

// A kit from new to overdue, over HTTP: what its page, its graph and its row
// in the lists say after each service, after a delete and its Undo, and once
// it and its vehicle are archived.
func TestKitPageSaysWhatIsNext(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	a := newAppAt(t, func() time.Time { return now })
	rec := a.post("/vehicles", url.Values{"name": {"Kestrel"}, "kind": {"motorcycle"}, "color": {"#3a8f8a"}, "odometer": {"700"}, "purchased_on": {"2025-05-20"}, "odometer_at_purchase": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	bike := rec.Header().Get("Location")
	rec = a.post("/items", url.Values{"name": {"Oil Filter"}, "unit": {"piece"}, "quantity": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	filter := itoa(mustID(t, rec.Header().Get("Location")))
	rec = a.post("/kits", url.Values{"vehicle_id": {itoa(mustID(t, bike))}, "name": {"Oil Service"}, "interval_distance": {"15000"}, "interval_months": {"12"},
		"between": {"halfway"}, "line_item": {filter}, "line_qty": {"1"}, "halfway_line_item": {filter}, "halfway_line_qty": {"2"}})
	expect(t, rec, http.StatusSeeOther)
	kit := rec.Header().Get("Location")
	log := func(tier, on, odo string) string {
		t.Helper()
		rec := a.post("/services", url.Values{"vehicle_id": {itoa(mustID(t, bike))}, "kit_id": {itoa(mustID(t, kit))}, "kit_tier": {tier},
			"title": {"Oil Service"}, "performed_on": {on}, "odometer": {odo}})
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}

	// Never done, bought new 19 months ago: no warranty, so they take
	// turns, the halfway one first.
	page := a.get(kit)
	kitSays(t, page, "[160% of the interval used] 160% Halfway overdue by 7 months", "[9% of the distance used] 9% 7 500 km 6 800 km to go", "20 May 2026 7 months overdue", "1 part missing",
		"| Full 12 months 15 000 km Never 20 May 2027 15 000 km", "| Halfway (next) 12 months 7 500 km Never 20 May 2026 7 500 km")
	if g := graphWords(page); !strings.Contains(g, "Halfway overdue 20 May 2026 Halfway overdue 7 months overdue by distance, not until 7 500 km") {
		t.Errorf("graph: %s", g)
	}

	// Each service moves the next one, on its page, its row and the graph.
	log("halfway", "2026-01-20", "8150")
	full := log("full", "2026-05-14", "12400")
	page = a.get(kit)
	kitSays(t, page, "[61% of the interval used] 61% Halfway in 5 months", "19 900 km 7 500 km to go", "14 May 2027 5 months to go", "1 part missing", "Add 1 missing",
		"| Full 12 months 15 000 km 14 May 2026 12 400 km 14 May 2028 27 400 km", "| Halfway (next) 12 months 7 500 km 20 Jan 2026 8 150 km 14 May 2027 19 900 km")
	g := graphWords(page)
	at := -1
	for _, w := range []string{"Bought 20 May 2025 0 km", "Halfway 20 Jan 2026 8 150 km", "8 150 km and 8 months after you bought it Open service",
		"Full 14 May 2026 12 400 km", "4 250 km and 4 months after the halfway service", "Now 23 Dec 2026 12 400 km Now 12 400 km 7 months since the full service",
		"Halfway due 14 May 2027 Halfway due 5 months to go or at 19 900 km, 7 500 km to go"} {
		i := strings.Index(g, w)
		if i <= at {
			t.Errorf("graph: no %q in its place in\n%s", w, g)
		}
		at = i
	}
	expect(t, page, http.StatusOK, `<b class="beside">Halfway due</b><span class="beside unnamed">14 May 2027</span>`, `<b class="beside">Now</b><span class="beside">`, `<b class="beside unnamed">Full</b><span class="beside unnamed">14 May 2026 · 12`+"\u202f"+`400 km</span>`,
		`class="graph-mark service" href="`+full+`"`, `<section class="card history" data-view="timeline" data-state="ok" style="--chip:#3a8f8a">`)

	// Deleted, the one before it counts; Undo brings it back.
	rec = a.postV(full+"/delete", nil)
	expect(t, rec, http.StatusSeeOther)
	page = a.get(kit)
	kitSays(t, page, "[92% of the interval used] 92% Full in 28 days", "Parts ready", "| Full (next) 12 months 15 000 km Never 20 Jan 2027 15 650 km", "| Halfway 12 months 7 500 km 20 Jan 2026 8 150 km —")
	if strings.Contains(graphWords(page), "14 May 2026 12 400 km") {
		t.Error("the deleted service is still on the graph")
	}
	expect(t, a.post("/trash/"+itoa(flashOf(t, rec).Undo)+"/restore", nil), http.StatusSeeOther)
	kitSays(t, a.get(kit), "Halfway in 5 months")

	// Ridden past it: overdue by distance, the date still ahead.
	expect(t, a.post(bike+"/odometer", url.Values{"odometer": {"21775"}}), http.StatusSeeOther)
	page = a.get(kit)
	kitSays(t, page, "[125% of the interval used] 125% Halfway overdue by 1 875 km", "19 900 km 1 875 km overdue", "[61% of the time used] 61% 14 May 2027 5 months to go")
	expect(t, page, http.StatusOK, `data-state="overdue"`, `class="ring ring-lg overdue"`, `<tr class="next overdue">`)
	for _, list := range []string{"/", "/services", bike, "/items/" + filter} {
		if got, want := kitRow(t, a.get(list), kit), "[125% of the interval used] 125% Oil Service Halfway overdue by 1 875 km was due at 19 900 km 1 part missing"; got != want {
			t.Errorf("%s: row %q, want %q", list, got, want)
		}
	}
	expect(t, a.get("/vehicles"), http.StatusOK, `Overdue</span><span class="what">Oil Service</span> <span class="which">(Halfway)</span><span class="when">· by 1`)

	// Archived, its page has no reminder: its services and their graph stay.
	expect(t, a.postV(kit+"/archive", nil), http.StatusSeeOther)
	page = a.get(kit)
	expect(t, page, http.StatusOK, "Archived 23 Dec 2026")
	expectNot(t, page, "kit-hero", "overdue", `data-state="overdue"`, "Halfway due")
	kitSays(t, page, "| Full 12 months 15 000 km 14 May 2026 12 400 km — | Halfway 12 months 7 500 km 20 Jan 2026 8 150 km —")
	if got, want := kitRow(t, a.get("/services?archived=1"), kit), "Oil Service Archived Last done 14 May 2026"; !strings.Contains(got, want) || strings.Contains(got, "%") {
		t.Errorf("archived row %q, want %q", got, want)
	}
	expect(t, a.postV(kit+"/restore", nil), http.StatusSeeOther)

	// A vehicle no longer kept: the line ends the day it was archived.
	expect(t, a.postV(bike+"/archive", nil), http.StatusSeeOther)
	now = now.AddDate(1, 0, 0)
	page = a.get(kit)
	expectNot(t, page, "kit-hero", "Halfway overdue", `/shortfall"`)
	if g := graphWords(page); !strings.Contains(g, "Archived 23 Dec 2026 21 775 km") || strings.Contains(g, "Now") {
		t.Errorf("archived vehicle's graph: %s", g)
	}
	if got, want := kitRow(t, a.get(bike), kit), "[Archived] Oil Service Last done 14 May 2026"; got != want {
		t.Errorf("archived vehicle's row %q, want %q", got, want)
	}
}

// A kit without an interval, one with a distance only (in miles) and one
// with a time only.
func TestKitPageLimits(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/vehicles", url.Values{"name": {"Wren"}, "kind": {"motorcycle"}, "color": {"#5c8f3a"}, "distance_unit": {"mi"}, "odometer": {"17900"}, "purchased_on": {"2025-05-20"}, "odometer_at_purchase": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	bike := itoa(mustID(t, rec.Header().Get("Location")))
	kitWith := func(name string, form url.Values) string {
		t.Helper()
		form.Set("vehicle_id", bike)
		form.Set("name", name)
		rec := a.post("/kits", form)
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	pads := kitWith("Brake Pads", url.Values{})
	page := a.get(pads)
	kitSays(t, page, "[No interval] – Whenever it needs it Not done yet No parts yet", "| Full No interval Never —")
	expectNot(t, page, "graph-plot") // nothing to draw yet
	expect(t, a.post("/services", url.Values{"vehicle_id": {bike}, "kit_id": {itoa(mustID(t, pads))}, "kit_tier": {"full"}, "title": {"Brake Pads"},
		"performed_on": {"2026-10-03"}, "odometer": {"15200"}}), http.StatusSeeOther)
	page = a.get(pads)
	kitSays(t, page, "Whenever it needs it Last done 3 Oct 2026 at 15 200 mi", "| Full No interval 3 Oct 2026 15 200 mi —")
	if g := graphWords(page); !strings.Contains(g, "2 700 mi and 3 months since the last service") || strings.Contains(g, "due") {
		t.Errorf("graph without an interval: %s", g)
	}

	plugs := kitWith("Spark Plugs", url.Values{"interval_distance": {"18200"}})
	page = a.get(plugs)
	// One limit: the big circle alone.
	kitSays(t, page, "[98% of the interval used] 98% Due in 300 mi 18 200 mi 300 mi to go")
	if n := strings.Count(page.Body.String(), `class="ring ring-lg"`) + strings.Count(page.Body.String(), `class="ring"`); n != 1 {
		t.Errorf("%d circles for a kit with one limit, want 1", n)
	}
	expect(t, page, http.StatusOK, `class="ring-fill soon"`, `data-state="soon"`)

	fluid := kitWith("Brake Fluid", url.Values{"interval_months": {"60"}})
	kitSays(t, a.get(fluid), "Due in 3.4 years 20 May 2030 3.4 years to go", "| Full 60 months Never 20 May 2030")

	// Most urgent first, the most used up first in each state: 35%
	// before 32%, though its name comes last.
	chain := kitWith("Valve Check", url.Values{"interval_distance": {"50000"}})
	body := a.get("/services").Body.String()
	at := -1
	for _, k := range []string{plugs, chain, fluid, pads} {
		i := strings.Index(body, `class="kit-row" href="`+k+`"`)
		if i <= at {
			t.Errorf("%s isn't in its place in the list", k)
		}
		at = i
	}
}

// The Schedule keeps saying a break-in was missed once a full service stands
// in for it, unless one was done in the break-in's time, and shows the kit's
// latest service when it is of a kind the kit no longer has.
func TestKitScheduleKeepsWhatWasDone(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/vehicles", url.Values{"name": {"Plover"}, "kind": {"motorcycle"}, "color": {"#8f3a6d"}, "odometer": {"9000"}, "purchased_on": {"2025-05-20"}, "odometer_at_purchase": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	bike := itoa(mustID(t, rec.Header().Get("Location")))
	log := func(kit, tier, on, odo string) {
		t.Helper()
		expect(t, a.post("/services", url.Values{"vehicle_id": {bike}, "kit_id": {itoa(mustID(t, kit))}, "kit_tier": {tier}, "title": {"Work"},
			"performed_on": {on}, "odometer": {odo}}), http.StatusSeeOther)
	}

	rec = a.post("/kits", url.Values{"vehicle_id": {bike}, "name": {"Oil Service"}, "interval_distance": {"12000"}, "interval_months": {"24"}, "break_in_at": {"1000"}})
	expect(t, rec, http.StatusSeeOther)
	oil := rec.Header().Get("Location")
	kitSays(t, a.get(oil), "The break-in was missed", "| Break-in 24 months 1 000 km Missed —")
	log(oil, "full", "2026-09-01", "7000")
	kitSays(t, a.get(oil), "| Full (next) 24 months 12 000 km 1 Sep 2026 7 000 km", "| Break-in 24 months 1 000 km Missed —")
	kitSaysNot(t, a.get(oil), "The break-in was missed")

	// Done in the break-in's time, before the kit had one: it is the break-in.
	form := url.Values{"vehicle_id": {bike}, "name": {"Chain Lube"}, "interval_distance": {"12000"}, "interval_months": {"24"}}
	rec = a.post("/kits", form)
	expect(t, rec, http.StatusSeeOther)
	chain := rec.Header().Get("Location")
	log(chain, "full", "2025-06-20", "950")
	form.Set("break_in_at", "1000")
	expect(t, a.postV(chain, form), http.StatusSeeOther)
	kitSays(t, a.get(chain), "| Break-in 24 months 1 000 km 20 Jun 2025 950 km —")

	form = url.Values{"vehicle_id": {bike}, "name": {"Air Filter"}, "interval_distance": {"12000"}, "interval_months": {"24"}, "between": {"halfway"}}
	rec = a.post("/kits", form)
	expect(t, rec, http.StatusSeeOther)
	air := rec.Header().Get("Location")
	log(air, "halfway", "2026-02-01", "6000")
	form.Set("between", "inspections")
	form.Set("inspections", "1")
	expect(t, a.postV(air, form), http.StatusSeeOther)
	page := a.get(air)
	kitNext(t, page, "Inspection (next) 1 year 6 000 km Never", "1 Feb 2027 12 000 km")
	kitSays(t, page, "| Halfway — 1 Feb 2026 6 000 km —")
}

// A used vehicle's graph starts with its service book, said to be a previous
// owner's; and a kit its running warranty asks for says when that ends.
func TestKitHistoryOfAUsedVehicle(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/vehicles", url.Values{"name": {"Curlew"}, "kind": {"motorcycle"}, "color": {"#3a5f8f"}, "bought": {"used"}, "odometer": {"21000"},
		"purchased_on": {"2026-03-10"}, "odometer_at_purchase": {"18000"}, "first_registered_on": {"2024-06-01"}, "has_warranty": {"1"}, "warranty_ends_on": {"2028-06-01"}})
	expect(t, rec, http.StatusSeeOther)
	bike := itoa(mustID(t, rec.Header().Get("Location")))
	rec = a.post("/kits", url.Values{"vehicle_id": {bike}, "name": {"Oil Service"}, "interval_distance": {"10000"}, "interval_months": {"12"}, "warranty_required": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	kit := rec.Header().Get("Location")
	for _, s := range [][2]string{{"2025-05-20", "9500"}, {"2026-03-01", "17900"}, {"2026-05-02", "19000"}} {
		expect(t, a.post("/services", url.Values{"vehicle_id": {bike}, "kit_id": {itoa(mustID(t, kit))}, "kit_tier": {"full"}, "title": {"Oil Service"},
			"performed_on": {s[0]}, "odometer": {s[1]}}), http.StatusSeeOther)
	}
	page := a.get(kit)
	expect(t, page, http.StatusOK, "Required by the warranty, which ends 1 Jun 2028</span></p>")
	g := graphWords(page)
	at := -1
	for _, w := range []string{"The first one logged By a previous owner", "after the one before By a previous owner", "Bought 10 Mar 2026", "Full 2 May 2026 19 000 km"} {
		i := strings.Index(g, w)
		if i <= at {
			t.Errorf("no %q in its place on the graph:\n%s", w, g)
		}
		at = i
	}
	if n := strings.Count(page.Body.String(), `class="graph-mark service book"`); n != 2 {
		t.Errorf("%d marks as a previous owner's, want 2", n)
	}
}

// The graph's switch is this device's choice, kept in a cookie: saved in
// the background (204) or by a plain post that goes back.
func TestHistoryView(t *testing.T) {
	a := newApp(t)
	rec := a.post("/history-view", url.Values{"view": {"distance"}}, "HX-Request", "true")
	expect(t, rec, http.StatusNoContent)
	c := rec.Result().Cookies()
	if len(c) != 1 || c[0].Name != "history_view" || c[0].Value != "distance" || c[0].MaxAge < 300*24*60*60 {
		t.Fatalf("cookies %+v", c)
	}
	expect(t, a.post("/history-view", url.Values{"view": {"distance"}}), http.StatusSeeOther)
	for _, v := range []string{"timeline", "nonsense"} {
		if c := a.post("/history-view", url.Values{"view": {v}}).Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
			t.Errorf("%s: cookies %+v, want it forgotten", v, c)
		}
	}
	// The kit's page is drawn that way from the start.
	k390, _ := a.seed()
	rec = a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil Service"}, "interval_months": {"12"}})
	expect(t, rec, http.StatusSeeOther)
	for value, want := range map[string]string{"distance": "distance", "": "timeline", "x": "timeline"} {
		req := httptest.NewRequest(http.MethodGet, rec.Header().Get("Location"), nil)
		req.AddCookie(&http.Cookie{Name: historyCookie, Value: value})
		expect(t, a.do(req), http.StatusOK,
			`data-view="`+want+`"`, `value="`+want+`" aria-pressed="true"`)
	}
}

// The circle's arcs: green up to its share, then red over it from the top.
func TestRing(t *testing.T) {
	for _, c := range []struct {
		used       int
		fill, over bool
		text       string
	}{{-1, false, false, "–"}, {0, false, false, "0%"}, {1, true, false, "1%"}, {100, true, false, "100%"}, {101, true, true, "101%"},
		{199, true, true, "199%"}, {200, false, true, "200%"}, {1400, false, true, ">999%"}} {
		r := ring{Used: c.used, State: stock.DueOK}
		if (r.Fill() != nil) != c.fill || (r.Over() != nil) != c.over || r.Text() != c.text {
			t.Errorf("%d%%: fill %v, over %v, %q", c.used, r.Fill(), r.Over(), r.Text())
		}
	}
	// A limit's circle has its own state's colour, and says what it is of.
	if r := limitRing(&stock.Limit{Used: 95, State: stock.DueSoon, ByDistance: true}); r.State != stock.DueSoon || r.Label() != "95% of the distance used" {
		t.Errorf("a distance due soon: %s, %q", r.State, r.Label())
	}
	// All of it is a circle without a dash, whose ends would show a slit.
	for _, a := range []*ringArc{ring{Used: 100}.Fill(), ring{Used: 103}.Fill(), ring{Used: 200}.Over()} {
		if a.Dash != "" {
			t.Errorf("a whole circle has a dash: %+v", *a)
		}
	}
	// Its round ends reach where the share does, not past it.
	if got := *(ring{Used: 50}).Fill(); got != (ringArc{Dash: "46.07 200", Offset: "-1.97", Turn: "-90", Round: true}) {
		t.Errorf("50%%: %+v", got)
	}
}

package web

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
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

// kitHeads checks what the headings over the graph and the Schedule say, the
// table's rows after them ("| ").
func kitHeads(t *testing.T, rec *httptest.ResponseRecorder, want ...string) {
	t.Helper()
	got := wordsOf(strings.ReplaceAll(rec.Body.String(), "<tr", "| <tr"))
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("the kit page has no heading %q", w)
		}
	}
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
	row := part(rec, `<a class="kit-row" href="`+kitURL+`">`, "</a>")
	if row == "" { // archived
		row = part(rec, `<a class="kit-row muted" href="`+kitURL+`">`, "</a>")
	}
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
	rec := a.post("/garage", url.Values{"name": {"Kestrel"}, "kind": {"motorcycle"}, "color": {"#3a8f8a"}, "odometer": {"700"}, "purchased_on": {"2025-05-20"}, "odometer_at_purchase": {"0"}})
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
	kitSays(t, page, "[Overdue] Halfway overdue by 7 months", "[9% of the distance used] 9% 7 500 km 6 800 km to go", "20 May 2026 7 months overdue", "1 part missing",
		"| Full 2 years 15 000 km Not done yet 20 May 2027 15 000 km", "| Halfway (next) 1 year 7 500 km Not done yet 20 May 2026 7 500 km")
	if g := graphWords(page); !strings.Contains(g, "Halfway overdue 20 May 2026 Halfway overdue 7 months overdue by distance, not until 7 500 km") {
		t.Errorf("graph: %s", g)
	}

	// Each service moves the next one, on its page, its row and the graph.
	log("halfway", "2026-01-20", "8150")
	full := log("full", "2026-05-14", "12400")
	page = a.get(kit)
	kitSays(t, page, "[61% of the interval used] 61% Halfway in 5 months", "19 900 km 7 500 km to go", "14 May 2027 5 months to go", "1 part missing", "Add to shopping list",
		"| Full 2 years 15 000 km 14 May 2026 12 400 km 14 May 2028 27 400 km", "| Halfway (next) 1 year 7 500 km 20 Jan 2026 8 150 km 14 May 2027 19 900 km")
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
		`class="graph-mark service" href="`+full+`"`, `<section class="history" data-view="timeline" data-state="ok" style="--chip:#3a8f8a">`)
	kitHeads(t, page, "History · 3 events", "Schedule 2 schedules")

	// Deleted, the one before it counts; Undo brings it back.
	rec = a.postV(full+"/delete", nil)
	expect(t, rec, http.StatusSeeOther)
	page = a.get(kit)
	kitSays(t, page, "[92% of the interval used] 92% Full in 28 days", "Parts ready", "| Full (next) 2 years 15 000 km Not done yet 20 Jan 2027 15 650 km", "| Halfway 1 year 7 500 km 20 Jan 2026 8 150 km —")
	if strings.Contains(graphWords(page), "14 May 2026 12 400 km") {
		t.Error("the deleted service is still on the graph")
	}
	expect(t, a.post("/trash/"+itoa(flashOf(t, rec).Undo)+"/restore", nil), http.StatusSeeOther)
	kitSays(t, a.get(kit), "Halfway in 5 months")

	// Ridden past it: overdue by distance, the date still ahead.
	expect(t, a.post(bike+"/odometer", url.Values{"odometer": {"21775"}}), http.StatusSeeOther)
	page = a.get(kit)
	kitSays(t, page, "[Overdue] Halfway overdue by 1 875 km", "[Overdue] 19 900 km 1 875 km overdue", "[61% of the time used] 61% 14 May 2027 5 months to go")
	expect(t, a.get("/services"), http.StatusOK, `<span class="kit-missing pressing">1 part missing</span>`)
	expect(t, page, http.StatusOK, `<span class="kit-state missing">`)
	expect(t, page, http.StatusOK, `data-state="overdue"`, `class="ring ring-lg overdue"`, `class="ring-over"`, `href="#i-exclamation"`, `<tr class="next overdue">`)
	for _, list := range []string{"/", "/services", "/services?v=" + itoa(mustID(t, bike)), "/items/" + filter} {
		if got, want := kitRow(t, a.get(list), kit), "[Overdue] Oil Service Halfway overdue by 1 875 km was due at 19 900 km · 1 part missing"; got != want {
			t.Errorf("%s: row %q, want %q", list, got, want)
		}
	}
	expect(t, a.get("/garage"), http.StatusOK, `Overdue</span><span class="what">Oil Service</span> <span class="which">(Halfway)</span><span class="when">· by 1`)

	// The database's clock isn't the test's.
	archivedNow := func(table string) {
		t.Helper()
		if _, err := a.pool.Exec(context.Background(), `UPDATE `+table+` SET archived_at = $1 WHERE archived_at IS NOT NULL`, now); err != nil {
			t.Fatal(err)
		}
	}

	// Archived, its page has no reminder: its services and their graph stay.
	expect(t, a.postV(kit+"/archive", nil), http.StatusSeeOther)
	archivedNow("service_kits")
	page = a.get(kit)
	expect(t, page, http.StatusOK, "Archived 23 Dec 2026")
	expectNot(t, page, "kit-hero", "overdue", `data-state="overdue"`, "Halfway due")
	kitSays(t, page, "| Full 2 years 15 000 km 14 May 2026 12 400 km — | Halfway 1 year 7 500 km 20 Jan 2026 8 150 km —")
	if got, want := kitRow(t, a.get("/services?archived=1"), kit), "Oil Service Archived Last done 14 May 2026"; !strings.Contains(got, want) || strings.Contains(got, "%") {
		t.Errorf("archived row %q, want %q", got, want)
	}
	expect(t, a.postV(kit+"/restore", nil), http.StatusSeeOther)

	// A vehicle no longer kept: the line ends the day it was archived.
	expect(t, a.postV(bike+"/archive", nil), http.StatusSeeOther)
	archivedNow("vehicles")
	now = now.AddDate(1, 0, 0)
	page = a.get(kit)
	expectNot(t, page, "kit-hero", "Halfway overdue", `/shortfall"`)
	if g := graphWords(page); !strings.Contains(g, "Archived 23 Dec 2026 21 775 km") || strings.Contains(g, "Now") {
		t.Errorf("archived vehicle's graph: %s", g)
	}
	// Its last mark is the archive box, not the bike it no longer is.
	expect(t, page, http.StatusOK, `<span class="own-mark"><svg class="icon" aria-hidden="true"><use href="#i-archive">`)
	expectNot(t, page, `<span class="own-mark"><svg class="icon" aria-hidden="true"><use href="#i-bike">`)
	if got, want := kitRow(t, a.get("/services?v="+itoa(mustID(t, bike))), kit), "[Archived] Oil Service Last done 14 May 2026"; got != want {
		t.Errorf("archived vehicle's row %q, want %q", got, want)
	}
}

// A kit without an interval, one with a distance only (in miles) and one
// with a time only.
func TestKitPageLimits(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/garage", url.Values{"name": {"Wren"}, "kind": {"motorcycle"}, "color": {"#5c8f3a"}, "distance_unit": {"mi"}, "odometer": {"17900"}, "purchased_on": {"2025-05-20"}, "odometer_at_purchase": {"0"}})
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
	kitSays(t, page, "[No interval] – Whenever it needs it Not done yet No parts yet", "| Full No interval Not done yet —")
	kitHeads(t, page, "Schedule | ")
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
	kitSays(t, a.get(fluid), "Due in 3.4 years 20 May 2030 3.4 years to go", "| Full 5 years Not done yet 20 May 2030")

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

// Whatever their percentages, overdue comes first, then due soon, then on
// track, in the lists and as a vehicle card's next kit, which is never an
// archived one.
func TestKitOrderIsByState(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/garage", url.Values{"name": {"Plover"}, "kind": {"motorcycle"}, "color": {"#5c8f3a"}, "odometer": {"45000"}, "purchased_on": {"2025-05-20"}, "odometer_at_purchase": {"43000"}})
	expect(t, rec, http.StatusSeeOther)
	bike := rec.Header().Get("Location")
	kitWith := func(name, every string) string {
		t.Helper()
		rec := a.post("/kits", url.Values{"vehicle_id": {itoa(mustID(t, bike))}, "name": {name}, "interval_distance": {every}})
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	onTrack, soon, late := kitWith("Air Filter", "53000"), kitWith("Chain Kit", "2000"), kitWith("Valve Check", "300")
	for k, odo := range map[string]string{soon: "43400", late: "44600"} {
		expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(mustID(t, bike))}, "kit_id": {itoa(mustID(t, k))}, "kit_tier": {"full"}, "title": {"Work"},
			"performed_on": {"2025-06-01"}, "odometer": {odo}}), http.StatusSeeOther)
	}
	order := func(path string, want ...string) {
		t.Helper()
		body, at := strings.ReplaceAll(a.get(path).Body.String(), `class="kit-row muted"`, `class="kit-row"`), -1
		for _, k := range want {
			i := strings.Index(body, `class="kit-row" href="`+k+`"`)
			if i <= at {
				t.Errorf("%s: %s isn't in its place", path, k)
			}
			at = i
		}
	}
	kitSays(t, a.get(onTrack), "] 84% Due in 8 000 km")
	kitSays(t, a.get(soon), "] 80% Due in 400 km")
	kitSays(t, a.get(late), "[Overdue] Overdue by 100 km")
	order("/services", late, soon, onTrack)
	order("/services?v="+itoa(mustID(t, bike)), late, soon, onTrack)
	order("/", late, soon)
	expect(t, a.get("/garage"), http.StatusOK, `Overdue</span><span class="what">Valve Check</span>`)
	expect(t, a.postV(late+"/archive", nil), http.StatusSeeOther)
	expect(t, a.get("/garage"), http.StatusOK, `Due soon</span><span class="what">Chain Kit</span>`)
	order("/services?v="+itoa(mustID(t, bike)), soon, onTrack)
	order("/services?archived=1&v="+itoa(mustID(t, bike)), late)

	// On an item's page an archived vehicle's kit, however late, comes after
	// those still in use.
	rec = a.post("/items", url.Values{"name": {"Chain Lube"}, "unit": {"piece"}, "quantity": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	lube := rec.Header().Get("Location")
	uses := func(name, on, every string) string {
		t.Helper()
		rec := a.post("/kits", url.Values{"vehicle_id": {itoa(mustID(t, on))}, "name": {name}, "interval_distance": {every}, "line_item": {itoa(mustID(t, lube))}, "line_qty": {"1"}})
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	kept := uses("Kept Kit", bike, "53000")
	rec = a.post("/garage", url.Values{"name": {"Dunlin"}, "kind": {"motorcycle"}, "color": {"#8f3a6d"}, "odometer": {"5700"}, "purchased_on": {"2025-05-20"}, "odometer_at_purchase": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	old := rec.Header().Get("Location")
	gone := uses("Gone Kit", old, "3000")
	order(lube, gone, kept)
	expect(t, a.postV(old+"/archive", nil), http.StatusSeeOther)
	order(lube, kept, gone)
}

// What a kit's page shows beside its words: a mark for each kind of service,
// the next one's with a dashed edge, a legend of them, what its icons and red
// stand for, a link to each kind's last service, and its notes; and neither
// its page nor its row counts an archived part, nor an archived kit's parts.
func TestKitPageMarksAndColours(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/garage", url.Values{"name": {"Siskin"}, "kind": {"motorcycle"}, "color": {"#5c8f3a"}, "odometer": {"7000"}, "purchased_on": {"2025-05-20"}, "odometer_at_purchase": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	bike := itoa(mustID(t, rec.Header().Get("Location")))
	item := func(name string) string {
		t.Helper()
		rec := a.post("/items", url.Values{"name": {name}, "unit": {"piece"}, "quantity": {"0"}})
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	filter, plug := item("Oil Filter"), item("Drain Plug")
	kitWith := func(form url.Values) string {
		t.Helper()
		form.Set("vehicle_id", bike)
		rec := a.post("/kits", form)
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	oil := kitWith(url.Values{"name": {"Oil Service"}, "interval_distance": {"6000"}, "between": {"inspections"}, "inspections": {"1"}, "break_in_at": {"1000"},
		"notes": {"Warm the engine up first."}, "line_item": {itoa(mustID(t, filter)), itoa(mustID(t, plug))}, "line_qty": {"1", "2"}})
	log := func(tier, on, odo string) string {
		t.Helper()
		rec := a.post("/services", url.Values{"vehicle_id": {bike}, "kit_id": {itoa(mustID(t, oil))}, "kit_tier": {tier}, "title": {"Oil Service"}, "performed_on": {on}, "odometer": {odo}})
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	log("break_in", "2025-06-10", "900")
	log("inspection", "2025-12-01", "2000")
	full := log("full", "2026-03-01", "2600")

	// The inspection was due at 5 600 km: overdue, in red wherever it says so.
	page := a.get(oil)
	kitSays(t, page, "Inspection overdue by 1 400 km", "No parts needed")
	expect(t, page, http.StatusOK, `<h2 class="kit-hero-next overdue">`, `<span class="overdue">1`, `<use href="#i-gauge"></use></svg><span><strong>5`,
		`<td><a href="`+full+`">1 Mar 2026</a>`)
	// Its notes are in the top card, and under the Schedule once that is gone.
	const notes = "Warm the engine up first.</p>"
	notesIn := func(card string) {
		t.Helper()
		p := a.get(oil)
		if got := part(p, card, "</section>"); !strings.Contains(got, notes) || strings.Count(p.Body.String(), notes) != 1 {
			t.Errorf("the notes aren't in %s, once: %s", card, got)
		}
	}
	notesIn(`<section class="card kit-hero">`)
	for _, archived := range []string{oil, "/garage/" + bike} {
		expect(t, a.postV(archived+"/archive", nil), http.StatusSeeOther)
		notesIn(`<table class="schedule">`)
		// Its vehicle archived, a kit's name is grey in a list, as an archived
		// kit's is.
		if archived != oil {
			expect(t, a.get("/services?v="+bike), http.StatusOK, `<a class="kit-row muted" href="`+oil+`">`)
		}
		expect(t, a.postV(archived+"/restore", nil), http.StatusSeeOther)
	}
	legend := wordsOf(part(page, `<div class="graph-legend">`, "</div>"))
	if legend != "Bought Break-in Full Inspection" {
		t.Errorf("legend %q", legend)
	}
	graph := part(page, `<div class="graph-plot"`, "</section>")
	for tier, shape := range map[string]string{"break_in": `<path class="shape"`, "inspection": `<rect class="shape"`, "full": `<circle class="shape" r="7"/></svg>`} {
		if !regexp.MustCompile(`(?s)class="tier-mark tier-` + tier + `" [^>]*>.{0,120}?` + regexp.QuoteMeta(shape)).MatchString(graph) {
			t.Errorf("no %s mark of its own shape", tier)
		}
	}
	if n := strings.Count(graph, `class="tier-mark tier-inspection due"`); n != 1 {
		t.Errorf("%d marks with the next one's dashed edge, want 1", n)
	}
	expect(t, a.get("/services"), http.StatusOK, `<span class="kit-next overdue">Inspection overdue`)

	// Missing parts are red only once the service is due soon; an archived
	// one isn't counted, nor said short.
	spring := kitWith(url.Values{"name": {"Spring Service"}, "interval_months": {"24"}, "line_item": {itoa(mustID(t, filter)), itoa(mustID(t, plug))}, "line_qty": {"1", "2"}})
	expect(t, a.get(spring), http.StatusOK, `<span class="kit-state"><svg class="icon" aria-hidden="true"><use href="#i-package"></use></svg> 2 parts missing</span>`, `<use href="#i-calendar"></use></svg><span><strong>20 May 2027`)
	expect(t, a.get("/services"), http.StatusOK, `<span class="kit-next ok">Due in `, ` · <span class="kit-missing">2 parts missing</span>`)
	expect(t, a.postV(filter+"/archive", nil), http.StatusSeeOther)
	page = a.get(spring)
	kitSays(t, page, "1 part missing")
	if n := strings.Count(page.Body.String(), `<span class="delta-neg">`); n != 1 {
		t.Errorf("%d parts said missing, want 1: the archived one isn't", n)
	}

	// Once archived itself, its row says nothing of parts.
	expect(t, a.post("/services", url.Values{"vehicle_id": {bike}, "kit_id": {itoa(mustID(t, spring))}, "kit_tier": {"full"}, "title": {"Spring Service"},
		"performed_on": {"2026-12-01"}, "odometer": {"7000"}}), http.StatusSeeOther)
	expect(t, a.postV(spring+"/archive", nil), http.StatusSeeOther)
	if got, want := kitRow(t, a.get("/services?archived=1"), spring), "[Archived] Spring Service Archived Last done 1 Dec 2026"; strings.Replace(got, " Siskin", "", 1) != want {
		t.Errorf("archived row %q, want %q", got, want)
	}
}

// The Schedule keeps saying a break-in was missed once a full service stands
// in for it, unless one was done in the break-in's time, and shows the kit's
// latest service when it is of a kind the kit no longer has.
func TestKitScheduleKeepsWhatWasDone(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/garage", url.Values{"name": {"Plover"}, "kind": {"motorcycle"}, "color": {"#8f3a6d"}, "odometer": {"9000"}, "purchased_on": {"2025-05-20"}, "odometer_at_purchase": {"0"}})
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
	kitSays(t, a.get(oil), "Full overdue by 8 000 km The break-in was missed", "| Break-in 2 years 1 000 km Missed —")
	log(oil, "full", "2026-09-01", "7000")
	kitSays(t, a.get(oil), "| Full (next) 2 years 12 000 km 1 Sep 2026 7 000 km", "| Break-in 2 years 1 000 km Missed —")
	kitSaysNot(t, a.get(oil), "The break-in was missed")

	// Done in the break-in's time, before the kit had one: it is the break-in.
	form := url.Values{"vehicle_id": {bike}, "name": {"Chain Lube"}, "interval_distance": {"12000"}, "interval_months": {"24"}}
	rec = a.post("/kits", form)
	expect(t, rec, http.StatusSeeOther)
	chain := rec.Header().Get("Location")
	log(chain, "full", "2025-06-20", "950")
	form.Set("break_in_at", "1000")
	expect(t, a.postV(chain, form), http.StatusSeeOther)
	kitSays(t, a.get(chain), "| Break-in 2 years 1 000 km 20 Jun 2025 950 km —")

	form = url.Values{"vehicle_id": {bike}, "name": {"Air Filter"}, "interval_distance": {"12000"}, "interval_months": {"24"}, "between": {"halfway"}}
	rec = a.post("/kits", form)
	expect(t, rec, http.StatusSeeOther)
	air := rec.Header().Get("Location")
	log(air, "halfway", "2026-02-01", "6000")
	form.Set("between", "inspections")
	form.Set("inspections", "1")
	expect(t, a.postV(air, form), http.StatusSeeOther)
	page := a.get(air)
	kitNext(t, page, "Full (next) 2 years 12 000 km Not done yet", "20 May 2027 12 000 km") // from new: the halfway one counts for nothing now
	kitSays(t, page, "| Halfway — 1 Feb 2026 6 000 km —")
	kitHeads(t, page, "Schedule 2 schedules") // not the one it no longer has
	kitSays(t, page, "| Type Every Last done Due | Full")
}

// The circle, its colour and the sentence are about one limit: the one that
// is due soon (400 km, 80%), though the time is further along (90%).
func TestKitDueSoonLeads(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/garage", url.Values{"name": {"Dipper"}, "kind": {"motorcycle"}, "color": {"#3a6d8f"}, "odometer": {"9600"}, "purchased_on": {"2025-05-20"}, "odometer_at_purchase": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	bike := rec.Header().Get("Location")
	rec = a.post("/kits", url.Values{"vehicle_id": {itoa(mustID(t, bike))}, "name": {"Chain Kit"}, "interval_distance": {"2000"}, "interval_months": {"12"}})
	expect(t, rec, http.StatusSeeOther)
	kit := rec.Header().Get("Location")
	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(mustID(t, bike))}, "kit_id": {itoa(mustID(t, kit))}, "kit_tier": {"full"}, "title": {"Chain Kit"},
		"performed_on": {"2026-01-28"}, "odometer": {"8000"}}), http.StatusSeeOther)
	page := a.get(kit)
	kitSays(t, page, "[80% of the interval used] 80% Due in 400 km", "[80% of the distance used] 80% 10 000 km 400 km to go", "[90% of the time used] 90% 28 Jan 2027 36 days to go")
	kitHeads(t, page, "History · 2 events", "Schedule 1 schedule | ")
	if n := strings.Count(page.Body.String(), `class="ring-fill soon"`); n != 2 {
		t.Errorf("%d amber circles, want the big one and the distance's", n)
	}
	if g := graphWords(page); !strings.Contains(g, "Full due 10 000 km Full due 400 km to go or by 28 Jan 2027, 36 days to go") {
		t.Errorf("graph: %s", g)
	}
	for _, list := range []string{"/", "/services", "/services?v=" + itoa(mustID(t, bike))} {
		if got, want := kitRow(t, a.get(list), kit), "[80% of the interval used] 80% Chain Kit Due in 400 km 10 000 km or 28 Jan 2027"; !strings.HasPrefix(strings.Replace(got, " Dipper", "", 1), want) {
			t.Errorf("%s: row %q, want %q", list, got, want)
		}
	}
	expect(t, a.get("/garage"), http.StatusOK, `Due soon</span><span class="what">Chain Kit</span><span class="when">· in 400`)

	// Activity (stock changes, an item's too) and History (a kit's services)
	// are told apart by their icons.
	rec = a.post("/items", url.Values{"name": {"Chain Lube"}, "unit": {"piece"}, "quantity": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	lube := rec.Header().Get("Location")
	for path, icon := range map[string]string{
		lube:        `<use href="#i-activity"></use></svg> Activity</h2>`,
		"/activity": `href="/activity" aria-current="page"><svg class="icon" aria-hidden="true"><use href="#i-activity">`, "/": `<use href="#i-activity"></use></svg> Recent activity`, kit: `<use href="#i-history"></use></svg> <span>History`} {
		if body := a.get(path).Body.String(); !strings.Contains(strings.Join(strings.Fields(body), " "), icon) {
			t.Errorf("%s: no %s", path, icon)
		}
	}

	// Due soon, what it is missing is red already, in a list and on its page.
	rec = a.post("/kits", url.Values{"vehicle_id": {itoa(mustID(t, bike))}, "name": {"Lube Kit"}, "interval_distance": {"2000"}, "line_item": {itoa(mustID(t, lube))}, "line_qty": {"2"}})
	expect(t, rec, http.StatusSeeOther)
	short := rec.Header().Get("Location")
	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(mustID(t, bike))}, "kit_id": {itoa(mustID(t, short))}, "kit_tier": {"full"}, "title": {"Lube Kit"},
		"performed_on": {"2026-01-28"}, "odometer": {"8000"}}), http.StatusSeeOther)
	expect(t, a.get("/services"), http.StatusOK, `<span class="kit-next soon">Due in 400`, `<span class="kit-missing pressing">1 part missing</span>`)
	expect(t, a.get(short), http.StatusOK, `<span class="kit-state missing">`)
}

// A used vehicle's graph starts with its service book, said to be a previous
// owner's; and a kit its running warranty asks for says when that ends.
func TestKitHistoryOfAUsedVehicle(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/garage", url.Values{"name": {"Curlew"}, "kind": {"motorcycle"}, "color": {"#3a5f8f"}, "bought": {"used"}, "odometer": {"21000"},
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
		req.AddCookie(&http.Cookie{Name: historyView.cookie, Value: value})
		expect(t, a.do(req), http.StatusOK,
			`data-view="`+want+`"`, `value="`+want+`" aria-pressed="true"`)
	}
}

// The circle's arc is its share of the interval, until it is overdue: then
// there is none, and it says so, the same however far overdue.
func TestRing(t *testing.T) {
	for _, c := range []struct {
		used          int
		fill, overdue bool
		label         string
	}{{-1, false, false, "No interval"}, {0, false, false, "0% of the interval used"}, {1, true, false, "1% of the interval used"},
		{100, true, false, "100% of the interval used"}, {101, false, true, "Overdue"}, {257, false, true, "Overdue"}, {1400, false, true, "Overdue"}} {
		r := ring{Used: c.used, State: stock.DueOK}
		if (r.Fill() != nil) != c.fill || r.Overdue() != c.overdue || r.Label() != c.label {
			t.Errorf("%d%%: fill %v, overdue %v, %q", c.used, r.Fill(), r.Overdue(), r.Label())
		}
	}
	// A limit's circle has its own state's colour, and says what it is of.
	if r := limitRing(&stock.Limit{Used: 95, State: stock.DueSoon, ByDistance: true}); r.State != stock.DueSoon || r.Label() != "95% of the distance used" {
		t.Errorf("a distance due soon: %s, %q", r.State, r.Label())
	}
	for used, want := range map[int]ringArc{
		// All of it is a circle without a dash, whose ends would show a slit.
		100: {},
		// Its round ends reach where the share does, not past it.
		50: {Dash: "46.07 200", Offset: "-1.97"},
		// Too little for its round ends to fit is a dot, never a negative dash.
		1: {Dash: "0.01 200", Offset: "-1.97"},
	} {
		if got := *(ring{Used: used}).Fill(); got != want {
			t.Errorf("%d%%: %+v, want %+v", used, got, want)
		}
	}
}

// A part that is archived has a badge of its own on the forms, beside how
// much is in stock; the form's tab names the vehicle.
func TestArchivedPartOnTheKitForm(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	made := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil Service"}, "line_item": {itoa(oil)}, "line_qty": {"1"}, "line_unit": {"l"}})
	expect(t, made, http.StatusSeeOther)
	kit := made.Header().Get("Location")
	badges := regexp.MustCompile(`data-stock-badge>(<span class="badge[^>]*>[^<]* in stock</span>)<span class="badge badge-muted"><svg.*?</svg> <span class="badge-word">Archived</span></span></span>`)
	rec := a.get(kit + "/edit")
	expect(t, rec, http.StatusOK, "<title>Edit Oil Service · KTM 390 ·")
	if badges.MatchString(rec.Body.String()) {
		t.Error("a part that isn't archived is marked")
	}
	it, err := a.store.GetItem(context.Background(), oil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.ArchiveItem(context.Background(), oil, it.Version); err != nil {
		t.Fatal(err)
	}
	if rec := a.get(kit + "/edit"); !badges.MatchString(rec.Body.String()) {
		t.Error("the archived part isn't marked")
	}
	made = a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-20"}, "odometer": {"10000"}})
	expect(t, made, http.StatusSeeOther)
	expect(t, a.get(made.Header().Get("Location")), http.StatusOK, "<title>Chain clean · KTM 390 ·")
}

// A list of kits counts its archived ones apart; the vehicle's card and its
// page's Kits tile leave them out. An archived vehicle's card counts them
// all, but its tile still only what Services lists.
func TestKitCount(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	var kits []string
	for _, name := range []string{"Chain", "Oil", "Forks"} {
		rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {name}, "line_item": {itoa(oil)}, "line_qty": {"100"}, "line_unit": {"ml"}})
		expect(t, rec, http.StatusSeeOther)
		kits = append(kits, rec.Header().Get("Location"))
	}
	pages := func(want string, active int) {
		t.Helper()
		expect(t, a.get(itemPath(oil)), http.StatusOK, `Service kits</h2><span class="meta">`+want+`</span>`)
		if got, want := tilesOf(t, a.get(vehiclePath(k390)))[1], fmt.Sprintf("Kits %d /services?v=%d#kits", active, k390); got != want {
			t.Errorf("the vehicle's page counts %q, want %q", got, want)
		}
	}
	pages("3 kits", 3)
	for i, want := range []string{"2 kits · 1 archived", "1 kit · 2 archived", "3 archived kits"} {
		id := mustID(t, kits[i])
		k, err := a.store.GetKit(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.store.ArchiveKit(t.Context(), id, k.Version); err != nil {
			t.Fatal(err)
		}
		pages(want, 2-i)
	}
	if err := a.store.ArchiveVehicle(t.Context(), k390, cur(t, a.store, store.WhatVehicle, k390)); err != nil {
		t.Fatal(err)
	}
	if got, want := tilesOf(t, a.get(vehiclePath(k390)))[1], "Kits 0 /services?v="+itoa(k390)+"#kits"; got != want {
		t.Errorf("the archived vehicle's page counts %q, want %q", got, want)
	}
	expect(t, a.get("/garage?archived=1"), http.StatusOK, "<strong>3</strong> kits")
}

// An archived vehicle's services aren't judged for its warranty: archived
// once, restored to look something up and archived again, its page says the
// same. In use, it says what was missed.
func TestArchivedVehicleWarranty(t *testing.T) {
	now := time.Now()
	clock := now
	a := newAppAt(t, func() time.Time { return clock })
	rec := a.post("/garage", url.Values{"name": {"Curlew"}, "kind": {"motorcycle"}, "color": {"#8f3a6d"}, "odometer": {"400"}, "odometer_at_purchase": {"0"},
		"purchased_on": {now.AddDate(0, -1, 0).Format("2006-01-02")}, "has_warranty": {"1"}, "warranty_ends_on": {now.AddDate(4, 0, 0).Format("2006-01-02")}})
	expect(t, rec, http.StatusSeeOther)
	bike := rec.Header().Get("Location")
	rec = a.post("/kits", url.Values{"vehicle_id": {itoa(mustID(t, bike))}, "name": {"Oil Service"}, "interval_months": {"12"}, "warranty_required": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	archived := func(when string) {
		t.Helper()
		expect(t, a.postV(bike+"/archive", url.Values{}), http.StatusSeeOther)
		rec := a.get(bike)
		expect(t, rec, http.StatusOK, "Curlew", "<strong>Warranty ends ", "Not checked while archived</span>")
		expectNot(t, rec, "Warranty lost", `>Lost</span>`)
		if t.Failed() {
			t.Fatal(when)
		}
	}
	archived("the first time")
	clock = now.AddDate(2, 0, 0)
	expect(t, a.postV(bike+"/restore", url.Values{}), http.StatusSeeOther)
	expect(t, a.get(bike), http.StatusOK, "Warranty lost", `<span class="hero-state overdue">Lost</span>`)
	expectNot(t, a.get(bike), "Not checked")
	archived("again, two years on")
}

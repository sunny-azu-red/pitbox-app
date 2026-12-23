package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// Services by visit, over HTTP: a vehicle's services on one day at one
// workshop are one row that opens to them, in the order they were logged,
// on the vehicle's page and Services (both cards), with your own work a
// visit of its own and a visit of one service its plain row. Pages and the
// vehicle page's limit count visits.
func TestServiceVisits(t *testing.T) {
	a := newApp(t) // 29 Oct 2026
	k390, _ := a.seed()
	rec := a.post("/vehicles", url.Values{"name": {"Lark"}, "kind": {"motorcycle"}, "color": {"#e8a33d"}, "odometer": {"15300"},
		"purchased_on": {"2024-07-09"}, "odometer_at_purchase": {"2350"}, "first_registered_on": {"2021-11-18"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	id := itoa(mustID(t, vPath))
	log := func(vehicle, title, on, odo, workshop, labour string) {
		t.Helper()
		expect(t, a.post("/services", url.Values{"vehicle_id": {vehicle}, "title": {title}, "performed_on": {on}, "odometer": {odo},
			"workshop": {workshop}, "labor_cost": {labour}}), http.StatusSeeOther)
	}
	log(id, "Tyres", "2026-06-20", "13200", "Moto24", "70")
	log(id, "Oil and filter change", "2026-10-20", "15300", "Moto24", "80")
	log(id, "Coolant change", "2026-10-20", "15300", "Moto24", "90")
	log(id, "Chain clean and lube", "2026-10-20", "15300", "", "") // your own work, the same day
	log(itoa(k390), "Brake fluid change", "2026-10-20", "10000", "Moto24", "")
	// The service book's: a visit too, in its own card.
	log(id, "Book oil change", "2022-03-05", "2080", "Moto24", "45")
	log(id, "Air filter check", "2022-03-05", "2080", "Moto24", "")

	// The visit's row: what was done, then the day, the reading, the
	// workshop, the labour and how many.
	visitTitle := `<span class="title">Oil and filter change, Coolant change</span>`
	visit := `<span class="meta"><span>20 Oct 2026</span> · <span>15` + "\u202f" + `300 km</span> · Moto24 · <span>170.00 EUR labour</span> · <span>2 services</span></span>`
	book := `<span class="title">Book oil change, Air filter check</span>`
	child := `<a class="title" href="/services/`
	absent := func(t *testing.T, body string, out ...string) {
		t.Helper()
		for _, s := range out {
			if strings.Contains(body, s) {
				t.Errorf("%q is there", s)
			}
		}
	}
	order := func(t *testing.T, body string, in ...string) {
		t.Helper()
		rest := body
		for _, s := range in {
			i := strings.Index(rest, s)
			if i < 0 {
				t.Errorf("%q isn't after what comes before it in %q", s, in)
				return
			}
			rest = rest[i+len(s):]
		}
	}

	t.Run("one vehicle's services", func(t *testing.T) {
		body := a.get("/services?v=" + id).Body.String()
		if n := strings.Count(body, `<li class="visit">`); n != 2 {
			t.Errorf("visits = %d, want 2 (one in each card)", n)
		}
		// The same day: your own work (logged last) first, then the
		// dealer's visit, its services in the order they were logged with
		// only their own labour; then the book's card.
		order(t, body, ">Chain clean and lube<", visitTitle, visit, ">Oil and filter change<", "80.00 EUR labour", ">Coolant change<", "90.00 EUR labour",
			">Tyres<", "Previous owners", book, ">Book oil change<", ">Air filter check<")
		absent(t, body, `<span class="title">Tyres`, `<span class="title">Chain clean and lube`)
		if !strings.Contains(body, child) {
			t.Error("the visit's services don't link to them")
		}
	})

	t.Run("every vehicle's", func(t *testing.T) {
		body := a.get("/services").Body.String()
		// Another vehicle at the workshop that day: a visit of its own,
		// and the book stays out.
		if n := strings.Count(body, `<li class="visit">`); n != 1 {
			t.Errorf("visits = %d, want 1", n)
		}
		absent(t, body, book)
		order(t, body, visitTitle, visit, `class="chip`)
		order(t, body, ">Brake fluid change<", "KTM 390")
	})

	t.Run("pages and the vehicle page count visits", func(t *testing.T) {
		useSettings(t, func(s *stock.Settings) { s.ServicesPageSize, s.VehicleServices = 2, 2 })
		page1 := a.get("/services?v=" + id).Body.String()
		order(t, page1, ">Chain clean and lube<", visit, ">Coolant change<", "Older")
		absent(t, page1, ">Tyres<")
		page2 := a.get("/services?v=" + id + "&page=2").Body.String()
		order(t, page2, ">Tyres<")
		absent(t, page2, ">Coolant change<", ">Chain clean and lube<")
		vehicle := a.get(vPath).Body.String()
		order(t, vehicle, "All services", ">Chain clean and lube<", visit, ">Coolant change<")
		absent(t, vehicle, ">Tyres<")
		expect(t, a.get("/settings"), http.StatusOK, "Visits per page", "Visits on a vehicle&#39;s page")
	})
}

// Undo brings a service back in the spellings in use now, as a save takes
// them: a "moto24" deleted, a "Moto24" logged that day since, then the
// Undo, is one visit at Moto24, not two.
func TestVisitAfterUndo(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	log := func(title, workshop string) string {
		t.Helper()
		rec := a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {title}, "performed_on": {"2026-10-20"},
			"odometer": {"12000"}, "workshop": {workshop}})
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	oil := log("oil service", "moto24") // the first of each: kept as typed
	expect(t, a.get(oil), http.StatusOK, `<dd>moto24</dd>`)
	del := a.postV(oil+"/delete", nil)
	expect(t, del, http.StatusSeeOther)
	log("Oil Service", "Moto24") // no "moto24" in use now: as typed
	expect(t, a.post("/trash/"+itoa(flashOf(t, del).Undo)+"/restore", nil), http.StatusSeeOther)

	expect(t, a.get(oil), http.StatusOK, `<dd>Moto24</dd>`, `Oil Service`)
	body := a.get("/services?v=" + itoa(k390)).Body.String()
	if n := strings.Count(body, `<li class="visit">`); n != 1 {
		t.Errorf("visits = %d, want 1", n)
	}
	if !strings.Contains(body, `<span class="title">Oil Service, Oil Service</span>`) {
		t.Errorf("the visit's title isn't both services in the spelling in use\n%s", truncate(body))
	}
}

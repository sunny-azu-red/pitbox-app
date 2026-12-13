package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// TestNameHints checks the icon-only controls' names (the hint partial):
// each control points at its own hint, on the page once, and none keeps a
// title too (the browser's tooltip would show over the hint).
func TestNameHints(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	// Something on the shopping list, a service whose parts the item's
	// history links to, and one in the trash.
	expect(t, a.post("/shopping", url.Values{"item": {"Gear oil"}, "quantity": {"1"}}), http.StatusSeeOther)
	expect(t, a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Top up"}, "performed_on": {"2026-10-29"},
		"part_item": {itoa(oil)}, "part_qty": {"25"}}), http.StatusSeeOther)
	rec := a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-29"}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.postV(rec.Header().Get("Location")+"/delete", nil), http.StatusSeeOther)

	hintRe := regexp.MustCompile(`<span class="name-hint" id="([^"]+)" popover="hint" aria-hidden="true">([^<]*)`)
	tagRe := regexp.MustCompile(`<(?:button|a)\b[^>]*\binterestfor="([^"]+)"[^>]*>`)
	pages := []struct {
		path, working string
		names         []string
	}{
		{"/stock?view=list", "", []string{"Settings", "Appearance", "Back to More", "Use 100 ml", "Add 100 ml (Adjusted)", "Scan a barcode", "Close"}},
		{"/items/" + itoa(oil), "", []string{"View service", "Edit or delete", "More actions"}},
		{"/activity", "", []string{"Edit or delete", "View service"}},
		{"/shopping", "", []string{"Remove"}},
		{"/trash", "", []string{"Delete permanently"}},
		{"/?v=" + itoa(k390), itoa(k390), []string{"All vehicles"}},
	}
	for _, p := range pages {
		var rec = a.get(p.path)
		if p.working != "" {
			rec = a.getWorking(p.path, p.working)
		}
		expect(t, rec, http.StatusOK)
		body := rec.Body.String()
		hints := map[string]string{}
		for _, m := range hintRe.FindAllStringSubmatch(body, -1) {
			if _, dup := hints[m[1]]; dup {
				t.Errorf("%s: two hints with id %s", p.path, m[1])
			}
			hints[m[1]] = m[2]
		}
		shown := map[string]bool{}
		for _, m := range tagRe.FindAllStringSubmatch(body, -1) {
			if strings.Contains(m[0], `class="tip-btn"`) {
				continue // a "?": its hint is the tip partial's
			}
			name, ok := hints[m[1]]
			if !ok {
				t.Errorf("%s: %s points at no hint", p.path, m[0])
			}
			if strings.Contains(m[0], " title=") {
				t.Errorf("%s: %s has a title as well as its hint", p.path, m[0])
			}
			shown[name] = true
		}
		for _, n := range p.names {
			if !shown[n] {
				t.Errorf("%s: no control named %q by a hint (hints: %v)", p.path, n, hints)
			}
		}
	}
	// The key that does the same shows in the hint.
	expect(t, a.get("/stock"), http.StatusOK, `aria-hidden="true">Settings<span class="kbd">,</span></span>`)
}

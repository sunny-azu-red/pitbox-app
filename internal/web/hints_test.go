package web

import (
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// titleAttr is a title attribute: what the hints replace (the browser's
// tooltip came late, in the system's look, never from the keyboard or on a
// phone). The page's <title> and an SVG's are elements, not this.
var titleAttr = regexp.MustCompile(`<[a-zA-Z][^>]*\stitle=`)

// TestNoTitles keeps every title a hint: the hint partial on a button or
// link, data-hint (app.js) on anything else, in the templates and in what
// app.js writes.
func TestNoTitles(t *testing.T) {
	err := fs.WalkDir(templateFS, "templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(templateFS, p)
		if err != nil {
			return err
		}
		for _, m := range titleAttr.FindAllString(string(b), -1) {
			t.Errorf("%s: %s…: a title; give a button or link the hint partial, anything else data-hint", p, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	js, err := fs.ReadFile(staticFS, "static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if m := regexp.MustCompile(`\.title\s*=|setAttribute\("title"`).Find(js); m != nil {
		t.Errorf("app.js: %s: set data-hint instead of a title", m)
	}
}

// TestNameHints checks the hints over HTTP: each control points at its own
// hint (the hint partial), on the page once and anchored by the same name;
// a description is the control's description; and no page has a title.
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
	svc := rec.Header().Get("Location")
	expect(t, a.postV(svc+"/delete", nil), http.StatusSeeOther)

	hintRe := regexp.MustCompile(`<span class="float" id="([^"]+)" popover="hint" aria-hidden="true"><span class="float-box hint-text( about)?" data-anchor="([^"]+)">([^<]*)`)
	tagRe := regexp.MustCompile(`<(?:button|a)\b[^>]*\binterestfor="([^"]+)"[^>]*>`)
	type found struct {
		text, anchor string
		about        bool
	}
	pages := []struct {
		path, working string
		names         []string // icon-only controls' names
		abouts        []string // what controls with their own text do
	}{
		{"/stock", "", []string{"Settings", "Appearance", "Back to More", "Use 100 ml", "Add 100 ml (Adjusted)", "Scan a barcode", "Close", "Violet"},
			[]string{"Pitbox test", "Download as CSV"}},
		{"/items/" + itoa(oil), "", []string{"Open service", "Edit or delete", "More actions"}, []string{"Start a similar item"}},
		{"/items/new", "", []string{"Remove", "Scan a barcode"}, nil},
		{"/activity", "", []string{"Edit or delete", "Open service"}, []string{"Download as CSV"}},
		{"/shopping", "", []string{"Remove"}, nil},
		{"/trash", "", []string{"Delete permanently"}, nil},
		{"/?v=" + itoa(k390), itoa(k390), []string{"All vehicles"}, nil},
	}
	for _, p := range pages {
		rec := a.getList(p.path) // its rows have more hints than Grouped's
		if p.working != "" {
			rec = a.getWorking(p.path, p.working)
		}
		expect(t, rec, http.StatusOK)
		body := rec.Body.String()
		if m := titleAttr.FindString(body); m != "" {
			t.Errorf("%s: %s…: a title", p.path, m)
		}
		hints := map[string]found{}
		for _, m := range hintRe.FindAllStringSubmatch(body, -1) {
			if _, dup := hints[m[1]]; dup {
				t.Errorf("%s: two hints with id %s", p.path, m[1])
			}
			hints[m[1]] = found{text: m[4], anchor: m[3], about: m[2] != ""}
		}
		shown := map[string]bool{}
		for _, m := range tagRe.FindAllStringSubmatch(body, -1) {
			if strings.Contains(m[0], `class="tip-btn"`) {
				continue // a "?": its hint is the tip partial's
			}
			h, ok := hints[m[1]]
			if !ok {
				t.Errorf("%s: %s points at no hint", p.path, m[0])
				continue
			}
			if !strings.Contains(m[0], `data-anchor="`+h.anchor+`"`) {
				t.Errorf("%s: %s: not the anchor its hint is placed by (%s)", p.path, m[0], h.anchor)
			}
			if h.about != strings.Contains(m[0], `aria-describedby="`+m[1]+`"`) {
				t.Errorf("%s: %s: a description hint is the control's description, a name hint not", p.path, m[0])
			}
			shown[h.text] = true
		}
		for _, n := range append(p.names, p.abouts...) {
			if !shown[n] {
				t.Errorf("%s: no control with the hint %q (hints: %v)", p.path, n, hints)
			}
		}
	}
	// The key that does the same shows in the hint.
	expect(t, a.get("/stock"), http.StatusOK, `>Settings<span class="kbd">,</span></span>`)
	// Anything else says it in data-hint.
	expect(t, a.get("/items/"+itoa(oil)), http.StatusOK, `<dd data-hint="`)
}

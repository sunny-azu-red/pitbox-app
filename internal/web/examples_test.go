package web

import (
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// An example goes in the box as its placeholder, never in a "?" or a
// section's note (docs/design.md, Forms), except where no placeholder would show.
func TestExamplesAreInTheBoxes(t *testing.T) {
	example := regexp.MustCompile(`(?i)\be\.g\.|\bsuch as\b|\bfor example\b|, say\b`)
	note := regexp.MustCompile(`(?s)\{\{template "tip" .*?\}\}|<p class="hint">.*?</p>`)
	err := fs.WalkDir(templateFS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(templateFS, path)
		if err != nil {
			return err
		}
		for _, n := range note.FindAllString(string(b), -1) {
			if example.MatchString(n) {
				t.Errorf("%s: the example goes in the box's placeholder: %s", path, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Boxes that are never empty.
	filled := []string{"currency", "sku_search_url"}
	for _, d := range settingDefs {
		if example.MatchString(d.Tip) && !slices.Contains(filled, d.Name) {
			t.Errorf("setting %s: the example goes in the box's placeholder (example): %s", d.Name, d.Tip)
		}
	}
}

// The item form's examples follow what the item is counted in, and the
// short forms are there for app.js to show with a keyboard.
func TestExamplesFollowTheUnit(t *testing.T) {
	a := newApp(t)
	a.seed()
	for unit, want := range map[string][]string{
		"piece": {`placeholder="e.g. 4"`, `placeholder="e.g. 1" data-examples`},
		"ml":    {`placeholder="e.g. 1.5 L"`, `placeholder="e.g. 500 ml"`, `placeholder="e.g. 1 L"`},
		"g":     {`placeholder="e.g. 400 g"`, `placeholder="e.g. 200 g"`},
	} {
		// Refused (no name), so the form comes back on that unit.
		rec := a.post("/items", url.Values{"name": {""}, "unit": {unit}})
		expect(t, rec, http.StatusUnprocessableEntity, want...)
	}
	body := a.get("/kits/new").Body.String()
	for _, want := range []string{`placeholder="e.g. 7500"`, `data-example-short-km="e.g. 7500 or 7.5k"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/kits/new lacks %s", want)
		}
	}
	expect(t, a.get("/settings"), http.StatusOK, `placeholder="e.g. site:ro"`)
}

// Every page's form has the button Ctrl+Enter presses (app.js), one only.
func TestFormsSaveWithCtrlEnter(t *testing.T) {
	pages, err := fs.Glob(templateFS, "templates/pages/*.html")
	if err != nil || len(pages) == 0 {
		t.Fatal(pages, err)
	}
	for _, p := range pages {
		b, err := fs.ReadFile(templateFS, p)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(b), `aria-keyshortcuts="Control+Enter"`); strings.Contains(string(b), "page-form") && n != 1 {
			t.Errorf(`%s: %d buttons with aria-keyshortcuts="Control+Enter", want its form's main one`, p, n)
		}
	}
}

// A page knows when its day ends in the app's zone, also on the day the
// clocks change.
func TestDayEnds(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		t.Skip(err)
	}
	for day, want := range map[string]string{"2026-12-17 23:59": "2026-12-17T22:00:00Z", "2026-10-25 01:00": "2026-10-25T22:00:00Z", "2026-03-29 12:00": "2026-03-29T21:00:00Z"} {
		at, err := time.ParseInLocation("2006-01-02 15:04", day, zone)
		if err != nil {
			t.Fatal(err)
		}
		if got := time.UnixMilli(dayEnds(at)).UTC().Format(time.RFC3339); got != want {
			t.Errorf("dayEnds(%s) = %s, want %s", day, got, want)
		}
	}
}

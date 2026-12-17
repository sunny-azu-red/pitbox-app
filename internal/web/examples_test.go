package web

import (
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// An example goes in the box as its placeholder, never in a "?" or a
// section's note (AGENTS.md, Hints), except where no placeholder would show.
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
	for _, want := range []string{`placeholder="e.g. 7500"`, `data-short-km="e.g. 7500 or 7.5k"`, `placeholder="e.g. 2 or 1.7 L"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/kits/new lacks %s", want)
		}
	}
	expect(t, a.get("/settings"), http.StatusOK, `placeholder="e.g. site:ro"`)
}

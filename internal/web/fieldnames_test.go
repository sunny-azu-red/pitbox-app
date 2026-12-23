package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// An error calls its field what the form calls it: "Purchased on is
// required" under Purchased on, never "Purchase date is required". It reads
// the labels out of the templates and the messages out of the code, so a
// field renamed, or a new message, can't leave them apart. A message that
// tells what to do ("Enter …", "Choose …") or is about the value ("That is
// in the future") names no field.
func TestErrorsNameTheirField(t *testing.T) {
	read := func(patterns ...string) string {
		var b strings.Builder
		for _, p := range patterns {
			files, err := filepath.Glob(p)
			if err != nil || len(files) == 0 {
				t.Fatalf("no files match %s (%v)", p, err)
			}
			for _, f := range files {
				if strings.HasSuffix(f, "_test.go") {
					continue
				}
				text, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				b.Write(text)
			}
		}
		return b.String()
	}

	// Each field's labels, by its name: two forms may name one apart
	// (quantity is "In stock" on an item, "Quantity" on the list).
	labels := map[string][]string{
		// Rows, whose headings name the boxes, not a label each.
		"line_%d": {"Quantity"}, "halfway_line_%d": {"Quantity"}, "sku_%d": {"Code", "Pack size"},
	}
	all := map[string]bool{}
	name := func(s string) string {
		s, _, _ = strings.Cut(s, " (") // "Time (months)", "Total price (EUR)"
		return strings.TrimSpace(s)
	}
	pages := read("templates/pages/*.html", "templates/partials/*.html")
	for _, m := range regexp.MustCompile(`<label for="([a-z_]+)[^"]*">([^<{]+)`).FindAllStringSubmatch(pages, -1) {
		labels[m[1]] = append(labels[m[1]], name(m[2]))
		all[name(m[2])] = true
	}
	for _, m := range regexp.MustCompile(`(?s)<legend>([^<{]+).*?</fieldset>`).FindAllStringSubmatch(pages, -1) {
		if f := regexp.MustCompile(`name="([a-z_]+)"`).FindStringSubmatch(m[0]); f != nil {
			labels[f[1]] = append(labels[f[1]], name(m[1]))
		}
	}
	if len(labels) < 25 {
		t.Fatalf("found only %d fields: %v", len(labels), labels)
	}

	code := read("*.go", "../stock/*.go", "../store/*.go")
	// What a message says of the field it starts with.
	of := regexp.MustCompile(`^(.+?) (is required|is too long|must be|cannot be|can't be)\b`)
	seen := 0
	check := func(field, msg string, want []string) {
		m := of.FindStringSubmatch(msg)
		if m == nil || m[1] == "That" {
			return
		}
		seen++
		for _, l := range want {
			if l == m[1] {
				return
			}
		}
		t.Errorf("%s: %q: the form calls it %q", field, msg, want)
	}
	for _, re := range []string{
		`\.Add\("([a-z_]+)", "([^"]+)"`,
		`\.Add\(fmt\.Sprintf\("([a-z_%]+)", i\), "([^"]+)"`,
		`ConflictError\{Field: "([a-z_]+)", Message: (?:fmt\.Sprintf\(\s*)?"([^"]+)"`,
	} {
		for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(code, -1) {
			if m[1] != "form" { // the banner's: about the whole form
				check(m[1], m[2], labels[m[1]])
			}
		}
	}
	for _, m := range regexp.MustCompile(`\.Add\(field, "([^"]+)"`).FindAllStringSubmatch(code, -1) {
		check("sku_%d", m[1], labels["sku_%d"])
	}
	for _, m := range regexp.MustCompile(`row\.Error = "([^"]+)"`).FindAllStringSubmatch(code, -1) {
		check("line_%d", m[1], labels["line_%d"])
	}
	for _, m := range regexp.MustCompile(`limitText\(errs, \w+, "([^"]+)"`).FindAllStringSubmatch(code, -1) {
		seen++
		if !all[m[1]] {
			t.Errorf("limitText %q: no field is called that", m[1])
		}
	}
	if seen < 40 {
		t.Errorf("checked only %d messages: does the code still say them the same way?", seen)
	}
}

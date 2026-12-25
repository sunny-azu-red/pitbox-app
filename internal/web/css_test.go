package web

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestCSSSpellings keeps one way to write each thing in app.css
// (docs/design.md, §2 and §17): each retired form says what to write instead.
func TestCSSSpellings(t *testing.T) {
	retired := []struct{ re, use string }{
		// The same colour, but read as a mix of two.
		{re: `color-mix\([^;]*\btransparent\b[^;]*\)`, use: "alpha(from <colour> / <N>%) for a see-through colour"},
	}
	b, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	for _, r := range retired {
		for _, loc := range regexp.MustCompile(r.re).FindAllStringIndex(css, -1) {
			line := strings.Count(css[:loc[0]], "\n") + 1
			t.Errorf("static/app.css:%d: %q: write %s", line, css[loc[0]:loc[1]], r.use)
		}
	}
}

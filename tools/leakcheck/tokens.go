package main

import (
	"context"
	_ "embed"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// token is one real value as it could be written in a file.
type token struct {
	text  string
	label string // where it comes from: schema.table.column
	day   bool   // a day, which skipDays files aren't checked for
}

// skipDays lists the files not checked for the owner's days: the kit
// matrix's data, which tools/kitscan writes from its sample vehicles (its
// source is checked like any file) day by day over years, so it holds
// almost every day, the owner's too, by chance. Names, readings and codes
// are still checked there.
var skipDays = map[string]bool{"docs/kit-matrix/data.json": true}

// withoutDays is toks less the days.
func withoutDays(toks []token) []token {
	var out []token
	for _, t := range toks {
		if !t.day {
			out = append(out, t)
		}
	}
	return out
}

// Columns whose values are the app's own words (enums, units, formats) or
// names everyone shares (a make, a brand): never the owner's.
var skipColumns = map[string]bool{
	"kind": true, "unit": true, "shown_in": true, "pack_unit": true, "kit_tier": true, "distance_unit": true,
	"color": true, "content_type": true, "make": true, "brand": true, "id": true, "version": true,
}

// Tables with nothing of the owner's to tell: migrations, form keys, the
// settings (preferences, whose defaults are in the code) and photos.
var skipTables = map[string]bool{
	"goose_db_version": true, "form_submissions": true, "settings": true, "item_photos": true,
}

// dateColumns are the days that tell the owner's vehicles apart: their
// registration, purchase and warranty. A service's or a purchase's day alone
// tells nothing (its reading does), and tests use every day of the year.
var dateColumns = map[string]bool{
	"vehicles.first_registered_on": true, "vehicles.purchased_on": true, "vehicles.warranty_ends_on": true,
}

// readingColumn reports whether a column holds a vehicle's reading.
func readingColumn(col string) bool {
	return strings.Contains(col, "odometer") || col == "warranty_ends_at"
}

// generic.txt lists common words that are in the data too (a part's usual
// name): one a line, # for comments.
//
//go:embed generic.txt
var genericTxt string

func genericWords() map[string]bool {
	g := map[string]bool{}
	for _, l := range strings.Split(genericTxt, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			g[strings.ToLower(l)] = true
		}
	}
	// The built-in lists (kit names, categories, …) ship with the app.
	v := reflect.ValueOf(stock.DefaultSettings())
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.String {
			for j := range f.Len() {
				g[strings.ToLower(f.Index(j).String())] = true
			}
		}
	}
	return g
}

// schemaTokens reads every column of every table in schema that could hold
// something of the owner's, the trash's snapshots too.
func schemaTokens(ctx context.Context, tx pgx.Tx, schema string) ([]token, error) {
	rows, err := tx.Query(ctx, `SELECT table_name, column_name, data_type FROM information_schema.columns
		WHERE table_schema = $1 AND data_type IN ('text', 'character varying', 'date', 'integer', 'bigint', 'jsonb')
		ORDER BY table_name, ordinal_position`, schema)
	if err != nil {
		return nil, err
	}
	type col struct{ table, name, typ string }
	cols, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (col, error) {
		var c col
		return c, r.Scan(&c.table, &c.name, &c.typ)
	})
	if err != nil {
		return nil, err
	}
	generic := genericWords()
	var toks []token
	for _, c := range cols {
		if skipTables[c.table] {
			continue
		}
		label := schema + "." + c.table + "." + c.name
		tbl := pgx.Identifier{schema, c.table}.Sanitize()
		ref := pgx.Identifier{c.name}.Sanitize()
		if c.typ == "jsonb" { // the trash's snapshots: each row's columns, read as the table's own
			snap, err := snapshotValues(ctx, tx, tbl, ref)
			if err != nil {
				return nil, err
			}
			for k, vals := range snap {
				t, err := valueTokens(k[0], k[1], label+"."+k[0]+"."+k[1], vals, generic)
				if err != nil {
					return nil, err
				}
				toks = append(toks, t...)
			}
			continue
		}
		if !wanted(c.table, c.name) {
			continue
		}
		vals, err := strs(ctx, tx, "SELECT DISTINCT "+ref+"::text FROM "+tbl+" WHERE "+ref+" IS NOT NULL")
		if err != nil {
			return nil, err
		}
		t, err := valueTokens(c.table, c.name, label, vals, generic)
		if err != nil {
			return nil, err
		}
		toks = append(toks, t...)
	}
	return toks, nil
}

// wanted reports whether a column is read at all.
func wanted(table, col string) bool {
	return !skipColumns[col] && !strings.HasSuffix(col, "_id") && !strings.HasSuffix(col, "_at") || col == "warranty_ends_at"
}

// snapshotValues reads a trash payload column, {"table": [{row}, …], …},
// as each table's columns and their values.
func snapshotValues(ctx context.Context, tx pgx.Tx, tbl, ref string) (map[[2]string][]string, error) {
	rows, err := tx.Query(ctx, "SELECT DISTINCT t.key, c.key, c.value FROM "+tbl+", jsonb_each("+ref+") t,"+
		" jsonb_array_elements(CASE WHEN jsonb_typeof(t.value) = 'array' THEN t.value ELSE '[]' END) r,"+
		" jsonb_each_text(CASE WHEN jsonb_typeof(r) = 'object' THEN r ELSE '{}' END) c WHERE c.value IS NOT NULL")
	if err != nil {
		return nil, err
	}
	snap := map[[2]string][]string{}
	for rows.Next() {
		var table, col, val string
		if err := rows.Scan(&table, &col, &val); err != nil {
			return nil, err
		}
		if wanted(table, col) {
			snap[[2]string{table, col}] = append(snap[[2]string{table, col}], val)
		}
	}
	return snap, rows.Err()
}

// valueTokens turns one column's values into tokens: a reading's numbers,
// a vehicle's days, any other text that could name something.
func valueTokens(table, col, label string, vals []string, generic map[string]bool) ([]token, error) {
	var toks []token
	switch {
	case readingColumn(col):
		for _, v := range vals {
			n, err := strconv.Atoi(v)
			if err != nil {
				continue // a snapshot's null
			}
			toks = append(toks, numberTokens(n, label)...)
		}
	case dateColumns[table+"."+col]:
		for _, v := range vals {
			d, err := time.Parse(time.DateOnly, v[:min(len(v), 10)])
			if err != nil {
				return nil, fmt.Errorf("%s: %q: %w", label, v, err)
			}
			toks = append(toks, dateTokens(d, label)...)
		}
	default:
		toks = textTokens(vals, label, table == "vehicles", generic)
		if col == "code" { // a SKU: the app ignores its spaces and dashes, so files may have any
			for _, t := range toks {
				toks = append(toks, codeTokens(t.text, label)...)
			}
		}
	}
	return toks, nil
}

// codeTokens writes a part number as labels do: together, or split where
// letters meet digits with a dash or a space (XQ123, XQ-123, XQ 123).
func codeTokens(code, label string) []token {
	bare := strings.NewReplacer(" ", "", "-", "", ".", "").Replace(code)
	var parts []string
	start := 0
	for i := 1; i < len(bare); i++ {
		if unicode.IsDigit(rune(bare[i])) != unicode.IsDigit(rune(bare[i-1])) {
			parts = append(parts, bare[start:i])
			start = i
		}
	}
	parts = append(parts, bare[start:])
	toks := []token{{text: bare, label: label}}
	if len(parts) > 1 {
		toks = append(toks, token{text: strings.Join(parts, "-"), label: label}, token{text: strings.Join(parts, " "), label: label})
	}
	return toks
}

func strs(ctx context.Context, tx pgx.Tx, q string) ([]string, error) {
	rows, err := tx.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", q, err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

var notWord = regexp.MustCompile(`^[^\p{L}\p{N}]+|[^\p{L}\p{N}]+$`)

// textTokens keeps the values that could name something of the owner's: a
// vehicle's text from 3 characters (a name, a plate, a VIN, a model), any
// other from 5, never a common word, a number or a day.
func textTokens(vals []string, label string, vehicle bool, generic map[string]bool) []token {
	least := 5
	if vehicle {
		least = 3
	}
	var toks []token
	for _, v := range vals {
		raw := strings.TrimSpace(v)
		v = notWord.ReplaceAllString(raw, "")
		if len([]rune(v)) < least || generic[strings.ToLower(raw)] || generic[strings.ToLower(v)] {
			continue
		}
		if _, err := strconv.ParseFloat(v, 64); err == nil {
			continue // a quantity, a price, a year
		}
		if _, err := time.Parse(time.DateOnly, v[:min(len(v), 10)]); err == nil {
			continue // a day or a time stamp
		}
		toks = append(toks, token{text: v, label: label})
		if vehicle && strings.Contains(v, " ") { // a plate written together
			if j := strings.ReplaceAll(v, " ", ""); len(j) >= 6 {
				toks = append(toks, token{text: j, label: label})
			}
		}
	}
	return toks
}

// numberTokens writes a reading as files do: 23457, 23 457 (a space, the
// narrow no-break space or its \u202f escape), 23,457 and 23.457. Round
// hundreds and readings under 1 000 are everyone's.
func numberTokens(n int, label string) []token {
	if n < 1000 || n%100 == 0 {
		return nil
	}
	s := strconv.Itoa(n)
	var grouped []string
	for i := len(s); i > 0; i -= 3 {
		grouped = append([]string{s[max(0, i-3):i]}, grouped...)
	}
	toks := []token{{text: s, label: label}}
	for _, sep := range []string{" ", "\u202f", `\u202f`, ",", "."} {
		toks = append(toks, token{text: strings.Join(grouped, sep), label: label})
	}
	return toks
}

// dateTokens writes a day as the app, the tests and people do.
func dateTokens(d time.Time, label string) []token {
	y, m, day := d.Date()
	var toks []token
	for _, s := range []string{
		d.Format(time.DateOnly), d.Format("2 Jan 2006"), d.Format("2 January 2006"), d.Format("Jan 2, 2006"),
		d.Format("02.01.2006"), d.Format("02/01/2006"), d.Format("01/02/2006"),
		fmt.Sprintf("%d, %d, %d", y, m, day), // d(2023, 5, 6) and time.Date(2023, 5, 6, …) in Go tests
	} {
		toks = append(toks, token{text: s, label: label, day: true})
	}
	return toks
}

// matcher finds tokens as whole words, ignoring case. Tokens are indexed by
// their first word, so a file is read once whatever their number.
type matcher struct {
	byWord map[string][]token // lower-cased first word → tokens, longest first
}

type hit struct {
	line        int
	label, text string
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// firstWord is s's leading run of letters and digits.
func firstWord(s string) string {
	for i, r := range s {
		if !isWord(r) {
			return s[:i]
		}
	}
	return s
}

func newMatcher(toks []token) *matcher {
	m := &matcher{byWord: map[string][]token{}}
	seen := map[string]bool{}
	for _, t := range toks {
		low := strings.ToLower(t.text)
		w := firstWord(low)
		if w == "" || seen[low] {
			continue
		}
		seen[low] = true
		m.byWord[w] = append(m.byWord[w], token{text: low, label: t.label, day: t.day})
	}
	for _, ts := range m.byWord {
		sort.Slice(ts, func(i, j int) bool { return len(ts[i].text) > len(ts[j].text) })
	}
	return m
}

// find lists every token in b, at most one a place; binary files are
// skipped.
func (m *matcher) find(b []byte) []hit {
	if len(m.byWord) == 0 || hasNUL(b) {
		return nil
	}
	var hits []hit
	for n, line := range strings.Split(string(b), "\n") {
		prevWord := false
		for i, r := range line {
			w := isWord(r)
			if w && !prevWord {
				for _, t := range m.byWord[strings.ToLower(firstWord(line[i:]))] {
					if end, ok := prefixFold(line[i:], t.text); ok {
						if rest := line[i+end:]; !startsWord(rest) {
							hits = append(hits, hit{n + 1, t.label, line[i : i+end]})
							break
						}
					}
				}
			}
			prevWord = w
		}
	}
	return hits
}

// prefixFold reports whether s starts with t (lower case) ignoring case,
// and where in s it ends.
func prefixFold(s, t string) (int, bool) {
	end := 0
	for _, tr := range t {
		if end >= len(s) {
			return 0, false
		}
		r, size := utf8.DecodeRuneInString(s[end:])
		if unicode.ToLower(r) != tr {
			return 0, false
		}
		end += size
	}
	return end, true
}

func startsWord(s string) bool {
	for _, r := range s {
		return isWord(r)
	}
	return false
}

func hasNUL(b []byte) bool {
	for _, c := range b[:min(len(b), 8000)] {
		if c == 0 {
			return true
		}
	}
	return false
}

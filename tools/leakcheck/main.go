// Command leakcheck refuses the owner's data in the repository: anything
// the dev or public schema holds about the owner's vehicles (their names,
// plates, VINs, readings and days, services, kits) and every note and
// location. The repository is public, so its tests, samples, docs and the
// kit matrix make those up; real makes, models, products and shops, and
// the stock's names, categories, SKUs and shops, are fine (AGENTS.md,
// Never the owner's data).
//
// It reads both schemas in a read-only transaction, never writes, and
// prints what it finds (file:line, the column, the text) for the user's
// terminal only. The git hooks in .githooks run it on every commit
// (`git config core.hooksPath .githooks`), and scripts/check.sh on the
// whole tree.
//
// Usage:
//
//	go run ./tools/leakcheck             every file git keeps or would (tracked, or new and not ignored)
//	go run ./tools/leakcheck -staged     the files a commit is about to record
//	go run ./tools/leakcheck -msg FILE   a commit message
//	go run ./tools/leakcheck -history [REF…]  every file and message in the history (of the refs, else all)
//
// Exit status: 0 nothing found, 1 real data found, 2 the check couldn't
// run (the database out of reach): a commit is refused then too.
package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sunny-azu-red/pitbox-app/internal/config"
)

var (
	staged  = flag.Bool("staged", false, "check the files staged for a commit")
	msg     = flag.String("msg", "", "check a commit message file")
	history = flag.Bool("history", false, "check every blob and commit message in the history of the refs given (default: all)")
)

func main() {
	flag.Parse()
	os.Exit(run())
}

func run() int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	toks, err := loadTokens(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "leakcheck: can't read the real data to check against: %v\n", err)
		fmt.Fprintln(os.Stderr, "leakcheck: nothing was checked, so the commit is refused. Reach the database (the VPN), then commit again.")
		return 2
	}
	m, noDays := newMatcher(toks), newMatcher(withoutDays(toks))
	found := 0
	// report checks b, found at where; path is the file it is ("" for a
	// commit message).
	report := func(where, path string, b []byte) {
		mm := m
		if skipDays[path] {
			mm = noDays
		}
		for _, h := range mm.find(b) {
			found++
			fmt.Printf("%s:%d: %s %q\n", where, h.line, h.label, h.text)
		}
	}
	switch {
	case *msg != "":
		b, err := os.ReadFile(filepath.Clean(*msg))
		if err != nil {
			fmt.Fprintln(os.Stderr, "leakcheck:", err)
			return 2
		}
		report("commit message", "", b)
	case *staged:
		for _, p := range gitLines("diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z") {
			b, err := gitOut("show", ":"+p)
			if err != nil {
				fmt.Fprintln(os.Stderr, "leakcheck:", err)
				return 2
			}
			report(p, p, b)
		}
	case *history:
		if err := checkHistory(report); err != nil {
			fmt.Fprintln(os.Stderr, "leakcheck:", err)
			return 2
		}
	default:
		for _, p := range gitLines("ls-files", "-z", "--cached", "--others", "--exclude-standard") {
			b, err := os.ReadFile(filepath.Clean(p))
			if errors.Is(err, os.ErrNotExist) {
				continue // deleted, not yet staged
			} else if err != nil {
				fmt.Fprintln(os.Stderr, "leakcheck:", err)
				return 2
			}
			report(p, p, b)
		}
	}
	if found > 0 {
		fmt.Fprintf(os.Stderr, "\nleakcheck: %d place(s) hold real data from the dev or public schema. The repository is public:\n"+
			"make those up (AGENTS.md, Never the owner's data). A real model, product or shop, or a common\n"+
			"word that happens to be in the data, goes in tools/leakcheck/generic.txt.\n", found)
		return 1
	}
	return 0
}

// checkHistory reads every blob and every commit message reachable from
// the refs given (all of them by default), once each.
func checkHistory(report func(string, string, []byte)) error {
	refs := flag.Args()
	if len(refs) == 0 {
		refs = []string{"--all"}
	}
	out, err := gitOut(append([]string{"rev-list", "--objects"}, refs...)...)
	if err != nil {
		return err
	}
	paths := map[string]string{}
	var ids []string
	for _, l := range strings.Split(string(out), "\n") {
		id, path, _ := strings.Cut(l, " ")
		if id != "" {
			paths[id] = path
			ids = append(ids, id)
		}
	}
	cmd := exec.Command("git", "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(strings.Join(ids, "\n") + "\n")
	var buf bytes.Buffer
	cmd.Stdout = &buf
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git cat-file: %w", err)
	}
	r := bufio.NewReader(&buf)
	for {
		head, err := r.ReadString('\n')
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		var id, kind string
		var size int
		if _, err := fmt.Sscanf(head, "%s %s %d", &id, &kind, &size); err != nil {
			return fmt.Errorf("git cat-file: %q: %w", head, err)
		}
		body := make([]byte, size+1) // the content and its newline
		if _, err := io.ReadFull(r, body); err != nil {
			return err
		}
		switch kind {
		case "blob":
			report(paths[id]+" (blob "+id[:10]+")", paths[id], body[:size])
		case "commit":
			if _, m, ok := bytes.Cut(body[:size], []byte("\n\n")); ok {
				report("message of "+id[:10], "", m)
			}
		}
	}
}

func gitOut(args ...string) ([]byte, error) {
	out, err := exec.Command("git", args...).Output() //nolint:gosec // fixed git subcommands; paths come from git itself
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out, nil
}

func gitLines(args ...string) []string {
	out, err := gitOut(args...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "leakcheck:", err)
		os.Exit(2)
	}
	var ls []string
	for _, l := range strings.Split(string(out), "\x00") {
		if l = strings.TrimSpace(l); l != "" {
			ls = append(ls, l)
		}
	}
	return ls
}

// dbConfig is the app's database settings, from the main worktree's .env
// when this one has none (a worktree's checkout has no .env).
func dbConfig() (config.DB, error) {
	if _, err := os.Stat(".env"); err != nil {
		if common, err := gitOut("rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
			main := filepath.Dir(strings.TrimSpace(string(common)))
			if _, err := os.Stat(filepath.Join(main, ".env")); err == nil {
				here, _ := os.Getwd()
				if err := os.Chdir(main); err == nil {
					defer func() { _ = os.Chdir(here) }()
				}
			}
		}
	}
	return config.LoadDB()
}

// loadTokens reads the real data of the dev and public schemas, read-only.
func loadTokens(ctx context.Context) ([]token, error) {
	cfg, err := dbConfig()
	if err != nil {
		return nil, err
	}
	cfg.Schema = "" // never db.Open: it creates the schema it is given
	pc, err := pgx.ParseConfig(cfg.URL())
	if err != nil {
		return nil, err
	}
	pc.RuntimeParams["default_transaction_read_only"] = "on"
	pc.ConnectTimeout = 10 * time.Second
	conn, err := pgx.ConnectConfig(ctx, pc)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close(context.Background()) }()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var toks []token
	for _, schema := range []string{"dev", "public"} {
		t, err := schemaTokens(ctx, tx, schema)
		if err != nil {
			return nil, fmt.Errorf("schema %s: %w", schema, err)
		}
		toks = append(toks, t...)
	}
	if len(toks) == 0 {
		return nil, errors.New("no data found in dev or public")
	}
	return toks, nil
}

package web

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Back shows a page as it was left, without asking the server, so a list
// would show the amounts from before a save. Every save therefore gives the
// saved cookie a new value; each page carries the value it was rendered with
// (data-saved), and app.js reloads one that Back brings with an older one.
const savedCookie = "saved"

// savedValue is what the cookie holds, as app.js reads it.
var savedValue = regexp.MustCompile(`^[0-9a-z]+$`)

// choices are the POSTs that save a choice of how pages look, not a record:
// app.js follows those itself on Back.
var choices = []string{"/theme", "/accent", "/history-view", "/prices-view", "/stock-view", "/working-on"}

// savedCookieValue is the cookie's value, "" for none or a foreign one.
func savedCookieValue(r *http.Request) string {
	if c, err := r.Cookie(savedCookie); err == nil && savedValue.MatchString(c.Value) {
		return c.Value
	}
	return ""
}

// savedRecorder sets the cookie as a POST is answered with success or a
// redirect (a form sent back with errors saved nothing).
type savedRecorder struct {
	http.ResponseWriter
	done bool
}

func (w *savedRecorder) WriteHeader(code int) {
	if !w.done && code < http.StatusBadRequest {
		http.SetCookie(w.ResponseWriter, &http.Cookie{Name: savedCookie, Value: strconv.FormatInt(time.Now().UnixNano(), 36), Path: "/", SameSite: http.SameSiteLaxMode})
	}
	w.done = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *savedRecorder) Write(b []byte) (int, error) {
	if !w.done {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *savedRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// markSaves wraps the answers to POSTs that save something.
func markSaves(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && !slices.Contains(choices, r.URL.Path) {
			w = &savedRecorder{ResponseWriter: w}
		}
		next.ServeHTTP(w, r)
	})
}

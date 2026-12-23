package web

import (
	"os"
	"testing"
	"time"
)

// TestMain pins the tests to one time zone, whatever the machine's: their
// clocks stand at noon UTC, already tomorrow in New Zealand, and the days
// they expect are UTC's. A test of another zone sets its own (dates_test.go).
func TestMain(m *testing.M) {
	time.Local = time.UTC
	os.Exit(m.Run())
}

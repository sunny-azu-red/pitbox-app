package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

func TestUndoAndRecentlyDeleted(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	oil := itemID(t, a.store, "Silkolene")
	rec := a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Top up"}, "performed_on": {"2026-10-29"},
		"part_item": {itoa(oil)}, "part_qty": {"25"}})
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")

	// Deleting offers Undo in its message.
	rec = a.postV(svc+"/delete", nil)
	f := flashOf(t, rec)
	if f.Undo == 0 || !strings.Contains(f.Message, "Deleted Top up") {
		t.Fatalf("flash = %+v", f)
	}
	expect(t, a.get("/"), http.StatusOK, `href="/trash"`, `Trash<span class="count count-muted">1</span>`)
	expect(t, a.get("/trash"), http.StatusOK, `href="/trash" aria-current="page"`, "Service: Top up (KTM 390, 29 Oct 2026)", `action="/trash/`+itoa(f.Undo)+`/restore"`)

	// Undo brings the service back and takes the oil again.
	rec = a.post("/trash/"+itoa(f.Undo)+"/restore", nil)
	expect(t, rec, http.StatusSeeOther)
	if l := rec.Header().Get("Location"); l != svc {
		t.Errorf("restore went to %q, want %q", l, svc)
	}
	if it, _ := a.store.GetItem(ctx, oil); it.Quantity != 500 {
		t.Errorf("oil = %v, want 500", it.Quantity)
	}
	expect(t, a.post("/trash/"+itoa(f.Undo)+"/restore", nil), http.StatusSeeOther) // twice: a message, not a 500

	// A restore that can't work explains why on the trash page.
	f = flashOf(t, a.postV(svc+"/delete", nil))
	expect(t, a.post("/items/"+itoa(oil)+"/movements", url.Values{"kind": {"used"}, "amount": {"525"}}), http.StatusSeeOther)
	rec = a.post("/trash/"+itoa(f.Undo)+"/restore", nil)
	if l := rec.Header().Get("Location"); l != "/trash" {
		t.Errorf("failed restore went to %q", l)
	}
	if msg := flashOf(t, rec); msg.Kind != "error" || !strings.Contains(msg.Message, "Can't restore") {
		t.Errorf("flash = %+v", msg)
	}

	// Ticking off and Bought offer Undo too; Empty clears the page.
	pads := itemID(t, a.store, "Rear Brake")
	entry, _ := a.store.AddShopping(ctx, stock.ShoppingInput{ItemID: &pads, Quantity: ptr(2.0)})
	f = flashOf(t, a.postV("/shopping/"+itoa(entry)+"/bought", url.Values{"amount": {"2"}}))
	if f.Undo == 0 {
		t.Fatalf("bought flash = %+v", f)
	}
	expect(t, a.post("/trash/"+itoa(f.Undo)+"/restore", nil), http.StatusSeeOther)
	if it, _ := a.store.GetItem(ctx, pads); it.Quantity != 1 {
		t.Errorf("pads = %v, want 1", it.Quantity)
	}
	expect(t, a.post("/trash/empty", nil), http.StatusSeeOther)
	expect(t, a.get("/trash"), http.StatusOK, "The trash is empty")
	expectNot(t, a.get("/"), `href="/trash"`)
}

func TestPurgeSaysWhatWentAlong(t *testing.T) {
	a := newApp(t)
	rec := a.post("/garage", url.Values{"name": {"Old bike"}, "kind": {"motorcycle"}})
	expect(t, rec, http.StatusSeeOther)
	v := rec.Header().Get("Location")
	rec = a.post("/kits", url.Values{"vehicle_id": {itoa(mustID(t, v))}, "name": {"Chain"}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.postV(rec.Header().Get("Location")+"/delete", nil), http.StatusSeeOther)
	f := flashOf(t, a.postV(v+"/delete", nil))
	if f.Undo == 0 {
		t.Fatalf("vehicle delete flash = %+v", f)
	}
	expect(t, a.get("/trash"), http.StatusOK, "Its deleted services and kits go too.")
	rec = a.post("/trash/"+itoa(f.Undo)+"/purge", nil)
	if msg := flashOf(t, rec).Message; msg != "Permanently deleted Old bike, and 1 more thing in the trash that needed it" {
		t.Errorf("flash = %q", msg)
	}
	if n, _ := a.store.CountTrash(context.Background()); n != 0 {
		t.Errorf("trash = %d", n)
	}
}

// A restore that had to drop links to things permanently deleted says so.
func TestRestoreSaysWhatItLeftOut(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ring := itemID(t, a.store, "O-Ring")
	pads := itemID(t, a.store, "Rear Brake")
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Brakes"},
		"line_item": {itoa(pads), itoa(ring)}, "line_qty": {"1", "2"}})
	expect(t, rec, http.StatusSeeOther)
	kitTrash := flashOf(t, a.postV(rec.Header().Get("Location")+"/delete", nil)).Undo
	ringTrash := flashOf(t, a.postV("/items/"+itoa(ring)+"/delete", nil)).Undo
	if kitTrash == 0 || ringTrash == 0 {
		t.Fatalf("trash ids %d, %d", kitTrash, ringTrash)
	}
	expect(t, a.post("/trash/"+itoa(ringTrash)+"/purge", nil), http.StatusSeeOther)
	msg := flashOf(t, a.post("/trash/"+itoa(kitTrash)+"/restore", nil)).Message
	if msg != "Restored Brakes. Left out 1 link to what was permanently deleted." {
		t.Errorf("flash = %q", msg)
	}
}

// Only permanent deletes ask, in a <dialog> their button opens itself
// (commandfor, no script), holding the real form; Cancel has the focus
// first, so Enter doesn't delete.
func TestPermanentDeletesAskInADialog(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	rec := a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Top up"}, "performed_on": {"2026-10-29"}})
	expect(t, rec, http.StatusSeeOther)
	id := itoa(flashOf(t, a.postV(rec.Header().Get("Location")+"/delete", nil)).Undo)
	page := a.get("/trash")
	expect(t, page, http.StatusOK,
		`type="button" commandfor="confirm-`+id+`" command="show-modal" aria-label="Delete Top up`,
		`<dialog class="confirm" id="confirm-`+id+`" closedby="any" aria-labelledby="confirm-`+id+`-title"`,
		`<form class="form-actions" method="post" action="/trash/`+id+`/purge">`,
		`command="close" autofocus>Cancel</button>`,
		`commandfor="confirm-empty" command="show-modal"`, `action="/trash/empty"`,
		"It can&#39;t be restored after that.")
	expectNot(t, page, "data-confirm", "after that.false")
}

// TestUndoTakesTheSpellingInUse: Undo brings a record back in the
// spellings in use now, ignoring case, as a save takes them: a "ktm"
// deleted, a "KTM" saved since, then the Undo, comes back as "KTM", so no
// name is in a suggestion list twice. A purchase's Shop shares its list
// with a service's Workshop. (A service's own: TestVisitAfterUndo.)
func TestUndoTakesTheSpellingInUse(t *testing.T) {
	ctx := context.Background()
	created := func(t *testing.T, rec *httptest.ResponseRecorder) string {
		t.Helper()
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	undo := func(t *testing.T, a *testApp, del *httptest.ResponseRecorder) {
		t.Helper()
		expect(t, del, http.StatusSeeOther)
		f := flashOf(t, del)
		if f.Undo == 0 {
			t.Fatalf("no Undo: %+v", f)
		}
		expect(t, a.post("/trash/"+itoa(f.Undo)+"/restore", nil), http.StatusSeeOther)
	}

	t.Run("item and its SKU", func(t *testing.T) {
		a := newApp(t)
		a.seed()
		item := func(name, brand, category, location string) url.Values {
			return url.Values{"name": {name}, "brand": {brand}, "category": {category}, "location": {location}, "unit": {"piece"}, "quantity": {"0"},
				"sku_code": {"F-" + name}, "sku_kind": {"manufacturer"}, "sku_brand": {brand}}
		}
		old := created(t, a.post("/items", item("Spark plug", "ngk iridium", "garage bits", "shelf q")))
		undoOf := a.postV(old+"/delete", nil)
		created(t, a.post("/items", item("Glow plug", "NGK Iridium", "Garage Bits", "Shelf Q")))
		undo(t, a, undoOf)
		it, err := a.store.GetItem(ctx, mustID(t, old))
		if err != nil {
			t.Fatal(err)
		}
		if got := it.Brand + " · " + it.Category + " · " + it.Location + " · " + it.SKUs[0].Brand; got != "NGK Iridium · Garage Bits · Shelf Q · NGK Iridium" {
			t.Errorf("restored item: %s", got)
		}
	})

	t.Run("vehicle", func(t *testing.T) {
		a := newApp(t)
		bike := func(name, make, model string) url.Values {
			return url.Values{"name": {name}, "kind": {"motorcycle"}, "color": {"#e8a33d"}, "odometer": {"100"}, "make": {make}, "model": {model}}
		}
		old := created(t, a.post("/garage", bike("Spare", "husqvarna", "svartpilen 401")))
		undoOf := a.postV(old+"/delete", nil)
		created(t, a.post("/garage", bike("Daily", "Husqvarna", "Svartpilen 401")))
		undo(t, a, undoOf)
		v, err := a.store.GetVehicle(ctx, mustID(t, old))
		if err != nil {
			t.Fatal(err)
		}
		if got := v.Make + " " + v.Model; got != "Husqvarna Svartpilen 401" {
			t.Errorf("restored vehicle: %s", got)
		}
	})

	t.Run("kit", func(t *testing.T) {
		a := newApp(t)
		k390, k1290 := a.seed()
		old := created(t, a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"sprocket swap"}}))
		undoOf := a.postV(old+"/delete", nil)
		created(t, a.post("/kits", url.Values{"vehicle_id": {itoa(k1290)}, "name": {"Sprocket Swap"}}))
		undo(t, a, undoOf)
		k, err := a.store.GetKit(ctx, mustID(t, old))
		if err != nil {
			t.Fatal(err)
		}
		if k.Name != "Sprocket Swap" {
			t.Errorf("restored kit: %s", k.Name)
		}
	})

	t.Run("purchase, beside a service's workshop", func(t *testing.T) {
		a := newApp(t)
		k390, _ := a.seed()
		oil := itemID(t, a.store, "Silkolene")
		expect(t, a.post(itemPath(oil)+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"l"}, "supplier": {"moto 24"}}), http.StatusSeeOther)
		moves, err := a.store.ListMovements(ctx, store.MovementFilter{ItemID: oil, Kind: stock.MoveBought})
		if err != nil || len(moves) != 1 {
			t.Fatalf("purchases = %+v, %v", moves, err)
		}
		bought := "/movements/" + itoa(moves[0].ID)
		undoOf := a.postV(bought+"/delete", url.Values{"back": {"/activity"}})
		created(t, a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-29"},
			"odometer": {"10000"}, "workshop": {"Moto 24"}}))
		undo(t, a, undoOf)
		m, err := a.store.GetMovement(ctx, moves[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if m.Supplier != "Moto 24" {
			t.Errorf("restored purchase: %s", m.Supplier)
		}
		expect(t, a.get("/services/new"), http.StatusOK, `<datalist id="workshops"><option value="Moto 24"></datalist>`)
	})
}

// A service whose reading no longer fits is refused in the form's words,
// as one sentence.
func TestServiceThatNoLongerFitsSaysWhy(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	log := func(day, odometer string) string {
		rec := a.post("/services", url.Values{"odometer": {odometer}, "vehicle_id": {itoa(k390)}, "title": {"Chain"}, "performed_on": {day}})
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	undo := flashOf(t, a.postV(log("2026-10-20", "15000")+"/delete", nil)).Undo
	log("2026-10-10", "16000")
	want := Flash{Kind: "error", Message: "Can't restore: lower than the " + stock.FormatDistance(16000, stock.UnitKm) + " logged on 10 Oct 2026, before this service."}
	if f := flashOf(t, a.post("/trash/"+itoa(undo)+"/restore", nil)); f != want {
		t.Errorf("flash = %+v, want %+v", f, want)
	}
}

// Undoing a deleted stock change answers in the words of the delete, and
// what can't be restored says why in one sentence.
func TestRestoredStockChangeIsNamed(t *testing.T) {
	a := newApp(t)
	a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	ctx := context.Background()
	price := 40.0
	if err := a.store.AddMovement(ctx, stock.MovementInput{ItemID: pads, Kind: stock.MoveBought, Delta: 2, TotalPrice: &price}); err != nil {
		t.Fatal(err)
	}
	if err := a.store.AddMovement(ctx, stock.MovementInput{ItemID: pads, Kind: stock.MoveUsed, Delta: -1}); err != nil {
		t.Fatal(err)
	}
	moves, err := a.store.ListMovements(ctx, store.MovementFilter{ItemID: pads})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		kind stock.MovementKind
		name string
	}{{stock.MoveBought, "purchase"}, {stock.MoveUsed, "use"}} {
		i := slices.IndexFunc(moves, func(m stock.Movement) bool { return m.Kind == tt.kind })
		f := flashOf(t, a.postV("/movements/"+itoa(moves[i].ID)+"/delete", nil))
		if !strings.HasPrefix(f.Message, "Deleted the "+tt.name+" of OEM Rear Brake Pads") || f.Undo == 0 {
			t.Fatalf("delete: %+v", f)
		}
		if got := flashOf(t, a.post("/trash/"+itoa(f.Undo)+"/restore", nil)); got != (Flash{Kind: "success", Message: "Restored the " + tt.name + " of OEM Rear Brake Pads"}) {
			t.Errorf("undo: %+v", got)
		}
	}
	// Deleted, then its item archived.
	i := slices.IndexFunc(moves, func(m stock.Movement) bool { return m.Kind == stock.MoveUsed })
	undo := flashOf(t, a.postV("/movements/"+itoa(moves[i].ID)+"/delete", nil)).Undo
	entry, err := a.store.AddShopping(ctx, stock.ShoppingInput{ItemID: &pads})
	if err != nil {
		t.Fatal(err)
	}
	listed := flashOf(t, a.postV("/shopping/"+itoa(entry)+"/delete", nil)).Undo
	if _, err := a.store.ArchiveItem(ctx, pads, cur(t, a.store, store.WhatItem, pads)); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int64]string{
		undo:   "Can't restore: OEM Rear Brake Pads is archived; restore it first.",
		listed: "Can't restore: its item is archived; restore it first.",
	} {
		if got := flashOf(t, a.post("/trash/"+itoa(id)+"/restore", nil)); got != (Flash{Kind: "error", Message: want}) {
			t.Errorf("restore: %+v, want %q", got, want)
		}
	}
}

// A message or a question about a trash entry names the thing, not its
// label; a deleted stock change or photo isn't its item, which is still
// there; and what was only ticked off wasn't deleted.
func TestTrashNamesTheThing(t *testing.T) {
	a := newApp(t)
	a.seed()
	ctx := context.Background()
	pads := itemID(t, a.store, "Rear Brake")
	for _, in := range []stock.MovementInput{{Kind: stock.MoveBought, Delta: 2}, {Kind: stock.MoveUsed, Delta: -1}, {Kind: stock.MoveAdjusted, Delta: 1}} {
		in.ItemID = pads
		if err := a.store.AddMovement(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	moves, err := a.store.ListMovements(ctx, store.MovementFilter{ItemID: pads})
	if err != nil {
		t.Fatal(err)
	}
	deleted := func(kind stock.MovementKind) int64 {
		i := slices.IndexFunc(moves, func(m stock.Movement) bool { return m.Kind == kind })
		return flashOf(t, a.postV("/movements/"+itoa(moves[i].ID)+"/delete", nil)).Undo
	}
	listed := func(text string) string {
		id, err := a.store.AddShopping(ctx, stock.ShoppingInput{FreeText: text})
		if err != nil {
			t.Fatal(err)
		}
		return "/shopping/" + itoa(id)
	}
	for _, tt := range []struct {
		undo              int64
		title, meta, name string // the question also says which stock change
	}{
		{deleted(stock.MoveUsed), "Used: OEM Rear Brake Pads (−1 pcs, ", "Deleted ", "the use of OEM Rear Brake Pads"},
		{deleted(stock.MoveAdjusted), "Adjusted: OEM Rear Brake Pads (&#43;1 pcs, ", "Deleted ", "the adjustment of OEM Rear Brake Pads"},
		{deleted(stock.MoveBought), "Bought: OEM Rear Brake Pads (&#43;2 pcs, ", "Deleted ", "the purchase of OEM Rear Brake Pads"},
		{flashOf(t, a.postV(listed("Zip ties")+"/bought", nil)).Undo, "Shopping list: Zip ties<", "Ticked off ", "the shopping list entry Zip ties"},
		{flashOf(t, a.postV(listed("Rags (blue)")+"/delete", nil)).Undo, "Shopping list: Rags (blue)<", "Removed ", "the shopping list entry Rags (blue)"},
	} {
		if tt.undo == 0 {
			t.Fatalf("%s: no Undo", tt.name)
		}
		_, row, _ := strings.Cut(a.get("/trash").Body.String(), `<span class="title">`+tt.title)
		row, _, _ = strings.Cut(row, "</li>")
		for _, want := range []string{`<span class="meta">` + tt.meta, "Delete " + tt.name, `aria-label="Delete ` + tt.name} {
			if !strings.Contains(row, want) {
				t.Errorf("%s: no %q in its row:\n%s", tt.title, want, row)
			}
		}
		asks := regexp.MustCompile(`Delete ` + regexp.QuoteMeta(tt.name) + `( \(&#43;2 pcs, [^()]+\)| \(&#43;1 pcs, [^()]+\)| \(−1 pcs, [^()]+\))? permanently\?`).FindStringSubmatch(row)
		if asks == nil || (asks[1] != "") != strings.HasSuffix(tt.name, "Brake Pads") {
			t.Errorf("%s: asked %q", tt.name, asks)
		}
		if got := flashOf(t, a.post("/trash/"+itoa(tt.undo)+"/purge", nil)); got != (Flash{Kind: "success", Message: "Permanently deleted " + tt.name}) {
			t.Errorf("purge: %+v, want %q", got, tt.name)
		}
	}
	// So does a purchase ticked off the list: its item is in stock.
	entry, err := a.store.AddShopping(ctx, stock.ShoppingInput{ItemID: &pads})
	if err != nil {
		t.Fatal(err)
	}
	bought := flashOf(t, a.postV("/shopping/"+itoa(entry)+"/bought", url.Values{"amount": {"1"}})).Undo
	expect(t, a.get("/trash"), http.StatusOK, "Everything you deleted or ticked off stays here", "Delete the shopping list entry OEM Rear Brake Pads permanently?")
	if got := flashOf(t, a.post("/trash/"+itoa(bought)+"/purge", nil)).Message; got != "Permanently deleted the shopping list entry OEM Rear Brake Pads" {
		t.Errorf("purge: %q", got)
	}
	// Undoing a tick says the thing alone.
	undo := flashOf(t, a.postV(listed("Zip ties")+"/bought", nil)).Undo
	if got := flashOf(t, a.post("/trash/"+itoa(undo)+"/restore", nil)).Message; got != "Restored Zip ties to the shopping list" {
		t.Errorf("restore: %q", got)
	}
	// Photos: removed, or replaced by another.
	for label, want := range map[string]string{
		"Photo: OEM Rear Brake Pads":            "the photo of OEM Rear Brake Pads",
		"Photo: OEM Rear Brake Pads (replaced)": "the photo of OEM Rear Brake Pads",
	} {
		if got := trashName(store.TrashPhoto, label); got != want {
			t.Errorf("trashName(%q) = %q, want %q", label, got, want)
		}
	}
}

// A deleted stock change's amount follows the number format, as its day
// does the date format, and the item's Shown in.
func TestTrashAmountFollowsTheFormat(t *testing.T) {
	useSettings(t, func(s *stock.Settings) { s.NumberFormat = stock.NumberCommaDot })
	a := newApp(t)
	expect(t, a.post("/items", url.Values{"name": {"Fork Oil"}, "unit": {"ml"}, "shown_in": {"ml"}, "quantity": {"0"}}), http.StatusSeeOther)
	item := itemPath(itemID(t, a.store, "Fork Oil"))
	expect(t, a.post(item+"/movements", url.Values{"kind": {"bought"}, "amount": {"1250"}, "amount_unit": {"ml"}, "occurred_on": {"2026-10-20"}}), http.StatusSeeOther)
	moves, err := a.store.ListMovements(context.Background(), store.MovementFilter{ItemID: mustID(t, item)})
	if err != nil || len(moves) != 1 {
		t.Fatal(moves, err)
	}
	expect(t, a.postV("/movements/"+itoa(moves[0].ID)+"/delete", nil), http.StatusSeeOther)
	expect(t, a.get("/trash"), http.StatusOK, "1,250 ml, 20 Oct 2026)")
	useSettings(t, func(s *stock.Settings) { s.NumberFormat = stock.NumberDotComma })
	page := a.get("/trash")
	expect(t, page, http.StatusOK, "1.250 ml, 20 Oct 2026)")
	expectNot(t, page, "1,250")
}

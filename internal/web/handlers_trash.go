package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// trashList lists what was deleted and can be restored.
func (s *Server) trashList(w http.ResponseWriter, r *http.Request) error {
	entries, err := s.store.ListTrash(r.Context())
	if err != nil {
		return err
	}
	s.render(w, r, http.StatusOK, "trash", View{Title: "Trash", Nav: "trash", Data: entries})
	return nil
}

// trashThumb serves the thumbnail of a photo in the trash. A trash entry
// never changes (restoring or purging removes it, and ids aren't reused),
// so the browser may keep it for good.
func (s *Server) trashThumb(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	p, err := s.store.TrashThumb(r.Context(), id)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", p.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	_, err = w.Write(p.Data)
	return err
}

// restoredTo is the page that shows what a restore brought back, or the
// trash when that belongs to another vehicle than the one worked on (its
// page is out of view meanwhile, elsewhere; a shopping list entry: it isn't on
// the vehicle's part of the list).
func (s *Server) restoredTo(r *http.Request, res store.Restored) (string, error) {
	working, err := s.working(r)
	if err != nil {
		return "", err
	}
	if working == 0 {
		return s.restoredToPart(r, res)
	}
	var vehicleID int64
	switch res.Kind {
	case store.TrashVehicle:
		vehicleID = res.ID
	case store.TrashKit:
		k, err := s.store.GetKit(r.Context(), res.ID)
		if err != nil {
			return "", err
		}
		vehicleID = k.VehicleID
	case store.TrashService:
		rec, err := s.store.GetService(r.Context(), res.ID)
		if err != nil {
			return "", err
		}
		vehicleID = rec.VehicleID
	case store.TrashShopping, store.TrashBought:
		// The entry is back on the list: on the vehicle's part, or the
		// trash it came from when it is another vehicle's.
		e, err := s.store.GetShopping(r.Context(), res.ID)
		if err != nil {
			return "", err
		}
		if e.For(working) {
			return restoredPath(res), nil
		}
		return "/trash", nil
	default:
		return restoredPath(res), nil
	}
	if vehicleID != working {
		return "/trash", nil
	}
	return restoredPath(res), nil
}

// restoredToPart is restoredPath, or for a shopping list entry the vehicle's
// part of the list it was undone on, when it is on that part.
func (s *Server) restoredToPart(r *http.Request, res store.Restored) (string, error) {
	path := restoredPath(res)
	from, err := url.Parse(s.back(r, path))
	if err != nil || path != "/shopping" || from.Path != path {
		return path, nil //nolint:nilerr // an address that can't be read is no part of the list
	}
	v := vehicleParam(from.Query())
	if v == 0 {
		return path, nil
	}
	e, err := s.store.GetShopping(r.Context(), res.ID)
	if err != nil || !e.For(v) {
		return path, err
	}
	return from.String(), nil
}

// restoredPath is the page that shows what a restore brought back.
func restoredPath(res store.Restored) string {
	switch res.Kind {
	case store.TrashService:
		return servicePath(res.ID)
	case store.TrashKit:
		return kitPath(res.ID)
	case store.TrashVehicle:
		return vehiclePath(res.ID)
	case store.TrashShopping, store.TrashBought:
		return "/shopping"
	}
	return itemPath(res.ID) // item, movement, photo
}

func (s *Server) trashRestore(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	res, err := s.store.RestoreTrash(r.Context(), id)
	if err != nil {
		var conflict *store.ConflictError
		var short *store.InsufficientStockError
		cant := "Can't restore: "
		if res.Kind == store.TrashBought {
			cant = "Can't undo: " // the button's word
		}
		switch {
		case errors.Is(err, store.ErrNotFound):
			s.redirectInfo(w, r, s.back(r, "/trash"), "That was restored or permanently deleted already")
			return nil
		case errors.As(err, &conflict):
			s.setFlash(w, "error", cant+conflict.Message)
		case errors.As(err, &short):
			s.setFlash(w, "error", cant+"only "+short.Qty(short.Have)+" of "+short.ItemName+
				" in stock, and it needs "+short.Qty(short.Need))
		default:
			return err
		}
		s.redirect(w, r, s.back(r, "/trash"), "")
		return nil
	}
	name := trashName(res.Kind, res.Label)
	msg := "Restored " + name
	switch res.Kind {
	case store.TrashKit, store.TrashService:
		// Without its vehicle and day, which tell it apart in the trash.
		msg = "Restored " + res.Name
	case store.TrashMovement:
		msg = "Restored the " + changeName(res.Movement) + " of " + res.Name
	case store.TrashShopping:
		msg = "Restored " + res.Name + " to the shopping list"
	case store.TrashBought:
		msg = "Undid buying " + res.Name + ". It's back on the shopping list."
	case store.TrashPhoto:
		msg = "Restored the photo of " + res.Name
	}
	if res.Dropped > 0 {
		msg = strings.TrimSuffix(msg, ".") + ". Left out " + plural(res.Dropped, "link") + " to what was permanently deleted."
	}
	to, err := s.restoredTo(r, res)
	if err != nil {
		return err
	}
	if res.Replaced != 0 {
		// The photo it took the place of went to the trash in turn.
		s.redirectUndo(w, r, to, strings.TrimSuffix(msg, ".")+". The newer photo is in the trash.", res.Replaced)
		return nil
	}
	s.redirect(w, r, to, msg)
	return nil
}

// trashName is what a message or a question calls a trash entry: the thing
// ("Brake Pads"), not its label ("Item: Brake Pads"). A shopping list entry
// goes without why it left the list; a stock change and a photo say what
// they are, as their item is another thing, which is still there.
func trashName(kind, label string) string {
	label, _ = stock.TrashWhy(kind, label)
	what, name, _ := strings.Cut(label, ": ")
	switch kind {
	case store.TrashPhoto:
		return "the photo of " + name
	case store.TrashMovement:
		name, _ = cutLast(name, " (") // its amount and day end the label
		var of stock.MovementKind
		for _, k := range []stock.MovementKind{stock.MoveBought, stock.MoveUsed, stock.MoveAdjusted, stock.MoveStarting} {
			if k.Label() == what {
				of = k
			}
		}
		return "the " + changeName(of) + " of " + name
	}
	return name
}

// trashGone is what a trash entry is called once it is deleted for good: a
// shopping list entry says it is one, or it would read as the item going.
func trashGone(kind, label string) string {
	name := trashName(kind, label)
	if kind == store.TrashShopping || kind == store.TrashBought {
		return "the shopping list entry " + name
	}
	return name
}

// trashAsk is what the question before that calls it: also which one, as an
// item may have several stock changes there ("the purchase of Brake Pads
// (+2 pcs, 3 Jan 2027)").
func trashAsk(kind, label string) string {
	name := trashGone(kind, label)
	if kind == store.TrashMovement {
		if _, which := cutLast(label, " ("); which != "" {
			name += " (" + which
		}
	}
	return name
}

// cutLast cuts s around the last sep; without one, after is empty.
func cutLast(s, sep string) (before, after string) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):]
	}
	return s, ""
}

func (s *Server) trashPurge(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	e, err := s.store.GetTrash(r.Context(), id) // for the message
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	others, err := s.store.PurgeTrash(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.redirectInfo(w, r, s.back(r, "/trash"), "That was restored or permanently deleted already")
		return nil
	} else if err != nil {
		return err
	}
	msg := "Permanently deleted " + trashGone(e.Kind, e.Label)
	if others > 0 {
		msg += fmt.Sprintf(", and %d more %s in the trash that needed it", others, pluralOnly(others, "thing"))
	}
	s.redirect(w, r, "/trash", msg)
	return nil
}

func (s *Server) trashEmpty(w http.ResponseWriter, r *http.Request) error {
	n, err := s.store.EmptyTrash(r.Context())
	if err != nil {
		return err
	}
	if n == 0 {
		s.redirectInfo(w, r, "/trash", "The trash was already empty")
		return nil
	}
	s.redirect(w, r, "/trash", "Emptied the trash")
	return nil
}

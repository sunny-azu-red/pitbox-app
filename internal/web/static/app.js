// Pitbox — the behaviour HTML and CSS can't give on their own (current
// Chrome; see AGENTS.md): repeating form rows, unit pickers and stock
// badges, suggestion dropdowns, photo shrinking, barcode scanning,
// clipboard, toasts, tabs, the Appearance panel without a reload, the
// double-submit guard, keyboard shortcuts, the History graphs (where their
// marks and line go) and the vehicle cards' glow under the cursor. Dialogs,
// popovers, the "?" hints and the kit form's choice of what comes between
// full services and Break-in at need none of it. JavaScript is assumed
// (docs/conventions.md); the server never relies on what it did.
(function () {
  "use strict";

  // ---- Toasts -------------------------------------------------------------
  function toast(message, kind) {
    var box = document.getElementById("toasts");
    if (!box || !message) return;
    var el = document.createElement("div");
    el.className = "toast" + (kind === "error" ? " error" : "");
    el.textContent = message;
    box.appendChild(el);
    setTimeout(function () { el.remove(); }, kind === "error" ? 6000 : 3000);
  }
  // Server sends `HX-Trigger: {"toast": {"message": "...", "kind": "success"}}`.
  document.addEventListener("toast", function (e) {
    var d = e.detail || {};
    toast(d.message, d.kind);
  });
  // Not for what Stock's heading asks by itself after a quick -/+: that was
  // saved and said so, and "Try again" would have it pressed twice.
  function heading(e) { return e.target.id === "stock-worth"; }
  document.addEventListener("htmx:response:error", function (e) {
    if (heading(e)) return;
    toast("Pitbox hit an error. Try again.", "error");
  });
  // htmx:error is any failed request (no answer, or a timeout), and also a
  // bug in a swap: only a request's says the server can't be reached.
  document.addEventListener("htmx:error", function (e) {
    if (!e.detail || !e.detail.ctx || e.detail.ctx.response || heading(e)) return;
    toast("Can't reach the server.", "error");
  });

  // Preserve keyboard focus across an htmx swap: of the sort direction (out
  // of band), and of a stock row, whose − and + come back as new buttons. −
  // off at 0 leaves it to +. Where it is as the answer comes: moved on
  // meanwhile, it stays there.
  var focusedId = null;
  document.addEventListener("htmx:before:swap", function () {
    var active = document.activeElement;
    var quick = active && active.closest(".item-actions") && active.matches(":focus-visible");
    focusedId = active && (quick || active.id === "dir-asc" || active.id === "dir-desc") ? active.id : null;
  });
  // After the whole swap: htmx 4 swaps the out-of-band parts (the sort
  // direction among them) after the results, each settling on its own.
  document.addEventListener("htmx:after:swap", function () {
    if (focusedId && document.activeElement === document.body) {
      var el = document.getElementById(focusedId);
      if (el && el.disabled) el = el.closest(".item-actions").querySelector("button:enabled");
      if (el) el.focus();
    }
    focusedId = null;
  });

  // ---- Double submits ---------------------------------------------------
  // A double click on "Save" must not log a service (and take its parts from
  // stock) twice. htmx forms (the quick -/+ buttons) are meant to be
  // clicked repeatedly and are left alone.
  //
  // A form with a one-time key (form_key) says "Saving…" on its button. Still
  // on the page after 15 s (a slow or lost connection), it unlocks and says
  // "Still saving… try again": the server saves a key at most once, so a
  // retry of a save that went through only leads to what it saved. One
  // without (Archive, the dial) unlocks then too, its button as it was: it
  // carries a version or says how it is to be, so a repeat changes nothing.
  // A photo stays locked: sending one can rightly take longer.
  var retryAfter = 15000;
  var pending = []; // [form, button, timer, original button HTML]
  function submitButton(form, submitter) {
    // Enter "clicks" the hidden plain-save button of the new item form.
    if (submitter && !submitter.classList.contains("sr-only")) return submitter;
    return form.querySelector('button[type="submit"].btn-primary') ||
      form.querySelector('button[type="submit"]:not(.sr-only)');
  }
  function label(btn, text) {
    var icon = btn.querySelector("svg");
    btn.textContent = "";
    if (icon) btn.append(icon, " ");
    btn.append(text);
  }
  function settle(form) {
    pending = pending.filter(function (p) {
      if (p[0] !== form) return true;
      clearTimeout(p[2]);
      if (p[1]) p[1].innerHTML = p[3];
      return false;
    });
  }
  document.addEventListener("submit", function (e) {
    var form = e.target;
    if (e.defaultPrevented || form.method !== "post" || form.hasAttribute("hx-post") ||
        form.closest(".appearance")) return;
    if (form.dataset.submitting) {
      e.preventDefault();
      return;
    }
    form.dataset.submitting = "1";
    // For retyped, on Back: saved when the cookie says another save than now.
    if (form === typedIn) history.replaceState(Object.assign({}, history.state, { sent: savedNow() }), "");
    var btn = form.querySelector('input[name="form_key"]') && submitButton(form, e.submitter);
    var original = btn ? btn.innerHTML : "";
    pending.forEach(function (p) {
      if (p[0] === form && p[1] === btn) original = p[3]; // a retry: keep the first label
    });
    settle(form);
    if (btn) label(btn, "Saving…");
    else if (form.enctype === "multipart/form-data") return;
    var timer = setTimeout(function () {
      delete form.dataset.submitting;
      if (btn) label(btn, "Still saving… try again");
    }, retryAfter);
    pending.push([form, btn, timer, original]);
  });
  // Coming back with the back button restores the page as it was left.
  window.addEventListener("pageshow", function () {
    retyped();
    document.querySelectorAll("select[data-submit-on-change]").forEach(function (s) { s.form.reset(); });
    document.querySelectorAll("form[data-submitting]").forEach(function (f) {
      delete f.dataset.submitting;
      // Saved: what was typed left with it. Not when it was refused, nor
      // when another form was sent (Work on, a quick +).
      if (f === typedIn && savedSince()) dirty = false;
    });
    document.querySelectorAll("[data-photo-label][data-text]").forEach(function (l) {
      l.textContent = l.dataset.text; // not "Uploading…" any more
    });
    pending.slice().forEach(function (p) { settle(p[0]); });
  });

  // Typing in a form (other than the stock filters) marks the page as
  // having unsaved changes, so the "a" and "l" shortcuts ask before leaving.
  var dirty = false;
  var typedIn = null; // the only form typed in, null for more than one
  function typed(form) {
    typedIn = !dirty || typedIn === form ? form : null;
    dirty = true;
  }
  // What the page holds was refused, or typed after it was sent (retyped).
  function notSent() {
    if (history.state && "sent" in history.state) history.replaceState(Object.assign({}, history.state, { sent: undefined }), "");
  }
  // The latest save (saved.go), and whether it is newer than the page.
  function savedNow() {
    var s = document.cookie.match(/(?:^|;\s*)saved="?([0-9a-z]+)"?(?:;|$)/);
    return s ? s[1] : "";
  }
  function savedSince() { return savedNow() !== (document.documentElement.getAttribute("data-saved") || ""); }
  document.addEventListener("input", function (e) {
    // The Appearance panel saves as it goes: trying a colour isn't typing.
    if (e.target.form && e.target.form.method === "post" && !e.target.closest(".appearance")) {
      typed(e.target.form);
      notSent();
    }
    if (e.target.matches("input[data-part-qty]")) updateStockBadges(e.target);
  });
  // The vehicle page's reading is changed in its dial (the "dial" partial):
  // a click turns the number into its box, Esc puts it back, and so does
  // leaving the box as it was. One typed in stays open when it is left.
  function editDial(dial, on) {
    var form = dial.querySelector(".dial-form"), box = form.elements.odometer;
    box.value = box.getAttribute("data-last");
    box.removeAttribute("aria-invalid"); // the reading refused is gone
    box.parentElement.classList.remove("has-error");
    form.hidden = !on;
    dial.querySelector(".dial-open").hidden = on;
    if (!on && typedIn === form) dirty = false; // what was typed is gone
    if (on) box.select();
  }
  document.addEventListener("click", function (e) {
    var open = e.target.closest(".dial-open");
    if (open) editDial(open.closest(".dial"), true);
    // A double click on the dial isn't one on the tick that came under it.
    else if (e.detail > 1 && e.target.closest(".dial-save")) e.preventDefault();
  });
  // Nor does its second press leave the box, nor one beside it. The tick's
  // own does: leaving the box is what writes "+350" out.
  document.addEventListener("mousedown", function (e) {
    if (e.target.closest(".dial-form") && !e.target.closest(e.detail > 1 ? "input" : "input, button")) e.preventDefault();
  });
  document.addEventListener("keydown", function (e) {
    var form = e.key === "Escape" && e.target.closest(".dial-form");
    if (!form) return;
    editDial(form.closest(".dial"), false);
    form.closest(".dial").querySelector(".dial-open").focus();
  });
  document.addEventListener("focusout", function (e) {
    var form = e.target.closest(".dial-form");
    // Not when the window is what was left, nor for the form's own tick.
    if (!form || form.hidden || !document.hasFocus() || form.contains(e.relatedTarget) || form.dataset.submitting) return;
    if (form.elements.odometer.value.trim() === form.elements.odometer.getAttribute("data-last")) editDial(form.closest(".dial"), false);
  });
  // A form sent back with errors still holds what was typed, unsaved.
  document.querySelectorAll('form[method="post"]').forEach(function (f) {
    if (f.querySelector(".has-error, .error-summary")) typed(f);
  });

  // ---- Repeating form rows ------------------------------------------------
  // A list of rows (<div class="rows" data-row-template="tpl-id">: an item's
  // SKUs, a kit's or service's parts) always ends with one empty row to
  // type into (withEmptyRow). Typing in the first box of the last row (the
  // SKU's code, the part's item) adds the next empty row from the
  // template; emptying it again while the row under it is that untouched
  // last row takes that row away, so this one is the empty row again. The
  // other boxes (the amount, its unit) add and remove nothing. A row with
  // nothing typed (spaces are nothing, as when saving) carries data-blank,
  // which hides the last one's × (app.css).
  document.addEventListener("input", function (e) {
    var row = e.target.closest(".row-line");
    var rows = row && row.parentElement;
    if (!rows || !rows.matches(".rows[data-row-template]")) return;
    row.toggleAttribute("data-blank", blankRow(row));
    if (keyBox(row) !== e.target) return;
    var shown = visibleRows(rows);
    var at = shown.indexOf(row);
    if (e.target.value.trim()) {
      if (at === shown.length - 1) addRow(rows);
    } else if (at === shown.length - 2 && blankRow(shown[at + 1])) {
      shown[at + 1].remove();
    }
  });
  document.addEventListener("click", function (e) {
    var rm = e.target.closest("[data-remove-row]");
    if (!rm) return;
    e.preventDefault();
    var row = rm.closest(".row-line");
    var container = row && row.parentElement;
    if (!row) return;
    typed(row.closest("form"));
    // Keep at least one row: clear it instead of removing it. (Rows
    // put aside for another vehicle, followVehicle, don't count.)
    if (container && visibleRows(container).length <= 1) {
      row.classList.remove("has-error");
      row.setAttribute("data-blank", "");
      row.querySelectorAll("input").forEach(function (i) { i.value = ""; i.removeAttribute("aria-invalid"); });
      row.querySelectorAll("select").forEach(function (s) { s.selectedIndex = 0; delete s.dataset.before; delete s.dataset.picked; });
      row.querySelectorAll("[data-stock-badge]").forEach(function (n) { n.textContent = ""; });
      row.querySelectorAll(".has-error").forEach(function (el) { el.classList.remove("has-error"); });
      row.querySelectorAll(".field-error").forEach(function (el) { el.remove(); });
      row.querySelectorAll("input[data-item-pick]").forEach(followItem);
      syncUnits(row.closest("form"));
      if (e.detail === 0) keyBox(row).focus();
    } else {
      var at = container ? visibleRows(container).indexOf(row) : -1;
      row.remove();
      if (!container) return;
      // Still one empty row at the end (the one removed may have been it).
      var shown = visibleRows(container);
      var last = shown[shown.length - 1];
      if (last && keyBox(last) && keyBox(last).value.trim()) addRow(container);
      // The rows left may share the removed row's item.
      updateStockBadges(container);
      // A key's click (detail 0) leaves the focus on the × of the row now in
      // its place, or in the box of the empty one, which has none.
      if (e.detail === 0) {
        shown = visibleRows(container);
        var next = shown[Math.min(at, shown.length - 1)];
        (blankRow(next) ? keyBox(next) : next.querySelector("[data-remove-row]")).focus();
      }
    }
  });

  // addRow adds a row from the template of rows (its data-row-template)
  // at its end, and returns it.
  function addRow(rows) {
    var tpl = document.getElementById(rows.getAttribute("data-row-template"));
    if (!tpl) return null;
    rows.appendChild(tpl.content.cloneNode(true));
    syncUnits(rows.closest("form"));
    var added = rows.lastElementChild;
    if (added) ownHints(added);
    if (added) added.querySelectorAll('input[list]:not([type="color"])').forEach(enhanceCombo);
    return added;
  }
  // ownHints gives the hints of a row copied from its template ids of their
  // own: with the template's, every added row's would open the first one's.
  var hintCopies = 0;
  function ownHints(row) {
    row.querySelectorAll("[interestfor]").forEach(function (control) {
      var old = control.getAttribute("interestfor");
      var hint = row.querySelector("#" + CSS.escape(old));
      if (!hint) return;
      var id = old + "-" + ++hintCopies;
      hint.id = id;
      control.setAttribute("interestfor", id);
      if (control.hasAttribute("aria-describedby")) control.setAttribute("aria-describedby", id);
      control.dataset.anchor = hint.firstElementChild.dataset.anchor = "--" + id;
    });
  }
  // visibleRows are the rows of a list, without its heading and the rows
  // put aside for another vehicle (followVehicle).
  function visibleRows(rows) {
    return Array.prototype.slice.call(rows.querySelectorAll(".row-line:not(.row-head):not([hidden])"));
  }
  // keyBox is a row's first box, whose text adds the next row: the SKU's
  // code, the part's item.
  function keyBox(row) {
    return row.querySelector('input:not([type="hidden"])');
  }
  // blankRow tells whether nothing is typed in a row. Its selects don't
  // count: they hold a default, as when saving (empty rows are dropped).
  function blankRow(row) {
    return Array.prototype.every.call(row.querySelectorAll('input:not([type="hidden"])'), function (i) {
      return !i.value.trim();
    });
  }

  // ---- Unit pickers -------------------------------------------------------
  // In the item form, Counted in (pieces, a volume or a weight: the radio's
  // value is its metric base unit, its kind) decides which sub units the
  // quantity selects offer: pcs; ml, L, then fl oz, qt, gal; g, kg, then
  // oz, lb (the <hr> between them shows when both systems do). The unit
  // picked says the system (stock.Unit.Kind): picking one of the other
  // system in one select switches the form's other selects to it, as an
  // item keeps to one, but never one beside a typed number: "4" in L must
  // not become 4 fl oz unseen, so it keeps its unit and saving refuses the
  // mix at its field. A select whose unit no longer applies (a new SKU
  // row's, or all of them when Counted in changes) takes the unit of the
  // one of its name above it, else of the first (In stock's), as packs are
  // usually alike: a new SKU under a 1 qt one is in qt too. Counted in
  // keeps the system: fl oz becomes oz, not g.
  function syncUnits(form, changed) {
    if (!form) return;
    var checked = form.querySelector('input[name="unit"]:checked');
    if (!checked) return;
    var kind = checked.value;
    var price = form.querySelector("#total_price");
    if (price) {
      if (kind === "piece") price.setAttribute("aria-describedby", "price-tip");
      else price.removeAttribute("aria-describedby");
    }
    var system = changed && changed.options[changed.selectedIndex] ?
      changed.options[changed.selectedIndex].getAttribute("data-base") : null;
    var lead = null, above = {};
    form.querySelectorAll("select[data-subunit]").forEach(function (sel) {
      var firstValid = null, firstImperial = null, firstOfSystem = null, metric = false, imperial = false;
      var was = sel.options[sel.selectedIndex];
      var wasImperial = !!was && was.hasAttribute("data-imperial");
      Array.prototype.forEach.call(sel.options, function (o) {
        var ok = o.getAttribute("data-kind") === kind;
        o.hidden = !ok;
        o.disabled = !ok;
        if (!ok) return;
        if (!firstValid) firstValid = o;
        if (!firstImperial && o.hasAttribute("data-imperial")) firstImperial = o;
        if (system && !firstOfSystem && o.getAttribute("data-base") === system) firstOfSystem = o;
        if (o.hasAttribute("data-imperial")) imperial = true;
        else metric = true;
      });
      sel.querySelectorAll("hr").forEach(function (hr) { hr.hidden = !(metric && imperial); });
      var cur = sel.options[sel.selectedIndex];
      if (!cur || cur.disabled) {
        var like = above[sel.name] || lead;
        var likeOpt = like && like.options[like.selectedIndex];
        var first = wasImperial && firstImperial ? firstImperial : firstValid;
        sel.value = likeOpt && !likeOpt.disabled ? likeOpt.value : (first ? first.value : "");
      } else if (system && sel !== changed && cur.getAttribute("data-base") !== system && firstOfSystem && !amountOf(sel)) {
        sel.value = firstOfSystem.value;
      }
      if (!lead) lead = sel;
      above[sel.name] = sel;
      // The box's example is in the unit's base (boxExamples).
      var box = amountBox(sel), now = sel.options[sel.selectedIndex];
      if (box && box.dataset.examples && now) box.placeholder = JSON.parse(box.dataset.examples)[now.getAttribute("data-base")] || box.placeholder;
      lockUnits(sel);
    });
    // A unit typed before its kind was picked ("5 L", then Volume).
    form.querySelectorAll("select[data-subunit]").forEach(function (sel) { followTypedUnit(amountBox(sel)); });
    syncShown(form);
  }

  // Shown in (the item form's, data-shown-in) offers Auto and the units of
  // In stock's system: Auto, ml, L or Auto, fl oz, qt, gal; for pieces
  // only Auto, locked. A new item's (data-follow, until Shown in is picked
  // by hand) follows In stock's unit as it is picked or typed: a US one
  // (5 qt) is kept, as US products read per product, a metric one is Auto
  // (stock.DefaultShown). A unit In stock's system no longer has goes the
  // same way.
  function syncShown(form) {
    var shown = form.querySelector("select[data-shown-in]");
    var qty = form.querySelector('select[name="quantity_unit"]');
    if (!shown || !qty) return;
    var opt = qty.options[qty.selectedIndex];
    var base = opt ? opt.getAttribute("data-base") : "";
    Array.prototype.forEach.call(shown.options, function (o) {
      var ok = !o.value || o.getAttribute("data-base") === base;
      o.hidden = !ok;
      o.disabled = !ok;
    });
    var cur = shown.options[shown.selectedIndex];
    // In stock's unit moved since the last sync (picked, typed, or moved
    // to another system by a unit picked further down).
    var moved = shown.dataset.qty !== undefined && shown.dataset.qty !== qty.value;
    shown.dataset.qty = qty.value;
    var follow = shown.hasAttribute("data-follow") && moved;
    if (follow || !cur || cur.disabled) shown.value = opt && opt.hasAttribute("data-imperial") ? qty.value : "";
    lockUnits(shown);
  }

  // A unit select with one unit to offer (pieces), or none yet (a part
  // row's "unit" before its item), is locked: app.css draws it without its
  // chevron and lets no click open it, and it leaves the tab order. It
  // isn't disabled, so it still posts its value (the "unit-select" partial,
  // which renders the same for the units it is given).
  // One that kept a unit which no longer applies (beside a typed number,
  // followItemUnits: enabled but hidden) counts it, so it stays open to be
  // changed.
  function lockUnits(sel) {
    var n = 0;
    Array.prototype.forEach.call(sel.options, function (o) { if (!o.disabled && o.value) n++; });
    if (n <= 1) {
      sel.setAttribute("aria-disabled", "true");
      sel.tabIndex = -1;
    } else {
      sel.removeAttribute("aria-disabled");
      sel.removeAttribute("tabindex");
    }
  }
  // amountBox is the amount box beside a unit select, and amountOf the
  // text typed in it.
  function amountBox(sel) {
    var box = sel.closest(".qty-input");
    return box && box.querySelector("input");
  }
  function amountOf(sel) {
    var input = amountBox(sel);
    return input ? input.value.trim() : "";
  }

  // A unit typed after the number ("5 qt") moves to the select beside it,
  // as if picked there (so the form's other selects follow it, as above),
  // and the box keeps the number: what the select shows is what saving
  // reads, also when another unit is picked after. (A unit left in the box
  // would win over it unseen, stock.ParseAmount.) It counts as picked even
  // when the select showed it already, so it stays with its number
  // (followItemUnits). One the select doesn't offer is left for saving to
  // refuse, or until it is offered: the item or Counted in picked after it.
  // A plain "oz" where fl oz is offered and oz isn't is fl oz.
  function followTypedUnit(input) {
    var box = input && input.closest(".qty-input");
    var sel = box && box.querySelector("select");
    if (!sel) return;
    var typed = amountParts(input.value);
    var sub = typed && stockConfig().suffixes[typed.suffix];
    if (!sub) return;
    var offered = function (v) {
      var o = sel.querySelector('option[value="' + v + '"]');
      return o && !o.disabled ? o : null;
    };
    if (sub === "oz" && !offered("oz") && offered("floz")) sub = "floz";
    if (!offered(sub) || !fits(typed, sub)) return;
    input.value = typed.k ? typed.num : /^[0-9.,]+/.exec(input.value.trim())[0];
    sel.value = sub;
    sel.dispatchEvent(new Event("change", { bubbles: true }));
  }

  // A short form is written out as the box is left ("20k" becomes 20000,
  // "2*17.3554+21%" 42, "2y" 24), in every number box: one with a number pad
  // (inputmode), or beside a unit select. Names, notes, SKUs and other text
  // have neither. Saving reads it the same (internal/stock/calc.go), so what
  // it would refuse is left for it to say why, and an amount with a unit
  // after it is followTypedUnit's. Capturing, so a form's own change
  // listener (Settings' marks) sees the number.
  document.addEventListener("change", function (e) {
    if (e.target.matches('input[inputmode="numeric"], input[inputmode="decimal"], .qty-input > input')) writeOut(e.target);
  }, true);
  function writeOut(box) {
    var text = box.value.trim(), out = null;
    if (box.inputMode === "numeric") {
      out = wholeText(box);
      // One only written with separators ("12 345") stays as typed.
      if (out === null || /^[0-9 ,._\u00a0\u202f]+$/.test(text)) return;
    } else {
      var sel = box.parentElement.querySelector("select");
      var typed = amountParts(text, !sel);
      if (!typed || !typed.k || typed.suffix || !fits(typed, sel ? sel.value : "")) return;
      out = typed.num;
    }
    if (box.value !== out) box.value = out;
  }
  // writeOutDistances reads again what waited for the form's vehicle: "+350"
  // for its last reading, "2000 km" for its unit.
  function writeOutDistances(form) {
    form.querySelectorAll("[data-distance]").forEach(writeOut);
  }

  document.addEventListener("change", function (e) {
    if (e.target.matches(".qty-input > input")) followTypedUnit(e.target);
    if (e.target.matches('input[name="unit"]')) syncUnits(e.target.form);
    if (e.target.matches("select[data-subunit]")) syncUnits(e.target.form, e.target);
    if (e.target.matches("select[data-shown-in]")) e.target.removeAttribute("data-follow"); // picked: it stays
    if (e.target.matches("select[data-part-unit]")) {
      // Picked by hand (or typed, followTypedUnit): it stays (followItemUnits).
      delete e.target.dataset.before;
      e.target.dataset.picked = "";
      updateStockBadges(e.target);
    }
    if (e.target.matches("input[data-kit-tier]")) switchKitTier(e.target);
    if (e.target.matches('input[name="performed_on"]')) syncBook(e.target.form);
    if (e.target.matches('input[name="distance_unit"]')) {
      writeOutDistances(e.target.form);
      syncDistanceExamples(e.target.form);
    }
    if (e.target.matches('input[name="inspections"]')) countSteps(e.target.closest("[data-steps]"));
    if (e.target.matches('input[name="vehicle_id"]')) {
      writeOutDistances(e.target.form);
      vehiclePicked(e.target.form);
    }
    if (e.target.matches("input[data-autosubmit]")) sendPhoto(e.target);
    // A picker that filters the page (Activity's year). Back shows the page
    // it left with the picker as it was, not as the page is (pageshow, above).
    if (e.target.matches("select[data-submit-on-change]")) e.target.form.requestSubmit();
  });

  // ---- Distance examples ----------------------------------------------------
  // A distance box's example (its placeholder) is in its vehicle's unit, as
  // its label is (the "unit" partial, app.css): the Distance unit ticked on
  // the vehicle form, or the vehicle picked or fixed on a kit or service
  // form; km until there is one. The boxes carry both (data-example-km,
  // data-example-mi); the server writes the one it knows.
  // With a keyboard, a box that takes a short form shows one beside its
  // example (data-example-short, or -km and -mi: "e.g. 7500 or 7.5k"). A phone's
  // number pad can't type them, so it keeps the server's.
  var keyboard = matchMedia("(pointer: fine)").matches;
  function exampleOf(box, unit) {
    return (keyboard && box.getAttribute("data-example-short-" + unit)) || box.getAttribute("data-example-" + unit) || box.getAttribute("data-example-km");
  }
  if (keyboard) document.querySelectorAll("[data-example-short]").forEach(function (box) { box.placeholder = box.getAttribute("data-example-short"); });
  // pickedUnit is that unit, or "" until a vehicle is picked.
  function pickedUnit(form) {
    var v = form.querySelector('input[name="distance_unit"]:checked, input[name="vehicle_id"]:checked, input[type="hidden"][name="vehicle_id"]');
    return (v && (v.name === "distance_unit" ? v.value : v.getAttribute("data-unit"))) || "";
  }
  function formUnit(form) { return pickedUnit(form) || "km"; }
  function syncDistanceExamples(form) {
    if (!form) return;
    var unit = formUnit(form);
    // The service form's odometer shows the vehicle's last reading instead
    // once one is picked (showKitStarts).
    form.querySelectorAll("[data-example-km]:not([data-last-reading])").forEach(function (box) {
      box.placeholder = exampleOf(box, unit);
    });
  }

  // vehiclePicked makes the rest of a kit or service form fit its Vehicle.
  function vehiclePicked(form) {
    syncDistanceExamples(form);
    syncSteps(form);
    showKitStarts(form);
    followVehicle(form);
    syncBook(form);
    // A copied kit's numbers are in its own vehicle's unit.
    document.querySelectorAll("[data-copied-unit]").forEach(function (note) {
      var unit = pickedUnit(form);
      note.hidden = !unit || unit === note.getAttribute("data-copied-unit");
    });
  }
  // restored: the browser put back something else in the fields than the
  // server sent (retyped).
  function restored(form, fields) {
    return Array.prototype.some.call(form.querySelectorAll(fields), function (el) {
      return el.checked !== el.defaultChecked || el.value !== el.defaultValue;
    });
  }

  // On a new service form without a kit, "Start from a kit" lists the
  // chosen vehicle's kits, and the odometer's placeholder shows the
  // vehicle's last reading. Picking a kit opens its form, keeping the date,
  // odometer and labour changed so far (only those: an untouched form
  // gives the kit's plain link).
  function showKitStarts(form) {
    var picked = form && form.querySelector('input[name="vehicle_id"]:checked');
    var odo = form && form.elements.odometer;
    if (odo) {
      var last = picked && picked.getAttribute("data-odometer");
      odo.placeholder = last ? "Last reading " + last : odo.getAttribute("data-example-" + formUnit(form)) || "e.g. 15000";
    }
    var sec = document.getElementById("kit-starts");
    if (!sec) return;
    var any = false;
    sec.querySelectorAll("[data-kit-vehicle]").forEach(function (k) {
      k.hidden = !picked || k.getAttribute("data-kit-vehicle") !== picked.value;
      if (!k.hidden) any = true;
    });
    sec.hidden = !any;
  }

  // ---- Inspection steps ----------------------------------------------------
  // A kit form's Inspection every (data-steps): a chip per step its interval
  // divides into, as stock.InspectionChoices offers them, which the server
  // checks again: whole steps of at least data-min-km (data-min-mi for a
  // vehicle in mi) and data-min-months apart, up to data-max inspections,
  // the fewest first; each the distance in the vehicle's unit over the time
  // (as stock.FormatMonths writes it, data-months-up-to its setting).
  // Rebuilt as the interval is typed or the vehicle changes; the step picked
  // stays picked while it is offered. The legend counts the inspections
  // picked.
  function monthsText(m, upTo) {
    if (m % 12 && (m <= upTo || m * 10 % 12)) return m === 1 ? "1 month" : m + " months";
    return m === 12 ? "1 year" : String(m / 12).replace(".", stockConfig().dec) + " years";
  }
  // wholeText is the whole number typed in a box, plain, or null when it
  // isn't one or has to wait: "10 000", "10k" and "2*7500" (stock.ParseWhole),
  // in a distance's (data-distance: its unit, or empty for the form's
  // vehicle's) "2000 km" (stock.ParseDistance), in months (data-months) "2y"
  // (stock.ParseMonths). In a box that knows the last reading (data-last, or
  // the vehicle picked's), "+350" and "-50" count from it: only here, as
  // saving one twice would add it twice (parseOptReading).
  function wholeText(box) {
    var v = box.value.trim(), m;
    if (box.hasAttribute("data-distance")) {
      m = /^(.*?)\s*(?:(km|kms|kilomet(?:er|re)s?)|mi|miles?)\.?$/i.exec(v);
      if (m) {
        if ((m[2] ? "km" : "mi") !== (box.getAttribute("data-distance") || pickedUnit(box.form))) return null;
        v = m[1];
      }
    }
    if (/^[-+]/.test(v)) {
      var last = lastReading(box);
      if (!last) return null;
      v = last + v;
    }
    if (box.hasAttribute("data-months")) {
      m = /^(.*?)\s*(?:mos?|months?)\.?$/i.exec(v);
      if (m) v = m[1];
      else if ((m = /^(.*?)\s*(?:y|yrs?|years?)\.?$/i.exec(v))) {
        var years = solve(m[1], decimalNumber);
        if (!years || years.n < 0n || years.n * 12n % years.d) return null;
        return String(years.n * 12n / years.d);
      }
    }
    if (isSum(v)) {
      var sum = solve(v, function (t) { return ungrouped(t) || decimalNumber(t); });
      return sum && sum.n >= 0n && !(sum.n % sum.d) ? String(sum.n / sum.d) : null;
    }
    var typed = amountParts(v);
    if (typed && typed.k && !typed.suffix) v = typed.num;
    else v = (ungrouped(v) || { num: v }).num;
    return /^[0-9]+$/.test(v) ? v : null;
  }
  function lastReading(box) {
    if (box.hasAttribute("data-last")) return box.getAttribute("data-last");
    var v = box.name === "odometer" && box.form.querySelector('input[name="vehicle_id"]:checked');
    return v ? v.getAttribute("data-last") : "";
  }
  // ungrouped is a whole number written with thousands separators, or null.
  function ungrouped(v) {
    return /^[0-9]{1,3}(?:[ ,._\u00a0\u202f][0-9]{3})+$/.test(v) ? { num: v.replace(/[ ,._\u00a0\u202f]/g, "") } : null;
  }
  // wholeNumber is the interval in a box, or null: what isn't a number above
  // 0 is none.
  function wholeNumber(box) {
    var v = box && wholeText(box);
    if (!v) return null;
    var n = parseInt(v, 10);
    return n > 0 ? n : null;
  }
  function syncSteps(form) {
    var field = form && form.querySelector("[data-steps]");
    if (!field) return;
    var d = wholeNumber(form.elements.interval_distance), m = wholeNumber(form.elements.interval_months);
    var unit = formUnit(form);
    var minD = +field.getAttribute(unit === "mi" ? "data-min-mi" : "data-min-km");
    var minM = +field.getAttribute("data-min-months"), max = +field.getAttribute("data-max");
    var was = field.querySelector('input[name="inspections"]:checked');
    var picked = was ? +was.value : 0;
    var sep = stockConfig().sep;
    var chips = field.querySelector(".step-chips");
    chips.replaceChildren();
    for (var n = 1; (d || m) && n <= max; n++) {
      var lines = [];
      if (d) {
        if (d % (n + 1) || d / (n + 1) < minD) continue;
        lines.push(String(d / (n + 1)).replace(/\B(?=(\d{3})+(?!\d))/g, sep) + " " + unit);
      }
      if (m) {
        if (m % (n + 1) || m / (n + 1) < minM) continue;
        lines.push(monthsText(m / (n + 1), +field.getAttribute("data-months-up-to")));
      }
      var label = document.createElement("label");
      var input = document.createElement("input");
      input.type = "radio";
      input.name = "inspections";
      input.value = String(n);
      input.autocomplete = "off";
      input.checked = n === picked;
      label.append(input);
      lines.forEach(function (text, i) {
        var span = document.createElement("span");
        if (i) span.className = "step-time";
        span.textContent = text;
        label.append(span);
      });
      chips.append(label);
    }
    field.querySelector("[data-steps-none]").hidden = chips.children.length > 0;
    countSteps(field);
  }
  function countSteps(field) {
    var picked = field.querySelector('input[name="inspections"]:checked');
    field.querySelector("[data-step-count]").textContent = picked ? " · " + picked.value + " between full services" : "";
  }
  document.addEventListener("input", function (e) {
    if (e.target.matches("#interval_distance, #interval_months")) syncSteps(e.target.form);
  });

  // ---- Item lists and the vehicle ------------------------------------------
  // Every list of stock items (the "item-picker" partial) offers them the
  // same way (docs/design.md, Item lists): with a vehicle in scope, only
  // the items that fit it (tagged with it, or General: stock.Item.Fits),
  // headed "For <vehicle>", then "General"; with none, all of them in the
  // stock page's sections (each option's data-group). The vehicle in scope
  // is the list's data-for (fixed by the page), else its form's vehicle_id:
  // the Vehicle chip picked, or the hidden field of a form that doesn't ask.
  function itemScope(list) {
    if (!list) return null;
    if (list.hasAttribute("data-for")) return { id: list.getAttribute("data-for"), name: list.getAttribute("data-for-name") };
    var form = list.closest("form");
    var field = form && form.querySelector('input[name="vehicle_id"]:checked, input[type="hidden"][name="vehicle_id"]');
    return field && field.value ? { id: field.value, name: field.getAttribute("data-name") || "" } : null;
  }
  // fitsScope tells whether an option is offered for the scope: any option
  // without data-vehicles (not a stock item) is.
  function fitsScope(opt, scope) {
    if (!scope || !opt.hasAttribute("data-vehicles")) return true;
    var ids = opt.getAttribute("data-vehicles").split(" ").filter(Boolean);
    return !ids.length || ids.indexOf(scope.id) >= 0;
  }
  // groupOf is the heading an offered option comes under.
  function groupOf(opt, scope) {
    if (!scope || !opt.hasAttribute("data-vehicles")) return opt.getAttribute("data-group");
    return opt.getAttribute("data-vehicles") ? "For " + scope.name : "General";
  }
  // A vehicle picked on a kit or service form: a part row whose item
  // doesn't fit it takes the one item of that name that does (two bikes'
  // "KTM Oil Filter Service Kit"), else is put aside (hidden, its fields
  // disabled so they aren't sent) where it is, and comes back when a
  // vehicle it fits is picked again, as typed. Empty rows and text that
  // names no item stay. What is put aside is named under the rows (the
  // "put-aside" partial). The list follows by itself (itemScope); "add the
  // item" adds one for it. A save refused for another field forgets the
  // rows put aside: they weren't sent.
  function followVehicle(form) {
    if (!form) return;
    form.querySelectorAll(".rows").forEach(function (rows) {
      var changed = false;
      rows.querySelectorAll(".part-line:not(.row-head)").forEach(function (row) {
        var opt = itemOption(row);
        var input = row.querySelector("input[data-item-pick]");
        var list = input && document.getElementById(input.getAttribute("data-item-pick"));
        var off = !!opt && !fitsScope(opt, itemScope(list));
        if (off) {
          var named = namedOptions(input);
          if (named.length === 1) {
            row.querySelector("[data-item-id]").value = named[0].getAttribute("data-id");
            off = false;
            changed = true;
          }
        }
        if (off === row.hidden) return;
        row.hidden = off;
        row.querySelectorAll("input, select, button").forEach(function (el) { el.disabled = off; });
        changed = true;
      });
      // What a row's text names may change with what is offered: "oil
      // filter", two items' name, is one vehicle's own.
      rows.querySelectorAll(".part-line:not(.row-head):not([hidden]) input[data-item-pick]").forEach(followItem);
      nameAside(rows); // also when only the vehicle's name changes
      if (!changed) return;
      if (!rows.querySelector(".part-line:not(.row-head):not([hidden])")) {
        if (rows.hasAttribute("data-row-template")) addRow(rows);
      }
      updateStockBadges(rows);
    });
    var picked = form.querySelector('input[name="vehicle_id"]:checked');
    form.querySelectorAll("a[data-vehicle-href]").forEach(function (a) {
      a.href = a.getAttribute("data-vehicle-href") + (picked ? "?vehicle=" + encodeURIComponent(picked.value) : "");
    });
  }
  // nameAside says which of the rows' parts are put aside: "Chain and
  // Sprocket aren't for KTM 390, so they're left out."
  function nameAside(rows) {
    var note = rows.nextElementSibling;
    if (!note || !note.matches(".put-aside")) return;
    var names = Array.prototype.map.call(rows.querySelectorAll(".part-line:not(.row-head)[hidden] input[data-item-pick]"), function (input) {
      return input.value.trim();
    }).filter(function (name, i, all) { return all.indexOf(name) === i; });
    note.hidden = !names.length;
    if (!names.length) return;
    var last = names.pop();
    var scope = itemScope(document.getElementById(rows.querySelector("input[data-item-pick]").getAttribute("data-item-pick")));
    note.querySelector("span").textContent = (names.length ? names.join(", ") + " and " + last + " aren't" : last + " isn't") + " for " + scope.name +
      (names.length ? ", so they're left out." : ", so it's left out.");
  }
  document.addEventListener("click", function (e) {
    var start = e.target.closest("a[data-kit-start]");
    var form = start && start.closest("form");
    if (!form) return;
    if (!start.hasAttribute("data-href")) start.setAttribute("data-href", start.getAttribute("href"));
    var url = new URL(start.getAttribute("data-href"), location.href);
    ["workshop", "performed_on", "odometer", "labor_cost"].forEach(function (name) {
      var input = form.elements[name];
      var v = input ? input.value.trim() : "";
      if (v && v !== input.defaultValue.trim()) url.searchParams.set(name, v);
    });
    start.href = url.pathname + url.search;
  });

  // A new service form with a kit pre-fills its part rows from the kit's
  // tier (a break-in takes the full ones, an inspection none: the
  // template kit-<parts>-parts), or none for a previous owner's service
  // ("book": they are bought on the invoice's day first). showParts swaps
  // them; the rows left are kept, as typed, and come back when their parts
  // are chosen again. An edit has no kit templates: its parts stay.
  var keptParts = {};
  function showParts(parts) {
    var rows = document.getElementById("part-lines");
    var tpl = document.getElementById("kit-" + (parts === "book" ? "none" : parts) + "-parts");
    if (!tpl || !rows) return;
    var was = rows.getAttribute("data-kit-parts") || "full";
    if (was === parts) return;
    var left = document.createDocumentFragment();
    while (rows.firstChild) left.appendChild(rows.firstChild);
    keptParts[was] = left;
    if (keptParts[parts]) {
      rows.appendChild(keptParts[parts]);
      delete keptParts[parts];
    } else {
      rows.appendChild(tpl.content.cloneNode(true));
      rows.querySelectorAll('input[list]:not([type="color"])').forEach(enhanceCombo);
      rows.querySelectorAll("input[data-item-pick]").forEach(followItem);
    }
    rows.setAttribute("data-kit-parts", parts);
  }

  // Choosing a kit's tier (Full, Halfway or Inspection, Break-in:
  // data-kit-tier) swaps its part rows, unless the service is a previous
  // owner's, and its title (data-kit-title), unless that was changed.
  function switchKitTier(radio) {
    var form = radio.form;
    var parts = radio.getAttribute("data-kit-tier");
    var rows = document.getElementById("part-lines");
    if (!form) return;
    if (rows) rows.setAttribute("data-tier-parts", parts);
    showParts(bookDate(form) ? "book" : parts);
    var title = form.querySelector("#title");
    if (title) {
      var titles = Array.prototype.map.call(form.querySelectorAll("input[data-kit-tier]"), function (r) {
        return r.getAttribute("data-kit-title");
      });
      if (titles.indexOf(title.value) >= 0 || !title.value.trim()) {
        title.value = radio.getAttribute("data-kit-title");
      }
    }
  }

  // A service dated before its vehicle was bought (one bought used: its
  // radio or hidden input carries data-bought, the purchase day) is from
  // the service book: the page's line says so, a choice of the kit
  // offered only for the book shows (data-book-tier; with one choice left,
  // none is asked), and a new one's rows start without the kit's parts
  // (showParts). Its parts and labour are asked as for the user's own.
  function bookDate(form) {
    if (!form.elements.performed_on) return false;
    var v = form.querySelector('input[name="vehicle_id"]:checked, input[type="hidden"][name="vehicle_id"]');
    var bought = v && v.getAttribute("data-bought");
    var on = form.elements.performed_on.value;
    return Boolean(bought && on && on < bought); // yyyy-mm-dd compares as text
  }
  function syncBook(form) {
    if (!form || !form.elements.performed_on || !document.querySelector("[data-book-line]")) return;
    var book = bookDate(form);
    // One of the kit's choices hidden while checked hands over to the first
    // shown, with its part rows (switchKitTier).
    var tiers = form.querySelector("[data-kit-tiers]");
    if (tiers) {
      tiers.querySelectorAll("[data-book-tier]").forEach(function (l) { l.hidden = !book; });
      var shown = Array.prototype.filter.call(tiers.querySelectorAll("label"), function (l) { return !l.hidden; });
      tiers.hidden = shown.length < 2;
      var checked = tiers.querySelector("input[data-kit-tier]:checked");
      if (checked && checked.closest("label").hidden && shown.length) {
        var first = shown[0].querySelector("input");
        first.checked = true;
        switchKitTier(first);
      }
    }
    // A new service with a kit: a previous owner's starts without its
    // parts, which come back when the date moves after the purchase.
    var rows = document.getElementById("part-lines");
    if (rows && form.contains(rows)) showParts(book ? "book" : rows.getAttribute("data-tier-parts") || "full");
    document.querySelectorAll("[data-own-line]").forEach(function (el) { el.hidden = book; });
    document.querySelectorAll("[data-book-line]").forEach(function (el) { el.hidden = !book; });
  }

  // ---- Photos -------------------------------------------------------------
  // A photo input sends itself once a file is chosen. A photo larger than
  // data-shrink (px) is shrunk here first, upright and on white, so a phone
  // uploads a few hundred KB instead of many MB and the server has little
  // to do. If Chrome can't (HEIC, which it doesn't decode, or any error),
  // the original goes and the server shrinks it.
  function shrinkPhoto(file, side, force) {
    if (!side) {
      return Promise.reject(new Error("can't shrink here"));
    }
    return createImageBitmap(file, { imageOrientation: "from-image" }).then(function (bmp) {
      var scale = Math.min(1, side / Math.max(bmp.width, bmp.height));
      if (scale === 1 && !force) {
        bmp.close();
        return null; // small already: the original is the better copy
      }
      var canvas = document.createElement("canvas");
      canvas.width = Math.max(1, Math.round(bmp.width * scale));
      canvas.height = Math.max(1, Math.round(bmp.height * scale));
      var g = canvas.getContext("2d");
      g.fillStyle = "#fff"; // JPEG has no transparency
      g.fillRect(0, 0, canvas.width, canvas.height);
      g.imageSmoothingQuality = "high";
      g.drawImage(bmp, 0, 0, canvas.width, canvas.height);
      bmp.close();
      return new Promise(function (resolve, reject) {
        canvas.toBlob(function (blob) {
          if (!blob) return reject(new Error("toBlob failed"));
          var name = file.name.replace(/\.[^.]*$/, "") + ".jpg";
          resolve(new File([blob], name, { type: "image/jpeg", lastModified: file.lastModified }));
        }, "image/jpeg", 0.9);
      });
    });
  }
  function sendPhoto(input) {
    var file = input.files && input.files[0];
    var form = input.form;
    if (!file || !form || form.dataset.preparing) return;
    var label = form.querySelector("[data-photo-label]");
    var text = label ? label.textContent : "";
    if (label) label.dataset.text = text;
    form.dataset.preparing = "1";
    var max = Number(input.getAttribute("data-max-bytes"));
    // Only say so when it takes a moment.
    var slow = setTimeout(function () { if (label) label.textContent = "Preparing photo…"; }, 300);
    var done = function (upload) {
      clearTimeout(slow);
      delete form.dataset.preparing;
      if (label) label.textContent = text;
      if (max && upload.size > max) {
        toast(input.getAttribute("data-too-large"), "error");
        input.value = "";
        return;
      }
      if (upload !== file) {
        try {
          var dt = new DataTransfer();
          dt.items.add(upload);
          input.files = dt.files;
        } catch (err) {
          if (max && file.size > max) {
            toast(input.getAttribute("data-too-large"), "error");
            input.value = "";
            return;
          }
        }
      }
      if (label) label.textContent = "Uploading…";
      form.requestSubmit();
    };
    shrinkPhoto(file, Number(input.getAttribute("data-shrink")), max && file.size > max)
      .then(function (small) { done(small || file); }, function () { done(file); });
  }

  // itemOption is the <option> of the item an item field holds (its
  // hidden [data-item-id], beside its input[data-item-pick] in scope), or
  // null for none.
  function itemOption(scope) {
    var hidden = scope.querySelector("[data-item-id]");
    var input = scope.querySelector("input[data-item-pick]");
    var list = input && document.getElementById(input.getAttribute("data-item-pick"));
    if (!hidden || !hidden.value || !list) return null;
    return list.querySelector('option[data-id="' + CSS.escape(hidden.value) + '"]');
  }

  // In kit / service part rows, the units and stock badge follow the
  // chosen item.
  function updatePartNote(el) {
    var row = el.closest(".row-line");
    if (!row) return;
    followItemUnits(itemOption(row), row);
    updateStockBadges(row);
  }

  // ---- Stock badges -------------------------------------------------------
  // A part row shows its item's stock badge, copied from the page's
  // <template id="stock-badges"> (the "stock-badge" partial). In a service
  // form (data-stock-need) saving takes the parts from stock, so the rows of
  // one item are compared, together, with what is in stock. This reads
  // amounts like stock.ParseAmount but never says why one can't be read:
  // such a row asks for nothing here, and saving explains.
  var stockUnits = null;
  function stockConfig() {
    if (stockUnits) return stockUnits;
    var tpl = document.getElementById("stock-badges") || document.getElementById("unit-config");
    try {
      stockUnits = JSON.parse(tpl.getAttribute("data-units"));
    } catch (err) {
      stockUnits = { suffixes: {}, units: {}, sep: " ", dec: "." };
    }
    return stockUnits;
  }
  // readAmount is the amount in the base unit, or null.
  function readAmount(text, subUnit, base) {
    var cfg = stockConfig();
    var typed = amountParts(text);
    if (!typed || !isSuffix(typed.suffix)) return null;
    var sub = cfg.suffixes[typed.suffix] || subUnit;
    // A plain "oz" on an item counted in fl oz is its fluid ounce.
    if (sub === "oz" && base === "fl_oz") sub = "floz";
    var factor = 1;
    if (sub) {
      var su = cfg.units[sub];
      if (!su || su.base !== base) return null;
      factor = su.factor;
    }
    // "1.500" could mean 1500 or 1.5 (stock.CheckAmbiguous).
    if (typed.nums ? !fits(typed, sub || base) : factor === 1 && ambiguous(typed.num)) return null;
    return Math.round(parseFloat(typed.num) * factor * 100) / 100;
  }
  // isSuffix reports whether s is a unit typed after a number, or none.
  function isSuffix(s) { return Object.prototype.hasOwnProperty.call(stockConfig().suffixes, s); }
  // amountParts reads an amount as stock.ParseAmount does: its number (num,
  // with a point for the decimal mark), its suffix, and whether num isn't
  // what was typed (k: a thousand, or a sum), or null. A sum is worked out
  // ("4*1.5 L" is 6 and "l"), a price's (price) to the cent
  // (stock.PlainPrice), and has its numbers (nums) for fits.
  function amountParts(text, price) {
    if (!isSum(text)) return amountNumber(text);
    var sum = solve(text, price ? decimalNumber : amountNumber);
    if (!sum || sum.n < 0n) return null;
    if (price) {
      var cents = (2n * sum.n * 100n + sum.d) / (2n * sum.d); // half up
      return { num: (cents / 100n + "." + String(cents % 100n).padStart(2, "0")).replace(/\.00$/, ""), suffix: "", k: true, nums: sum.nums };
    }
    var num = decimalText(sum.n, sum.d);
    return num === null ? null : { num: num, suffix: sum.suffix, k: true, nums: sum.nums };
  }
  // fits tells whether a sum can be saved in the unit sub ("" for a price,
  // rounded already): its numbers clear (stock.CheckAmbiguous) and, in the
  // base unit, at most two decimals, none for pieces (stock.CheckQuantity).
  // One that can't stays in its box, for saving to say why. What isn't a
  // sum is always written out.
  function fits(typed, sub) {
    if (!typed.nums) return true;
    var u = stockConfig().units[sub], factor = u ? u.factor : 1;
    if (factor === 1 && typed.nums.some(ambiguous)) return false;
    if (!u) return true;
    var q = fraction(typed.num);
    return !(q.n * BigInt(factor) * (u.base === "piece" ? 1n : 100n) % q.d);
  }
  // ambiguous: "1.500" could mean 1500 or 1.5 (stock.CheckAmbiguous).
  function ambiguous(num) { return /^[1-9][0-9]{0,2}\.[0-9]{3}$/.test(num); }

  // A sum: more than one number (stock.isSum), worked out exactly as
  // stock.solve does, in whole numbers over whole numbers: × and ÷ before +
  // and −, a percentage of everything before it, one unit at the end. read
  // reads each number. The answer is n/d, or null for what isn't a sum.
  function timesOut(text) { return text.trim().replace(/\s*[xX×]\s*(?=[0-9.,])/g, "*"); }
  function isSum(text) { return /^.+[-+*/%]/.test(timesOut(text)); }
  function fraction(num) {
    var parts = num.split("."), frac = parts[1] || "";
    return { n: BigInt(parts[0] + frac), d: 10n ** BigInt(frac.length) };
  }
  function solve(text, read) {
    if (text.length > 200) return null; // stock.maxSum
    text = timesOut(text);
    var total = { n: 0n, d: 1n }, term = total, nums = [], op = "+", percent = false, suffix = "";
    var add = function (a, b) { return { n: a.n * b.d + b.n * a.d, d: a.d * b.d }; };
    var parts = text.split(/([-+*/])/);
    for (var i = 0; i < parts.length; i += 2) {
      var adds = op === "+" || op === "-";
      var isPercent = parts[i].indexOf("%") >= 0;
      if ((isPercent && (!i || !adds)) || (percent && !adds)) return null;
      var num = read(parts[i].replace("%", " ").trim());
      if (!num || (num.suffix && i < parts.length - 1)) return null;
      nums.push(num.num);
      suffix = num.suffix || "";
      var v = fraction(num.num);
      if (op === "-") v.n = -v.n;
      if (isPercent) {
        total = add(total, term);
        total = { n: total.n * (100n * v.d + v.n), d: total.d * 100n * v.d };
        term = { n: 0n, d: 1n };
      } else if (adds) {
        total = add(total, term);
        term = v;
      } else if (op === "*") {
        term = { n: term.n * v.n, d: term.d * v.d };
      } else {
        if (!v.n) return null;
        term = { n: term.n * v.d, d: term.d * v.n };
      }
      percent = isPercent;
      op = parts[i + 1];
    }
    total = add(total, term);
    return { n: total.n, d: total.d, suffix: suffix, nums: nums };
  }
  // decimalText is n/d as a plain decimal, or null for one with no end (a
  // third: stock.ratText).
  function decimalText(n, d) {
    var whole = String(n / d), digits = "";
    for (var rest = n % d; rest; rest %= d) {
      if (digits.length > 800) return null;
      rest *= 10n;
      digits += rest / d;
    }
    return digits ? whole + "." + digits : whole;
  }

  // amountNumber splits one number and its unit: "12 fl oz" is 12 and "floz"
  // (stock.normalizeSuffix), and a comma groups thousands with the 1,500.50
  // number format, else it is the decimal mark (stock.plainNumber). A k is a
  // thousand, written out in num ("20k" is 20000, "2k ml" 2000 and "ml"),
  // and k says there was one; a unit wins ("2kg" is 2 and "kg":
  // stock.splitAmount).
  function amountNumber(text) {
    var s = text.trim().toLowerCase().replace(/fl(?:uid)?\.?\s*(?:ounces?|ozs?)/g, "floz");
    if (stockConfig().sep === ",") {
      if (s.indexOf(",") >= 0) {
        // The whole number must be grouped: "1,5000" is not "1,500" and a 0.
        var num = /^[0-9.,]*/.exec(s)[0];
        if (!/^[0-9]{1,3}(?:,[0-9]{3})+(?:\.[0-9]+)?$/.test(num) || s.slice(num.length).indexOf(",") >= 0) return null;
        s = num.replace(/,/g, "") + s.slice(num.length);
      }
    } else {
      s = s.replace(/,/g, ".");
    }
    var m = /^([0-9]+(?:\.[0-9]+)?|\.[0-9]+)\s*(?:(k)\s+)?([a-z]*)\.?$/.exec(s);
    if (!m) return null;
    var k = !!m[2], suffix = m[3];
    if (!k && !isSuffix(suffix) && suffix.charAt(0) === "k" && isSuffix(suffix.slice(1))) {
      k = true;
      suffix = suffix.slice(1);
    }
    return { num: k ? thousandTimes(m[1]) : m[1], suffix: suffix, k: k };
  }
  // decimalNumber is one without a unit (a price, years), or null.
  function decimalNumber(text) {
    var n = amountNumber(text);
    return n && !n.suffix ? n : null;
  }
  // thousandTimes is num (digits and a point) times 1000, exactly: its point
  // moved three places, as stock.convertedText works it out.
  function thousandTimes(num) {
    var parts = num.split(".");
    var frac = (parts[1] || "").padEnd(3, "0");
    var whole = (parts[0] + frac.slice(0, 3)).replace(/^0+(?=[0-9])/, "");
    var rest = frac.slice(3).replace(/0+$/, "");
    return rest ? whole + "." + rest : whole;
  }
  // formatQty is stock.FormatIn: q of an item counted in base and shown
  // in shown (its data-shown: "qt", "l", "floz"): in that unit when q is
  // at least one of it and exact in two decimals of it, else in the base
  // unit ("5 qt", "204 fl oz"); with no shown, the largest unit that shows
  // it exactly ("1.7 L", "1 525 ml", "1.25 qt"). Pieces are "3 pcs".
  function formatQty(q, base, shown) {
    var cfg = stockConfig();
    var small = base, large = [];
    var own = shown && cfg.units[shown] && cfg.units[shown].base === base ? cfg.units[shown] : null;
    Object.keys(cfg.units).forEach(function (k) {
      var u = cfg.units[k];
      if (u.base !== base) return;
      if (u.factor === 1) small = u.label;
      else if (!own || u === own) large.push(u);
    });
    large.sort(function (a, b) { return b.factor - a.factor; });
    var r = Math.round(q * 100) / 100;
    var dec = cfg.dec || ".";
    for (var i = 0; i < large.length; i++) {
      var c = r / large[i].factor * 100;
      if (r >= large[i].factor && Math.abs(c - Math.round(c)) < 1e-6) {
        return String(Math.round(c) / 100).replace(".", dec) + " " + large[i].label;
      }
    }
    var parts = String(r).split(".");
    parts[0] = parts[0].replace(/\B(?=(\d{3})+(?!\d))/g, cfg.sep);
    return parts.join(dec) + " " + small;
  }
  // stockBadgeFor is the stock badge of an item's <option> (data-have,
  // data-have-base, data-low, data-min, data-unit) when need (base units, 0
  // for none) is asked of it: a copy of the page's template, filled in.
  function stockBadgeFor(opt, need) {
    var tpl = document.getElementById("stock-badges");
    if (!tpl) return null;
    var have = parseFloat(opt.getAttribute("data-have-base")) || 0;
    var level = have <= 0 ? "out" : need > have ? "short" : opt.hasAttribute("data-low") ? "low" : "ok";
    var badge = tpl.content.querySelector('[data-stock-level="' + level + '"]');
    if (!badge) return null;
    badge = badge.cloneNode(true);
    var fill = function (s) {
      return s.replace("{have}", opt.getAttribute("data-have"))
        .replace("{need}", formatQty(need, opt.getAttribute("data-unit"), opt.getAttribute("data-shown")))
        .replace("{min}", opt.getAttribute("data-min") || "");
    };
    var last = badge.lastChild;
    if (last && last.nodeType === 3) last.nodeValue = fill(last.nodeValue);
    if (badge.dataset.hint) {
      badge.dataset.hint = fill(badge.dataset.hint);
      badge.setAttribute("aria-description", badge.dataset.hint);
    }
    return badge;
  }
  // archivedBadgeFor is the badge beside it of an archived item's <option>
  // (data-archived: only the row that has the item already offers it).
  function archivedBadgeFor(opt) {
    var tpl = document.getElementById("stock-badges");
    var badge = tpl && opt.hasAttribute("data-archived") && tpl.content.querySelector("[data-archived-badge] > .badge");
    return badge ? badge.cloneNode(true) : "";
  }
  function updateStockBadges(el) {
    if (!document.getElementById("stock-badges")) return;
    var group = el.closest("[data-stock-need]");
    var row = el.closest(".part-line");
    var rows = group ? group.querySelectorAll(".part-line:not([hidden])") : row ? [row] : [];
    var picked = [];
    var need = {};
    Array.prototype.forEach.call(rows, function (r) {
      var opt = itemOption(r);
      var id = opt ? opt.getAttribute("data-id") : "";
      var qty = r.querySelector("input[data-part-qty]");
      var unit = r.querySelector("select[data-part-unit]");
      var base = opt ? opt.getAttribute("data-unit") : "";
      var q = opt && group && qty ? readAmount(qty.value, unit ? unit.value : "", base) : null;
      if (q) need[id] = Math.round(((need[id] || 0) + q) * 100) / 100;
      picked.push({ row: r, opt: opt, id: id });
    });
    picked.forEach(function (p) {
      var slot = p.row.querySelector("[data-stock-badge]");
      if (!slot) return;
      slot.textContent = "";
      var short = false;
      if (p.opt) {
        var n = need[p.id] || 0;
        var badge = stockBadgeFor(p.opt, n);
        if (badge) {
          var level = badge.getAttribute("data-stock-level");
          short = level === "short" || (level === "out" && n > 0);
          slot.append(badge, archivedBadgeFor(p.opt));
        }
      }
      // A row a save marked short stays marked until it isn't.
      if (p.row.hasAttribute("data-short") && !short && !p.row.querySelector(".field-error")) {
        p.row.classList.remove("has-error");
        p.row.removeAttribute("data-short");
        p.row.querySelector("[data-part-qty]").removeAttribute("aria-invalid");
      }
    });
  }

  // Next to an item picker, the quantity's hint and unit select follow the
  // chosen item's <option> (null for none): only its units are offered,
  // preferring the first above the base (L, kg, qt, lb). A unit the item chose goes back to
  // the one before it once no item is chosen; one picked by hand stays
  // (data-before holds the unit to go back to while the item's applies).
  function followItemUnits(opt, scope) {
    if (!scope) return;
    var qty = scope.querySelector("input[data-part-qty]");
    if (qty) {
      // Keep the generic hint while no item is chosen.
      if (qty.dataset.defaultPlaceholder === undefined) qty.dataset.defaultPlaceholder = qty.placeholder;
      qty.placeholder = (opt && opt.getAttribute("data-placeholder")) || qty.dataset.defaultPlaceholder;
    }
    var unit = scope.querySelector("select[data-part-unit]");
    if (!unit) return;
    var base = (opt && opt.getAttribute("data-unit")) || "";
    // Without an item, a part row's unit is its "unit" alone, as there is
    // nothing to choose yet; Shopping's (no "unit": something new is
    // counted in any unit) offers them all.
    var placeholder = unit.querySelector('option[value=""]');
    var shown = [];
    Array.prototype.forEach.call(unit.options, function (o) {
      var ok = base ? o.getAttribute("data-base") === base : !placeholder || o === placeholder;
      o.hidden = !ok;
      o.disabled = !ok;
      if (ok && o.value) shown.push(o);
    });
    // One item is one system: no separator then.
    unit.querySelectorAll("hr").forEach(function (hr) { hr.hidden = !!base || !!placeholder; });
    followTypedUnit(qty); // typed before the item ("500 ml", then an oil)
    var cur = unit.options[unit.selectedIndex];
    // A unit someone chose beside a typed number stays, even one the item
    // can't take: picked or typed (data-picked), set for the item the row
    // had (data-before), as when a kit's vehicle moves the row to its own
    // item of that name, or sent back by the server (its selected
    // attribute: what was posted, or saved). "500 ml" must not read 500 qt
    // unseen: it stays enabled, so it is posted and saving refuses it on
    // its row (a disabled option isn't posted, which would save 500 in the
    // item's unit), and the select stays open to change it; hidden, as the
    // list offers what the item takes. Only a default nobody chose
    // (Shopping's first unit, a part row's "unit") follows the item, so
    // "2" then an oil reads 2 L.
    var chosen = unit.dataset.picked !== undefined || (base && unit.dataset.before !== undefined) ||
      (cur && cur.defaultSelected);
    if (cur && cur.disabled && cur.value && chosen && amountOf(unit)) {
      cur.disabled = false;
      lockUnits(unit);
      return;
    }
    if (base && (!cur || cur.disabled || !cur.value)) {
      if (unit.dataset.before === undefined) unit.dataset.before = unit.value;
      // The unit the item is shown in (data-shown), else the first above
      // the base (L, kg, qt, lb), else the base.
      var own = opt && unit.querySelector('option[value="' + opt.getAttribute("data-shown") + '"]');
      var pick = own && !own.disabled ? own : shown[1] || shown[0];
      unit.value = pick ? pick.value : "";
    } else if (!base && unit.dataset.before !== undefined) {
      unit.value = unit.dataset.before;
    }
    if (!base) delete unit.dataset.before;
    // Without a number, one picked for the item before goes once it
    // doesn't apply.
    cur = unit.options[unit.selectedIndex];
    if (!cur || cur.disabled) unit.value = placeholder ? "" : shown[0] ? shown[0].value : "";
    lockUnits(unit);
  }

  // ---- Suggestion lists ---------------------------------------------------
  // <input list="…"> gets a dropdown styled like the selects. The browser's
  // datalist popup can't be styled and mixes in autofill history. Without
  // JS the plain datalist still works. The list is a
  // popover so cards with overflow: clip do not cut it off.
  // An option for a stock item (data-have, as the part rows' options) shows
  // its stock badge. With data-new-entry ("Something new: “{text}”") on the
  // input, the list ends with that entry for text that names no option.
  // Picking an entry fires "combo-pick" on the input, its <option> (null
  // for the new entry) as the detail, before "input" and "change".
  var comboSeed = 0;
  // namesOption is stock.NamesItem for an <option>: the text is its name
  // (data-name, else its value) or "brand name", ignoring case and spaces.
  function namesOption(text, opt) {
    var t = text.trim().toLowerCase();
    if (!t) return false;
    var name = opt.hasAttribute("data-name") ? opt.getAttribute("data-name") : opt.value;
    var brand = opt.getAttribute("data-brand") || "";
    return t === name.trim().toLowerCase() || t === (brand + " " + name).trim().toLowerCase();
  }
  function enhanceCombo(input) {
    var list = document.getElementById(input.getAttribute("list"));
    if (!list) return;
    if (input.closest(".combo")) return;
    if (!input.id) input.id = "combo-" + (++comboSeed);
    var entries = Array.prototype.slice.call(list.options);
    if (!entries.length) return; // no chevron that opens nothing
    var newEntry = input.getAttribute("data-new-entry");
    // An item field's box (.item-box: the field and its status) is the
    // combo already, and what the list hangs under.
    var wrap = input.parentNode.matches(".item-box") ? input.parentNode : null;
    if (wrap) {
      wrap.classList.add("combo");
    } else {
      // Moved, the field loses the focus (a page painted before this ran
      // has given it to its first field, maybe typed in already).
      var had = document.activeElement === input, from = input.selectionStart, to = input.selectionEnd;
      wrap = document.createElement("div");
      wrap.className = "combo";
      input.parentNode.insertBefore(wrap, input);
      wrap.appendChild(input);
      if (had) {
        input.focus({ preventScroll: true });
        input.setSelectionRange(from, to);
      }
    }
    var anchor = wrap.matches(".item-box") ? wrap : input;
    var toggle = document.createElement("button");
    toggle.type = "button";
    toggle.className = "combo-toggle";
    toggle.tabIndex = -1;
    toggle.setAttribute("aria-hidden", "true");
    // The list, in its layer (the popover, app.css .float), anchored to the
    // field or the item box.
    var box = document.createElement("ul");
    box.id = input.id + "-suggestions";
    box.className = "float-box combo-list";
    box.setAttribute("role", "listbox");
    box.dataset.anchor = anchor.dataset.anchor = "--" + box.id;
    var layer = document.createElement("div");
    layer.className = "float";
    layer.setAttribute("popover", "manual");
    layer.appendChild(box);
    wrap.append(toggle, layer);
    input.removeAttribute("list");
    input.setAttribute("autocomplete", "off");
    input.setAttribute("role", "combobox");
    input.setAttribute("aria-autocomplete", "list");
    input.setAttribute("aria-controls", box.id);
    input.setAttribute("aria-expanded", "false");

    var active = -1;
    function isOpen() { return layer.matches(":popover-open"); }
    function options() { return box.querySelectorAll('[role="option"]'); }
    function show(filter) {
      var q = filter.trim().toLowerCase();
      box.textContent = "";
      var group = null;
      var into = box;
      // A list of stock items offers those for the vehicle in scope, read
      // each time: a form's Vehicle may change (itemScope).
      var scope = itemScope(list);
      var offered = entries.filter(function (o) { return fitsScope(o, scope); });
      entries.forEach(function (o, i) {
        if (!fitsScope(o, scope)) return;
        if (q && o.value.toLowerCase().indexOf(q) < 0) return;
        // Each group's entries in a group named by its heading, as a
        // <select>'s optgroup: an item list's always (For KTM 390 says
        // whose list it is), other lists' none.
        var g = groupOf(o, scope);
        if (g && g !== group) {
          var wrapper = document.createElement("li");
          var head = document.createElement("div");
          var sub = document.createElement("ul");
          head.className = "combo-group";
          head.id = box.id + "-group-" + i;
          head.textContent = g;
          wrapper.setAttribute("role", "group");
          wrapper.setAttribute("aria-labelledby", head.id);
          sub.setAttribute("role", "none");
          wrapper.append(head, sub);
          box.appendChild(wrapper);
          into = sub;
        } else if (!g) {
          into = box;
        }
        group = g;
        var li = document.createElement("li");
        li.id = box.id + "-" + i;
        li.setAttribute("role", "option");
        li.setAttribute("data-entry", i);
        var badge = o.hasAttribute("data-have") && stockBadgeFor(o, 0);
        if (badge) {
          var text = document.createElement("span");
          text.className = "combo-text";
          text.textContent = o.value;
          li.append(text, badge, archivedBadgeFor(o));
        } else {
          li.textContent = o.value;
        }
        into.appendChild(li);
      });
      if (newEntry && q && !offered.some(function (o) { return namesOption(filter, o); })) {
        var li = document.createElement("li");
        li.id = box.id + "-new";
        li.className = "combo-new";
        li.setAttribute("role", "option");
        li.textContent = newEntry.replace("{text}", filter.trim());
        box.appendChild(li);
      }
      if (!options().length) return hide();
      if (!isOpen()) layer.showPopover();
      input.setAttribute("aria-expanded", "true");
      setActive(-1);
    }
    function hide() {
      if (isOpen()) layer.hidePopover();
      input.setAttribute("aria-expanded", "false");
      input.removeAttribute("aria-activedescendant");
    }
    function setActive(i) {
      active = i;
      var opts = options();
      Array.prototype.forEach.call(opts, function (li, j) {
        li.setAttribute("aria-selected", j === i ? "true" : "false");
      });
      var li = opts[i];
      if (li) {
        input.setAttribute("aria-activedescendant", li.id);
        // A group's first entry brings its heading into view too.
        var head = !li.previousElementSibling && li.parentElement !== box && li.parentElement.previousElementSibling;
        if (head) head.scrollIntoView({ block: "nearest" });
        li.scrollIntoView({ block: "nearest" });
      } else {
        input.removeAttribute("aria-activedescendant");
      }
    }
    function pick(li) {
      var opt = li.hasAttribute("data-entry") ? entries[Number(li.getAttribute("data-entry"))] : null;
      if (opt) input.value = opt.value;
      else input.value = input.value.trim(); // the new entry: what was typed
      input.dispatchEvent(new CustomEvent("combo-pick", { bubbles: true, detail: opt }));
      input.dispatchEvent(new Event("input", { bubbles: true }));
      input.dispatchEvent(new Event("change", { bubbles: true }));
      hide();
    }

    input.addEventListener("input", function () { show(input.value); });
    input.addEventListener("blur", hide);
    input.addEventListener("keydown", function (e) {
      var n = options().length;
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        if (!isOpen()) return show(input.value);
        setActive(e.key === "ArrowDown" ? (active + 1) % n : (active <= 0 ? n : active) - 1);
      } else if (e.key === "Enter" && isOpen() && active >= 0) {
        e.preventDefault();
        pick(options()[active]);
      } else if (e.key === "Enter" && isOpen() && input.hasAttribute("data-item-pick")) {
        // An item field searches as it is typed in: Enter with nothing
        // picked closes the list rather than saving half a name.
        e.preventDefault();
        hide();
      } else if (e.key === "Escape" && isOpen()) {
        e.preventDefault();
        hide();
      }
    });
    // Keep focus in the input while clicking the list or the chevron.
    box.addEventListener("mousedown", function (e) { e.preventDefault(); });
    box.addEventListener("click", function (e) {
      var li = e.target.closest('li[role="option"]');
      if (li) pick(li);
    });
    toggle.addEventListener("mousedown", function (e) { e.preventDefault(); });
    toggle.addEventListener("click", function () {
      if (isOpen()) return hide();
      input.focus();
      show("");
    });
  }

  // ---- Item fields --------------------------------------------------------
  // <input data-item-pick="datalist-id"> names a stock item (Shopping's
  // Item, a part row's item): the one picked from its list while the text
  // still names it, else the one item the text names, as the server
  // decides (shoppingItem, lineItem). Its id goes in the [data-item-id]
  // beside it, in its .field, and its name in its box's hint (data-hint; the box
  // may cut it short; on the box, not the field, so a screen reader
  // doesn't read the name twice). A part row's units and stock badge follow
  // (updatePartNote); Shopping's units and the end of its box
  // ([data-item-status]: the item's stock badge, [data-new-status] or
  // [data-many-status]) too.
  // pickedItem is the item the field is ({opt}), or null with the number
  // of items the text names ({named}: several only when it names more
  // than one, which is none of them unless one is picked).
  function pickedItem(input) {
    var picked = itemOption(input.closest(".field"));
    if (picked && namesOption(input.value, picked)) return { opt: picked, named: 1 };
    var named = namedOptions(input);
    return { opt: named.length === 1 ? named[0] : null, named: named.length };
  }
  // namedOptions are the options an item field's text names among those
  // its list offers: an archived item is in the list only for the row that
  // has it, and only the items for the vehicle in scope are offered
  // (itemScope).
  function namedOptions(input) {
    var list = document.getElementById(input.getAttribute("data-item-pick"));
    var opts = list ? Array.prototype.slice.call(list.options) : [];
    var scope = itemScope(list);
    return opts.filter(function (o) { return !o.hasAttribute("data-archived") && fitsScope(o, scope) && namesOption(input.value, o); });
  }
  function followItem(input) {
    var field = input.closest(".field");
    var p = pickedItem(input);
    var opt = p.opt;
    field.querySelector("[data-item-id]").value = opt ? opt.getAttribute("data-id") : "";
    var itemBox = input.closest(".item-box");
    if (itemBox) itemBox.dataset.hint = opt ? input.value : "";
    if (input.closest(".row-line")) return updatePartNote(input);
    followItemUnits(opt, input.form);
    var status = field.querySelector("[data-item-status]");
    if (!status) return;
    status.querySelectorAll(".badge[data-stock-level]").forEach(function (b) { b.remove(); });
    var badge = opt && stockBadgeFor(opt, 0);
    if (badge) status.appendChild(badge);
    var many = status.querySelector("[data-many-status]");
    var several = !opt && p.named > 1;
    if (many) {
      // {n} in its hint and both its texts (the short one shown, the
      // sentence for screen readers).
      if (many.dataset.hintWas === undefined) many.dataset.hintWas = many.dataset.hint;
      many.dataset.hint = many.dataset.hintWas.replace("{n}", p.named);
      many.querySelectorAll("span").forEach(function (s) {
        if (s.dataset.text === undefined) s.dataset.text = s.textContent;
        s.textContent = s.dataset.text.replace("{n}", p.named);
      });
      many.hidden = !several;
    }
    status.querySelector("[data-new-status]").hidden = !!opt || several || !input.value.trim();
  }
  // A click on an item box's status (or its padding) is a click in the
  // field.
  document.addEventListener("mousedown", function (e) {
    var boxEl = e.target.closest(".item-box");
    if (!boxEl || e.target.closest("input, button, .combo-list")) return;
    e.preventDefault();
    var input = boxEl.querySelector("input[data-item-pick]");
    if (input) input.focus();
  });
  document.addEventListener("combo-pick", function (e) {
    if (!e.target.matches("input[data-item-pick]")) return;
    e.target.closest(".field").querySelector("[data-item-id]").value = e.detail ? e.detail.getAttribute("data-id") : "";
  });
  document.addEventListener("input", function (e) {
    if (e.target.matches("input[data-item-pick]")) followItem(e.target);
  });

  // ---- Clipboard ----------------------------------------------------------
  // navigator.clipboard only exists on HTTPS or localhost, so fall back to
  // execCommand for plain HTTP on the home network.
  function copyText(text) {
    if (window.isSecureContext) {
      return navigator.clipboard.writeText(text);
    }
    return new Promise(function (resolve, reject) {
      var ta = document.createElement("textarea");
      ta.value = text;
      ta.setAttribute("readonly", "");
      ta.style.position = "fixed";
      ta.style.opacity = "0";
      document.body.appendChild(ta);
      ta.select();
      var ok = false;
      try { ok = document.execCommand("copy"); } catch (err) { ok = false; }
      ta.remove();
      ok ? resolve() : reject(new Error("copy failed"));
    });
  }
  // <a href="….txt" data-copy-url> copies that text; without JS (or when
  // copying fails) the link shows it instead.
  document.addEventListener("click", function (e) {
    var btn = e.target.closest("[data-copy-url]");
    if (!btn) return;
    // Ctrl/Cmd/Shift-click or a middle click opens the text, as on any
    // link.
    if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    var url = btn.getAttribute("data-copy-url");
    var text = fetch(url, { headers: { Accept: "text/plain" } })
      .then(function (r) { if (!r.ok) throw new Error(r.statusText); return r.text(); })
      .then(function (t) { btn.setAttribute("data-copied", t); return t; });
    var copied;
    if (window.isSecureContext) {
      // Handing the clipboard a promise keeps this click's permission
      // while the text loads.
      var blob = text.then(function (t) { return new Blob([t], { type: "text/plain" }); });
      copied = navigator.clipboard.write([new ClipboardItem({ "text/plain": blob })])
        .catch(function () { return text.then(copyText); });
    } else {
      copied = text.then(copyText);
    }
    copied
      .then(function () { toast("Copied to clipboard"); })
      .catch(function () { window.location.href = url; });
  });

  // ---- More part numbers --------------------------------------------------
  // "+3 more" in a stock row links to the item page; with JS it shows the
  // hidden part numbers in place instead.
  document.addEventListener("click", function (e) {
    var more = e.target.closest("[data-reveal-skus]");
    if (!more) return;
    e.preventDefault();
    var extra = more.parentNode.querySelectorAll(".sku[hidden]");
    extra.forEach(function (s) { s.hidden = false; });
    more.remove();
    if (extra.length) extra[0].focus();
  });

  // ---- Tabs ---------------------------------------------------------------
  function selectTab(tab) {
    var list = tab && tab.closest('[role="tablist"]');
    if (!list) return;
    list.querySelectorAll('[role="tab"]').forEach(function (t) {
      var on = t === tab;
      t.setAttribute("aria-selected", on ? "true" : "false");
      t.tabIndex = on ? 0 : -1;
      var panel = document.getElementById(t.getAttribute("aria-controls"));
      if (panel) panel.hidden = !on;
    });
  }
  document.addEventListener("click", function (e) {
    selectTab(e.target.closest('[role="tab"]'));
  });
  // Left/right arrows move between tabs, like any tab list.
  document.addEventListener("keydown", function (e) {
    var tab = e.target.closest && e.target.closest('[role="tab"]');
    if (!tab || (e.key !== "ArrowLeft" && e.key !== "ArrowRight")) return;
    var tabs = Array.prototype.slice.call(tab.closest('[role="tablist"]').querySelectorAll('[role="tab"]'));
    var next = tabs[(tabs.indexOf(tab) + (e.key === "ArrowRight" ? 1 : tabs.length - 1)) % tabs.length];
    e.preventDefault();
    selectTab(next);
    next.focus();
  });

  // ---- Appearance: theme and accent (theme.go) ---------------------------
  // Both forms work without this (they post and come back); here a change
  // shows on the spot and is saved in the background, so trying colours is
  // instant and the panel stays open.
  function post(url, body) {
    return fetch(url, {
      method: "POST",
      headers: { "HX-Request": "true", "Content-Type": "application/x-www-form-urlencoded" },
      body: body
    }).then(function (r) { if (!r.ok) throw new Error(r.status); });
  }
  function save(url, body, what) {
    return post(url, body).catch(function () { toast("The " + what + " changed here but couldn't be saved.", "error"); });
  }
  // applyTheme shows "light", "dark" or "system" (no choice).
  function applyTheme(theme) {
    var root = document.documentElement;
    var meta = document.querySelector('meta[name="color-scheme"]');
    if (theme === "system") {
      root.removeAttribute("data-theme");
      if (meta) meta.content = "light dark";
    } else {
      root.setAttribute("data-theme", theme);
      if (meta) meta.content = theme;
    }
    document.querySelectorAll(".theme-pick button[name=theme]").forEach(function (b) {
      b.setAttribute("aria-pressed", String(b.value === theme));
    });
    syncThemeColor();
  }
  // The browser's own bar takes the accent too (Chrome on Android).
  function syncThemeColor() {
    var mark = document.querySelector(".app-brand-mark");
    var meta = document.querySelector('meta[name="theme-color"]');
    if (mark && meta) meta.content = getComputedStyle(mark).backgroundColor;
  }
  // applyAccent shows hue and intensity, or the default (Violet) for null,
  // and moves the panel to match: the sliders, the pressed swatch, the
  // name on the heading's line ("Custom" for no preset) and Reset to
  // default (hidden on the default). A preset or Reset closes Custom; a
  // slider (fromSliders) leaves it open even on a preset's value, so it
  // doesn't fold away under the thumb.
  var DEFAULT_ACCENT = "295-75";
  function applyAccent(value, fromSliders) {
    var root = document.documentElement;
    var v = value || DEFAULT_ACCENT;
    var hi = v.split("-");
    if (value && value !== DEFAULT_ACCENT) {
      root.style.setProperty("--accent-h", hi[0]);
      root.style.setProperty("--accent-i", hi[1]);
    } else {
      root.style.removeProperty("--accent-h");
      root.style.removeProperty("--accent-i");
      if (!root.getAttribute("style")) root.removeAttribute("style");
    }
    document.querySelectorAll(".accent-pick").forEach(function (f) {
      f.elements.hue.value = hi[0];
      f.elements.intensity.value = hi[1];
      var preset = null;
      f.querySelectorAll(".swatch").forEach(function (b) {
        if (b.value === v) preset = b;
        b.setAttribute("aria-pressed", String(b.value === v));
      });
      var name = f.querySelector(".accent-name");
      if (name) {
        name.replaceChildren(preset ? preset.dataset.name : "Custom");
        if (preset && v === DEFAULT_ACCENT) {
          var def = document.createElement("span");
          def.className = "accent-default";
          def.textContent = "· default";
          name.append(" ", def);
        }
      }
      var reset = f.querySelector("button[name=reset]");
      if (reset) reset.hidden = v === DEFAULT_ACCENT;
      var custom = f.querySelector(".swatch-custom");
      if (custom && !fromSliders) custom.checked = !preset;
      var row = f.querySelector(".swatches");
      if (row) fitSwatches(row);
    });
    syncThemeColor();
  }
  document.addEventListener("submit", function (e) {
    var form = e.target;
    if (!form.classList) return;
    if (form.classList.contains("theme-pick")) {
      e.preventDefault();
      var theme = e.submitter && e.submitter.value;
      if (theme !== "light" && theme !== "dark") theme = "system";
      applyTheme(theme);
      save(form.action, "theme=" + theme, "theme");
    } else if (form.classList.contains("accent-pick")) {
      e.preventDefault();
      var s = e.submitter;
      if (s && s.name === "reset") {
        applyAccent(null);
        save(form.action, "reset=1", "accent");
      } else {
        var preset = s && s.name === "accent";
        var v = preset ? s.value : form.elements.hue.value + "-" + form.elements.intensity.value;
        applyAccent(v, !preset);
        save(form.action, "accent=" + encodeURIComponent(v), "accent");
      }
    }
  });
  // The swatches keep to one row: the presets that don't fit hide, from
  // the end, never the first (the default), the one in use or Custom
  // (without this the row wraps). Swatches are fixed sizes, so the row's
  // width alone decides; it has none while Appearance is closed, and the
  // observer fits it as it opens.
  function fitSwatches(row) {
    var presets = Array.prototype.slice.call(row.querySelectorAll(".swatch"));
    var custom = row.querySelector(".swatch-custom");
    presets.forEach(function (b) { b.hidden = false; });
    if (!custom || !presets.length || !row.offsetWidth) return;
    for (var i = presets.length - 1; i > 0 && custom.offsetTop > presets[0].offsetTop; i--) {
      if (presets[i].getAttribute("aria-pressed") !== "true") presets[i].hidden = true;
    }
  }
  var swatchObserver = new ResizeObserver(function (entries) {
    entries.forEach(function (e) { if (e.contentRect.width) fitSwatches(e.target); });
  });
  document.querySelectorAll(".accent-pick .swatches").forEach(function (row) { swatchObserver.observe(row); });
  // The sliders recolour the page as they move, and save once let go.
  document.querySelectorAll(".accent-pick").forEach(function (f) {
    var saveButton = f.querySelector(".accent-save");
    if (saveButton) saveButton.hidden = true;
    f.addEventListener("input", function (e) {
      if (e.target.type !== "range") return;
      applyAccent(f.elements.hue.value + "-" + f.elements.intensity.value, true);
    });
    f.addEventListener("change", function (e) {
      if (e.target.type === "range") f.requestSubmit();
    });
  });
  syncThemeColor();
  // A page that Back restores from the browser's page cache (pageshow with
  // persisted) or reloads from its HTTP cache shows the theme and accent it
  // had when it was left; the choice may have changed on another page
  // since. The cookies the server renders from say what they are now.
  window.addEventListener("pageshow", function () {
    var m = document.cookie.match(/(?:^|;\s*)theme=(light|dark)(?:;|$)/);
    var theme = m ? m[1] : "system";
    if (theme !== (document.documentElement.getAttribute("data-theme") || "system")) applyTheme(theme);
    var a = document.cookie.match(/(?:^|;\s*)accent=(\d{1,3}-\d{1,3})(?:;|$)/);
    var root = document.documentElement.style;
    var shown = root.getPropertyValue("--accent-h") ? root.getPropertyValue("--accent-h").trim() + "-" + root.getPropertyValue("--accent-i").trim() : null;
    if ((a ? a[1] : null) !== shown) applyAccent(a ? a[1] : null);
  });
  // The same for the vehicle worked on (working.go): it decides what the
  // list pages show, and the bar says so. A page from before a switch
  // reloads, unless it holds unsaved typing. Only the plain digits the
  // server counts (no leading zero), so the two never disagree in a loop.
  // And for what was saved since (saved.go): a list would show the amounts
  // from before. Not a page that is a form: its key says whether it was
  // saved already, and a new copy of it would have a new one.
  window.addEventListener("pageshow", function () {
    var m = document.cookie.match(/(?:^|;\s*)working_on="?([1-9]\d*)"?(?:;|$)/);
    var switched = (m ? m[1] : "") !== (document.documentElement.getAttribute("data-working-on") || "");
    var saved = savedSince() && !document.querySelector("form.page-form");
    if ((switched || saved || stockViewChanged()) && !dirty) location.reload();
  });
  // Stock's Grouped and List (theme.go stockView): the server draws each, so
  // the page loads again once the choice is saved, in its place in the
  // history: the form's own post would leave one more for Back to go
  // through. Before the double submits, which would lock the form.
  document.addEventListener("submit", function (e) {
    if (!e.submitter || !e.target.matches("#results .view-switch")) return;
    e.preventDefault();
    post(e.target.action, "view=" + e.submitter.value).then(function () { location.reload(); }, function (err) {
      // fetch fails with a TypeError when there is no answer at all.
      toast(err instanceof TypeError ? "Can't reach the server." : "Pitbox hit an error. Try again.", "error");
    });
  }, true);
  // Whether it was changed since this page was rendered.
  function stockViewChanged() {
    var results = document.querySelector("#results[data-view]");
    return !!results && results.dataset.view !== (document.cookie.split(/;\s*/).includes("stock_view=list") ? "list" : "grouped");
  }

  // Whatever popover is open (the phone's More sheet, the header's ⋯ menu, a
  // graph's card) closes on the way out, so a page that Back brings from the
  // page cache doesn't come with one open.
  window.addEventListener("pagehide", function () {
    document.querySelectorAll(":popover-open").forEach(function (p) { p.hidePopover(); });
  });
  // While Appearance is in the More sheet's place, the tab bar's More goes
  // back to More, as ‹ does. A tap there is outside Appearance, which closes
  // it (light dismiss, on pointerup); the click that follows would then
  // toggle More shut too, so it is cancelled. Whether Appearance was open
  // is noted as the tap starts; a key (a click without a pointer, detail 0)
  // finds it still open and closes it here.
  var moreTab = document.querySelector('.tabbar [popovertarget="more"]');
  var appearancePanel = document.getElementById("appearance");
  if (moreTab && appearancePanel) {
    var fromAppearance = false;
    moreTab.addEventListener("pointerdown", function () {
      fromAppearance = appearancePanel.matches(":popover-open");
    });
    moreTab.addEventListener("click", function (e) {
      var open = appearancePanel.matches(":popover-open");
      if (!open && !(fromAppearance && e.detail > 0)) return;
      e.preventDefault();
      if (open) appearancePanel.hidePopover();
    });
    // Back in More (by ‹ or Esc), focus returns to the palette button. The
    // browser tries as Appearance closes, while the button is still out of
    // sight with the sheet under it, and leaves focus on the hidden ‹.
    var palette = document.querySelector('.sidebar-head [popovertarget="appearance"]:not(.appearance-back)');
    appearancePanel.addEventListener("toggle", function (e) {
      var more = document.getElementById("more");
      if (e.newState !== "closed" || !palette || !more || !more.matches(":popover-open")) return;
      var at = document.activeElement;
      if (at === document.body || appearancePanel.contains(at)) palette.focus();
    });
  }

  // ---- Settings: what differs from its default ---------------------------
  // A field (data-setting) whose box differs from its data-default is
  // tinted and shows its ↺ (data-reset), which puts the default back; each
  // section's heading and the foot count them. The server renders the same
  // from what the boxes hold, and nothing is saved until Save settings.
  function settingValue(kind, v) {
    if (kind === "list") return v.split("\n").map(function (l) { return l.trim(); }).filter(Boolean).join("\n");
    return v.trim();
  }
  function markSettings(form) {
    var total = 0;
    form.querySelectorAll("[data-settings-section]").forEach(function (sec) {
      var n = 0;
      sec.querySelectorAll("[data-setting]").forEach(function (f) {
        var box = f.querySelector(".input");
        var changed = settingValue(f.dataset.kind, box.value) !== settingValue(f.dataset.kind, f.dataset.default);
        f.classList.toggle("changed", changed);
        f.querySelector("[data-reset]").hidden = !changed;
        f.querySelector("[data-changed-sr]").hidden = !changed;
        if (changed) n++;
      });
      var badge = sec.querySelector("[data-changed-count]");
      if (badge) {
        badge.hidden = n === 0;
        badge.textContent = n + " changed";
      }
      total += n;
    });
    // The header's Reset all, while anything differs.
    document.querySelectorAll("[data-reset-all]").forEach(function (b) { b.hidden = total === 0; });
    var note = form.querySelector("[data-changed-note]");
    if (note) {
      note.textContent = total === 0 ? "Every setting is at its default" :
        total === 1 ? "1 setting differs from its default" : total + " settings differ from their defaults";
    }
  }
  document.querySelectorAll(".settings-form").forEach(function (form) {
    form.addEventListener("input", function () { markSettings(form); });
    form.addEventListener("change", function () { markSettings(form); });
    form.addEventListener("click", function (e) {
      var b = e.target.closest("[data-reset]");
      if (!b) return;
      var f = b.closest("[data-setting]");
      var box = f.querySelector(".input");
      box.value = f.dataset.default;
      box.dispatchEvent(new Event("input", { bubbles: true }));
      box.focus(); // the ↺ goes, so the focus goes to what it changed
    });
    // Reset all: every default in its box, as each ↺ does; Save settings
    // keeps them, Cancel doesn't.
    document.querySelectorAll("[data-reset-all]").forEach(function (b) {
      b.addEventListener("click", function (e) {
        form.querySelectorAll("[data-setting]").forEach(function (f) {
          var box = f.querySelector(".input");
          if (box.value === f.dataset.default) return;
          box.value = f.dataset.default;
          box.dispatchEvent(new Event("input", { bubbles: true })); // unsaved: Leave asks
        });
        // The button goes, and the page stays where it is: from the keyboard
        // the focus goes on to the first box, right under it.
        if (e.detail === 0) form.querySelector("[data-setting] .input").focus({ preventScroll: true });
      });
    });
  });

  // ---- Keyboard shortcuts -------------------------------------------------
  // "/" focuses search (opening the stock page when this page has none),
  // "a" opens Add item and "l" Log service: the first letter of the button
  // each stands for (the sidebar's), on every page alike. "," opens
  // Settings, as in most apps.
  document.addEventListener("keydown", function (e) {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    var t = e.target;
    // An open select's list has the focus on its option: a letter there
    // picks by typing, as in the closed select.
    if (t.isContentEditable || t.closest("input, textarea, select")) return;
    if (e.key === "/") {
      e.preventDefault();
      if (focusSearch()) return;
    } else if (e.key !== "a" && e.key !== "l" && e.key !== ",") {
      return;
    }
    if (dirty && !window.confirm("Leave this page? What you typed isn't saved yet.")) return;
    window.location.href = { "/": "/stock#search", a: "/items/new", l: "/services/new", ",": "/settings" }[e.key];
  });
  function focusSearch() {
    var s = document.querySelector("[data-search]");
    if (!s) return false;
    s.focus();
    s.select();
    return true;
  }

  // Ctrl+Enter saves the form its box is in, also from Notes, where Enter is
  // a new line, with its main button, the one with aria-keyshortcuts (the
  // key isn't drawn on it: too busy); from elsewhere on the page the page's
  // form. Where Enter is an open suggestion list's (it picks, or closes it
  // on half an item's name), so is this: pressed again, it saves.
  document.addEventListener("keydown", function (e) {
    if (e.key !== "Enter" || !(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey || e.defaultPrevented) return;
    if (document.querySelector("dialog[open]")) return;
    var typing = e.target.closest("input, textarea, select");
    if (!typing && e.target.closest("button, a, summary") && !e.target.closest(".page-form")) return; // its own click
    var form = typing && typing.form ? typing.form : document.querySelector(".page-form");
    var btn = form && form.method === "post" && form.querySelector('button[type="submit"]:not(.sr-only)[aria-keyshortcuts="Control+Enter"]');
    if (!btn) return;
    e.preventDefault();
    if (e.repeat) return;
    btn.focus(); // leaves the box first, so what was typed in it is written out
    btn.click();
  });
  // In a date box "t" is today and "y" yesterday: the app's day when the
  // page was made (data-today: stock.DateOnly), and on by as many days as a
  // page left open has seen end (data-day-ends, an instant).
  document.addEventListener("keydown", function (e) {
    var back = { t: 0, y: 1 }[e.key.toLowerCase()];
    if (back === undefined || e.ctrlKey || e.metaKey || e.altKey || !e.target.matches('input[type="date"]')) return;
    e.preventDefault();
    var page = document.body.dataset;
    var ended = Math.max(0, Math.floor((Date.now() - page.dayEnds) / 864e5) + 1);
    e.target.value = new Date(Date.parse(page.today) + (ended - back) * 864e5).toISOString().slice(0, 10);
    e.target.dispatchEvent(new Event("input", { bubbles: true }));
    e.target.dispatchEvent(new Event("change", { bubbles: true }));
  });

  // ---- Header buttons that don't fit (docs/design.md#header-buttons) -----
  // The header's buttons stay on one line. A button marked data-more moves
  // into the ⋯ menu while they don't fit, lowest number first (Archive or
  // Delete, then Duplicate, Edit, other actions), and back to its place
  // once there is room. Beside the heading they don't fit when the heading
  // gets less than it needs on one line, up to half the room from it to
  // the header's end; in a narrow column (one row of equal cells, CSS sets
  // --head-narrow) when a button's icon and text no longer fit in it with
  // its own padding (14px a side) around them, before they look squeezed.
  var headWidths = new WeakMap(); // the header's width, the one before, and when a fit last moved buttons
  var headCanvas = document.createElement("canvas").getContext("2d");
  function squeezed(b) {
    var range = document.createRange();
    range.selectNodeContents(b);
    var cs = getComputedStyle(b);
    var edges = parseFloat(cs.paddingLeft) + parseFloat(cs.paddingRight) + parseFloat(cs.borderLeftWidth) + parseFloat(cs.borderRightWidth);
    return range.getBoundingClientRect().width + edges > b.getBoundingClientRect().width + 0.5;
  }
  var headObserver = new ResizeObserver(function (entries) {
    entries.forEach(function (e) {
      var w = Math.round(e.contentRect.width), was = headWidths.get(e.target) || {};
      if (was.w === w) return; // only a height changed
      headWidths.set(e.target, { w: w, prev: was.w, moved: was.moved });
      // A width that undoes the last one, by a scrollbar's width (up to
      // 24px), the moment a fit moved buttons is the page's scrollbar coming
      // and going because of that fit (a heading that wraps makes the page
      // taller): keep the fit, or the two would take turns for ever.
      if (w === was.prev && Math.abs(w - was.w) <= 24 && was.moved && performance.now() - was.moved < 100) return;
      fitHead(e.target);
    });
  });
  function headFits(head, actions) {
    if (getComputedStyle(head).getPropertyValue("--head-narrow").trim() === "1") {
      return Array.prototype.every.call(actions.querySelectorAll(":scope > .btn, :scope > form > .btn"), function (b) {
        return b.hidden || !squeezed(b);
      });
    }
    var h1 = head.querySelector(":scope > h1");
    if (!h1) return true;
    // Its width on one line, measured in its font (wrapped, the lines
    // leave out the spaces they break at).
    var cs = getComputedStyle(h1);
    headCanvas.font = cs.fontWeight + " " + cs.fontSize + " " + cs.fontFamily;
    headCanvas.letterSpacing = cs.letterSpacing === "normal" ? "0px" : cs.letterSpacing;
    var line = headCanvas.measureText(h1.textContent.trim().replace(/\s+/g, " ")).width;
    var box = h1.getBoundingClientRect();
    var room = head.getBoundingClientRect().right - box.left;
    // (2px over the measure: laid out, the text comes out a little wider.)
    return box.width >= Math.min(line + 2, room / 2);
  }
  function fitHead(head) {
    var actions = head.querySelector(":scope > .actions");
    var more = actions && actions.querySelector(":scope > .more-btn");
    if (!more) return;
    // The menu's layer (the popover, app.css .float) and the menu in it.
    var layer = more.nextElementSibling, menu = layer.firstElementChild;
    var order = function (a, b) { return a.dataset.i - b.dataset.i; };
    var before = menu.children.length;
    // The first time, number the buttons in their order, to put them back in it.
    Array.prototype.forEach.call(actions.children, function (el, i) {
      if (el !== more && el !== layer && !el.dataset.i) el.dataset.i = i;
    });
    // Everything back in the row, in order, before ⋯.
    var all = Array.prototype.filter.call(actions.children, function (el) { return el !== more && el !== layer; })
      .concat(Array.prototype.slice.call(menu.children)).sort(order);
    all.forEach(function (el) { actions.insertBefore(el, more); });
    more.hidden = true;
    // Then into ⋯, the lowest number first (of two alike, the later one).
    var queue = all.filter(function (el) { return el.dataset.more; }).sort(function (a, b) {
      return a.dataset.more - b.dataset.more || b.dataset.i - a.dataset.i;
    });
    while (queue.length && !headFits(head, actions)) {
      var el = queue.shift();
      var after = Array.prototype.find.call(menu.children, function (m) { return order(m, el) > 0; });
      menu.insertBefore(el, after || null);
      more.hidden = false;
    }
    if (more.hidden && layer.matches(":popover-open")) layer.hidePopover();
    var state = headWidths.get(head);
    if (state && menu.children.length !== before) state.moved = performance.now();
  }
  function watchHeads(root) {
    var heads = root.matches && root.matches(".page-head") ? [root] : root.querySelectorAll(".page-head");
    Array.prototype.forEach.call(heads, function (head) {
      if (!head.querySelector(":scope > .actions > .more-btn")) return;
      headWidths.set(head, { w: Math.round(head.getBoundingClientRect().width) });
      fitHead(head);
      headObserver.observe(head);
      // The first fit laid the header out, which starts loading its font:
      // fit again once that is in (it changes the widths, not the header's).
      document.fonts.ready.then(function () { fitHead(head); });
    });
  }
  // Opened from the keyboard (a click with no pointer), the menu takes the
  // focus on its first item; Esc or a tap outside closes it, and the
  // browser puts the focus back on ⋯.
  document.addEventListener("click", function (e) {
    var b = e.target.closest && e.target.closest(".more-btn");
    if (b) b.dataset.keyboard = e.detail === 0 ? "1" : "";
  }, true);
  document.addEventListener("toggle", function (e) {
    var menu = e.target;
    if (menu.id !== "head-more" || e.newState !== "open") return;
    if (menu.previousElementSibling.dataset.keyboard !== "1") return;
    var first = menu.querySelector("a, button");
    if (first) first.focus();
  }, true);

  // ---- Hints of what can't open one (data-hint) ---------------------------
  // A button or link shows its hint itself (interestfor, the hint partial).
  // A badge, a date or a label says what it means in data-hint, and
  // the page's one hint (#page-hint, app.css .float) shows it the same way:
  // after .4s of hover, going .1s after the pointer leaves (not while it is
  // on the hint), and on a touch screen while it is pressed for .5s and
  // held, instead of the text selection and its menu. Not over a picker's
  // list or chevron, nor while an item box's list is open. One that only
  // says its element's own text (a pick-one option's, an item box's name)
  // shows while that is cut with "…", as it repeats what is there otherwise.
  var pageHint = document.getElementById("page-hint");
  if (pageHint) {
    var hintText = pageHint.firstElementChild;
    var hintFor = null, hintNext = null, showWait = 0, hideWait = 0;
    var hintAt = null; // has the hint's anchor name, also while it fades out
    var readWhole = function (el) {
      var text = el.querySelector(":scope > .seg-text") || (el.matches(".item-box") && el.querySelector("input"));
      return !!text && text.scrollWidth <= text.clientWidth;
    };
    var hintOf = function (node, touch) {
      var el = node && node.closest ? node.closest("[data-hint]") : null;
      if (!el || !el.dataset.hint || readWhole(el)) return null;
      if (node.closest(".combo-toggle, .float") || el.querySelector(".float:popover-open")) return null;
      if (touch && node.closest("input, textarea, select")) return null;
      return el;
    };
    var showHint = function (el) {
      clearTimeout(hideWait);
      hintNext = null;
      if (hintAt && hintAt !== el) hintAt.style.anchorName = ""; // or the hint could open at that one
      hintFor = hintAt = el;
      hintText.textContent = el.dataset.hint;
      el.style.anchorName = "";
      var own = getComputedStyle(el).anchorName;
      el.style.anchorName = (own && own !== "none" ? own + ", " : "") + "--page-hint";
      if (!pageHint.matches(":popover-open")) pageHint.showPopover();
    };
    // The one showing goes; the one the pointer went on to still comes.
    var closeHint = function () {
      hintFor = null;
      if (pageHint.matches(":popover-open")) pageHint.hidePopover();
    };
    var hideHint = function () {
      clearTimeout(showWait);
      hintNext = null;
      closeHint();
    };
    document.addEventListener("pointerover", function (e) {
      if (e.pointerType === "touch") return;
      if (pageHint.contains(e.target)) { clearTimeout(hideWait); return; }
      var el = hintOf(e.target, false);
      if (el && el === hintFor) { clearTimeout(hideWait); clearTimeout(showWait); hintNext = null; return; }
      if (hintFor) { clearTimeout(hideWait); hideWait = setTimeout(closeHint, 100); }
      if (el === hintNext) return;
      clearTimeout(showWait);
      hintNext = el;
      if (el) showWait = setTimeout(function () { showHint(el); }, 400);
    });
    document.addEventListener("pointerout", function (e) {
      if (e.pointerType === "touch" || e.relatedTarget) return;
      clearTimeout(showWait);
      hintNext = null;
      if (hintFor) { clearTimeout(hideWait); hideWait = setTimeout(hideHint, 100); }
    });
    document.addEventListener("pointerdown", function (e) {
      if (e.pointerType !== "touch") return;
      var el = hintOf(e.target, true);
      clearTimeout(showWait);
      if (el) showWait = setTimeout(function () { showHint(el); }, 500);
    });
    ["pointerup", "pointercancel"].forEach(function (type) {
      document.addEventListener(type, function (e) {
        if (e.pointerType !== "touch") return;
        clearTimeout(showWait);
        if (hintFor) hideHint();
      });
    });
    document.addEventListener("contextmenu", function (e) {
      if (e.pointerType === "touch" && hintOf(e.target, true)) e.preventDefault();
    });
    // The heading's own swap comes a moment later, with the pointer on its
    // way to another hint.
    document.addEventListener("htmx:before:swap", function (e) { if (!heading(e)) hideHint(); });
  }

  // ---- What scrolls sideways (.scroll-x, app.css) ----------------------------
  // Once all of it fits, after a phone is turned or a window made wider,
  // Chrome leaves the fades as they were last: .fits takes them off.
  var edges = new ResizeObserver(function (entries) {
    entries.forEach(function (e) {
      var box = e.target.closest(".scroll-x");
      box.classList.toggle("fits", box.scrollWidth <= box.clientWidth);
    });
  });
  document.querySelectorAll(".scroll-x").forEach(function (box) {
    edges.observe(box);
    Array.prototype.forEach.call(box.children, function (c) { edges.observe(c); });
  });

  // ---- History graphs, a kit's and a vehicle's (history-graph) -------------
  // The marks come from the server in order of day, each with its day, its
  // reading's height (0 to 1) and its radius; here they get their place for
  // the width there is, and the line behind them. The days are spaced as
  // they are: a gap only grows where two marks would touch (4px of line
  // stay between them) or, on the timeline, two names on the same side
  // would. The graph fits the card while it can keep the days' proportions
  // so, or a year keeps 120px, and every mark has 36px; else it takes that much a year at least and
  // scrolls sideways, now in view.
  var GRAPH_GAP = 4, GRAPH_NAMES = 108, GRAPH_YEAR = 120;
  // spreadDays gives each mark (day) its x for a width, near(a, b) being
  // the least distance between two next to each other and names between one
  // and the one after next.
  function spreadDays(marks, width, near, names, whole) {
    var n = marks.length, days = Math.max(1, marks[n - 1].day);
    var at = function (perDay) {
      var x = [0];
      for (var i = 1; i < n; i++) {
        var step = (marks[i].day - marks[i - 1].day) * perDay;
        x[i] = Math.max(x[i - 1] + Math.max(step, near(marks[i - 1], marks[i])), i > 1 ? x[i - 2] + names : 0);
      }
      return x;
    };
    var natural = width / days, lo = 0, hi = natural;
    for (var i = 0; i < 40; i++) {
      var mid = (lo + hi) / 2;
      if (at(mid)[n - 1] > width) hi = mid; else lo = mid;
    }
    var fits = whole || (lo >= .8 * natural || lo * 365 >= GRAPH_YEAR) && width >= 36 * (n - 1);
    var perDay = fits ? lo : Math.max(natural, GRAPH_YEAR / 365);
    var xs = at(perDay);
    marks.forEach(function (m, i) { m.x = Math.round(xs[i]); });
    return perDay;
  }
  // dayX is a day's place among marks already placed.
  function dayX(marks, day, perDay) {
    if (day <= marks[0].day) return marks[0].x + (day - marks[0].day) * perDay;
    for (var i = 1; i < marks.length; i++) {
      var a = marks[i - 1], b = marks[i];
      if (day <= b.day && b.day > a.day) return a.x + (day - a.day) / (b.day - a.day) * (b.x - a.x);
    }
    var last = marks[marks.length - 1];
    return last.x + (day - last.day) * perDay;
  }
  function graphPath(points, kind) {
    var p = document.createElementNS("http://www.w3.org/2000/svg", "path");
    p.setAttribute("d", points.map(function (m, i) { return (i ? "L" : "M") + m.x + " " + m.y; }).join(""));
    if (kind) p.setAttribute("class", kind);
    return p;
  }
  // graphNamesMeet reports whether, by distance, the names of now and the
  // next one (places in marks) would run into each other or the next one's
  // over another mark: now's ends over its mark, the next one's starts over
  // its own. Two on one line keep 30px between them, to read as two.
  function graphNamesMeet(marks, now, due, under) {
    var box = function (m, under, left, right) {
      return { left: m.x + left, right: m.x + right, top: under ? m.y + m.r + 4 : m.y - m.r - 22, bottom: under ? m.y + m.r + 22 : m.y - m.r - 4 };
    };
    var mark = function (m) { return { left: m.x - m.r, right: m.x + m.r, top: m.y - m.r, bottom: m.y + m.r }; };
    var meet = function (a, b, gap) { return a.right + gap > b.left && b.right > a.left && a.bottom > b.top && b.bottom > a.top; };
    var a = box(marks[now], under.includes(now), -120, 8), b = box(marks[due], under.includes(due), -9, 80);
    return meet(a, b, 30) || meet(a, mark(marks[due]), 2) || marks.some(function (m, i) { return i !== due && meet(mark(m), b, 2); });
  }
  // With a width to print on, all of it is laid out on that, or on the least
  // its marks take; returned is what it takes.
  function layGraph(card, toNow, paper) {
    var scroll = card.querySelector(".graph-scroll"), plot = card.querySelector(".graph-plot");
    var style = getComputedStyle(scroll);
    // Beside the plot: the card's insets, and by distance the readings.
    var beside = parseFloat(style.paddingLeft) + parseFloat(style.paddingRight) + card.querySelector(".graph-axis").offsetWidth;
    var width = Math.floor((paper || scroll.clientWidth) - beside);
    if (width <= 0) return;
    var distance = card.dataset.view === "distance", state = card.dataset.state;
    var marks = Array.prototype.map.call(plot.querySelectorAll(".graph-mark"), function (el) {
      var kind = ["bought", "now", "due"].filter(function (k) { return el.classList.contains(k); })[0] || "service";
      return { el: el, kind: kind, day: +el.dataset.day, height: +el.dataset.height, r: +el.dataset.radius };
    });
    var find = function (kind) { return marks.findIndex(function (m) { return m.kind === kind; }); };
    var now = find("now"), due = find("due"), last = marks.findLastIndex(function (m) { return m.kind === "service"; });
    var from = last < 0 ? find("bought") : last;
    var height = plot.clientHeight, overdue = state === "overdue";
    var lines = [], start, room, perDay;
    plot.querySelectorAll(".graph-date").forEach(function (d) { d.remove(); });
    if (distance) {
      // Its readings are 30px under the top and 28px over the bottom, or
      // 50px where the next one, near the bottom, has its name under it.
      var foot = due >= 0 && marks[due].height < .15 ? 50 : 28;
      var yOf = function (h) { return Math.round(height - foot - h * (height - 30 - foot)); };
      start = 18; room = due < 0 ? 24 : 86;
      marks.forEach(function (m) { m.y = yOf(m.height); });
      perDay = spreadDays(marks, width - start - room, function (a, b) {
        var apart = a.r + b.r + GRAPH_GAP;
        return Math.ceil(Math.sqrt(Math.max(0, apart * apart - (a.y - b.y) * (a.y - b.y))));
      }, 0, !!paper);
    } else {
      start = 46; room = 50;
      marks.forEach(function (m) { m.y = height / 2; });
      perDay = spreadDays(marks, width - start - room, function (a, b) { return a.r + b.r + GRAPH_GAP; }, GRAPH_NAMES, !!paper);
    }
    marks.forEach(function (m) { m.x += start; });
    var end = marks[marks.length - 1].x + room;
    if (end < width) end = width;
    plot.style.width = end + "px";

    if (distance) {
      card.querySelectorAll(".graph-axis span").forEach(function (t) {
        var y = yOf(+t.dataset.height);
        t.style.top = y - 8 + "px";
        lines.push(graphPath([{ x: 0, y: y + .5 }, { x: end, y: y + .5 }], "grid"));
      });
      graphDates(plot, marks, perDay, end);
    } else {
      lines.push(graphPath([{ x: marks[0].x - 30, y: height / 2 }, { x: marks[marks.length - 1].x + 30, y: height / 2 }]));
    }
    // Grey up to the last service, then the colour of what is left until
    // the next one; past where that was due, red.
    if (distance) lines.push(graphPath(marks.slice(0, from + 1)));
    if (due >= 0 && overdue) {
      if (due > from) lines.push(graphPath(marks.slice(from, due + 1), "ok"));
      lines.push(graphPath(marks.slice(due, now + 1), "overdue"));
    } else {
      if (due >= 0 || distance) lines.push(graphPath(marks.slice(from, now + 1), due < 0 ? "" : state));
      if (due >= 0 && distance) lines.push(graphPath(marks.slice(now, due + 1)));
    }
    var svg = plot.querySelector(".graph-lines");
    svg.replaceChildren.apply(svg, lines);

    // By distance now's name and the next one's go over them, or where
    // they would meet, the next one's under it, or now's; once overdue the
    // next one's goes under first, clear of the red line. On the timeline
    // the names take turns.
    var under = [];
    if (distance && due >= 0) {
      under = (overdue ? [[due], []] : [[], [due], [now]]).find(function (u) { return !graphNamesMeet(marks, now, due, u); }) || [due];
    }
    marks.forEach(function (m, i) {
      m.el.style.left = m.x + "px";
      m.el.style.top = m.y + "px";
      m.el.dataset.side = !distance ? (i % 2 ? "above" : "below") :
        (i === now || i === due) && !under.includes(i) ? "below" : "above";
      var name = m.el.querySelector(".graph-name");
      if (!name || !distance) return;
      var w = name.offsetWidth, x = i === now ? m.x + 8 - w : m.x - 9;
      x = Math.max(2, Math.min(end - w - 2, x));
      name.style.left = Math.round(x - m.x + m.el.offsetWidth / 2) + "px";
    });
    card.classList.add("laid");
    if (toNow) scroll.scrollLeft = Math.min(end - width, marks[now].x - 60);
    return end + beside;
  }
  // graphDates writes the years under the distance graph, and the months
  // between them where there is room.
  function graphDates(plot, marks, perDay, end) {
    var first = new Date(plot.dataset.from + "T00:00:00Z");
    var months = perDay * 365 > 900 ? 1 : perDay * 365 > 300 ? 3 : perDay * 365 > 140 ? 6 : 12;
    for (var m = 0, before = -99; m < 1200; m += months) {
      var d = new Date(Date.UTC(first.getUTCFullYear(), m, 1));
      var x = Math.round(dayX(marks, (d - first) / 864e5, perDay));
      if (x > end - 20) break;
      if (x < 16 || x - before < 42) continue;
      before = x;
      graphDate(plot, x, d.getUTCMonth() ? d.toLocaleString("en", { month: "short", timeZone: "UTC" }) : d.getUTCFullYear());
    }
  }
  function graphDate(plot, x, text) {
    var label = document.createElement("span");
    label.className = "graph-date";
    label.setAttribute("aria-hidden", "true");
    label.style.left = x + "px";
    label.textContent = text;
    plot.append(label);
  }
  // ---- An item's Prices card ----------------------------------------------
  // The Prices card (item_show.html): a dot for each purchase, by day and
  // price, or a row for each shop. Dots are at least PRICE_GAP apart by day,
  // room for a finger, and SHOP_GAP in a shop's row, so none ever touch.
  var PRICE_GAP = 36, SHOP_GAP = 20;
  function layPrices(card, toNow, paper) {
    if (card.dataset.view === "shops") return layShops(card, paper);
    var scroll = card.querySelector(".graph-scroll"), plot = card.querySelector(".graph-plot");
    var labels = Array.from(card.querySelectorAll(".graph-axis span"));
    if (!scroll.clientWidth) return;
    card.style.setProperty("--axis", Math.max(50, 10 + Math.ceil(Math.max.apply(null, labels.map(function (t) { return t.offsetWidth; })))) + "px");
    var style = getComputedStyle(scroll);
    var beside = parseFloat(style.paddingLeft) + parseFloat(style.paddingRight) + card.querySelector(".graph-axis").offsetWidth;
    var width = Math.floor((paper || scroll.clientWidth) - beside);
    if (width <= 0) return;
    var marks = Array.prototype.map.call(plot.querySelectorAll(".graph-mark"), function (el) {
      return { el: el, day: +el.dataset.day, height: +el.dataset.height, name: el.querySelector(".graph-name"), keep: el.classList.contains("keep") };
    });
    // Over the highest and under the lowest there is room for its price,
    // and at the foot for the years: more where a price is written there.
    var height = plot.clientHeight, side = 30;
    var foot = marks.some(function (m) { return m.height < .08; }) ? 46 : 34;
    var yOf = function (h) { return Math.round(height - foot - h * (height - 28 - foot)); };
    if (marks[marks.length - 1].day) {
      spreadDays(marks, width - 2 * side, function () { return PRICE_GAP; }, 0, !!paper);
    } else { // all on one day: around the middle
      var step = Math.max(PRICE_GAP, Math.min(110, Math.floor((width - 2 * side) / marks.length)));
      var first = Math.max(0, Math.round((width - 2 * side - step * (marks.length - 1)) / 2));
      marks.forEach(function (m, i) { m.x = first + i * step; });
    }
    marks.forEach(function (m) { m.x += side; m.y = yOf(m.height); });
    var end = Math.max(width, marks[marks.length - 1].x + side);
    plot.style.width = end + "px";

    var lines = labels.map(function (t) {
      var y = yOf(+t.dataset.height);
      t.style.top = y - 8 + "px";
      return graphPath([{ x: 0, y: y + .5 }, { x: end, y: y + .5 }], "grid");
    });
    lines.push(graphPath(marks));
    var svg = plot.querySelector(".graph-lines");
    svg.replaceChildren.apply(svg, lines);

    plot.querySelectorAll(".graph-date").forEach(function (d) { d.remove(); });
    marks.forEach(function (m) {
      m.el.style.left = m.x + "px";
      m.el.style.top = m.y + "px";
      if (m.el.dataset.year) graphDate(plot, m.x, m.el.dataset.year); // PRICE_GAP holds one
    });
    // The lowest and the last price are always written, on the other side
    // of the dot if they would meet, the others where they run into no
    // price written already and no dot.
    var written = [], dots = marks.map(function (m) { return { of: m, left: m.x - 7, right: m.x + 7, top: m.y - 7, bottom: m.y + 7 }; });
    marks.filter(function (m) { return m.name; }).sort(function (a, b) { return b.keep - a.keep; }).forEach(function (m) {
      m.name.hidden = false;
      var w = Math.ceil(m.name.offsetWidth), h = m.name.offsetHeight, own = m.el.offsetWidth / 2;
      var left = Math.max(2, Math.min(end - w - 2, Math.round(m.x - w / 2)));
      var at = function (side) { // its card's, the price is on the other
        var top = side === "above" ? m.y + own + 4 : m.y - own - 4 - h;
        return { of: m, left: left, right: left + w, top: top, bottom: top + h };
      };
      var meets = function (box, others) {
        return others.some(function (o) { return o.of !== m && o.left < box.right + 4 && box.left < o.right + 4 && o.top < box.bottom && box.top < o.bottom; });
      };
      var side = m.el.dataset.usual = m.el.dataset.usual || m.el.dataset.side;
      if (m.keep && meets(at(side), written)) side = side === "above" ? "below" : "above";
      m.el.dataset.side = side;
      var box = at(side);
      m.name.hidden = !m.keep && meets(box, written.concat(dots));
      if (m.name.hidden) return;
      m.name.style.left = left - m.x + own + "px";
      written.push(box);
    });
    card.classList.add("laid");
    if (toNow) scroll.scrollLeft = end;
    return end + beside;
  }
  // layShops places the dots of every shop's row: one price stands in one
  // place in all of them, a pricier one never left of a cheaper one, and two
  // in a row SHOP_GAP apart. Where there are more than fit, the shop with the
  // most keeps its lowest, its highest and its last, then the next one. So it says who is cheaper; by how
  // much is the timeline's to say. Printed, the places are parts of the
  // row's width, as the paper's is not known here.
  function layShops(card, paper) {
    var rows = Array.prototype.map.call(card.querySelectorAll(".price-track"), function (track) {
      return { bar: track.querySelector("i"), dots: Array.prototype.map.call(track.querySelectorAll(".price-dot"), function (el) {
        return { el: el, cents: +el.dataset.cents, height: +el.dataset.height, last: el.classList.contains("last") };
      }) };
    });
    var width = paper ? 400 : card.querySelector(".price-track").clientWidth, edge = 7;
    if (width <= 2 * edge) return;
    var place = function (shown, gap) {
      var by = new Map();
      shown.forEach(function (dots, row) {
        dots.forEach(function (d) {
          if (!by.has(d.cents)) by.set(d.cents, { cents: d.cents, x: edge + d.height * (width - 2 * edge), rows: new Set() });
          by.get(d.cents).rows.add(row);
        });
      });
      var at = Array.from(by.values()).sort(function (a, b) { return a.cents - b.cents; });
      // Right as far as those before need, then left as far as the edge.
      var near = new Map(), x = 0;
      at.forEach(function (p) {
        x = p.x = Math.round(Math.max(p.x, x));
        p.rows.forEach(function (r) { if (near.has(r)) x = p.x = Math.max(p.x, near.get(r) + gap); });
        p.rows.forEach(function (r) { near.set(r, p.x); });
      });
      near = new Map(); x = width - edge;
      at.reverse().forEach(function (p) {
        x = p.x = Math.min(p.x, x);
        p.rows.forEach(function (r) { if (near.has(r)) x = p.x = Math.min(p.x, near.get(r) - gap); });
        p.rows.forEach(function (r) { near.set(r, p.x); });
      });
      return x < edge ? null : by;
    };
    var shown = rows.map(function (r) { return r.dots; }), at = place(shown, SHOP_GAP);
    while (!at) {
      var most = shown.reduce(function (m, dots, n) { return dots.length > shown[m].length ? n : m; }, 0);
      if (shown[most].length <= 3) break;
      shown[most] = shown[most].filter(function (d, i) { return d.last || !i || i === shown[most].length - 1; }); // lowest first (stock.PriceShop)
      at = place(shown, SHOP_GAP);
    }
    for (var gap = SHOP_GAP - 1; !at && gap >= 0; gap--) at = place(shown, gap);
    if (!at) return;
    var to = function (x) { return paper ? x / width * 100 + "%" : x + "px"; };
    rows.forEach(function (r, n) {
      var xs = shown[n].map(function (d) { return at.get(d.cents).x; });
      r.dots.forEach(function (d) {
        d.el.hidden = !shown[n].includes(d);
        if (!d.el.hidden) d.el.style.left = to(at.get(d.cents).x);
      });
      var from = Math.min.apply(null, xs);
      r.bar.style.left = to(from);
      r.bar.style.width = to(Math.max.apply(null, xs) - from);
    });
    card.classList.add("laid");
  }

  // ---- Cards with a graph -------------------------------------------------
  // A kit's or a vehicle's History, an item's Prices: lay(card, toNow, paper) puts it in
  // place in the view the card is in, box is what holds that view, and
  // cookie keeps the other view than the usual timeline (theme.go).
  var GRAPHS = [
    { cards: ".history", cookie: "history_view", other: "distance", lay: layGraph,
      box: function (card) { return card.querySelector(".graph-scroll"); } },
    { cards: ".prices", cookie: "prices_view", other: "shops", lay: layPrices,
      box: function (card) { return card.querySelector(card.dataset.view === "shops" ? ".price-shops" : ".graph-scroll"); } }
  ];
  function showGraph(graph, card, view) {
    hideCards(card);
    card.dataset.view = view;
    card.querySelectorAll(".view-switch button").forEach(function (b) { b.setAttribute("aria-pressed", String(b.value === view)); });
    graph.lay(card, true);
  }
  function hideCards(card) {
    card.querySelectorAll(".graph-mark + .float:popover-open").forEach(function (f) { f.hidePopover(); });
  }
  function startGraph(kind, card) {
    // The box's width, not the card's: it may still be 0 when the card has
    // its own.
    var scroll = card.querySelector(".graph-scroll"), width = 0;
    // Printed, the whole graph is on the paper, scaled to it (app.css): it
    // is laid out 640px wide, or as wide as its marks need, then put back.
    var graph = card.querySelector(".graph"), printing = false, left = 0;
    addEventListener("beforeprint", function () {
      if (!kind.box(card).clientWidth) return;
      printing = true;
      left = scroll.scrollLeft;
      graph.style.setProperty("--graph-h", card.querySelector(".graph-plot").clientHeight + "px");
      graph.style.setProperty("--print-w", kind.lay(card, false, 640) || 640);
    });
    addEventListener("afterprint", function () {
      if (!printing) return;
      printing = false;
      graph.removeAttribute("style");
      kind.lay(card, false);
      scroll.scrollLeft = left;
    });
    var resized = new ResizeObserver(function () {
      var now = kind.box(card).clientWidth;
      if (printing || now === width) return;
      width = now;
      kind.lay(card, true);
    });
    card.querySelectorAll(".graph-scroll, .price-shops").forEach(function (box) { resized.observe(box); });
    // The names' widths change once their font is in, the box's doesn't.
    document.fonts.ready.then(function () { if (!printing && kind.box(card).clientWidth) kind.lay(card, false); });
    var views = card.querySelector(".view-switch");
    if (views) views.addEventListener("submit", function (e) {
      if (!e.submitter) return;
      e.preventDefault();
      showGraph(kind, card, e.submitter.value);
      save(this.action, "view=" + e.submitter.value, "graph");
    });
    scroll.addEventListener("scroll", function () { hideCards(card); }, { passive: true });
    // A tap shows a service's card, whose Open service opens it; the mouse
    // and the keyboard, which show the card without a click, open it.
    card.addEventListener("click", function (e) {
      var mark = e.target.closest("a.graph-mark");
      if (!mark || e.pointerType !== "touch") return;
      e.preventDefault();
      var float = mark.nextElementSibling;
      if (!float.matches(":popover-open")) float.showPopover({ source: mark });
    });
  }
  GRAPHS.forEach(function (kind) {
    document.querySelectorAll(kind.cards).forEach(function (card) { startGraph(kind, card); });
  });
  // Back may bring a page from before the choice changed on another one.
  window.addEventListener("pageshow", function () {
    GRAPHS.forEach(function (kind) {
      var view = document.cookie.split(/;\s*/).includes(kind.cookie + "=" + kind.other) ? kind.other : "timeline";
      document.querySelectorAll(kind.cards).forEach(function (card) {
        if (card.querySelector(".view-switch") && card.dataset.view !== view) showGraph(kind, card, view);
      });
    });
  });

  // ---- Vehicle cards ------------------------------------------------------
  // The glow under the cursor (app.css .vehicle-card): where the pointer is
  // on the card, once a frame. A tap on a phone, which has no hover, lights
  // the card under the finger for the moment before the page changes.
  function placeGlow(card, e) {
    var r = card.getBoundingClientRect();
    var x = e.clientX - r.left, y = e.clientY - r.top;
    card.style.setProperty("--x", x + "px");
    card.style.setProperty("--y", y + "px");
  }
  var glowFrame = 0, glowEvent = null;
  document.addEventListener("pointermove", function (e) {
    glowEvent = e;
    if (glowFrame) return;
    glowFrame = requestAnimationFrame(function () {
      glowFrame = 0;
      var card = glowEvent.target.closest && glowEvent.target.closest(".vehicle-card");
      if (card) placeGlow(card, glowEvent);
    });
  }, { passive: true });
  document.addEventListener("pointerdown", function (e) {
    var card = e.pointerType !== "mouse" && e.target.closest && e.target.closest(".vehicle-card");
    if (!card) return;
    placeGlow(card, e);
    card.classList.add("touched");
    setTimeout(function () { card.classList.remove("touched"); }, 700);
  });

  // ---- Barcode scanner ------------------------------------------------------
  // Where Chrome reads barcodes (Android; desktop Chrome on Windows and
  // Linux can't), data-scan on <html> shows the scan buttons (CSS). One
  // opens #scanner: the rear camera, read a few times a second until the
  // same valid EAN/UPC comes twice in a row. The stock search's button
  // (lookup) then opens the item with it (/stock?scan=); a SKU row's
  // (fill) puts it in the box beside it. However the scanner closes, the
  // camera stops.
  var scanFormats = ["ean_13", "ean_8", "upc_a"]; // UPC-E's 8 digits aren't a GTIN-8
  if ("BarcodeDetector" in window) {
    BarcodeDetector.getSupportedFormats().then(function (formats) {
      if (formats.indexOf("ean_13") >= 0) document.documentElement.setAttribute("data-scan", "");
    }, function () {});
  }
  // validGTIN is stock.ValidGTIN: 8, 12, 13 or 14 digits, the last one
  // the check digit (weights 3, 1, 3, … from the right).
  function validGTIN(code) {
    if (!/^(\d{8}|\d{12,14})$/.test(code)) return false;
    var sum = 0;
    for (var i = code.length - 2, w = 3; i >= 0; i--, w = 4 - w) sum += Number(code[i]) * w;
    return (10 - sum % 10) % 10 === Number(code[code.length - 1]);
  }
  var scanning = null; // the scan under way: its button, stream and timer
  function openScanner(btn) {
    var dialog = document.getElementById("scanner");
    if (!dialog || scanning) return;
    var video = dialog.querySelector("video");
    var msg = dialog.querySelector(".scanner-msg");
    var scan = { btn: btn, stream: null, timer: 0, last: "" };
    scanning = scan;
    dialog.classList.remove("blocked");
    msg.textContent = "Point at a barcode";
    dialog.showModal();
    navigator.mediaDevices.getUserMedia({ video: { facingMode: "environment" }, audio: false }).then(function (stream) {
      if (scanning !== scan) { // closed meanwhile
        stream.getTracks().forEach(function (t) { t.stop(); });
        return;
      }
      scan.stream = stream;
      video.srcObject = stream;
      return video.play().then(function () {
        var detector = new BarcodeDetector({ formats: scanFormats });
        var busy = false;
        scan.timer = setInterval(function () {
          if (busy || scanning !== scan || video.readyState < 2) return;
          busy = true;
          detector.detect(video).then(function (found) {
            busy = false;
            var hit = found.find(function (b) { return validGTIN(b.rawValue); });
            if (!hit || scanning !== scan) return;
            if (hit.rawValue !== scan.last) { // once more, to be sure
              scan.last = hit.rawValue;
              return;
            }
            navigator.vibrate(40);
            dialog.close();
            scanned(btn, hit.rawValue);
          }, function () { busy = false; });
        }, 150);
      });
    }).catch(function () {
      if (scanning !== scan) return;
      dialog.classList.add("blocked");
      msg.textContent = "Pitbox can't use the camera. Allow it for this site in Chrome's site settings (the icon left of the address), then try again.";
    });
  }
  function stopScanner(dialog) {
    var scan = scanning;
    scanning = null;
    if (!scan) return;
    clearInterval(scan.timer);
    if (scan.stream) scan.stream.getTracks().forEach(function (t) { t.stop(); });
    dialog.querySelector("video").srcObject = null;
  }
  function scanned(btn, code) {
    if (btn.getAttribute("data-scan-btn") === "lookup") {
      window.location.assign("/stock?" + new URLSearchParams({ scan: code }));
      return;
    }
    var input = btn.parentElement.querySelector("input");
    input.value = code;
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.dispatchEvent(new Event("change", { bubbles: true }));
    input.focus();
  }
  document.addEventListener("click", function (e) {
    var btn = e.target.closest("[data-scan-btn]");
    if (!btn) return;
    openScanner(btn);
  });
  // "close" doesn't bubble: caught on its way down.
  document.addEventListener("close", function (e) {
    if (e.target.id === "scanner") stopScanner(e.target);
  }, true);

  // ---- Init ---------------------------------------------------------------
  function init(root) {
    // Not forEach(syncUnits): its index would be taken for the select changed.
    root.querySelectorAll("form").forEach(function (f) { syncUnits(f); });
    root.querySelectorAll("form").forEach(syncDistanceExamples);
    root.querySelectorAll("form").forEach(syncBook);
    root.querySelectorAll('input[list]:not([type="color"])').forEach(enhanceCombo);
    root.querySelectorAll("input[data-item-pick]").forEach(followItem);
    watchHeads(root);
  }
  // Back to a page Chrome no longer kept loads it again and puts what was
  // typed back in its fields, with no event, after init and before pageshow:
  // the rest of the form follows, and it is unsaved as before, unless the
  // page was left by saving it.
  var sent = new Map(); // what each form held as the page came
  function holds(form) {
    return JSON.stringify(Array.prototype.map.call(form.querySelectorAll("input:not([type=hidden], [type=file]), select, textarea"),
      function (el) { return [el.value, el.checked]; }));
  }
  function retyped() {
    var saved = history.state && typeof history.state.sent === "string" && history.state.sent !== savedNow();
    sent.forEach(function (was, f) {
      if (holds(f) === was) return;
      if (restored(f, 'input[type="radio"][name="vehicle_id"]')) vehiclePicked(f);
      else if (restored(f, "#interval_distance, #interval_months")) syncSteps(f);
      if (f.matches(".settings-form")) markSettings(f);
      if (!saved) typed(f);
    });
    sent.clear();
    if (!saved) notSent();
  }
  document.addEventListener("DOMContentLoaded", function () {
    init(document);
    document.querySelectorAll('form[method="post"]').forEach(function (f) {
      if (!f.closest(".appearance")) sent.set(f, holds(f));
    });
    // After a form error, start at the first field to fix rather than the
    // autofocused one: once init has moved the fields with suggestions into
    // their boxes, which takes the focus from them. In a part's row that is
    // the amount when it is what is wrong.
    var first = document.querySelector(".has-error input:not([type=hidden]), .has-error select, .has-error textarea");
    if (first) (first.closest(".has-error").querySelector('[aria-invalid="true"]') || first).focus();
    if (window.location.hash === "#search" && focusSearch()) {
      history.replaceState(null, "", window.location.pathname + window.location.search);
    }
  });
  document.addEventListener("htmx:after:process", function (e) { init(e.target); });
})();

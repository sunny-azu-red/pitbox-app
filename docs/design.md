# Design & UI Conventions

This is the spec for how Pitbox looks and behaves on screen: tokens, components, link styles, layout and alignment. `internal/web/static/app.css` follows it; change this document first, then the CSS. The platform rules (current Chrome, native HTML first, the Modern Web Guidance skill) are in [internal/web/AGENTS.md](../internal/web/AGENTS.md#the-web-platform).

---

## 1. Look and feel

Calm, friendly and dense enough for a garage full of parts:

* **Mellow, not stark.** Soft text, a muted accent, faint outlines and medium weights: nothing on the page shouts (see [Contrast](#contrast)).
* **Panels, by their surface.** Cards sit on a lightly tinted page, set off by their own lighter surface alone: no outline and no shadow (printed, they get the `--border` hairline). Rules between a card's rows are that hairline; a list of rows (`.list`, `.item-list`) draws it as a gap decoration, a `row-rule` in a 1px `row-gap`, so it sits only between rows, whichever are shown. Nothing has a shadow, what floats included: popovers, a select's list, suggestions and dialogs keep the `--border` hairline as their edge; the phone's tab bar and sheet, edge to edge, have it along their top only; a toast (dark on a light page, light on a dark one) has no edge; a hint, in the same turned-round colours, has none either.
* **Colour means something.** The accent marks what you can do (the main button, the current page, focus). Status colours say how things are (green on track, amber low or due, red missing or out of stock). A vehicle's colour washes what belongs to it (its stock section, its page's avatar, the Working on bar).
* **Tight corners.** Squircles: cards 13px, buttons and fields 10px, badges 6px ([§4](#4-shape-and-size)). Vehicle chips come to a point at the front, like a key tag. Only pills (counts, meters) and circles (a kit's circle, the close ×, swatches) are round.
* **One typeface:** Manrope, semi-bold for headings and figures, medium for text.

---

## 2. Colour

All colours are tokens on `:root` in `app.css`, each written once as `light-dark(light, dark)` (but the barcode scanner's viewfinder, `--viewfinder…`, black under white in either theme, like any camera's); `color-scheme` picks one: the system's setting, unless the theme cookie sets `data-theme` on `<html>`. A component never sets a colour of its own outside the tokens (the vehicles' colours are data).

A see-through colour is the token at an alpha, `alpha(from var(--accent) / 30%)` (a border over the card, a soft ring, the chip's wash); a tint of one on the surface beneath is `color-mix(in oklab, var(--chip) 12%, var(--surface))`.

### The accent

The accent is worked out from two numbers, so it can change without touching a token:

| Custom property | Default | Range | Means |
|---|---|---|---|
| `--accent-h` | 295 (Violet) | 0–359 | the hue on the colour wheel |
| `--accent-i` | 75 | 0–100 | intensity: 0 is grey (Graphite), 100 full colour |

`--accent`, `--accent-strong` (hover, text on soft fills), `--accent-soft` (selected fills), `--accent-line` (an item's price line) and `--on-accent` (text on the accent) come from these at fixed lightnesses, so every hue looks equally calm. The neutrals (`--bg`, `--surface*`, `--border`, `--text`, `--muted`) lean towards the hue as much as the intensity says, so a grey accent gives true greys. `--info` (best before, a message that nothing was done) is a sky blue of its own (235°); the preset accents keep 30° from it, so it never reads as a button.

### Contrast

The palette is mellow on purpose ("Mist"): text is a soft grey-blue rather than near black (near white in dark), the dark theme is a lighter slate, the accent is muted, and outlines are faint. This sits below the usual contrast advice (4.5:1 for text, 3:1 for field borders), Modern Web Guidance's included, by the owner's choice: don't raise colours back to meet those ratios. Where something must stand out, it does so through its own colour, not through more contrast everywhere: a state has a colour of its own (below), and the main button is a tint of the accent with accent text and an accent edge (`.btn-primary`, the same as a picked `.segmented` option), not a solid block.

### Appearance (theme.go)

The sidebar's palette button opens **Appearance** (on a phone, in the More sheet's place). **Theme** is three small pictures of the app, System, Light and Dark, each a sidebar and a card in that theme's colours and the accent (System light with dark over its corner); the one in use is ringed and named in the accent. **Accent** says on its heading's line which is in use (*Violet · default*, *Orchid*, *Custom*), with **Reset to default** (`.reset-link`, ↺ on the left) at the line's end whenever it isn't the default. Under it is one row: the presets, Violet, Teal, Orchid, Cobalt, Rose, Graphite, Moss and Mauve, then, after a divider, **Custom**. The row never wraps: the presets that don't fit hide from the end (`fitSwatches` in `app.js`), never the first (the default), the one in use or Custom. Custom is a checkbox drawn as a rainbow swatch, filled with the accent once checked, that slides open a Colour slider over the whole wheel and an Intensity slider (`:has()`). A colour that is no preset keeps Custom checked; a preset or Reset closes it. Both are the device's, in cookies (`theme`; `accent` as `hue-intensity`, e.g. `318-80`), like the vehicle worked on: the garage phone can be dark and orchid while the desktop is light and violet. The server renders them on `<html>` (`data-theme`, `style="--accent-h: …; --accent-i: …"`), so a page never flashes the default first. `app.js` shows a change on the spot and saves it in the background; without it the forms post and come back (Custom's sliders with **Save accent**).

**Choosing the presets.** A preset must read apart from the status colours (red 20–22°, amber 60–75°, green 155°) and the info badge (235°): in full colour it keeps 30° from each, which leaves 105–125°, 185–205° and 265–350°; a muted one (Mauve) may come to 15°, and Graphite has no colour. Vehicle colours are the user's and don't count. The order mixes the hues, so the presets a narrower row keeps still differ. `TestAccentPresets` checks every preset; a custom colour may go anywhere.

### Settings (handlers_settings.go)

Beside the palette is the gear, **Settings**: Appearance is this device's, Settings everyone's (the `settings` row). It isn't in the main menu, which is for the app's own pages; on a phone it is in the More sheet's head with the palette, and More is lit on the Settings page; `,` opens it from any page. The page is one form, a section per area in the order AGENTS.md gives, each field with its "?" saying what it changes. A field whose box differs from its default is marked the way Appearance marks its accent: the box tinted (`--accent-soft`), its label in `--accent-strong`, and at its label row's end a **↺** that shows the default (`↺ EUR`, `↺ 10%`; "Reset to EUR" on hover) and puts it in the box; a section's heading counts them (a `badge-accent`), and the foot says how many differ where a form says "* required". **Reset all** in the header puts every default in its box. Nothing is saved until **Save settings**, so neither asks first. No bar or other mark beside a changed field (VS Code's was turned down).

### Status and data colours

| Token | Means |
|---|---|
| `--ok`, `--ok-soft` | on track, enough in stock, a stock change in |
| `--warn`, `--warn-soft` | low stock, due soon |
| `--danger`, `--danger-soft` | missing, out of stock, overdue, a stock change out, errors: the app's one red, for text, badges, circles and lines alike, so two reds never meet in a row |
| `--info`, `--info-soft` | information (a fixed sky blue, 235°): a message that nothing was done and nothing needs doing (`.flash-info`); best before's badge |
| `--tier-full`, `--tier-halfway`, `--tier-break-in`, `--tier-inspection` | a kit's kinds of service on its page, always with a shape of their own (`tier-mark`) |
| `--border` | the rules between rows, under heading bars and table headers, and the edge of what floats (popovers, menus, lists, dialogs) |
| `--field-border` | fields' and outlined buttons' borders: a light line, not a hard edge |

**One colour for each state, wherever it shows:** text, badges, circles, bars, lines and tints all use the same four. Badges and circles once had brighter greens and ambers of their own, and a page showed two or three of each side by side. A state that needs a livelier colour changes its token for the whole app; never add one for a place. The four are a family: green, red and blue share one lightness in light mode (63%) and sit within three points in dark (75–78%), with amber a step lighter, as a deeper one reads brown. They are light and clean enough to fill a large circle and still deep enough for a badge's small text; the darker, greyer set they replaced suited text only, and looked mossy and brick red in the circles. Change one and look at all four, in both themes, on a circle and on a badge (e2e "one green, one amber and one blue, wherever a state shows").

Tiles (`.tile`: the dashboard's figures, and a vehicle's page's) are quiet like every card: only their icon is in the accent. Low stock and Expiring turn amber and red, the whole tile (`.warn`, `.danger`), only while they count something. No figure has a colour of its own: a fixed hue would sooner or later match the device's accent, or a status colour while nothing is wrong.

---

## 3. Type

* **Manrope** (vendored, SIL OFL; the system's sans-serif stands in for a letter it lacks), with tabular figures everywhere, so numbers line up and don't shift. `word-spacing: .05em` on the body: Manrope's own space runs "13 items" together at small sizes. Buttons and fields inherit it (the browser sets theirs to 0), so a button is as wide as the same one as a link.
* **Sizes are in rem**, so the browser's text size setting scales them; lengths stay in px (§5).
* **Codes are in the system's mono font** (`.mono`, and every `.sku-link`; `--mono`): a SKU, a VIN and a plate, on a page and in their boxes, as they are read and copied letter by letter and its 0 is no O. Only the font differs: the size and weight are those of the text around it. Quantities, distances, dates and money stay in Manrope.

| Token | Size | For |
|---|---|---|
| `--text-xs` | .65rem (10.4px) | chips, badges, table headers, counts, keys, tab labels |
| `--text-sm` | .84rem (13.4px) | body text, fields, buttons, toggles, labels, nav, card links, meta in heading bars |
| h2, h3 | 1rem | card and section headings, a small circle's percentage and its limit in a kit's top card |
| 1.125rem | 18px | a vehicle card's name and odometer |
| h1 | 1.625rem (1.4375rem on a phone) | the page heading |
| 1.75rem, money at most 1.3125rem | 28px, 21px | the reading in a vehicle's dial (1.19rem on a phone); the tiles' figures; money goes down with its tile under 173px (14.5% of its inside), so six digits with cents and a currency fit one of 140px, and further with more letters (a million, a currency like *Lei (RON)*) |
| `--text-hero` | 2.0625rem (33px, which centres in the circle; 34px is half a pixel off) | the one thing a page is about, the biggest text there is: an item's quantity, a kit's big circle and its sentence |

Weights: 650 for page and section headings (`h1`, `h2`), figures, badges and vehicle chips; 600 for smaller headings (`h3`), names, labels and buttons; 500 for secondary links, nav and text. (Manrope is a variable font, so 650 is a real weight.) Headings balance their lines (`text-wrap: balance`); paragraphs avoid a lone last word (`text-wrap: pretty`).

### Text centred in its box

Chrome rounds the font's ascent and descent to whole pixels and puts the baseline on a whole pixel, so where Manrope's capitals (.735em tall; ascent 1.066em, descent .300em) land in a line is fixed by the font size. In a box of even height only some sizes leave the same space above the capitals as below; the others leave a pixel more on one side, whatever the padding or line height. Measured in Chromium:

| Font size | In an even box |
|---|---|
| .63–.73rem (10.1–11.7px) | centred: `--text-xs` .65rem (chips, badges, table headers, counts, tab labels) |
| .735–.79rem | off by a pixel: don't use in a box |
| .80–.90rem (12.8–14.4px) | centred: `--text-sm` .84rem (buttons, toggles, nav rows, fields) |
| .905–.965rem | off by a pixel: don't use in a box |
| .97–1.07rem (15.5–17.1px) | centred: 1rem (heading bars) |
| 1.14–1.24rem | centred |

A box is anything with its text centred in a background, a border or a bar: buttons, chips, badges, nav rows, counts, table headers, heading bars. Text not in a box (meta lines, hints, figures) may use any size. The e2e test "every box sits on whole pixels and its text lines up" fails on a box whose capitals are more than .3px off its middle. The one exception is a kit start's status, on the button name's baseline (§10).

---

## 4. Shape and size

Corners are squircles (`corner-shape: squircle`, one rule in `base`), which bend later than a circle's arc, so the radii are 1.6 times what round corners had (8, 6, 4px became 13, 10, 6px) to look as soft. Pills (counts, meters) and circles (a kit's circle, the close ×, swatches) stay round, and a vehicle's chip is cut to a point at the front (`corner-shape: bevel`).

| Thing | Size | Radius |
|---|---|---|
| Card (panel) | — | `--radius` 13px |
| Field, button | `--control-h` 36px (a 20px or 16px line in its padding and border) | `--radius-sm` 10px |
| Small button, icon button, toggle, chip you pick | `--control-sm` 30px | 10px |
| Pick one (`.segmented`): one joined control, its options sharing their edges. On a form it is a field: it fills its field like an input, options sized to their labels, the longest cut with "…" when short; a long one spans two columns (`.span-2`: a vehicle's Type, Distance unit and Bought, Counted in, a kit's Kind under Between full services, Log service's Schedule). In a bar it keeps its natural size | 36px on a form; 30px in a bar (filters, results heading) | 10px on its outer corners |
| Pick one of many (`.step-chips`): a kit's Inspection every, a chip per step that wraps, each a `.segmented` option on its own (its border, picked tint and ring), the distance over the time on two lines, the fewest first; the field takes its row (`.span-all`), under Kind, which stays half a row like every segmented choice (`.span-2`) | at least 36px, two lines 50px | 10px |
| Chip (vehicle) | 24px | a point 9px deep at the front, `--radius-xs` 6px at the end |
| Badge (state) | 24px | `--radius-xs` 6px |
| Kit circle (`.ring`) | 60px; 188px at the top of a kit's page (`.ring-lg`) | round |
| Service mark (`.tier-mark`) | 16px, a break-in's diamond 18px, in a 20px box; the vehicle's own (`.own-mark`) 24px, Bought 20px | — |
| Close × (`.close-btn`: the Working on bar's All vehicles, the photo viewer's and the barcode scanner's Close) | 30px | round |
| Heading bar (card head, section head) | 45px with its rule | — |
| Card footer | 47px with its rule | — |
| Nav row, Work on row | 36px | 10px |
| Tab bar (phone) | 57px: 56px tabs and the hairline on top (and the safe area), on the bottom edge | — |

Every height that something is centred against is even, so centring lands on whole pixels (§16).

---

## 5. Spacing

One scale: the same space wherever the same kind of space is. The values are tokens on `:root`; a new component uses them, never a number of its own.

| Space | Desktop | Phone (≤ 820px) | Token / where |
|---|---|---|---|
| Around the page | 20px on all four sides, the content filling the width | 14px; at the bottom, the tab bar's space and 14px | `--page`, `.main` |
| Between cards, sections, tiles and columns | 12px | 12px | `--gap`: `.card + .card`, `.grid`, `.split`, `.tiles`, `.stack`, `.mt`, `.mb` |
| Inside a card, left and right, for every part of it | 16px | 14px | `--inset` |
| Under the page header | 18px | 18px | `.page-head` |
| Between the header's line and its buttons, in a narrow column | 12px | 12px | `.page-head .actions` |
| Under the Working on bar (or its offer) | 18px, a flash under it too | `--page` (it runs edge to edge) | `.working-on` |
| Above and below a results heading (**All stock** · 24 items, and its buttons) | 12px | 12px | `--gap`, `.results-head` |
| Under a flash (the page header is 18px under whichever band is above it). A flash is 42px, the bar's box, its icon, text and Undo in line with the bar's icon, text and × | 18px | 18px | `.flash` |
| Between table columns | 10px each side; `--inset` at the table's edges | the same | `.table` |
| A page that is a form | at most `--form-width` 980px, its header and flash too | the page's width | `.page-form` |
| A form's fields | 4, 2 or 1 a row (never 3), at least 200px each | one a row | `.form-grid` |
| Inside a form, as you see it | 10px to what belongs to a thing, 17px to the next ([Forms](#forms)) | the same | `.form-section`, `.field`, `.rows` |
| A page's side column | 300–480px (384px at least with a kit's Schedule, which fits at full size in that, as the parts do); the main column takes the rest | under the main column (below 680px of content, a kit's page 780px) | `.split` |
| Vehicle cards | 400px or wider, as many as fit | one a row | `.grid-3` |

* **Wide windows: lists fill, the rest stops.** Lists, tables and the dashboard fill the window; a form stops at four fields a row, a side column at 480px, and vehicle cards keep their width (`auto-fill`, not `auto-fit`), so a big screen gets five cards a row and a laptop two, none under 400px unless it is alone in its row.
* **The same space on every side of the page.** Nothing at the end of a page or a card adds a margin of its own: `.main > :last-child`, `.card-pad > :last-child`, `.card-body > :last-child` and `.empty > :last-child` have none (a `<p>` keeps its 12px only between paragraphs).
* **The inset is the card's, for every part.** `.card-pad`, `.card-head`, `.card-body`, `.form-section`, `.filters`, `.section-head`, `.item-row`, `.list > li`, `.kit-row`, `.pager`, `.card-foot`, `.tabs`, `.vehicle-card .body` and the table's outer cells all use `--inset` left and right, so text, icons and buttons line up from the card's heading to its last row. Top and bottom padding is the part's own. The one exception is the item's photo (`.photo`): it fills its card's top edge to edge, trimmed by the card's corners, with a hairline above its buttons' `.card-body`. The buttons are **Take** (camera, `capture="environment"`, shown only on a touch screen, `pointer: coarse`), **Browse** and **Remove**: the card says what they act on, so they don't repeat "photo" (each input's `aria-label` does).
* **Kept on purpose:** 14px between a row's picture and its text (a stock row's photo, a kit's circle), 12px in a row without one; a tile (`.tile`) is padded 12px 14px: its figures need the width, and nothing lines up against them. A kit's Schedule has 8px each side between its columns (6px, then 4px in a narrow card), as four of them share a side column.
* **The logo is level with the page heading.** The sidebar starts `--page` down, as the page does, and its header row is a control tall (36px), as the heading row is.
* **The sidebar's rows have the same space on both sides.** The sidebar has no background or edge and is padded `--page` on the left only: the main column's `--page` padding is the space on the other side, so the rows sit 20px from the window and 20px from the cards.
* **Spacing utilities win** (`.mt`, `.mb`; §17).
* The e2e test "every page's spacing follows the scale" checks every page in every e2e project.

---

## 6. Layout

* **Shell.** On a desktop: the sidebar (220px, on the page's background, no edge) beside the main column. On a phone (≤ 820px, the one viewport breakpoint): a tab bar fixed to the bottom edge, edge to edge with a hairline on top (Dash · Stock · Services · Shop · More), the current tab's icon in a soft box. More opens the sidebar itself as a sheet, so the two layouts are one shell and everything has one place.
* **Components follow their own width, not the window's.** Every card is a size container, and so is `main` (`container: main`). Breakpoints are container queries:

| What | Changes at | Container |
|---|---|---|
| Page header: buttons on their own row; vehicle avatar 52px | 680px | main |
| `.split`: one column | 680px, a kit's page 780px | main |
| Tiles (the dashboard's and a vehicle's page's): two a row | 520px | main |
| Form buttons share the width | 520px | the card |
| Kit page's top card: its circle centred over its text | 560px | main |
| Kit page's top card: the kit's notes under the rest, not beside it | 1060px | main |
| Vehicle page's top card: the dial 112px, not 160px | 560px | main |
| Vehicle page's top card: the notes under the rest, not beside it | 1060px | main |
| Every table's text is .75rem (a phone under 412px; the page's width decides, not the card's, so no table is small beside others) | 384px | the page |
| A kit's Schedule: 6px on each side of a cell, then 4px | 440px, 420px | the card |
| A kit's History graph by distance: 250px high (a vehicle's always is) | 520px | the card |
| An item's Prices by shop: names up to 92px wide, not 220px | 520px | the card |
| An item's Last, Lowest and Average: 4px before the line after each, not 8px | 320px | the card |
| Stock rows: 60px quantity column | 540px | the card |
| SKU and part rows: two lines (under four fields a row) | 868px | the card |
| Sort by on its own line | 620px | the card |
| Activity's table keeps 640px and scrolls inside its card (`.scroll-x`) | 660px | the card |

  Only the shell (tab bar, More sheet, the sticky Working on bar, toasts) follows the window, at 820px.
* **A button in a field's box** (`scan-btn`, the barcode scanner's: the stock search, a SKU row's Code) sits at its end, 30px in the 36px box, grey like the search icon, and the text stops short of it. It shows only where the device reads barcodes (`data-scan` on `<html>`, app.js: Chrome on Android) and, in a SKU row, only while its Type is Barcode (`:has()`). It opens the scanner (`scan-dialog`): the rear camera filling the window, a white frame to aim with, a line saying what to do (or why the camera can't be used), and Close on a frosted disc, as over the photo; black in either theme (`--viewfinder…`), like any viewfinder. The same code read twice in a row is taken; the camera stops however the dialog closes.
* **Confirmations** (only the trash's permanent deletes ask) are a modal `<dialog>`, the `confirm-dialog` partial: centred, 420px at most, on the `--scrim`; its button opens it (`commandfor`), Cancel has the focus first, and Esc or a click outside closes it. The page behind doesn't scroll while it or the photo viewer is open: `overscroll-behavior: contain` on the dialog and its `::backdrop`, never `overflow: hidden` on the page (it would drop the scrollbar and shift the page).
* **Popovers and sheets** (More, Appearance, suggestion lists) are `popover`s: Esc and a tap outside close them, without JavaScript. A phone has one sheet, More: edge to edge, rounded at the top, resting on the tab bar, which stays live (a tab closes it and opens). The page behind goes grey (`--scrim`), stopping at the tab bar; a tap on the grey only closes the popover. Nothing opens on top of the sheet: Appearance, from its palette button, takes the sheet's place at once (no fade, so the greys never overlap); ‹, the tab bar's More and Esc go back to More. On a desktop Appearance drops under the same button.
* **Hints** (the "?" after a label, the `tip` partial) are `popover="hint"`s in the top layer, so no card clips them, and need no JavaScript: hovering or focusing the "?" shows one (`interestfor`, after .15s), a click or tap keeps it open (`popovertarget`, action `show`), Esc or a click elsewhere closes it. It has the one look of all that says more about something (`.tip-text`, `.hint-text`, and the card of a mark on a kit's [History](#kits)): the page's colours turned round (`--text` behind, `--surface` at 78% for a sentence and in full for a name or a figure), `--radius-sm` corners, no edge or shadow, and a 12 × 6px point to what it is about, on whichever side it opened. It is as wide as its text, up to 340px, at every width, and hangs from its "?", staggered over the field's box: CSS anchor positioning puts it 4px down into the box (7px under the "?"), starting 10px left of the "?", its point under the "?". Where that would run past the card it ends 4px inside the fields' right edge, the point still under the "?", and in a column too narrow for either (under about 404px wide) it narrows to the space between the two 4px steps; near the screen's bottom it opens the same way 7px over the "?", the point on its bottom edge (an anchored container query turns it: `--point`). None of its edges lands on the box's: flush with the box, or a few pixels off it (it once sat 3px into the box, the fields' width on a phone), it read as a field out of place.
* **Every other hint, never a `title`.** The browser's tooltip came late, in the system's look, never from the keyboard or on a phone, so nothing has a `title` (`TestNoTitles`). A button or link shows its hint itself (the `hint` partial, `interestfor`): an icon-only control's name (`hint`: the sidebar's Settings, Appearance and ‹, ⋯, the bar's ×, Close, a stock row's − and +, Shopping's × and +, the Appearance presets, …), which keeps its `aria-label`, the hint being `aria-hidden`; or what a control with its own text does (`about`: Duplicate's "Start a similar item", Delete's "You can undo it", a sortable column's, a chip's, a SKU's, the logo's version), which a screen reader reads as its description. Anything else (a badge, a date, a pick-one option, an item box, Appearance's Custom) says it in `data-hint`, and `app.js` shows it in the page's one hint (`#page-hint`) the same way, but a hint that only repeats its element's text (a pick-one option's label, an item box's name) only while that text is cut with "…"; a badge whose hint says what nothing else does also carries it as its `aria-description`. A name is on one 26px line, `.82rem` 600, with its key (**Settings ,**); a description at the text's weight, wrapping at 340px. After .4s of hover, on keyboard focus (a button or link) and on a long press it shows centred 8px under what it is about, kept 8px inside the screen; on a touch screen over it, clear of the finger. A focus the keyboard didn't give and the pointer isn't on (a dialog's autofocus, the focus back on a button after its dialog) shows nothing.
* **Popups go under the bars.** The browser draws a popover over everything, but on a phone the tab bar and the Working on bar stay in view and stay on top: what is anchored to something on the page (a hint, the ⋯ menu, a suggestion list) is a `.float`, a clear layer over the screen that clips its popup to the space between the bars (`--bar-top`, `--bar-bottom`; in a dialog, which hides them, the whole screen), so a popup never shows over them. It opens where it fits between them: under its anchor when there is room above the tab bar, else over it when there is room under the Working on bar; in a window too short for either the ⋯ menu stays under ⋯ and scrolls, and a suggestion list shortens. Kept open and scrolled along with its control, it stays where it opened while it fits; scrolled into a bar, it moves to the other side of its control when there is room there (Chrome checks an anchored box's placement again as the page scrolls: a hint over its "?" scrolled into the Working on bar drops under it), and goes under the bar only when there is none. A popup finds its control by name: both carry `data-anchor="--…"`, which app.css reads with `attr()`.
* **Every button shrinks a little while pressed** (`scale: .98`), one with a hint too: its hint follows by under half a pixel, so its box and text stay where they are. Only ⋯ keeps its size: Chrome placed its menu by the shrunk button, so it opened 1px off and slid back as ⋯ grew again.
* **Suggestion lists** are anchored the same way (`app.js` opens one with its field, or an item field's box, as the source): under its field and as wide, above it when the whole list fits there and not below. Each group of entries is a `role="group"` named by its heading. ArrowDown opens the list on what was typed.
  - **Free text.** A list offers each spelling once, ignoring case, and text typed in another case than a spelling in use is saved in that spelling (`ktm` as the `KTM` the list shows; `store/spellings.go`). Text that matches nothing just closes the list: on a field of free text (Brand, Shop, Workshop, Category, Location, Make, Model, Work performed, a kit's Name) the text is saved either way, so it gets no "Something new" entry.
  - **Item fields** (Shopping's Item, a part row's item) are a box, `.item-box`, holding the text and, at its end, what the text is: that badge never shrinks, an archived item (a kit's or a past service's part) has **Archived** in a badge of its own beside it, its icon alone where the page is under 560px, so the name keeps some room (`app.js` draws both again as the row changes, from the `stock-badge-templates` partial), the name ends in "…" before it while the field isn't focused (its hint, `data-hint`, says it whole), and the box has the field's ring and error border. A stock item's entry (an `<option>` with `data-have`… attributes) ends in its stock badge, copied from the page's `stock-badge-templates`, as tall as an entry without. Shopping's Item (`data-new-entry`) ends its list with *Something new: “…”* (accent) for text that names no item, and its box says which it will be: the item's stock badge, *New* (accent), or *2 matches* (amber) for a name several items have, each with its sentence in its hint (`data-hint`) and for screen readers (`.sr-only`) (*Not in stock: added as something new*, *2 items have this name: pick one, or it's added as something new*). Part rows pick from the `part-items` list (once per page), but a part must be an item: no "Something new", and text that names no item, several, or only another vehicle's is a row error (`lineItem`). An archived item is in the part list only for the rows that have it (`data-archived`), and isn't matched by name.
  - **Picking an item** sets the unit picker to its units (Unit boxes, under [Forms](#forms)); once the field names no item again, a unit the item chose goes back to the one before (`data-before`), and one picked by hand stays while it still applies. Saving goes by the hidden id (`shoppingItem`, `lineItem`), which the page clears as soon as the text no longer names its item, so a form opened before the item was renamed still saves that item; text alone is matched by name. Enter with nothing highlighted only closes an item field's list, since it searches as it is typed in.
* **Item lists** (the `item-picker` partial, `itemPicker`: the part rows', Shopping's Item) offer items like the stock page. **With a vehicle in scope**, only the items that fit it (`stock.Item.Fits`: tagged with it, shared, or General), headed **For KTM 390**, then **General**; other vehicles' items are neither offered nor matched by a typed name (here and on the server), so *2 matches* and *New* count only what is offered. **With none**, every item under the stock page's section headings (**Only KTM 390**, **Shared KTM 390 + KTM 1290**, **General**: `stock.Section.PickerTitle`), so two items of one name tell apart. The headings always show, also for one group. Each item carries its vehicles (`data-vehicles`) and section (`data-group`); `app.js` (`itemScope`) reads the vehicle as the list opens: the list's `data-for` where the page fixes it (a vehicle's part of the shopping list), else its form's `vehicle_id` (the Vehicle picked, or the hidden field of a form that doesn't ask). A new kit or service form starts with the one vehicle when there is only one.
  - **A part must fit the form's vehicle** (picking another puts those that don't aside, and a blue note under the rows names them: the `put-aside` partial), on the server too (`lineItem`: "“…” isn't for KTM 390: pick one from the list"). A kit is for jobs to come, so a part whose item was retagged since is flagged at its row on the kit's next save, not dropped; a service is a record of what was done, so its edit keeps the parts it has (as it keeps an archived item). Picking another vehicle on the form moves a row to the one item of its name that fits it (two bikes' *KTM Oil Filter Service Kit*), else puts the row aside (hidden, its fields disabled, so not sent: a save, even a refused one, leaves it out) and brings it back as typed when a vehicle it fits is picked again (`followVehicle`); empty rows and text that names no item stay. A duplicated kit whose vehicle is known already starts that way (`fittingRows`), its copy note naming what is left out. Back restoring another vehicle than the page came with does the same (`restored`).
  - **Shopping's "Already have it?"** (a free-text entry that names items in stock, on its Bought page and the new item's form, which carry the list's `v`) shows each item's vehicles as a stock row does (`matchRows`), and on a vehicle's part offers only the items that fit it; linking another vehicle's from there is refused. Adding it as a new item comes back to that part of the list.

### Forms

Every form is laid out the same way. [internal/web/AGENTS.md](../internal/web/AGENTS.md#rules) sums these rules up; this is the full version.

* **A page that is a form** (`form.card.page-form`: item, vehicle, kit, service, Settings) is a run of `.form-section`s. The **first has no heading**: the page's `<h1>` (Add item, Edit KTM 390, Log service) names it. **Every later section has an `<h2>`**, a short noun in sentence case (Vehicles, Stock, Purchase, SKUs, Details, Odometer, Warranty, Interval, Parts, Between full services, Parts used), never a question.
* **Spaced by what you see: 10px or 17px.** A line of text keeps about 5px above its capitals and under its letters, so a CSS gap looks 5px larger next to text, 10px between two lines. Measured from a box's edge or a line's capitals and baseline, a form has two gaps: **10px** from a thing to what belongs to it (a label to its box, a box to its error, the rows' heading to the rows, an error over the rows), **17px** to the next thing (a section's heading to what follows it, a section's note to its fields, a field to the field under it, also under its error). In CSS: a label 5px over its box and an error 5px under it (`.field`'s gap); a heading 8px over the text under it; a note 7px over text (labels, the rows' heading, an error) and 12px over a box (chips, a toggle, part rows on two lines); a field with an error pulls the next row 5px up (and a row with one the next row); the rows' heading 5px over them. Boxes keep the scale between them (8px inside a row, 12px between rows and fields). Never give a form's heading or note a margin of its own (no `mb`); a new kind of block under a heading or note gets its rule in `.form-section`.
* **Hints are of three kinds, each in one place:**
  - **A section's note** goes right under its heading, before its fields (`<p class="hint">`, one at most): for example Item's Purchase and SKUs, a kit's Interval and Between full services, Log service's Parts used. A heading with a button beside it (Parts used, Add to shopping list) is a row as tall as the heading, so the note is as far under it either way. A note may change with the form: Log service's Parts used says "Remove rows for parts you did not use, or that did not come from your stock.", and while its Schedule is Inspection, "An inspection takes no parts from the kit. Add any you used, like a top-up." (CSS swaps them).
  - **A note about one field** goes behind a "?" at its label (`tip`), a sentence with its full stop: for example Keep at least, Total price, Start from a kit, Break-in at, a kit's Kind, Shopping's Item.
  - **An example goes in the box**, as its placeholder ("e.g. 24.90"), never in the "?" or a section's note: the "?" is for what needs explaining. A label that says it all has no "?". The example follows what is picked beside it (km or mi, Counted in), and a box that takes a short form may show one after it on a computer ("e.g. 7500 or 7.5k"), never on a phone, whose number pad can't type it. Where no placeholder would show (Currency, never empty; a kit's Kind, a choice), the "?" has the examples.
  - **Under a field**, inside its `.field` at the field's 5px gap: its error (`field-err`, a part row's `err`), and nothing else. A note about a box goes behind its "?"; what an item field's text is goes at the end of its box.
* **Four fields a row, two or one, never three**, page forms and the cards' forms alike (the item page's Bought / Used / Adjust, Add to the list), so the fields sit on the same columns as the sections and rows around them. **No field stands alone in a short last row.** Of three, one takes two columns (`.span-2`): the item's Name, the vehicle's Odometer at purchase (its label and "?" outgrow one column at four a row; on the edit form it shares a row with Purchased on and First registered on), a use's Note. A long code takes two columns and starts its row (the vehicle's VIN, after Year and Plate). Five have no one layout: each form takes what reads better for its fields, the fifth across the row (`.span-all`) or two rows with a wide field in each (Log service: Workshop and Work performed half a row each, then Done on, Odometer and a wide Labour cost; an edited purchase or starting stock: Amount and Total price half a row each, then Shop, the day and a wide Note, somewhat as the item page's Bought card has them).
* **A field that decides what the rest of the form holds gets a row of its own:** Counted in (with Shown in beside it, two columns each), the vehicle's Bought (New · Used or demo: Used shows Odometer at purchase and First registered on, `.used-only`), a kit's and Log service's Vehicle (chips across the row; Log service's kits to start from right under it, a labelled row of buttons with a "?"), Log service's Schedule from a kit (Full · Halfway · Break-in · Inspection, as the kit has them), so the service's fields fill their own rows, and a kit's Between full services (Kind: None · Halfway · Inspections, with Inspection every under it while Inspections is picked, and the Halfway parts rows under it while Halfway is). Rows that come and go are stacked by `.form-rows`.
* **Repeating rows keep the form's columns** (`.row-line`: four equal ones at the `.form-grid`'s gap), so every box of a row stands under a field above it: a SKU is Code · Type · Brand · Pack size and its ×; a part is its item (three columns, its stock badge at the end of its box) · Quantity and its ×. Under four fields a row they take the form's two columns: a SKU is Code · Type and its × over Brand · Pack size, a part its item and × (the whole line) over its Quantity, as wide as the item's box. On two lines a SKU's heading names each column's two boxes (Code · Brand, Type · Pack size); a part's is left out, its item picker and unit saying what they are. A part's quantity hint is the number alone (e.g. 2; e.g. 1.5 for a liquid, e.g. 1 for a weight): the unit picker beside it says the unit. The rows end with one empty row and have no Add button: typing in its first box adds the next ([conventions.md](conventions.md#web)). The empty row's × is hidden but keeps its place, so its boxes end where the rows' above do.
* **Unit boxes** (the `unit-select` partial, every unit beside an amount) offer only the units that apply: an item's own system (ml, L or fl oz, qt, gal; g, kg or oz, lb), both systems, with a hairline between them, only where the form decides which (the item form's Volume or Weight, and Shopping's Item for something new, which starts at pcs). With one unit to offer (pieces), or none yet (a part row before its item, a muted *unit*), the box is locked (`lockUnits`): no chevron, out of the tab order, nothing opens it, but not disabled, so it is still posted (SKU rows post their packs and units as lists that must line up). A new SKU row's pack unit is the one above it, the first In stock's. A unit typed after a number (`5 qt`, `5qt`) moves to its box as you leave the amount (`followTypedUnit`): `5` with qt picked, so the box always shows what saving reads, also when another unit is picked after. One it doesn't offer stays typed, for saving to refuse, or until it is offered (`500 ml` typed before a part's item, `5 L` before Counted in).
  - **A unit never changes under a typed number.** Picking the other system in one box moves only the empty boxes; a part row moved to an item of the other system keeps a unit that was picked, typed, set before or sent back by the server (posted, but hidden from the list), and saving refuses it at its row. Only a default nobody chose follows the item (Shopping's first unit, a part row's *unit*: `2` then an oil reads 2 L). Changing Counted in keeps the system (fl oz becomes oz).
  - **Shown in** (`items.shown_in`, the item form's select beside Counted in) is Auto (NULL) or one of In stock's system's units, its "?" giving examples; hidden for pieces (it still posts Auto). A new item's follows In stock's unit as it is picked or typed (`syncShown`, `data-follow`: a US unit kept, a metric one Auto, `stock.DefaultShown`) until picked by hand; on an edit form only Shown in changes it. An edit form's In stock opens on it when the amount fits two decimals of it, else on the base unit; a part row picking an item selects it (`data-shown`), with a hint in it (*e.g. 500* beside ml, *e.g. 1.5* beside L). A SKU's pack is the exception: it reads, and its box opens, in the unit it was typed in (`item_skus.pack_unit`), as the label on the bottle does.
* **Notes is the last section**, on its own and without a heading: its label says it.
* **The record's own fields come first** (what it is and what it's called), and a new form has the focus on the first field to type in.
* **Dates say what happened on them**: Bought on, Used on, Adjusted on, Started on (starting stock), Done on, Purchased on, First registered on, Warranty ends on.
* **A form of one section** (editing a stock change, Bought, the item page's Bought / Used / Adjust, Add to the list) has no section headings: `.form card-body`.
* **A sub-line under a form's title says what saving does** (Log service: the parts are taken from stock), never what the record is.
* **Checked by the e2e tests**, in every e2e project and at 1100px and 900px (the two columns in between): "every form follows the Forms rules" (sections and headings, hints, Notes last, date labels, four, two or one columns, no field alone on a row), "a form's rows keep its columns" (every field, row box and row heading on the rows' columns) and "a form's gaps are 10px or 17px as you see them" (every heading, note, label, error and row, with errors too). A new form's page goes in their lists of pages.

---

## 7. Page Headers

Every page starts with the same header: the heading and the record's buttons on one row, and one line under it that runs the full width, under the buttons too.

**`layout.html` writes the header; a page only fills it in.** A page template defines up to four blocks next to `content`, and `render` (`renderHead` in `render.go`) renders each one and trims it. A block that is missing or renders nothing leaves no element behind:

```html
{{define "head-title"}}…{{end}}                        <!-- required: the <h1>'s text -->
{{define "head-line"}}                                  <!-- optional: the line under it -->
  {{template "archived-date-badge" …}}                  <!-- 1. Archived, when it is -->
  {{template "chip-link" …}}                            <!-- 2. vehicle chips -->
  <a class="badge badge-muted" …>…</a>                  <!-- 3. kit, item or category, then states -->
  <span>One sentence.</span>                            <!-- 4. text, if any, always in a <span> -->
{{end}}
{{define "head-actions"}}…{{end}}                      <!-- optional: the page's buttons (Header buttons, below) -->
{{define "head-lead"}}<span class="avatar" …>{{end}}   <!-- optional: the vehicle page's tile -->
```

The layout turns them into `<div class="page-head" id="page-head">`, holding the lead, `<h1>`, `<div class="sub">` (the line) and `<div class="actions">`, all of them items of one grid. A page never writes this markup itself: `TestPageHeads` fails on a page without `head-title`, or on one with its own `<h1>`, `page-head` or `sub` class. The line is a flex row with no margin of its own (never a `<p>`, whose margin would add to the 18px), so a sentence alone sits exactly where chips would.

* **Heading row**: `.page-head` is a grid. Its first row is at least a button tall (36px) with the heading centred in it, so the heading sits in the same place with or without buttons.
* **The line**: at most one line under the heading, 4px below the heading row, spanning the full width. In order: the **Archived** badge first when the record is archived, then **chips**, then the other **badges** (the kit, item or category the record belongs to, then its states), then **text** in a `<span>`. Text never comes before a chip or badge.
* **Under the header**: 18px to whatever comes next, on every page.
* **The heading names the record or the action** and nothing else: no vehicle names after a ` · `. A vehicle that can't change on the page (a kit's service, an edit) is a chip on the line; when a field on the page still chooses it, it isn't shown. On a form's line, chips and badges are plain labels.
* **No back buttons.** The page's name comes first: nothing comes before it but the vehicle page's tile, and beside it only the page's own buttons. Up is there twice already: the nav's highlighted item (an item's page lights Stock, a service's and a kit's Services, a vehicle's Garage) and the line's chips (a service's vehicle and kit, a kit's vehicle). Back is the browser's, which also keeps the list's filters and place. `TestHeadActions` fails on a ghost or ‹ button in `head-actions`.
* **A long heading wraps** (`overflow-wrap: break-word`) instead of running under the buttons; the buttons give way first (below), so it wraps only when it needs more than half the row.
* **Narrow content** (under 680px of main column): the heading, the line, then, 12px below, the buttons as one row of equal cells (each button filling its cell, every cell starting at a button's padding so a form's cell is as wide as a link's), ⋯ at its end, a button square. What doesn't fit goes into ⋯, never onto a second row. Only Settings' **Reset all**, which comes and goes as a box is changed, stands beside the heading there too, so nothing under it moves.
* **Vehicle page**: the kind icon in a 64px tile of the vehicle's colour, left of the heading and the line and spanning both; 52px under 680px.
* The e2e test "every page header has the same spacing" checks all of this on every page: one header, from the layout; the heading's place; the line 4px under it, in order, text in spans; 18px under the header; the narrow column's buttons 12px under the line; one row of buttons, none squeezed under its padding; ⋯ exactly when its menu holds something, holding only marked buttons.

### Header buttons

The header holds what you do to or from the page's subject, and nothing that acts on one card or list of it (that goes in the card's foot or the list's heading, small: Services' **Add kit**, Shopping's **Copy as text**, the stock's **Copy as text** and **CSV**). A page that is one table may keep its export in the header (Activity's **CSV**). With nothing to export, each stays in its place, faded (`disabled`, as an item's − is with nothing in stock), never hidden.

* **At most one main button** (`btn-primary`, tinted): the page's most common action (**Add item**, **Log service**, **Add vehicle**); **Restore** takes its place on an archived record.
* **In this order, left to right:** Edit, Duplicate, the other actions, the main button, then Archive or Delete (Restore when archived). A button alone (Stock's Add item, Activity's CSV, Trash's Empty trash, a stock change's Delete) needs no order.
* **⋯ when they don't fit.** The buttons stay on one line. Every button except the main one, a lone button, and one that opens a dialog (Empty trash) carries `data-more`, the order it gives way in: **1** Archive or Delete, **2** Duplicate, **3** Edit, **4** the other actions (Log service beside Add item, Add kit beside Log service). While they don't fit, `app.js` (`fitHead`) moves them, lowest first, into the ⋯ menu at the row's end, and back once there is room (a `ResizeObserver` on the header, set up again on `htmx:after:process` when a swap replaces it; a resize by a scrollbar's width right after a fit, the page's scrollbar coming and going because of it, is ignored). Beside the heading they don't fit when the heading would get less than it needs on one line, up to half the room from it to the header's end; in a narrow column, when a button's icon and text no longer fit in its cell with its own padding (14px a side) around them. ⋯ (**More actions**, its name a hint) shows only with something in its menu.
* **The menu** is a popover anchored under ⋯, ending at its right edge (above it when there's no room under it between the bars, starting at its left edge when there's no room to its left, and in a window too short for either, under it and scrolling), with the `--border` hairline and no shadow, fading in. It holds the buttons themselves, in their order, as rows: no edge of their own, the hover grey, Delete in red with a hairline above it. The buttons show no hints in it: one would lie over the button below. Tab goes through it; a tap outside or Esc closes it; opened from the keyboard, it takes the focus on its first button. The layout adds ⋯ and its menu only to a header with a `data-more` button (`PageHead.More`).
* `TestHeadActions` checks every page's `head-actions`: no back button, and `data-more` on every button that should have one; `TestHeadMore` checks the rendered pages (⋯ only where something can go into it, one main button, Archive, Delete or Restore last).

---

## 8. Cards, Heading Bars and Footers

* **Heading bars** (`.card-head`, `.section-head`) are 45px whatever they hold: a 20px line or a 24px chip in 10px padding, and the rule under it; a badge (the item page's **On shopping list**) hangs into the padding. Only a head whose links wrap under the title on a narrow card grows. What leads on ends in the chevron, never a → drawn as text (**All services ›**, a kit's row, a mark's **Open service ›**, **Older ›**; back is **‹**), in the colour of the words it belongs to, also on hover. A heading bar holds text, counts and links, never a button or a switch (30px would make it 51px): those go in the card's foot, or in a results heading (`.results-head`) over it. Their headings are `display: flex; align-items: center; gap: 8px`, so icons, text, chips and counts share one centre line; the icon is muted.
* **A stock section's heading is washed in its vehicle's colour** (`--chip` on the section, from the "stock-section" partial); a shared section in the accent, General in grey.
* **Vehicle cards** (`/garage`, `.vehicle-card`) are quiet at rest like every card: the vehicle's colour only in its kind icon's 40px tile and a 20% tint in the line above the foot. The name and its make, model and year sit beside the tile, the odometer on the right, the item and kit counts under the name, and the next service (or the archived badge) in a `.card-foot`: its state's badge, the kit and how far off it is ("OVERDUE Coolant · by 33 days"; the kit's name is cut with "…", and on the narrowest phones so is how far off, never which service it is), no circle. Under the cursor the card lights up in its colour: a soft glow follows the pointer (8% of the colour in light, 12% in dark), the edge lights near it (75% at its brightest), the foot's line takes 70% and a › in the vehicle's colour slides into the foot (not on a card under 340px, where the foot's words need its place). `app.js` sets the pointer's place (`--x`/`--y`); on a phone a tap lights the card under the finger. It is all paint and `translate`, so no box leaves its whole pixels.
* **Delimiters**: a title and its count or secondary info are separated by ` · ` (`Stock for Kestrel · 0 items`).
* **Meta in a heading bar** (`.card-head .meta`): inline-flex, `gap: 6px`, muted, `--text-sm`. **A card that is a list says how many are in it** ("3 kits", "28 suggestions"), before a link of its own ("3 kits · 1 archived kit ›"); archived kits listed with the others are counted apart ("6 kits · 1 archived", `kitCount`), as a vehicle's card leaves them out; and nothing when it is empty (its text says so); one on the dashboard links to its whole list instead (**All low stock ›**), never both.
* **A results heading** (`.results-head`, over the cards it is about) is an `<h2>` like any other: an icon, what the list holds, and its count muted after a dot. Stock's names its vehicles (**All stock**, **General stock**, **Stock for KTM 390**, **Stock for 3 vehicles** · 19 items, or · 3 items match; the archived ones are counted plainly too, `stockFilter.Searched`), with **Clear filters** beside it, after a dot of its own (gone when the link has a line to itself); a kit's is **History** · 4 events. The sections under it are `<h3>`s.
* **An empty list**, a page's or a card's, is always the `empty` partial, on a new page too (`TestEmptyLists`), never a line of its own: in the middle of its card the list's own icon, a short title (what there is none of), what will show up here or what to do, and its button; for what is archived the title alone, or why. Kits have one for every page (`empty-kits`). While it shows, the card has no foot repeating its button. Under a card's heading (`"Sub" true`) it has 24px above and below, 36px as a page's only content. The text is about 520px wide at most, its lines even (`text-wrap: balance`), never across a whole wide card with one word left over. Its button, or two, stand 12px under it (`.empty-actions`), on whole pixels.
* **Previous owners** (the "services-card" partial, with `Book`): the services from before a vehicle was bought (the service book) are a card of their own, headed by the book icon and **Previous owners**, right under Service history in its column (Services wraps the two in a `.stack`), shown only when there are any. It is the same card as Service history: its own count, its own pager on Services (`book_page`), and its own **Labour in total**, so Service history's total is the user's own. Services for every vehicle leaves the book out, so has none.
* **Visits** (the "visit-list" partial, `stock.Visit`): Service history and Previous owners, on Services, list a vehicle's services on one day at one workshop (no workshop, your own work, is one of its own) as one row, a native `<details>` closed at first and not remembered. Its summary is a list row like a service's: the services' titles as its title (on one line, cut with …, as a single service's is), then the day, the visit's highest reading, the workshop, the labour in total and how many ("2 services") as its meta, which wraps in a narrow column so all of it shows. Hovered, it lights and its title turns purple, as a single service's row does. It looks as a kit's row does: the vehicle's chip beside the title (a single service's too; the title is cut before the chip is), and at the row's end a chevron, in the title's colour on hover: down while closed, up once open. It is never the ›, which leads to another page. A single service's row has none: only what opens to more here has it. The whole summary is the toggle and links nowhere. Open, its services follow in the order they were logged, a line each on a tree under the visit's title (a rail in `--border` with a rounded branch to each, the last turning into it, meeting the line's middle): the title, then only what is its own after a " · " (*Oil and filter change · 1 part · 80.00 EUR labour*), on the left like every row's facts. A visit of one service is that service's plain row. Pages count visits, so none is split; the card's count stays in services. The kit page lists one kit's services, which it keeps as plain rows.
* **Card footer (`.card-foot`)**, 47px with its rule (8px around a 30px button): a total that sums the card's list (Service history's "Labour in total") goes here, not in the header, the label on the left and the amount on the right; with pages, Newer / Older take the left and the total the right.
* **A card's actions are in its footer** (`.card-foot.card-actions`), under what they act on, from the left like the pager: Services' **Add kit** (its header has it too, as a long history pushes the card down), Shopping's **Copy as text** under On the list and **Add all**, a kit parts card's **Add to shopping list** (gone once everything missing is listed, as each part's row says so; the kit page's top card has the next service's beside "2 parts missing", then **On shopping list**). The heading names the card (title, a count, a link such as **All services ›**, **Reset order**) and holds nothing you do there; a state of the record (the item page's **On shopping list**) may stay in it. Printed pages leave the footer out.

---

## 9. Links

Links say they are links without the browser's default blue. Six tiers:

| Link Tier | Default Styling | Hover Styling | When to Use |
|---|---|---|---|
| **SKU / Part Numbers (`.sku-link`)** | `text-decoration: underline dotted; text-underline-offset: 3px;`, in the mono font ([Type](#3-type)) | `color: var(--accent-strong); text-decoration-style: solid;` | **Exclusively** for part numbers and SKUs. Signals an external part number lookup. |
| **Data Links (`.schedule a`)** | bold, underlined (40% of the text colour), offset 3px | `color: var(--accent-strong);` | Clickable values in a kit's Schedule ("Last done"). |
| **Inline Paragraph Links** | underlined (40% of the text colour), offset 3px | `color: var(--accent-strong);` and a full underline | Links in body text, empty states and hints. |
| **Contextual & Content Links** | `color: inherit; font-weight: 600;` | `color: var(--accent-strong);` | Titles in lists (`.list .title`), table items (`.table a`), card links (`.more`, muted). Row context already says they are clickable. |
| **Reset & Filter Actions** | muted, bold | `color: var(--accent-strong);` | `✕ Reset order` (icon on the left when right-aligned), `Clear filters ✕` (`.reset-link`, `.sort-reset`). |
| **Metadata Actions** | muted, bold | `color: var(--accent-strong);` | `+N more` SKUs (`.sku-more`). |

> [!NOTE]
> The global rule is `a { color: inherit; text-decoration: none; }`. Running text (`p`, `.hint`, `.card-body`, `.welcome`, `.empty`) underlines its links that have no class; component links (`.btn`, `.chip`, `.badge`, `.tile`, `.vehicle-card`, `.kit-row`) control their own states and never inherit an underline or hover colour. A vehicle title in a list (`.list .title.vehicle-title`) takes its vehicle's colour on hover, matching its icon.
> **Rows, one hover everywhere.** Every row lights under the pointer (`--surface-2` half mixed into `--surface`, fading in .15s): stock rows, table rows, kit rows, a visit's summary and every `.list` row that runs edge to edge in its card (a red card's in its red). A row with one destination is wholly its link and turns its title `--accent-strong` anywhere on it: a kit row (an `<a>`), a visit's summary (its toggle), and a `.list` row whose title is a link, whose link stretches over the row (`a.title::after`, still the one link: the keyboard, middle-click and a new tab work) with what else in it can be clicked or shows a hint (Bought, ×, **Stock ›**, a badge, Warranty lost's "Done at …") above it. A row that leads to several places (a table's: the item, the service, ✎) only lights, and each link turns purple on its own, as a stock row's name does beside its − and +. A row with no link (Trash, a free-text shopping list entry) only lights.

---

## 10. Chips vs. Badges

Chips and badges do different jobs, but stand side by side as one set: both **24px** tall, in the same capitals at the same size, on one baseline. The chip's shape and its dot say it is a vehicle, so a red one never reads as a state beside **Out of stock**.

### Vehicle Chips (`.chip`, `a.chip`)
* **Purpose**: names a vehicle or a set of vehicles.
* **Shape**: a key tag: a point at the front (`corner-shape: bevel`, half the height up and down), the badge's corners at the end, a 20% fill of the vehicle's colour, text 50% of the colour into the text colour.
* **Dot**: an 8px `.dot` in the vehicle's colour, the tag's hole.
* **No outline**, so a tag never looks picked. A full line in a vehicle's colour belongs to what you pick or work on: the Working on bar, the lit row under Work on, a chip you picked (or point at); dashed, it is the offer to work on it.
* **Typography**: the badge's: capitals (`text-transform: uppercase`), weight 650, tracked out `.04em`. The HTML has the name as typed, and so does every place that isn't such a chip (titles, the bar, the sidebar, the chips you pick).
* **Two tokens for one colour**: `--chip` is the colour as picked (`chipStyle`), for a wash under text; `--chip-ink` is for what must be seen on a card or the page: the chip's fill, the dot, icon, borders, coloured text, the History graph's marks and the bar's ×. It is the picked colour too, except one too close to the page: in light, one lighter than 80% (oklch) gets darker the lighter it is (white becomes a 72% grey); in dark, none is darker than 55%. So a white or a black vehicle doesn't disappear.
* **Size**: 24px (`--text-xs`, an 18px line in 3px padding).
* **Hover (as a link)**: the fill deepens, to 32%. **No underline.**
* **Chips you pick** (`.chip-toggle`: the filter bars, the item form's Vehicles, a kit's and a service's Vehicle) are 30px, `--text-sm`, the name as typed, with a 10px radius and a border like the other toggles; picked, they take the vehicle's colour. A kit or service form's Vehicle is one pick (radios, the `vehicle-pick` partial, a `fieldset` with its legend). A filter's picked chip is taken off by a second click, a link's too (`VehicleChip`, `KindChip`, …).
* **In the sidebar** (and the More sheet), **Work on** and **Stock by vehicle** are a list like the nav above them: 36px rows, the vehicle's dot where the nav has its icon, the name where its labels start; the one worked on is lit in its colour.
* **Placement in rows**: in compound rows (`.kit-row`), the chip sits on the title line (`.title-row`), leaving the meta line plain; inside a vehicle's scope (below) it is left out.
* **Vehicle entity titles**: where the vehicle itself is the record (the `/garage` cards, the dashboard's Garage card), it is a title with its kind icon in its colour (`.vehicle-title`; on a `/garage` card the icon sits in a tile of its colour beside `.name`), not a chip.

#### Scope: say the vehicle once
A page about one vehicle names it once, at the top. Its rows and headings show a chip only for a *different* vehicle ("Shared with KTM 1290"). A list that mixes vehicles keeps every chip: there it tells the rows apart.

| Page | Names the vehicle by | Leaves out its chip on |
|---|---|---|
| A vehicle's page | its header (tile and heading) | everything under it |
| A kit's page | the header `chip-link` | service rows |
| `/services?v=ID` | the title ("KTM 390 services") and the active filter chip* | service rows, kit rows |
| `/stock?v=ID` (exactly one vehicle) | the title ("KTM 390 stock", or "KTM 390 archived items") and the active filter chip* | section headings, and list rows that fit only that vehicle |
| `/?v=ID` (the dashboard while working on it) | the Working on bar | Upcoming service's kit rows |
| `/shopping?v=ID` | the title ("KTM 390 shopping") and the active filter chip* | every row's chips, not even a shared entry's other vehicles |
| An item fitting one vehicle | the header chip | the rows of that vehicle's kits |

\* While it is the vehicle worked on, the Working on bar names it instead: the title stays plain and the chips are hidden (§12).

A stock row (`item-row`), the one row with several vehicles, leaves out its chips only when it fits the scope vehicle alone; otherwise it shows all of them, so a shared item never reads as one of the others' alone.

The partials take the scope as `"Here"` (a vehicle id, 0 for none): `stock-section`, `service-list` (and `service-row`), `services-card` (and `visit-list`), and `item-row` (`rowFor`, kept across a quick +/- by a hidden `here` input). `kit-row` takes `kitView.HideVehicle` (`scopeKits`).

**With one active vehicle**, there is nothing to work on (no Work on list, no bar), and that vehicle is the scope of every page (`soleVehicle`): rows leave out its chip everywhere (services, the dashboard's kits, an item's kits, and stock list rows that fit only it). Headers, section headings, filters and forms keep it, and a row of an archived vehicle or of General keeps its chip.

Stock section headings (`stock-section`) say which vehicles the items fit, with an icon and a word up front: `warehouse` **Only** + chip, `tag` **Shared** + chips, `toolbox` **General** (not tied to a vehicle; the box, `package`, is the stock's and an item's). Inside a scope they read `warehouse` **Only this vehicle** and `tag` **Shared with** + the other vehicles' chips.

### Status & State Badges (`.badge`, `a.badge`)
* **Purpose**: states, statuses, quantities, kit tags and categories (`ARCHIVED`, `OVERDUE`, `ON SHOPPING LIST`, `OUT OF STOCK`, `525 ML IN STOCK`).
* **A name longer than its row** (up to 80 letters) wraps inside its chip or badge, in a list's, a kit's or a stock row, on a page header's line and in a filter; it never runs out of the card or makes the page scroll. Anything shorter stays on one line, 24px high.
* **Category badge**: item categories are `.badge.badge-muted` with the tag icon. On an item page they sit after the vehicle chips on the header's line, as a plain label; on a stock row they link to the stock filtered by that category.
* **Shape**: 6px radius, a soft fill of its state's colour (`--ok-soft`, `--warn-soft`, …), that colour (`--ok`, `--warn`, …) for its text.
* **Typography**: capitals (`text-transform: uppercase`), `--text-xs`, weight 650, tracked out `.04em`; a 12px icon.
* **Size**: 24px (an 18px line in 3px padding).
* **Hover (as a link)**: the fill deepens (`.badge-muted:hover`), or turns into the accent (`.badge-accent:hover`). **Never an underline.**
* **A status that belongs to a button is part of it**, never a badge beside it. Log service's "Start from a kit" buttons (`.kit-start`) end in the kit's due badge, flush to the button's border behind a 1px divider, with `Due.Summary` as the button's hint (`about`). Its text stands on the name's baseline, not centred. Every kit with a schedule ends in its status, On track too; a kit without a schedule is just its name.

### The stock badge

How much of an item there is, wherever it shows, is one badge: `{{template "stock-badge" (stockBadge item withQty)}}` (`internal/web/stockbadge.go`). It is never written by hand. Its level comes from `stock.Item.LevelFor(need)`, checked in this order:

| Level | When | State only (`withQty` false) | With quantity (`withQty` true) |
|---|---|---|---|
| `out` | nothing left, whatever is asked | `badge-danger` **Out of stock** | the same |
| `short` | a service's parts ask for more than there is (Log/Edit service only) | not used | `badge-danger`, triangle icon, **525 ml in stock**, hint "Need 1.7 L" |
| `low` | below the item's minimum | `badge-warn`, triangle icon, **Low · min 2 pcs** | `badge-warn`, triangle icon, **1 pcs in stock**, hint "Below the minimum of 2 pcs" |
| `ok` | everything else | no badge | `badge-muted` **6 pcs in stock** |

* **State only** where the page shows the quantity already (stock rows, `item-row`, and the item page header); **with quantity** where the badge is the only place it shows (an edit of a stock change, the kit and service part rows, the shopping list's suggestions and its "Already have it?" matches).
* **Part rows** (`line-row`): on the service form (`#part-lines[data-stock-need]`) the rows of one item are compared, together, with what is in stock, so a row that saving would refuse is red before Save. The kit form shows out, low or ok only. A refused save marks the short rows (`has-error`) without repeating the badge as an error. `app.js` keeps each row's badge up to date, copying it from the page's `{{template "stock-badge-templates"}}`, so the markup and icons live only in the Go template.
* Every stock badge carries `data-stock-level`, for tests and scripts. It is a plain label, never a link.

### The warranty badge

Where a vehicle's warranty stands is one badge, `{{template "warranty-badge" (vehicle.Warranty today)}}` (`stock.WarrantyOf`), never written by hand: `badge-ok` shield-check **Under warranty**, `badge-warn` shield-alert **Warranty ends soon** (its last 30 days or 1 000 km, 600 mi for a vehicle in mi, by default: Settings' Ends soon), `badge-danger` shield-x **Warranty lost** (a kit it asks for missed a service, [kit-schedules.md](kit-schedules.md)), `badge-muted` shield **Warranty ended**, nothing without one. It is a plain label, never a link.

* **The vehicle page**: on the header's line, before the make and model (badges, then text); the kind isn't written there, the tile's icon shows it. An archived vehicle shows its Archived badge instead. The [top card](#a-vehicles-page) says *Warranty ends* (*Warranty ended* once it has) with the date and reading, and under it what is left (`Warranty.Left`), or **Lost** in `--danger` while it is lost (the date alone would read as covered). An archived vehicle's services aren't judged, so there it says "Not checked while archived" (muted) while the warranty would still run and a kit is required by it.
* **The Warranty lost card** (`.card-danger`): right under the vehicle page's top card while the warranty is lost, the whole card red like the dashboard's `.danger` tile (`--danger-soft`, its heading and icon in `--danger`, its rules a red line, its rows lighting in its red). One `.list` row per service missed, the first to lose it first: the kit and kind as the title (linked to the kit), "Was due by" the limits it missed (never the grace: [kit-schedules.md](kit-schedules.md#the-warranty)), then what happened (done at … on …, linked to the service, or "Not logged"). Its `.card-foot` says how a miss comes off the list. It is the one card that is red: something you lose, not a reminder.
* **The vehicle's card** (`/garage`): a stat like its items and kits, the badge's icon and words in the stats' grey (`warranty-text`); **the dashboard's Garage card**: the badge's words at the end of the vehicle's grey line ("13 items · 27 102 km · Warranty ended"). Both in all four states.
* **A kit's Schedule**: a line at its foot, *Required by the warranty* and *the warranty ends* with the date and reading while it runs and the kit has an interval, the badge too when it ends soon.

### When a chip or badge is a link

A chip or badge is a link only when it takes you somewhere you would go next from it, so the same thing does the same everywhere:

| It | Links to | Where |
|---|---|---|
| **Goes up** to the record the page belongs to | that record | A service's header: its vehicle (`chip-link`) and its kit. A kit's header: its vehicle. |
| **Filters the stock** from a stock row (`item-row`) | `/stock?v=ID` (General: `/stock?general=1`), `/stock?cat=…` | The row's vehicle chips (`vehicle-chips` with `"Link" true`) and its category badge. |
| **Is a filter** | the filtered list | The filter bars (`chip-toggle`), and the sidebar's "Stock by vehicle" while there is one vehicle. |
| **Switches what you work on** | `POST /working-on`, then back to the page | The sidebar's Work on rows (on a phone, in the More sheet): `button.chip` with `aria-pressed`, in a form of their own, never on a record's form. (A vehicle's own page also offers it in the bar's place: a bar, not a chip; see §12.) |

Everything else is a plain label (`{{template "chip" …}}`, `<span class="badge">`):

* Tags that only describe the record in its own header: an item's vehicles and category.
* Chips and badges in list rows other than stock rows: kit rows, service lists, an item's "Service kits" card, the shopping list's entries and suggestions. A row that is a link itself (`.kit-row`, `.vehicle-card`) can't hold another link; the others match it.
* Status and state badges (due, stock, expiry, archived). The exception is **On shopping list**, on the item page and on a kit's page, which links to `/shopping` (a plain label while a vehicle is worked on and the entry is on another vehicle's part of the list).
* Anything on a form. A link there would leave what was typed; Cancel goes back: to the page that opened the form for something new, a stock change's form or Settings (`formBack`, kept through an error, Save & add another, Start from a kit, Work on, Reload and Save settings; from another of these it goes to the list, the item or the dashboard instead, as two could lead to each other for ever), to the record from any other edit.

Only links that leave the app open a new tab (`target="_blank" rel="noopener noreferrer"`): SKU searches; and a form's hint whose point is to keep the form (the kit form's "add the item"). A chip or badge never does. The item's photo opens larger in a modal `<dialog>` on the page (`.lightbox`, `command="show-modal"`; Close, Esc, Back or a tap outside closes it), never in a tab; its Close is a `.close-btn` in the corner on a small frosted disc: a grey ×, red on hover, the disc as it is (the scanner's too).

---

## 11. Tables

* **Rows are centred vertically** (`vertical-align: middle`).
* **Columns**: each takes what it needs and they stand 20px apart; **what a wide card has to spare is shared out between all of them, never given to one**, or the others huddle at the far right of a big screen. That holds for every table, a new one too (e2e "a table's columns stand 20px apart, a wide card's spare width shared between them"): one that is a grid has `justify-content: space-between` over columns no wider than what is in them (`.changes`, `.skus`); in a kit's parts, with a bar under each name to fill its column, the three figures' columns grow with the card instead, all alike, from about 750px (`.kit-lines`). Activity is a grid (`.changes`, its rows subgrids), which a table's own columns can't match: an item's name is on one line up to 360px, a type (a service's title, a supplier) up to 240px and a note up to about a quarter of the table, and all three wrap before the table would scroll. As its spare width is between the cells, a row's line is the row's, not the cells'. An item's SKUs are a grid too (`.skus`), so a part number stays on one line while its card has the room. On paper both are plain tables, so their headings repeat on every sheet, and no table's row is cut between two. Cells have 10px on each side, the first and last cell the card's `--inset`, so the first column lines up with the card's heading. Headers are `--text-xs` capitals on the card's surface, a `--border` hairline under them.
* **Narrow cards**: below 660px of card, Activity's table keeps 640px and scrolls inside its card; Spending's four short columns fit a phone. There a type is on one line up to 130px, so a long one wraps and leaves the note its room. A kit's parts have four short columns and fit a phone too, scrolling only where three amounts in the thousands meet the narrowest (10px between columns under 440px, and no arrows on the columns not sorted by under 384px). On a phone under 412px every table's text goes down to .75rem, the Schedule's too, never one table's alone. The page itself never scrolls sideways.
* **What scrolls sideways** (`.scroll-x`: Activity's table, a kit's parts and Schedule, its graph, and anything new that can be wider than its card; an item's SKUs and a service's parts always fit) does it one way: a thin bar on the card's bottom edge, with what is around the content padded inside the scroller, never outside it; and 36px of fade at each edge that has more past it, never over the bar. What stays in view beside it (the graph's readings) is `position: sticky`, with its width in `--edge`, where the fade starts.
* **A kit's parts** (`kit-parts-table`): under the item's name a `<meter>` (as wide as its column in every row, so the bars line up and their fill can be compared) shows what is in stock against what the kit needs (6px, green, red when short; `aria-hidden`, as the row's figures say it), and the Missing column says how much is missing, in red, or "—". There is no icon for it: the bar and the figure say it already. What neither says is a badge beside the name: **On shopping list** (missing, and the list asks for at least that much: `stock.KitLine.Listed`; it opens the list) or **Archived**.
* **An × only removes, closes or clears**: Remove, Close, Clear filters, Reset order. Never a sign for "missing" or "wrong", as beside words it looks like a button, and never for a delete, which has the bin (`trash-2`), Delete permanently in the trash too.
* **Say a thing once.** A state and the button for it stand side by side without the same words: "2 parts missing" and **Add to shopping list**, not "Add 2 missing".

### Kits

What a kit's page and its row in a list answer, in this order: what is next, how far off it is, whether it is overdue. The words and figures come from `internal/stock` (`progress.go`, `history.go`), so every place says the same.

* **The circle** (the "ring" partial, `ring.go`) is how much of the interval is used, by the limit the sentence is about (below), so the big one always equals one of the two small ones: empty after a service, green up to 100%, amber while it is due soon. Its figure is in it. **Overdue it is all red**: the ring as thick as ever, in about half its red (55% of `--danger`: in full red a list of overdue kits shouts from every row, and much paler, one alone is quieter than a kit due soon), soft red inside (`--danger-soft`, as the Expiring tile and the Warranty lost card), and an exclamation mark in `--danger` in place of the figure, the same at 101% and at 300%: nothing is left to measure, only something to do now, and the words beside it say by how much. Red over the green looked fine at a glance when a service had only just become overdue, and the fill and the mark tell it from a green one without its colour too. A kit without an interval has a dashed circle and "–", an archived one (or one of an archived vehicle) the archive icon. 100% shows only on the limit itself: rounded down before it, up after it. Its `aria-label` says it ("61% of the interval used", "Overdue").
* **The sentence** (`Due.Sentence`) is in the hero size on the kit's page (as the circle's percentage), and ordinary text in a list, red when overdue: "Halfway in 2 000 km", "Full overdue by 33 days", "Due in 5 months" on a kit with one kind of service; the limit it is about (`Due.Lead`) is the one that makes it overdue or due soon (400 km left at 80%, gone in a day or two, not the 36 days left at 90%), else the one further along. A time is said as you would say it (`FormatSpan`: days under two months, then months, then years), beside its date. Whole years are always years ("1 year"), other times months up to the “Months” up to setting ("18 months"), longer ones years ("2.5 years"); a kit's own interval reads the same but is never rounded (`FormatMonths`: 25 months stay months). Forms take and show months.
* **A kit in a list** (`kit-row`: the dashboard, Services, an item's kits): the 60px circle, the name (muted) with its vehicle chip, the sentence, then when it is due ("19 900 km or 14 May 2027", "was due at 19 900 km"). Its parts are named only when some are missing (`kit-missing`: "· 2 parts missing", in red, no icon). It ends in a › in the colour of its name, also on hover, always there, as a kit of another vehicle than the one worked on has none: it isn't a link. A list goes by state (overdue, due soon, on track, no interval), then the most used up first. A kit without an interval, an archived one and one of an archived vehicle say only when it was last done (or "Not done yet"; "Never done" for the archived).
* **The top of a kit's page** (`.kit-hero`): the big circle, the sentence, a 60px circle for each of the two limits in its own colour with its target and what is left (with one limit an icon as tall as those two lines, 40px, its lines thinner to match the letters, as the big circle is it), and the next service's parts (`.kit-state`: the Parts card's icon in the colour of the answer, with the words): "Parts ready", "2 parts missing" in red with **Add to shopping list** (**On shopping list** once all of it is), "No parts needed" for an inspection, "Only archived parts" when it has no others, or "No parts yet". A kit without an interval says "Whenever it needs it", then "Last done 3 Oct 2026" and its reading, or "Not done yet"; one whose break-in was missed adds that the full service takes its place. The page header has no badge for any of it. The kit's notes are at its right behind a line, in lines of 720px at most (the circle stays at the top beside long ones), and with under 1060px beside the menu, and on paper, under everything, below a line. No top card once the kit or its vehicle is archived; its notes are then at the foot of the Schedule.
* **Schedule** (`.schedule`): how many the kit has ("3 schedules", none without an interval) in its heading bar, and a row for each kind of service (its column headed **Type**) with its mark, how often ("1 year", as the form's inspection chips say it; a full service that takes turns with a halfway one, the longest that can take: "2 years" on a 12-month kit without a warranty), when last done and when due, the time over the distance; the next one's row is tinted in its state's colour when there are several. A kind whose turn isn't known has "—" under Due; a break-in not done in time says "Missed" (a full service done in its time is it, as for the warranty); a kind the kit no longer has keeps its row while the kit's latest service is one. Under Inspection is how many come between two full ones ("2 between fulls"). One never done says "Not done yet" ("Never done" once archived), as the top card and the lists do. The warranty is a line at the foot.
* **History** (the "history-card" partial; the clock with the arrow, `history`, while **Activity**, stock changes on their page, the dashboard and an item's own card, is the pulse line, `activity`): under a results heading with how much has happened ("History · 4 events", the purchase and the services), the kit's services on a line, from the day the vehicle was bought (or the first service in its book) to today and the next one. Each kind has a mark, a shape and a colour together: a circle for Full, half filled for Halfway, a diamond for Break-in, a filled square for Inspection; the vehicle's own are in its colour, a key for **Bought**, its kind's icon for **Now** (the archive box once it is archived); a previous owner's services have their mark, day and reading at half strength; the next one is pale and dashed, where the first of its limits falls, named by it or by the only one due soon (once overdue, where it was due, before Now). The line is grey up to the last service, then in the colour of the state (overdue, green to where it was due and red from there).
  * **The line is one everywhere**: 4px in `--surface-3`, the state's part as thick, on the timeline and by distance; an item's Prices has it in `--accent-line`.
  * **The line runs into its marks** in both views, with no gap cut round one, and the timeline has as much room over its names as under them.
  * **Timeline or Distance** (`.segmented.view-switch`, in the results heading, as Stock's Grouped and List: a heading bar holds no buttons): a straight line with every mark named, over and under it in turns, or the readings as the height, with only Now and the next one named and a legend for the rest. The choice is this device's (the `history_view` cookie, `POST /history-view`), like Appearance, and the same on every kit; so is Stock's (`stock_view`, `POST /stock-view`), which is therefore never in its address: every link to the stock keeps it.
  * **The days are spaced as they are**; a gap grows only where two marks would touch (4px of line stays between any two) or, on the timeline, two names on the same side would. What doesn't fit scrolls sideways inside the card with Now in view, never the page. Printed, all of it is on the paper: `layGraph` lays it out 640px wide, or as wide as its marks need, and it is scaled to the page.
  * **A mark's card** (hover, focus or tap) says only what isn't written beside it: how long and how far after the service before. It has the hints' look ([Hints](#6-layout)), 16px from its mark, clear of the halo round it (its point, when it is right under **Open service**, takes the link's hover shade), and opens sooner (.08s), as one reads along the line from mark to mark. Without room on its own side it covers the mark's name, and says that too. A click opens the service; a tap shows the card first, with **Open service**.

### A vehicle's page

A list has one home, and a vehicle's page tells about the vehicle: how it is, its facts and its own story, with a tile for each of its lists instead of their rows ([the rule](architecture.md#what-each-page-shows)). The options, drawn: [artifact](https://claude.ai/artifact/YATcUyG4GJHSwKq7hR7vS2).

**The top card** (`.vehicle-top`) says what matters first and large, the rest quieter. It repeats nothing the header says (make, model, year), and the reading says the unit. Changing the reading, drawn: [artifact](https://claude.ai/artifact/RTPG1M1c9MrWNZr9S1MpP3).

* **The dial** (the "dial" partial, `nextRing`): the reading in three quarters of a circle, 160px, or 112px on a phone, where it stays beside its text. Its arc is the circle of the vehicle's next service ([Kits](#kits)): how much of the interval is used, by the limit its sentence is about, which may be the time, with the percentage in the opening; green, then amber, and all red with the exclamation mark once overdue. All grey, without a percentage, when no service is planned or the vehicle is archived. The reading has proportional digits: at this size a 1 as wide as the others leaves a hole.
* **Next service and warranty** are text beside it, without icons: a name, and under it how it stands, after an 8px dot in the colour of its state (muted without one). The service is the most urgent of the vehicle's kits (`nextKit`, the one its card in the Garage names), linked, or "No service planned". Without a warranty there is no line for it.
* **The notes** are at the right behind a line, as a kit's are, in two columns when they take more lines than the dial is tall (`LongNotes`: many short lines of tyre sizes and torques); with under 1060px of page, and on paper, under the rest.
* **The foot** has what is only looked up: VIN, plate, purchased and, bought used, first registered, each only when there is one, labels and values on one baseline (a code's font stands higher in its line).
* **The reading is changed in the dial**, and by logging a service; it has no card of its own. The whole dial is a button that looks like nothing but the dial: no hover background, only a 12px pencil beside the unit, under the pointer or on keyboard focus (a phone has neither, so a tap is all there is). The number becomes its box in place (`.dial-form`, `editDial` in `app.js`), with a line under it for its border and ring and a round tick in the circle's opening. Enter or the tick saves; Esc puts the number back, and so does leaving the box as it was; with something typed it stays open. There is no room for an error under it, so a refused reading is said in the message at the top, and the page comes back with the box as typed, its line red. An archived vehicle's dial is only a picture.

**Its lists' tiles** (the "tiles" partial, `vehicleTiles`), under the top card (and Warranty lost), are the dashboard's: as many in a row as fit at 140px or more (all six on a laptop window), two a row under 520px. **Services**, **Kits** (Services at its kits, `#kits`), **Items**, **Low stock** (amber while it counts something), **Shopping list** and **Activity**; each counts what the page it opens lists, so archived kits aren't in it. An archived vehicle needs nothing, so it has no Low stock and no Shopping list. How many kits are overdue isn't on them: the top card names the most urgent, and Services lists them in that order. While the vehicle is worked on, Items, Low stock and Activity count the General items too, as the lists they open do.

**History** (`VehicleHistory`, the "history-graph" partial), from the first service on: the odometer over time, from the purchase, or the first service from its book, to now. Only what no other page shows: a kit's page has one kit's services, this has them all.

* **The line** is the kit graph's grey one, straight through the marks as an item's [Prices](#prices) line is, and so are the services: hollow 12px dots (`.service-dot`), a previous owner's at half strength. They aren't told apart by kind: they are of many kits.
* **The vehicle's own marks** are the kit graph's: the key where it was bought, its kind's icon now. Archived, the last mark is the archive box and the line ends that day (on a kit's page too). Only it is named, over the mark: *Now 32 450 km*.
* **A dot is a day.** Its card says what was done, the day and the highest reading, and **Open service** opens it. A day of several services says how many and has a link to each.
* **A year's distance** is in the heading, to two figures, since it was bought, once it was kept a month and ridden.
* Only readings with a day can be drawn: one typed in the dial replaces the last, so it shows only as now's.

**Spending** (the "spending-table" partial, `stock.Spending`), beside History in the side column (under it on a phone, alone the full width), once something was spent on it: a row a year, the newest first, with Items, Labour and Total, "—" where there is none. The currency is said once, in the heading.

* **The total** is a row like the others with no background: a muted line, only the grand total bold, as "Labour in total" is in a card's foot.
* **What previous owners paid** is a line of its own under the table, *Previous owners, not counted*, only when there is any.
* What counts is in [data-model.md](data-model.md#derived-values-not-stored).
* **In the Garage** the same table has a row for each vehicle something was spent on, linked, in the cards' order, then the archived ones (*Heron, archived*) and *Shared & General*. It stands under the vehicle cards and the link to the archived ones, with its heading over the card, as it has a control: the **Year** picker, All years to start with. A year with nothing in it says *Nothing spent in 2026*. On paper, without the picker, the heading says the year (`.in-print`). The archived vehicles' list doesn't have it.

### An item's page

Beside Stock, Prices and Activity: the photo, the facts and the notes (where it is kept, what one looks up on the way to it; short, much the same height on every item), the SKUs, which can be many, then the kits that use it.

### Prices

What an item cost each time it was bought (the "prices-card" partial in `item_show.html`), between Stock and Activity on its page from the second purchase on, archived or not. The design's options and awkward cases, drawn: [artifact](https://claude.ai/artifact/PUCSUJS2j9Z6yRtCno41Y1), from before the card waited for a second purchase and its figures lost the lines under them.

* **Built as [History](#kits) is**: a results heading ("Prices · 5 purchases") with a switch over the card, the choice in a cookie (`prices_view`, `POST /prices-view`), the same axis, sideways scrolling (starting at the newest, the scale staying in view), dark cards and print. No legend: a dot for each purchase in the accent, hollow, the last one filled.
* **The figures** Last, Lowest and Average are over the graph in both views, a third of the card each with a hairline between them (a price too long for its third takes the next line), and nothing under them: the graph shows the change, a dot's card says the shop and the day. The facts have no last price beside the card.
* **What it draws**: every purchase that cost something, per unit in the item's Shown in; pieces whose last price reads under 0.10 are per 100 pieces, the whole card and the CSV's `price_per` alike (`priceUnit`), so two decimals are enough: never a third. None: no card. One: no card either, as there is nothing to compare and Activity says the shop, the day and the total; what that doesn't say, the price per unit, is the facts' Last price. Bought at fewer than two named shops: always Timeline, no switch.
* **Timeline**: the scale covers at least 40% of the price, so a small rise looks small, on round steps, never below 0. Up to six purchases have their prices written, more only the lowest and the last; those two always (on the other side of the dot if they would meet), others where they touch nothing. Dots are at least 36px apart; purchases all on one day stand around the middle. The year is under its first purchase.
* **Shops**: the lowest last price first, that price filled in; the rest hollow. Dots in a row are at least 20px apart, one price is in one place in every row, and pricier is never left of cheaper, so it says who is cheaper and not by how much: "cheaper" and "pricier" at the ends, no scale. Where there are more than fit, the shop with the most shows its lowest, its highest and its last, then the next one. A price paid there more than once is one dot, whose card says when else.

---

## 12. Working on a vehicle (`web/working.go`)

You pick the vehicle you work on, and the dashboard, Stock, Services, Activity and Shopping are about it, the way parts shops let you pick your vehicle once and show what fits it. It is a cookie (`working_on`, like the theme and the accent), so it belongs to the device: the phone in the garage works on the bike on the stand while the desktop sees every vehicle. The hard rule is in [internal/web/AGENTS.md](../internal/web/AGENTS.md#rules); this is how it looks.

* **While the bar shows, a list page shows its vehicle.** Dashboard, Stock, Services, Activity and Shopping always show the vehicle worked on (Stock and Activity with General). An address that asks for anything else (no vehicle, `v=all`, another vehicle, General only, the vehicle without General, a vehicle that doesn't exist, an old bookmark) gets a 303 to the same address for the vehicle (`/stock?general=1&v=ID`, `/services?v=ID`, `/activity?general=1&v=ID`, `/?v=ID`), keeping its search, filters and sort (not its page number), so the address always says what the page shows. Titles are plain ("Stock"): the bar names the vehicle. Only an item's activity (`/activity?item=`) is a record and keeps its address. Activity counts a vehicle's own services' parts, not the parts another vehicle's service took from a shared or General item (its subtitle says so); its vehicle and General chips, shown when no vehicle is worked on, work like the stock's. Without a vehicle worked on, a vehicle id that doesn't exist counts as none chosen.
* **The bar** (`working-on` partial) is the first thing in `<main>` on every page, washed in the vehicle's colour: its kind icon in its colour, **Working on KTM 390** (plain text: the nav's Vehicle opens its page), its warranty in the warranty badge's words, muted ("· Warranty ended", `.working-meta`; nothing without one), and **All vehicles**, an × that stops (a `.close-btn`: round, no fill, the × in the vehicle's colour, on a see-through disc of it when hovered: closing deletes nothing, so no red; its name a hint and the screen reader's label). Switching is the sidebar's Work on list, so a vehicle is chosen in one place (the bar's place on a vehicle's own page aside, below). On a phone the bar runs edge to edge at the top and stays in view as the page scrolls. Nothing narrows a page without the bar saying so.
* **The bar is the vehicle control.** Meanwhile the pages hide their own vehicle and General chips: the vehicle's stock always comes with General, so nothing floats on its own (Stock's filter keeps them in hidden fields), and Log service and Add kit don't ask for the vehicle. Links to another vehicle's list are hidden: a stock row's vehicle chips are labels, and the dashboard leaves out its vehicle cards. To see another vehicle, work on it (or stop).
* **Another vehicle is out of view.** Its page, kits, services and their edit forms, and the pages about every vehicle (the Garage, its archived vehicles too, and Add vehicle) wait until you switch or stop: a GET gets a 303 to the worked-on vehicle's page (a kit or a service: to Services), with htmx too (`elsewhere`). Links to them render as names: an item page's kits and its Activity's services of other vehicles. Switching on a vehicle's page opens the one now worked on; stopping there opens the list. A save from a page opened before isn't refused (it changes what is there already), and restoring another vehicle's records stays on the trash.
* **Shopping is the vehicle's part of the list** (`/shopping?v=ID`), with the same 303. An entry is on it when its item fits the vehicle or is General, or when one of the vehicle's active kits uses it (so a kit's shortfall stays on the list even for an item tagged elsewhere); free text always is, as it belongs to no vehicle. Which vehicles an entry is for is worked out (`stock.ShoppingEntry.For`), never stored: each item has one entry, so a shared item two vehicles need is one line, and a stored vehicle would go stale on a retag. The suggestions are the vehicle's too: what fits it below its minimum, and its own kits' shortfalls; what is listed counts whoever it was added for. The Add form offers the vehicle's items and the General ones, so nothing added there disappears. The list says **N more for other vehicles**, and the whole list is the bar's × away. The sidebar's and the tab bar's counts are the part's. Without a vehicle worked on, chips filter it like Services' (All vehicles · each vehicle), and what you do on a vehicle's part comes back to it (its forms and the Bought page carry `v`). On the whole list each entry and suggestion carries its vehicles as chips (labels; none for General and free text; an archived vehicle's too, never the sole active vehicle's); a vehicle's part has no row chips. The vehicle is a chip, never text: a reason names what needs the part, **Short for the Air Filter kit** (`stock.ShortNote`). The whole list's Copy as text ends each line with its vehicles, `[Falcon, Kestrel]`.
* **Never narrowed:** what is shared, an item (it may fit several vehicles, or none) and its edit form, and Trash (the undo safety net, many of whose entries belong to no one vehicle): they show the bar only. Archives need nothing of their own: Stock's Archived is a filter on `/stock`, archived kits are behind Services' link to them, and an archived vehicle can't be worked on. Exports (Copy as text, CSV) have no bar and follow their address only. A search on the vehicle's stock says what it finds elsewhere: **N more in other vehicles** (the bar's All vehicles keeps the search).
* **New work is for the vehicle worked on.** **Log service** and **Add kit** are for it without a Vehicle field, and Log service offers only its kits to start from. An old link to another vehicle's form (`?vehicle=`, `?kit=`) opens the worked-on one's, and a save from a form opened before a switch comes back (422, keeping what was typed, with the Vehicle field and the other vehicle chosen) saying "You're working on Falcon: choose it, or work on Lark first to log this service" (a kit's service, which can't change vehicle: "work on Lark first to log this service"; a kit: "… to add this kit"). **Add item** starts with the vehicle ticked, but its vehicles stay a choice (an item may fit several, or none), and its *add another* keeps a General item General.
* **The nav's Garage becomes Vehicle**, with the vehicle's kind icon in its colour, and opens its page; so does `/garage`. Stopping leads back to the list.
* **The dashboard** leaves out its Garage card. Its stock figures link to the vehicle's stock (with General), and each counts the rows it opens; Stock value counts those items too. **Spent in 2026** is the vehicle's own cost, without what is shared, and opens its Spending (on the whole dashboard, the Garage's of that year). **All low stock ›** opens the vehicle's low stock; the Shopping list figure counts the vehicle's part of the list and opens it; so does a vehicle's dashboard without one worked on (`/?v=ID`).
* **Where you choose it:** the sidebar's **Work on** list (on a phone, in the More sheet), with 2 or more active vehicles; with one it is off, the choice is cleared (so it doesn't come back months later with a second vehicle), and the sidebar keeps "Stock by vehicle". And on a vehicle's own page, while no vehicle is worked on, the bar's place offers it (`work-on-offer` in `layout.html`; not for an archived vehicle): one quiet, muted line, **Work on KTM 390**, in the bar's box with a dashed edge and no wash, as tall as the bar; hovered or focused it shows the bar it becomes, and its tooltip says what working on does. Taking it opens the page again with the bar in the same place. On a phone it runs edge to edge like the bar but scrolls away: it's an offer, not a state.
* **On a phone** More opens the sidebar as a sheet (§6), without what the tab bar has (Stock) or Add item and Log service with their keys. Those two are only on the pages where they belong, by choice (no page or sheet gets them just for the phone): Add item in the headers of the dashboard, Stock and a vehicle's page (and in empty states), Log service in the headers of the dashboard, Services, a vehicle's page and a kit's; Dash, one tap away, has both. The sheet closes when the page is left, so Back doesn't bring it open. More is lit only on the pages it leads to, not for being open. So the phone has what the desktop has, in one place: Appearance, Vehicle or Garage, Activity, Trash, Settings and the Work on list.
* A vehicle archived or deleted stops being worked on (the cookie is cleared on the next page, and so is one that isn't the plain digits the server writes). A page that Back brings from before a switch reloads (`app.js`, on `pageshow`, comparing the cookie with the page's `data-working-on`, which is rendered even when the vehicles can't be read), unless it holds unsaved typing.

---

## 13. Capitalization: Catalog Entities vs. System Labels

* **Catalog entities and products (Title Case)**: part names, brands, categories, services, vehicle names and service kits: `Hiflofiltro Oil Filter`, `Oil Service (Halfway)`, `Air Filter`, `Brake Pads (Rear)`, `Oil & Fluids`, `Gaskets & O-Rings`.
* **System actions, filters and statuses (sentence case)**: actions, status texts, notes and filter options: `Starting stock`, `All types`, `All vehicles`, `Out of stock`, `Clear filters`, `Used in this service`, `1 part missing`. Badges show them in capitals through CSS (`text-transform`), so the text itself stays sentence case; so do the vehicle chips beside them, whose names stay as typed.

---

## 14. Focus Rings

Where focus is always shows, the way browsers decide it (`:focus-visible`). A new control gets its ring from its class, never one of its own.

* **Fields show it on any focus**, click or keyboard: anything you type into or choose from (`.input` on an input, select, textarea, suggestion, date or search field). The ring is the field's own 1px border plus a 1px box-shadow in `--ring` (2px solid), then a 3px `--ring-soft` glow. `--ring` is the accent, or `--danger` in a field with an error (`.has-error`, or `:user-invalid` once you have left a required field empty), so a field never mixes a red border with an accent ring. An open select keeps it (`select.input:open`), as its list takes the focus from it.
* **Buttons and other clickables show it from the keyboard only** (`:focus-visible`): a 2px solid `--accent` outline, 2px off the control (1px for sort links), so it shows on a filled button too. A mouse click leaves no ring.
* **Forced colours.** Windows contrast themes drop box-shadows, so a field's focus also sets `outline: 2px solid transparent`, which the system paints as a real ring there. Cards have no edge of their own, so each has a 1px transparent outline, which the system draws as a real line there. A card that is a link (a tile, a vehicle's card) has the buttons' ring instead while focused.
* **Always there, 2px.** Both rings show on focus (2.4.7) and are 2px of the accent; the glow alone isn't the ring. The accent is softer than the 3:1 of 2.4.13 asks, on purpose ([Contrast](#contrast)).
* **Nothing moves.** A ring is a box-shadow or an outline, never a thicker border.
* **For a new control:** `.input` for a field, `.btn` or `.icon-btn` for a button (`.close-btn` for a close ×), and the ring comes with the class. Never `outline: none` without a ring in its place.

---

## 15. Motion

* **Page changes are instant**: no cross-fade (no `@view-transition`), so following a link and an in-place update (the stock's filters) feel the same.
* **Popovers and dialogs come in**: More and Appearance slide a few pixels and fade (on a phone Appearance takes the sheet's place at once, no fade), a confirmation and a hint fade (and grow) in (`@starting-style`). A hint, a confirmation and a desktop's Appearance go out the same way (`overlay`, `display` with `allow-discrete`, and a closed look with `opacity: 0`). A phone's sheets close at once (More fading out would show under an Appearance closing over it). The ⋯ menu slides 4px down as it fades, and its buttons fade in one after another, 20ms apart (`sibling-index()`), and out together; with reduced motion nothing waits (the More sheet's links don't: its hidden copies of the tab bar's would count). Toasts rise in; a flash fades in; a vehicle card glows where the cursor is (above); a stock row flashes the accent's soft tint after a quick +/-.
* **Short and quiet**: .15–.3s, ease-out. Hover states fade in .15s.
* **The edges of what scrolls sideways fade** while there is more past them (`.scroll-x`, a scroll-driven animation, so it isn't motion of its own).
* **Less motion when asked.** Under `prefers-reduced-motion: reduce` every transition and animation ends at once.

---

## 16. Whole Pixels & Alignment Rules

Every box starts and ends on a whole CSS pixel (why: [internal/web/AGENTS.md](../internal/web/AGENTS.md#rules)). In `app.css`:

* Line heights through `--lh` (each element's line is `--lh` times its own font size, rounded to an even number of pixels), never `line-height`.
* Lengths in `px`; only font sizes in `rem` (§3). No lengths in inline styles.
* Heights that something is centred against are even: icons `round(1.15em, 2px)`, controls 36/30px, chips and badges 24px, a kit's circles 60 and 188px.
* Ratio- or font-based sizes are rounded (`round(…, 2px)`, `round(down, …, 1px)`).
* Text in a box at a size that centres in Manrope ([Text centred in its box](#text-centred-in-its-box)).
* Icon-and-text or mixed-font inline content is a flex row with `align-items: center`, never default baselines.
* The e2e test "every box sits on whole pixels and its text lines up" checks every page: text within 1px of its icons and neighbours, within .3px of its own box's middle, and chips and badges 24px.

---

## 17. The stylesheet

`app.css` is hand written, with no build step, in cascade layers declared up front:

```css
@layer reset, tokens, base, shell, components, pages, utilities;
```

* **reset**: box sizing, the whole-pixel line height, `[hidden]`, reduced motion. Its `!important` beats every later layer's.
* **tokens**: `:root` custom properties: colours, type, sizes, spacing.
* **base**: elements, running-text links, and the small utilities a component may refine (`.flex`, `.muted`, `.small`).
* **shell**: sidebar, tab bar, More sheet, the main column.
* **components**: one nested block per component, holding its variants, states, `:has()` forms and its `@container` rules.
* **pages**: print only (light colours whatever the theme, no buttons, tabs, filters or forms, nor a card that is only a form, except a form's own page, tables as wide as the paper, their page in one column, a card of 8 rows or more and a form going on over the next sheet, a shorter card whole, no row or field cut in two, a kit's graph whole). A page's own blocks (the item page, Settings) are components like the rest.
* **utilities**: spacing asked for in the markup (`.mt`, `.mb`), which wins over a component's own margins. Only spacing: a utility that set more would override the components that refine it.

Native nesting, with declarations before nested rules; never nest under a selector list (its `:is()` takes the list's highest specificity). No `@supports` and no fallbacks: what current Chrome has is used as it is (customizable `<select>`, `text-wrap: pretty`, exit transitions, `interestfor`).

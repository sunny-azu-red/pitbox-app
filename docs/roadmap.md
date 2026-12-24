# Roadmap

Ideas to come back to, with why they were left for later. Nothing here is decided or promised; an idea moves into the app (and out of this list) when it is built.

## Spending: items, labour and the total

**Now:** the dashboard's "Spent in YEAR" tile counts only what was paid for items (priced purchases, `store.GetVehicleStats`) and opens that year's purchases in Activity, so the tile and its list add up. Labour shows only in the "Labour in total" footers: Service history's, the user's own services, and Previous owners', the service book's (the Services page and each vehicle's page).

**Planned:** one place that shows what the vehicles cost, all together:

- **Total = items bought + service labour.** Parts taken from stock for a service were paid for when bought (`kind = 'bought'`), so they are never counted twice: a service's parts cost may show on its own page, for the job's cost, but spending summaries add only priced purchases and labour.
- **The previous owners' services:** their parts were bought (dated on the invoice) and count like any purchase; their labour has its own total, kept apart from the user's (the Previous owners card). Whether it counts in a vehicle's cost belongs to this item's design.
- **Per vehicle:** items tagged to that vehicle alone count for it; items for several vehicles or none (cleaners, grease, bulk fluid) are *Shared & General stock*. A vehicle's cost = its items + the labour on its services; the garage total = every vehicle's items + shared and General items + all labour. (While working on a vehicle, the dashboard's "Stock value" and "Spent" count the items its stock list shows, its own, shared and General, so each tile adds up to the list it opens; revisit that when this is built.)
- **Where:** a summary card on the Services page (*Items bought*, linking to `/activity?kind=bought&year=YYYY`; *Service labour*; *Total*), and a Spending breakdown on the vehicle page under the Facts/Odometer column; by year (as the Activity and Services filters) and all-time.
- **Later:** a month-by-month chart, and this year against last.

## Odometer readings from Pitbox Tap

**Now:** a vehicle's odometer changes only by hand: the vehicle page's Odometer box (`store.SetOdometer`) or logging a service (`moveOdometer`). [Pitbox Tap](https://github.com/sunny-azu-red/pitbox-tap) (`~/pitbox-tap`, a separate repo; from here only its docs about Pitbox change, see AGENTS.md) is a CAN-to-BLE dongle for the KTMs. Its last phase is the companion, an Android app that saves each bike from its dongle and syncs its odometer here. Its roadmap ("Who does what", phase 8) has the whole design. It waits on the dongle's go/stop gate (can the odometer be read from the bike at all), so nothing is built yet.

**When the companion is built**, Pitbox needs:
- **One endpoint.** It takes a VIN and a unit (`km` or `mi`), and optionally an odometer. The status codes are Pitbox Tap's first proposal, to be confirmed or improved when it is built:
  - **200 OK:** the VIN and unit match a vehicle and no odometer was sent. The companion uses this to check a vehicle before saving it.
  - **204 No Content:** they match and the odometer was saved.
  - **404 Not Found:** no vehicle has this VIN, and only that.
  - **422 Unprocessable Content:** the VIN is found but the unit isn't the vehicle's, or `SetOdometer` refuses the odometer. The response names the error. The companion shows it on its save form or in its sync history.
- **No token and no login, for now.** Pitbox is plain HTTP on the home server, reached on the home network or over the VPN, never directly from the internet ([deployment.md](deployment.md)). The companion reaches it there, and syncs only when `GET /healthz` answers. Obscurity behind the VPN is enough for now (the owner's call, 2026-12-09); the earlier idea of a token per dongle on the Settings page is dropped.
- **Which vehicle.** By VIN. It stays optional, but one entered is 17 letters and digits without I, O or Q, saved upper case without spaces, and no two vehicles (archived ones too) share it, so a VIN finds exactly one vehicle or none. A vehicle needs one to sync: fill it in on each bike.
- **Units.** Each vehicle's unit is set on its form to the unit the dongle reads (the number the companion shows), whatever the dash displays. Getting it right is the owner's job here. Nothing converts a reading: a wrong unit is a 422.
- **The same rules as the box.** `SetOdometer` refuses a reading below the purchase reading or the highest logged service (a 422), and an unchanged one changes nothing. It leaves the vehicle's version alone, so an open edit form stays good. The vehicle page could show when the last reading came from the dongle.

## The vehicle page's top card

**Now:** a vehicle's page starts with its facts as a grid of labels and values, two or three across (Make, Model, Year, Plate, VIN, Distance unit, Purchased, First registered, Warranty), and its notes under a line in the same card. Every fact weighs the same, so nothing stands out and it is hard to read; beside a kit's page since its redesign it looks dated.

**Wanted (the owner, 2026-12-23):** a top card for the vehicle as a kit's page has one ([design.md](design.md#kits), `.kit-hero`): what matters first and large, the rest quieter, easy to take in at a glance.

- **It starts with design options, not code**, as the kits did: an artifact with several quite different top cards side by side (Current beside them), drawn with the app's real tokens, light theme, at laptop and phone width, for the owner to pick from and combine, then changed as they comment. Nothing is built before a pick.
- **To decide in it:** which facts lead (the reading, the warranty and what is due next, or make, model and plate), which are looked up now and then (VIN, distance unit, first registered) and could be small or folded away, whether the Odometer box belongs in the card, and what becomes of long notes, which people fill with specifications (torque, tyre sizes and pressures).
- **Every state:** new and used, no plate or VIN or notes, warranty running, ending, ended and lost, archived, km and mi, a long model name.

## A graph of what an item cost

**Now:** an item's page says its last price (`store.LastUnitPrice`), and its Activity lists each purchase's total. The totals are for different amounts, so whether the last one was dear takes working out.

**Wanted (the owner, 2026-12-24):** a graph of the item's prices on its page, with Activity. The options (a line over time, a column for each purchase, a row for each shop) and the build plan are in an artifact, <https://claude.ai/artifact/PUCSUJS2j9Z6yRtCno41Y1>, for the owner to pick from; nothing is built before a pick.

- **Settled:** the price is per unit in the item's Shown in, as Last price is; a purchase at 0 (a gift, a replacement) or without a price is left out.
- **Proposed:** one priced purchase gets no graph; it reads every purchase, not only the rows Activity shows; its scale covers at least 40% of the price, so a small rise looks small. No migration: the prices are saved with each purchase.
- **To decide:** which design, above or under Activity (up to 100 rows long), and whether the last, lowest and average price stand over it.

## Small things

- **A purchase dated tomorrow.** Activity lists it at once, while "Spent in YEAR" counts it only from its date (`store.GetVehicleStats` stops at today). That is meant, but the two can disagree for a day. Either leave it, or keep tomorrow's purchases out of the Spent link's list too.
- **A long press on a History graph's mark.** Untested on a real phone: on a kit's page a tap on a mark shows its card and **Open service** opens it, but a long press may bring up Chrome's own link menu, the card, or both. Try it on the Pixel, on a service's mark and on the others (Bought, Now and the next one due, which aren't links): nothing should overlap or stay open.

## Renaming a spelling many records share

**Now:** fields with suggestions keep one spelling of each name (`store/spellings.go`): text typed in another case than a spelling in use is saved in that spelling, not counting the record being saved. So the only record with a spelling can change it, but when several share one ("Hiflo" on five items and their SKUs), each edit takes the spelling the others still have, and nothing changes. Renaming it to something else ("Hiflofiltro") means editing every record that has it.

**If it is wanted:** a rename action on a suggestion list's spellings (Brand, Category, Location, Shop, Make, Model, kit names and service titles): pick a spelling, type the new one, and every record that has it (items and SKUs for a brand, purchases and services' workshops for a shop, …) changes in one transaction. It would bump each changed record's version (an edit form opened before is stale), go to the trash as one entry so Undo puts the old spelling back, and merge into an existing spelling when the new one differs from it only in case.

## A vehicle for free-text shopping list entries

**Now:** which vehicles a shopping list entry is for is worked out from its item's tags and the kits that use it (`stock.ShoppingEntry.For`), never stored. A free-text entry ("Chain lube") has no item, so it is on every vehicle's part of the list, like General stock. Storing a vehicle on entries would need a link table (an item has one entry, and a shared item two vehicles need is one line), with its own trash, version and lock rules, and it would go stale when an item is retagged.

**If it is wanted:** a nullable `vehicle_id` on free-text entries only, set when one is added while working on a vehicle, would scope them too. Deleting a vehicle would then set it to null (and restoring the vehicle wouldn't bring the link back), and the Bought flow that turns free text into an item would carry it over as the item's tag.

## The web platform: left for later

Pitbox targets current Chrome ([AGENTS.md](../AGENTS.md#browser-support-and-the-web-platform)) and uses HTML and CSS before JavaScript. A few things stay in `app.js` or as they are, waiting on the platform or on a better design:

- **Toasts as popovers.** A `popover="manual"` toast would sit in the top layer above the sheets, but a live region that is shown rather than changed isn't announced reliably by screen readers. They stay a plain `role="status"` box.
- **Focus on the first error from the server.** An `autofocus` on the first invalid field would need every form's handler to know its field order; two lines of `app.js` do it now.
- **Capitals trimmed with `text-box`.** `text-box: trim-both cap alphabetic` would centre text in its box at any font size, but its boxes are a fraction of a pixel tall (.735em), which the whole-pixel rule forbids. The type scale uses the sizes Chrome centres instead ([design.md](design.md#text-centred-in-its-box)).
- **Tables as cards on a phone.** Activity keeps its columns at 640px and scrolls inside its card on a narrow screen (a kit's parts fit). A card per row would read better on a phone; it needs its own markup for the same data, so it waits until the tables are used more there.

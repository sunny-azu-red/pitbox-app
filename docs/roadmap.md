# Roadmap

Ideas to come back to, with why they were left for later. Nothing here is decided or promised; an idea moves into the app (and out of this list) when it is built.

## Spending over time

**Now:** a vehicle's page has what it cost by year, the Garage every vehicle's, and the dashboard this year's total ([data-model.md](data-model.md#derived-values-not-stored) says what counts).

**Later:** a month-by-month chart, and this year against last.

## Odometer readings from Pitbox Tap

**Now:** a vehicle's odometer changes only by hand: the vehicle page's dial (`store.SetOdometer`) or logging a service (`moveOdometer`). [Pitbox Tap](https://github.com/sunny-azu-red/pitbox-tap) (`~/pitbox-tap`, a separate repo; from here only its docs about Pitbox change, see AGENTS.md) is a CAN-to-BLE dongle for the KTMs. Its last phase is the companion, an Android app that saves each bike from its dongle and syncs its odometer here. Its roadmap ("Who does what", phase 8) has the whole design. It waits on the dongle's go/stop gate (can the odometer be read from the bike at all), so nothing is built yet.

**When the companion is built**, Pitbox needs:
- **One endpoint.** It takes a VIN and a unit (`km` or `mi`), and optionally an odometer. The status codes are Pitbox Tap's first proposal, to be confirmed or improved when it is built:
  - **200 OK:** the VIN and unit match a vehicle and no odometer was sent. The companion uses this to check a vehicle before saving it.
  - **204 No Content:** they match and the odometer was saved.
  - **404 Not Found:** no vehicle has this VIN, and only that.
  - **422 Unprocessable Content:** the VIN is found but the unit isn't the vehicle's, or `SetOdometer` refuses the odometer. The response names the error. The companion shows it on its save form or in its sync history.
- **No token and no login, for now.** Pitbox is plain HTTP on the home server, reached on the home network or over the VPN, never directly from the internet ([deployment.md](deployment.md)). The companion reaches it there, and syncs only when `GET /healthz` answers. Obscurity behind the VPN is enough for now (the owner's call, 2026-12-09); the earlier idea of a token per dongle on the Settings page is dropped.
- **Which vehicle.** By VIN. It stays optional, but one entered is 17 letters and digits without I, O or Q, saved upper case without spaces, and no two vehicles (archived ones too) share it, so a VIN finds exactly one vehicle or none. A vehicle needs one to sync: fill it in on each bike.
- **Units.** Each vehicle's unit is set on its form to the unit the dongle reads (the number the companion shows), whatever the dash displays. Getting it right is the owner's job here. Nothing converts a reading: a wrong unit is a 422.
- **The same rules as the dial.** `SetOdometer` refuses a reading below the purchase reading or the highest logged service (a 422), and an unchanged one changes nothing. It leaves the vehicle's version alone, so an open edit form stays good. The vehicle page could show when the last reading came from the dongle.

## Small things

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

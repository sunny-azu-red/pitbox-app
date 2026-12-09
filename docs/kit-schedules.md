# Kit schedules and the warranty

How a service kit decides which service comes next, when it is due, and when the vehicle's warranty is lost. The rules live in `internal/stock` (`kits.go`, `warranty.go`, `validate.go`); the store loads what they need and enforces what can be saved (`internal/store/kits.go`, `services.go`, `vehicles.go`). Change the code and this file together.

The worked examples are the kit schedule matrix (artifact <https://claude.ai/artifact/CUe5MX3g8DFptHWuPQGgia>): every case ID below (B6, W11, L4, …) is one of its situations, run through this code on a sample kit (10 000 km / 12 months, halfway, break-in at 1 000, bought new on 1 Jan 2025); the U cases are used, demo and pre-registered vehicles (LittleJoy's kits among them). It also has simulated riders over three years on a new and a used bike, and a full scan of every kit shape.

**The thresholds are settings** (the Settings page, `stock.Settings`; [conventions.md](conventions.md#settings)): the grace (10% and 30 days), due soon (30 days; 10% of the distance, at least 500 km, or 300 mi for a vehicle in mi) and ends soon (1 000 km, or 600 mi, and 30 days). Distances are in each vehicle's unit. The rules below use those defaults. Nothing computed is stored, so a change applies to every kit and vehicle at once: a warranty lost by a Full overdue past a 10% grace is kept by a 20% one, and lost again at 10%. The last quarter and "at most half the interval" are the model's shape, not settings.

## Terms

| Term | Meaning | Code |
|---|---|---|
| Kit | A recurring job on one vehicle: parts, and optionally an interval. | `stock.Kit` |
| Interval | When the job repeats: its **Distance** (`interval_distance`) and/or **Time** in months (`interval_months`), whichever comes first (the kit form's Interval section). | `IntervalDistance`, `IntervalMonths` |
| Full | The kit's main service, with its full parts. | `TierFull` |
| Intermediate | With **Between full services: Halfway** picked: a lighter service halfway through the interval. On a kit with a distance, at half the distance (an even one) at the full time; on a kit with a time only, at half the time (an even number of months: Coolant every 48 months, its intermediate at 24). | `Kit.Intermediate`, `InterStep`, `InterMonths` |
| Inspection | With **Between full services: Inspections** picked: 1 to 3 checks with no parts between full services (a manual's I, I, R: the air filter inspected twice, replaced on the third visit), each a step after the one before. Never on a kit with Halfway: one or the other. No other schedule and never the warranty reads one. | `TierInspection`, `Kit.Inspections`, `InspectionDue`, `NextIsInspection` |
| Inspection step | The interval divided into inspections + 1 equal steps, by distance and by time alike: 60 000 km / 36 months with 2 is every 20 000 km / 12 months. Whole kilometres (or miles) and months, so the last inspection and the Full add up to the interval. | `InspectionStep`, `InspectionMonths` |
| Break-in | A new vehicle's first service, due at the kit's **Break-in at** reading or its time from new (Start), whichever comes first, with the full parts. Only on a vehicle bought below that reading. | `TierBreakIn`, `Kit.HasBreakIn`, `BreakInDue` |
| Break-in window | The kit's first service read by Break-in at + the grace, 10% (1 100): it must be the break-in (a Full there is refused). | `store.checkKitTier` |
| Break-in as the first Full | A break-in done once the first Full's time is close (its last quarter, due soon or past it): a light rider's, near the end of the year. The time counts from it, the distance still from 0. | `BreakInIsFull`, `Kit.breakInFull` |
| Step | With halfway, from one service to the next: half the distance and the full time, or half the time on a kit with a time only. | `InterStep`, `InterMonths` |
| Start | Where a kit's schedule counts from before its first service on the vehicle: the manual's milestones, from 0 and the vehicle's **First registered on** (`first_registered_on`, the delivery certificate's Registration date: Bought Used or demo; the purchase day for one bought New, at 0). The last milestone of the interval at or before the purchase (a multiple of the distance at or below `odometer_at_purchase`, a step of months from the registration not after `purchased_on`), so the first due is the next one after it, as if the first owner had kept to the manual. When the kit's first service is from before the purchase (the service book), its date and reading take the purchase's place, so that service is never judged. | `stock.Start`, `Start.base`, `Start.dates`, `Start.from` |
| Counted from | The service a schedule counts from: the last service of any kind (`counted`) or the last Full (`lastFull`); the Start before the first. Never the break-in, unless it is also the first Full: then its date, and the distance from 0. | `Kit.counted`, `Kit.lastFull` |
| Required by the warranty | A kit checkbox: the warranty asks for this kit's break-in and Full on time. | `Kit.WarrantyRequired`, `service_kits.warranty_required` |
| Grace | How overdue a required service may be before the warranty is lost: 10% of its distance (100 km on a break-in at 1 000, 1 500 on a 15 000 km interval) and 30 days, whatever the interval (Settings: Grace (%), Grace (days)). | `WarrantyGrace`, `Settings.GracePercent`, `GraceDays` |
| Last quarter | A quarter of the kit's own distance and of its months in days (2 500 km or about 91 days on 10 000 km / 12 months): the Full takes over from the intermediate inside it. | `FullTakesOver`, `Kit.fullClose` |

**The service book.** A service dated before the purchase is a previous owner's, from the service book (decided 2026-12-06, reversing "own work only"): on a vehicle first registered before it was bought, not before that registration, read at or below the purchase reading, with no parts or labour ([data-model.md](data-model.md)). A stamp whose work is unknown is a service with no kit: a record, which no schedule or verdict reads, except as a reading that dates a miss (`WarrantyKit.Readings`). One logged with a kit counts like the user's own: the schedules count from the book's last service, and the warranty judges the book. The kit's first service, when it is from the book, takes the purchase's place in Start (`Start.from`): nothing before it is known, so it is never judged, and the milestones before it count from 0 and the registration as on a bike bought new. A vehicle bought past Break-in at has a break-in only when that first service from the book is read by Break-in at + 10% (`Kit.HasBreakIn`, `breakInOn`): then it is the break-in, and the break-in window holds in the book as on a new bike (a Full there is refused; a break-in past it is logged as Full). A break-in logged as the kit's first service stays its break-in when the kit's Break-in at or the vehicle's purchase reading changes past it later: it is judged by the numbers as they are now, as on a vehicle bought new. A previous owner's break-in counts as the first Full when a new bike's would (`BreakInIsFull`, from the registration day: `breakInStart`), so one done just past the year counts as that year's Full, and the next Full is a year from it. Nothing changes for a vehicle without a book: the scan's no-history differential gave the same results on every day.

Before the first service, schedules take the first owner's part as kept to the manual (Start): LittleJoy, bought at 2 148 km and first registered on 11 Nov 2021, owes its 15 000 km Valve Check at 15 000, not 17 148; a bike bought at 20 000 km owes its 15 000 km job at 30 000; a demo bike registered 4 months before it was bought owes its first Full 12 months after the registration. A vehicle bought new (Bought New: at 0, registered when bought) counts as it always did.

## The warranty

A vehicle's warranty ends on `warranty_ends_on` (its last day) or past `warranty_ends_at` (a reading), whichever comes first (`stock.WarrantyOf`). Its state, worked out for today and the current odometer (`Vehicle.Warranty`, `Kit.Warranty`):

| State | Badge | When |
|---|---|---|
| `none` | nothing | No end entered. |
| `active` | Under warranty (green) | It runs. |
| `soon` | Warranty ends soon (amber) | It runs, with 30 days or 1 000 km (600 mi for a vehicle in mi) left (Settings: Ends soon (days), Ends soon (km), Ends soon (mi)). |
| `lost` | Warranty lost (red) | It would run, but a required kit missed a service (below). |
| `ended` | Warranty ended (grey) | Past its day or reading. Shown even if it was lost first. |

`Warranty.Runs()` is true for `active` and `soon` only. **Lost and ended work the same as no warranty** for the schedules.

### When it is lost

Worked out from the history every time it is read (`warrantyWithKits`, `WarrantyKit.misses`), never stored. For each kit of the vehicle that is ticked **Required by the warranty** and not archived (`store.loadWarrantyKits` loads its break-in and Full services, oldest first):

1. **The break-in** (only when the kit has one on this vehicle): the kit's first Break-in or Full service must be read at most Break-in at + 10% (1 100). Done later, or not done while the odometer is past that, loses it (B2, L3). A Full there is refused now (the break-in window); one saved before that rule still counts as the break-in (B7), as does one left the kit's first there by a later change: the break-in deleted or moved off the kit, a restore, or a kit's Break-in at raised. An intermediate doesn't (L13).
2. **Each Full**: within the kit's distance + 10% and months + 30 days of the last Full, or, before the first one, of the first milestone after the purchase (Start). A break-in that is also the first Full counts as it, by its date (the distance still from 0); any other break-in doesn't. Done later, or not done while past them, loses it (L7, L9, L11).
3. **Intermediates never count**, early, overdue or skipped (W12).

Every limit that passed fell before the warranty ended (the first limit is the first milestone after the purchase, or after the kit's first service from the book, and the book starts at the first registration), so no dates need comparing. With a book, a miss may fall before the purchase: the previous owner's, judged as a dealer reads the service book, and listed on the red card like any other. Each Full is checked from the one before it, overdue or not, so a kit can miss several. `Warranty.Misses` lists every miss of every kit, sorted by **the day it lost the warranty** (`WarrantyMiss.lostOn`, unexported: it only orders the list); the first is the one that lost it:

| The miss | `lostOn` |
|---|---|
| Its date (+ 30 days) passed, its reading didn't | the day after the date + 30 days |
| Its reading passed (done overdue or not) | the day of the first service logged past the reading, with any kit or none (`WarrantyKit.Readings`; the overdue service itself when none came earlier), or the day after the date + 30 days if the date passed too and that came first |
| Its reading passed, not done, and no service was logged past it (only an odometer typed in shows it) | today (sorted last) |

The app keeps no reading for a day except a service's, so a reading's miss is dated by the first service logged past it: the day it was lost or later.

**The grace is applied, never shown.** The app aims at the limit itself: a dealer may not allow the grace, so showing it would make it look like the limit to plan to. Nothing on a page says the latest a service could be done or the day or reading the warranty was lost by; `WarrantyMiss` keeps those unexported (`latestOdometer`, `latestDate`, `lostOn`), out of the templates' reach, and the service form's refusals name only the limit. Decided 2026-11-27.

The vehicle page shows it with the red **Warranty lost** badge, its facts' *Warranty ends* followed by "· lost" in red (it would still run, so the date alone would read as covered), and a red card under the Odometer, **Warranty lost**, listing every miss, the first first: the kit (linked), and the kind missed on a kit with more than one (halfway, or a break-in on the vehicle: Oil Service · full service; Spark Plugs alone), "Was due by" the limits it missed (a full service missed by its reading doesn't name a date still ahead), and what happened: done at a reading on a day (linked to the service) or not logged.

- **Backfilling clears it**: logging the missed services with their real dates and readings (B10 → L4), or correcting a wrongly entered reading, puts the warranty back.
- **Otherwise it stays lost**: on-time services after an overdue Full don't bring it back (L14). Decided 2026-11-26.
- A kit not ticked never loses it (L5). Ticking only decides that; it doesn't change the kit's schedule.
- **A ticked kit can't be archived** (`store.ArchiveKit`: `Untick "Required by the warranty" before archiving Oil Service: its services count for the warranty.`), and **an archived kit can't be ticked** (`store.UpdateKit`: `Restore Oil Service before ticking "Required by the warranty".`): only kits that aren't archived count, so archiving would drop its misses. Unticking is the one way to say the warranty no longer asks for a kit.
- **A kit stays with its vehicle** (`store.UpdateKit`: "A kit stays with its vehicle: duplicate it for another vehicle."; its edit form shows the vehicle as a chip, as an edited service's does). Its services stay with the vehicle they were logged for, so a moved kit would lose its history and drop its misses there. **Duplicate** makes one for another vehicle, unticked.
- **A kit's history is its own.** A new kit for the same job starts with no services, from its first milestone after the purchase (Start; a service can't move to another kit), so each service due since the purchase counts as missed: edit a kit rather than replacing it. The kit form's hint says so. Duplicate starts unticked: the other vehicle's warranty may not ask for it.
- **Judged by the kit's numbers as they are now.** Changing a ticked kit's distance, months or Break-in at changes the verdict on services already done: GreyJoy's Full at 12 822 km on 28 Apr 2026 is on time on a 15 000 km kit, overdue on a 10 000 km one (limit 11 000). Decided 2026-11-26: the kit's numbers are the manual's and rarely change; changing them back gives the warranty back.
- The **Overdue** badge still shows from the limit itself: the app aims at the limit, and the grace only decides the warranty.

## The schedules

| | Under warranty (`active`, `soon`) | No warranty, ended or lost |
|---|---|---|
| **Break-in** | Due at Break-in at or the kit's months from new (Start), whichever comes first (`BreakInDue`); due soon within half of what is left from the purchase reading, as on a vehicle bought at 0. Only as the kit's first service on the vehicle, once; the kit's first service by Break-in at + 10% must be it. No schedule counts from it, unless it is also the first Full (below). | The same. |
| **Intermediate** | A step after the last service of any kind (`InterDue`). | The same. |
| **Full** | Its own distance and months from the last Full (`FullDue`). Intermediates never move it. | Without halfway: the full interval from the last service. With halfway, **services take turns**: one step after an intermediate, two steps after anything else (the full distance at twice the time, or the full time on a kit with a time only). While the break-in is waited for, its own interval from new (below). |

Losing or ending the warranty changes the Full the same day, also for services done while it ran: a light rider whose Full is a month past its year sees an overdue Intermediate next, with the Full at 24 months (W13). Kept on purpose: an ended warranty should not force an overdue full service. Without a warranty the Full can stay in 24 months for a light rider (N9, N10): the distance matters more than the duration.

**While the break-in is waited for** (`breakInPending`: nothing logged, the vehicle not past its first full distance), the break-in is next, due at Break-in at or the kit's months from new, whichever comes first, with a warranty or without, lost or not. The Full counts the kit's own distance and months from new (Start) in every mode: the first service is the break-in (or, past its grace, the Full), never an intermediate, so nothing takes turns yet.

A **missed break-in** (`breakInMissed`): still waited for (nothing logged, the vehicle not past its first full distance) but the odometer is past Break-in at + 10%. A break-in can no longer be logged at that reading, so the Full is due in its place, at the break-in's reading or the kit's months from new, overdue (`FullDue`; B2). Past the first full distance with nothing logged, the kit no longer waits for a break-in at all (B10, B11).

**The break-in window** (decided 2026-11-27; explainer: <https://claude.ai/artifact/SMacfCKV2T8RothvLt2BjH>): the kit's first service read by Break-in at + 10% is its break-in, and the store refuses a Full there. A **break-in done once the first Full's time is close** (its last quarter, about 3 months on a 12-month kit, due soon or past it: `BreakInIsFull`) is that Full too. A light rider (100 km a month) reaches 1 000 km in month 10, so that break-in is also the yearly service. The schedules and the warranty's Full chain then count the **time** from it and the **distance** from 0 (`Kit.breakInFull`): a break-in at 1 000 km on 2 Nov 2025 makes the intermediate service due at 5 000 km and the Full at 10 000 km, or 2 Nov 2026, never at 11 000. A normal rider's break-in, in the first months, restarts nothing: the first Full is at 10 000 km or 12 months from new, as the manual says.

## Inspections

Decided 2026-12-09, from KillJoy's manual (a grid of visits every 20 000 km or 12 months, each part's row inspect or replace), whose air filter kit had used Halfway as a stand-in: Halfway keeps the full time (its inspection fell at 24 months, not 12), takes turns without a warranty (the Full at 48 months) and allows one service in between. Inspections are their own kind, with their own schedule, and **an inspection is a service with no kit for every other rule**: the store leaves it out of everything the break-in, the Full, Halfway, the Start and the warranty read (`ListKits`' `LastService`, `FirstService`, `LastFullService`, `InterSinceFull`; `loadWarrantyKits`' `First` and `Services`), and loads the inspections since the last Full apart (`InspectionsSinceFull`). Like a service with no kit, it still dates a reading a warranty miss passed (`WarrantyKit.Readings`).

- **Due:** a step after the later of the last inspection since the Full's reference and the service the Full counts from (`fullFrom`: `lastFull` under warranty, `counted` without), or after the step's milestone before the purchase (Start) before either, like a dash reset (`InspectionDue`). Before the first Full, a previous owner's inspection (the service book) counts only when it is at or after the Full's last milestone (`Start.base`) by every reading and date the kit has: one before it is a cycle the Full doesn't count either (`inspectionsSince`).
- **Next** (`NextIsInspection`): not while the break-in is waited for (it comes first, as before: kept so on 2026-12-09, FI3 below); not once the kit has had its inspections since the Full's reference (a service indicator counting visits: one done early by distance and the next by time would otherwise fit one more in); and only when it falls due strictly before the Full by reading or by date (`dueBefore`, as the intermediate service), the Full isn't overdue, and the Full is more than **half a step** away by distance and by days (`inspectionClose`). Half a step is a quarter of the interval with one inspection (the last quarter, as with Halfway), a sixth with two, an eighth with three: the last inspection on time, a whole step before the Full, always comes; one overdue or skipped doesn't come right before the Full. Due soon doesn't take over: on a short kit "soon" would reach the last inspection. On a used vehicle the distance and the months can be at different steps (bought at 45 000 km on a 60 000 / 36 kit, registered that day): the inspections the months ask for come first, but once the Full is within half a step by distance it takes over, even for a light rider whose Full the months will bring a year later (the scan's X10, below).
- **The Full** counts as on a kit without Halfway, whatever the inspections: under warranty from the last Full, without one from the last service with the kit (an inspection is none).
- **Parts:** none from the kit (`ActiveLines` is empty, so the readiness for one has none). Log service starts Parts used empty, with its note "An inspection takes no parts from the kit. Add any you used, like a top-up.", and any part can be added. The kit page shows the Full's parts beside "Next: Inspection" ("Full: 1 part missing", or "Full: parts ready"), and Add missing offers them.
- **The warranty** never judges an inspection: none is required, and missing one loses nothing.
- **Changing a kit:** picking Halfway or None drops the inspections; services logged as inspections keep their kind and are read by no schedule, as an intermediate on a kit no longer on Halfway. A Full changed into an inspection leaves the Full chain, as deleting it does (B7, L13).

**FI3 (decided 2026-12-09: keep).** On a kit with both a break-in and inspections, a light rider who reaches Break-in at only after the first step's months sees no inspection before the break-in, so that first cycle has one fewer: 3 km a day, 1 000 km in month 11 on a 15 000 / 12 kit with 2 inspections every 4 months. The scan's only broken rule (I4: a rider on time has exactly N inspections between two Fulls) was this, in 1 680 scenarios: 1 442 with the break-in as the first Full by time, 238 with it logged on its own. Inspections before a pending break-in would have been a new rule beside the break-in window, for a combination unlikely in a manual (break-ins are for engine oil; inspections for filters and fluids).

## Which service is next

`Kit.Due` gives the next one, `NextIsBreakIn`, `NextIsInspection` and `NextIsIntermediate` which kind it is; Log service preselects that kind (`handlers_services.go`).

1. **Break-in**, if the kit waits for one and it isn't missed (`NextIsBreakIn`), due at Break-in at or the kit's months from new.
2. **Full**, if the break-in is missed (then due at the break-in's reading or the kit's months from new), or an intermediate was done since the last Full (`InterSinceFull`).
3. **Full**, if it is in its **last quarter**, due soon or overdue (`fullClose`), with a warranty or without (W11, N6, E7, B11).
4. Under warranty only: **Full**, unless the intermediate falls due strictly before it by distance or by date (`dueBefore`).
5. Otherwise **Intermediate**.

Without halfway it is always the Full (after the break-in), unless the kit has inspections: then an **Inspection** while one falls due well before the Full and outside half a step of it (Inspections, above).

**Due soon** (the badge, `dueFrom`) is separate from the last quarter: within max(500 km, or 300 mi for a vehicle in mi, 10% of the distance), at most half the interval, or 30 days (at most half the interval in days); the 500 km, 300 mi, 10% and 30 days are Settings' …but at least (km), …but at least (mi), Due soon (%) and Due soon (days). Exactly at the limit is still "soon", one unit or day past is "overdue". Months end on the same day of the month or the month's last day (`addMonths`).

## What is refused

**The service form** (`store.checkKitTier`, inside the transaction):

| Saving | Message |
|---|---|
| Intermediate with a kit without halfway | This kit has no intermediate service |
| Inspection with a kit without inspections, when it becomes one | This kit has no inspections |
| Break-in with a kit without Break-in at, or on a vehicle bought past it (unless it is the kit's first service, from the service book, read by Break-in at + 10%) | This kit has no break-in on this vehicle |
| Break-in from the service book read past Break-in at + 10%, as the kit's first service on a vehicle bought past it | The break-in was due by 1 000 km, and this one is 200 km overdue: log it as Full |
| Break-in after another service with the kit | This kit has an earlier service: only its first is the break-in |
| Another service with the kit before its break-in | This kit's first service is its break-in: date this one after it |
| A second break-in | This kit has a break-in already |
| Intermediate as the first service of a kit with a break-in | This kit's first service is its break-in: log it as Break-in or Full |
| Break-in read past Break-in at + 10%, when it becomes a break-in or its reading changes | The break-in was due by 1 000 km, and this one is 101 km overdue: log it as Full |
| Full as the kit's first service read by Break-in at + 10% (a kit with a break-in), when it becomes a Full or its day or reading changes | This close to 1 000 km, the kit's first service is its break-in: log it as Break-in |

Log service offers Break-in on a new service until one is logged with the kit (`Kit.BreakIn`), also after other services, to backfill one done on time: the store takes it only as the kit's first service, so it must be dated before them, and refuses it dated after ("This kit has an earlier service: only its first is the break-in"). It starts with the kind due next, never Break-in once something is logged. Intermediate isn't offered as a break-in kit's first service. The order rules (a break-in after another service, another service before the break-in), the window, an intermediate as the first service and whether the kit has a break-in apply when a service is new or changes its kind, day or reading (a day decides whether it is from the service book, and which service is the kit's first), so one saved before them still saves unchanged; restoring a service from the trash dated before a break-in logged since is refused too. Restoring (Undo) otherwise puts a service back as it was: it checks its reading against the services logged since, the service book's no parts or labour, and the kit's one break-in, its first; not the kinds the kit offers (the window, whether it has a break-in or an intermediate service, an intermediate first), which a delete or a kit change may leave as a restore does, judged as above (B7, L13; a break-in under a cleared Break-in at, or an intermediate on a kit no longer on Halfway, is a service the warranty doesn't judge as one). A break-in saved overdue before the 10% rule, or a Full saved in the window before the window rule, still saves while its kind and reading stay. Services with an archived kit or vehicle are refused too; one before the purchase is from the service book, with its own rules ([data-model.md](data-model.md)), checked first: a reading past the purchase reading is refused for that, not for what the kit says about it. The edit form of a break-in always offers Break-in, checked. An inspection has none of the order rules: it may come before the break-in, between any two services, or from the service book, and restoring one checks nothing about the kit's kinds; Log service offers Inspection whenever the kit has inspections (and on the edit of one, always).

**The kit form** (`KitInput.Validate`):

| Kit | Message |
|---|---|
| Distance 0 or less | Distance must be greater than zero |
| Time 0 or less | Time must be greater than zero |
| Halfway with no distance or time | Enter a distance or time: the intermediate service comes halfway through it |
| Halfway with an odd distance | Enter an even distance: the intermediate service comes halfway through it |
| Halfway with an odd time and no distance | Enter an even number of months: the intermediate service comes halfway through the time |
| Break-in at without a distance | Enter the distance: the break-in comes before it |
| Break-in at 0 | Break-in reading must be more than 0 |
| Break-in at at or past halfway (with halfway) | The break-in comes before the first 5 000 km: with Halfway, the intermediate service is due there |
| Break-in at at or past the first inspection's step (with inspections) | The break-in comes before the first 5 000 km: the first inspection is due there |
| Break-in at at or past the distance | The break-in comes before the first 10 000 km |
| Required by the warranty with no distance or time | Enter a distance or time: the warranty asks for the job at its interval |
| More than 3 inspections | Choose up to 3 inspections |
| Inspections with Halfway (a post the form can't make: one choice) | Choose Halfway or inspections, not both |
| Inspections with no distance or time | Enter a distance or time: the inspections divide it |
| Inspections with a distance that doesn't divide evenly | Enter a distance that divides into 3 equal steps: an inspection comes at each |
| Inspections with months that don't divide evenly | Enter a number of months that divides into 3 equal steps: an inspection comes at each |

The form asks **Between full services: None · Halfway · Inspections** in one choice, with **How many (1 · 2 · 3)** beside it for Inspections and the intermediate parts under it for Halfway; the server drops what the choice doesn't keep (`between`, `inspections`; CHECKs in the migration hold the cap, one or the other, an interval and whole steps).

A Break-in at at or below the vehicle's purchase reading saves: the kit has no break-in on the vehicle, unless its first service is from the service book and read by Break-in at + 10%, or is a break-in logged (`Kit.HasBreakIn`). The vehicle form may raise the purchase reading past a kit's Break-in at. A break-in logged stays one either way, judged by the new numbers (lowered past it, the warranty counts it overdue, as on a vehicle bought new). Break-in at cleared, the kit has no break-in: one logged keeps its kind (its edit form keeps it), and counts only as the first Full when it was done that close to the year (`BreakInIsFull`). A kit ticked Required by the warranty can't be archived, an archived kit can't be ticked, and a kit's vehicle can't change (above).

## Decisions

Settled with the owner, each checked by a run of the matrix; reopen one only with a new case.

- 2026-11-23: the warranty, not the kit, decides strict or taking turns; the switch is the day after its end.
- 2026-11-24: one halfway intermediate (an even distance), counted from the last service like a trip meter; no schedule counts from the break-in (the manual's intervals run from new); one break-in, the kit's first service.
- 2026-11-26 (the matrix, an independent review and a fresh-eyes review; explainer <https://claude.ai/artifact/GYB4vn83UCCw3eEMVXNZ7V>): Warranty lost from history, for kits ticked Required by the warranty; the grace 10% of the distance and 30 days, uncapped (dealers tolerate about that; KTM's terms state none); lost works as no warranty at once and stays lost; every miss is listed in a red card, the earliest named; the Full takes over in the last quarter in both modes; Break-in at is below halfway; an intermediate can't be a break-in kit's first service; a ticked kit can't be archived (untick it first); editing a ticked kit's numbers re-judges its history (documented, not prevented); while the break-in is waited for, the Full counts the kit's own interval; Log service offers Break-in until one is logged; Duplicate starts unticked.
- 2026-11-27 (halfway by time): a kit with a time only can have an intermediate, at half the time (an even number of months); with a distance it stays at half the distance and the full time (halving the time on every kit would move GreyJoy's to 6 months). The form's section is **Interval**: **Distance (km)**, **Time (months)**.
- 2026-11-27 (the review before the deploy): an archived kit can't be ticked; a kit stays with its vehicle (Duplicate for another); the break-in window replaced the Full counting as the break-in; a reading passed with nothing logged is dated by the first service logged past it.
- 2026-11-27 (the Start; prototype and scan: <https://claude.ai/artifact/5FHLTrJYVD1SAvpE9fECCe>): before the first service with a kit, its schedules and the warranty's Full chain count from the manual's milestones, from 0 and **First registered on**, not from the purchase (a dealer resets the dash at every service, and so does Pitbox after the user's first). The vehicle form asks **Bought: New · Used or demo**; an empty `first_registered_on` means New, at 0 (a CHECK). The break-in's due soon stays half of what is left from the purchase reading.
- 2026-11-27 (the grace on the card): applied, never shown; the card says "Was due by" the limits missed and what happened.
- 2026-12-06 (the service book; matrix v9, mockup <https://claude.ai/artifact/94zHFLKTEFPFUrErWUi5Qi>): a previous owner's services may be logged, dated before the purchase, with no parts or labour (history is worked out from the date, never stored); the book is judged as a dealer reads it, and a gap clears by logging the missing service; the kit's first logged service is never judged (F2); the break-in window holds in the book (F1: a first Full inside it is entered as Break-in or a stamp; F3: a break-in past it says how overdue, "log it as Full"); a kit service dated before the kit's break-in is refused (F4); lists of one vehicle put the book under "Previous owners".
- 2026-12-07 (sweep, matrix v10): a break-in logged first stays one when Break-in at or the purchase reading changes past it (`breakInOn`); the kit's kinds are checked when a service's day moves too; a service's side of the purchase is checked first, and an edit moving one with parts or labour before the purchase keeps them for the store to refuse; a previous owner's break-in counts as the first Full as on a bike bought new (`breakInStart`). Stated, not changed: a delete, a restore, moving a service off its kit or a kit edit may leave a Full first in the window (B7), an intermediate first (L13), or a kind the kit no longer has; the store's fuzz found no other way to break a rule.
- 2026-12-09 (inspections; matrix v11, its Inspections section; kit form mockup <https://claude.ai/artifact/DqxpGB4axVxNLkB9WCBPJn>): their own kind, not Halfway, one or the other per kit (two kits cover both); up to 3, at equal steps of the distance and the time; the Full takes over within half a step; never for the warranty; no parts, while Log service keeps Parts used for a top-up with its own note; FI3 kept (above); the kit form is option B, Kind and How many as segmented controls. The independent review the same day: an inspection is next when it comes first by reading or by date (`dueBefore`; requiring both skipped a used vehicle's inspections for over two years), a previous cycle's inspections from the book don't count for this one, and a kit's row shows the Full's parts while an inspection is next.

## Tests

- `internal/stock/inspections_test.go`: `TestInspections` (the grid, the half-step window by distance and by days, after a Full, no parts), `TestInspectionWindow` (a quarter, a sixth, an eighth), `TestInspectionsWaitForBreakIn`, `TestInspectionsOnAUsedVehicle`, `TestInspectionsFromBeforeTheStart`, `TestInspectionsValidate`; `internal/store/inspections_test.go`: `TestInspectionsStore` (the refusal, the loads leaving them out, before the break-in, restored, a kit dropping them), `TestInspectionsLeaveTheWarrantyAlone`; over HTTP, `internal/web/inspections_test.go`: `TestInspectionsWebFlow`.
- `internal/stock/kits_test.go`: `TestFullAndHalfService`, `TestBreakIn`, `TestBreakInWaitOwnInterval`, `TestBreakInWindow`, `TestHalfwayByTime`, `TestFullTakesOver`, `TestScheduleStart` (the milestones), `TestServiceBook`, `TestHasBreakInWithServiceBook`, `TestBookBreakInIsFull`.
- `internal/stock/warranty_test.go`: `TestWarrantyLost` (the grace edges), `TestWarrantyLostSchedulesInTurns`, `TestWarrantyLostNamesTheEarliestMiss`, `TestWarrantyMisses` (every miss, `lostOn` and the grace edge), `TestWarrantyMissesFromStart`, `TestWarrantyFromServiceBook`, `TestKitWarrantyEachFromItsOwnStart`.
- `internal/store/archive_test.go`: `TestArchiveKitRequiredByWarranty` (also: an archived kit can't be ticked).
- `internal/store/services_test.go`: `TestKitStaysWithItsVehicle`, `TestServiceBeforeItsBreakIn`, `TestBreakInAtBelowThePurchase`; `vehicles_test.go`: `TestServiceBookServices`; `locks_test.go`: `TestSavingAKitAndLoggingAServiceWithItTakeTurns`.
- `internal/db/migrations_test.go`: `TestHalfwayByTimeMigration`, `TestBoughtNewMigration`.
- `internal/stock/validate_test.go`: the kit form rows above.
- Over HTTP, `internal/web/warranty_test.go`: `TestBought`, `TestBreakIn`, `TestBreakInLateRefused`, `TestBreakInWindowOverHTTP`, `TestBreakInMarkedOnEdit`, `TestBreakInBackfill`, `TestServiceBeforeItsBreakIn`, `TestWarrantyLostAndBackfilled`, `TestWarrantyLostHistory`, `TestWarrantyLostCard`, `TestArchiveRequiredKit`, `TestKitStaysWithItsVehicle`, `TestHalfwayByTime`, `TestWarrantyDecidesKitSchedule`; `servicebook_test.go`: `TestServiceBookOverHTTP`, `TestServiceBookWarranty`, `TestBreakInEditKeepsItsKind`, `TestServiceBookMovedByItsDay`, `TestServiceBookFloorFirst`, `TestServiceBookEditKeepsLabour`, `TestBreakInWindowLeftByDelete`.
- e2e, `e2e/tests/garage.spec.ts`: "a missed service the warranty asks for shows in a red card", "a service from before the purchase is logged from the service book" (and the page-wide tests then measure the card and the Previous owners line).
- The full scan (the matrix's last section): every kit shape `KitInput.Validate` accepts × every kind of vehicle the vehicle form can save (New at 0; Used or demo bought at 0 to 31 000 km and first registered the same day to almost five years before, on a 31st or a 29 Feb) × riders on time, late inside the grace and late past it, every day for four years, against R1–R12 and N1–N3 (what is due first falls after the purchase; a vehicle bought New behaves as at 5e62f20, checked by a second build of the old code; no warranty miss has a limit before the purchase), with a throwaway harness run through `go run -overlay`.

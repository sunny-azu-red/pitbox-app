import { chromium, expect, test, type Dialog, type Locator, type Page, type Request, type TestInfo } from "@playwright/test";
import * as zlib from "node:zlib";

// One realistic walk through the app, using the inventory from the
// original request. Tests run in order and build on each other.
test.describe.configure({ mode: "serial" });

type ItemSpec = {
  brand?: string;
  name: string;
  volume?: boolean;
  qty: string;
  qtyUnit?: "pcs" | "ml" | "l" | "floz" | "qt";
  min?: string;
  vehicles: string[];
  category?: string;
  skus?: { code: string; kind?: string; brand?: string; pack?: string; packUnit?: "pcs" | "ml" | "l" | "g" | "kg" }[];
};

const exact = (s: string) => new RegExp(`^\\s*${s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}\\s*$`);

// The projects (playwright.config.ts): a phone has the tab bar and its
// More sheet; desktop and laptop the sidebar.
const phone = (t: TestInfo) => !!t.project.use.isMobile;
// lastReading is the reading an odometer's placeholder shows.
const lastReading = async (box: Locator) => ((await box.getAttribute("placeholder")) ?? "").replace(/\D/g, "");

// The widths a sweep of every form checks, besides the project's own: the
// two columns a form has between a laptop window and a phone, at 1100px
// and 900px. The same Chrome at the same size measures the same, so the
// 2K screen checks one and the laptop the other, instead of both each.
const widths = (t: TestInfo) => (phone(t) ? [0] : t.project.name === "desktop" ? [0, 1100] : [0, 900]);

// The phone reads barcodes, as the Pixel does: a stand-in BarcodeDetector
// (it reads window.scanCode, once set) and a camera that films a canvas
// (each stream it gives is kept in window.streams).
// So every phone test sees the scan buttons, the layout checks too.
test.beforeEach(async ({ page }, testInfo) => {
  if (!phone(testInfo)) return;
  await page.addInitScript(() => {
    const w = window as any;
    w.BarcodeDetector = class {
      static getSupportedFormats() { return Promise.resolve(["ean_13", "ean_8", "upc_a"]); }
      detect() { return Promise.resolve(w.scanCode ? [{ rawValue: w.scanCode, format: "ean_13" }] : []); }
    };
    navigator.mediaDevices.getUserMedia = async () => {
      const canvas = document.createElement("canvas");
      canvas.width = 64;
      canvas.height = 48;
      const g = canvas.getContext("2d")!;
      let n = 0;
      setInterval(() => { g.fillStyle = n++ % 2 ? "#333" : "#444"; g.fillRect(0, 0, 64, 48); }, 50);
      const stream = canvas.captureStream(20);
      (w.streams ??= []).push(stream);
      return stream;
    };
  });
});

// A field by its label. Exact, since a label's "?" hint is a button named
// "More about <label>", which a loose match finds too.
const field = (scope: Page | Locator, label: string) => scope.getByLabel(label, { exact: true });

// A button in the page header, from its ⋯ menu when it went in there
// because the buttons don't fit (design.md#header-buttons): ⋯ opens first.
async function headAction(page: Page, role: "link" | "button", name: string | RegExp, exact = false): Promise<Locator> {
  const head = page.locator(".page-head");
  const more = head.locator(".more-btn");
  if (await more.isVisible() && (await head.locator(".head-more").getByRole(role, { name, exact, includeHidden: true }).count()) > 0) {
    await more.click();
    const menu = head.locator(".head-more");
    await expect(menu).toBeVisible();
    // Done sliding in first (app.css .head-more). Clicked while it moves, on
    // a slow machine Playwright retries and scrolls the page to bring the
    // button into view; the menu, anchored to ⋯, moves with the page, the
    // click lands beside it and closes it, and the button never shows again.
    await menu.evaluate((el) => Promise.allSettled(el.getAnimations().map((a) => a.finished)));
  }
  return head.getByRole(role, { name, exact });
}

// Picks an item in a part row: types its name and picks it from the list.
async function pickPart(input: Locator, name: string) {
  await input.fill(name);
  await input.page().getByRole("listbox").getByRole("option").filter({ has: input.page().locator(".combo-text", { hasText: exact(name) }) }).click();
}

// A kit or service form's Vehicle: its chip.
async function pickVehicle(page: Page, name: string) {
  await page.locator("#vehicle_id label.chip-toggle").filter({ hasText: exact(name) }).click();
}

// Shows a kit form's halfway service: it comes halfway through the
// distance, so its section shows once one is entered; then Halfway picked.
async function showBetween(page: Page) {
  const distance = page.locator("#interval_distance");
  if (!(await distance.count())) return;
  if (!(await distance.inputValue())) await distance.fill("8000");
  await between(page, "Halfway");
}

// Picks what comes between a kit's full services: None, Halfway or
// Inspections.
async function between(page: Page, kind: string) {
  await page.locator("#between-section .segmented label").filter({ hasText: exact(kind) }).click();
}

// The headings of an open item list, in order.
const listGroups = (page: Page) => page.getByRole("listbox").locator(".combo-group").allTextContents();

// Every vehicle has what its owner knows (the odometer and purchase are
// required; make, model, year and VIN only shown): here bought used on
// 1 Mar 2024 at its current reading, first registered that day, so a kit
// never done is overdue by its months and on track by its distance,
// whatever the day the tests run.
async function addVehicle(page: Page, name: string, odometer: string, warrantyEndsOn?: string) {
  await page.goto("/garage/new");
  await field(page, "Name").fill(name);
  await page.locator("label", { hasText: exact("Motorcycle") }).click();
  const [make, ...model] = name.split(" ");
  await field(page, "Make").fill(make);
  await field(page, "Model").fill(model.join(" "));
  await field(page, "Year").fill("2023");
  // A made-up VIN of 17, one per model (no I, O or Q).
  await field(page, "VIN").fill(("SMPE2E" + model.join("").toUpperCase().replace(/[^A-Z0-9]/g, "").replace(/[IOQ]/g, "X")).padEnd(17, "0").slice(0, 17));
  await page.getByRole("textbox", { name: "Odometer (km)", exact: true }).fill(odometer);
  await field(page, "Purchased on").fill("2024-03-01");
  await page.locator("label", { hasText: exact("Used or demo") }).click();
  await page.getByRole("textbox", { name: "Odometer at purchase (km)", exact: true }).fill(odometer);
  await field(page, "First registered on").fill("2024-03-01");
  if (warrantyEndsOn) {
    // Its fields show once the box is ticked.
    await expect(page.getByLabel("Warranty ends on")).toBeHidden();
    await page.getByLabel("Has a warranty").check();
    await page.getByLabel("Warranty ends on").fill(warrantyEndsOn);
  }
  await page.getByRole("button", { name: "Save vehicle" }).click();
  await expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
}

async function addItem(page: Page, it: ItemSpec) {
  await page.goto("/items/new");
  await page.getByLabel("Name", { exact: true }).fill(it.name);
  if (it.brand) await page.getByLabel("Brand", { exact: true }).fill(it.brand);
  if (it.volume) await page.locator("label", { hasText: exact("Volume") }).click();
  await page.getByLabel("In stock").fill(it.qty);
  if (it.qtyUnit) await page.locator('select[name="quantity_unit"]').selectOption(it.qtyUnit);
  if (it.min) await field(page, "Keep at least").fill(it.min);
  if (it.category) await page.getByLabel("Category").fill(it.category);
  for (const v of it.vehicles) {
    await page.locator("label.chip-toggle").filter({ hasText: exact(v) }).click();
  }
  for (const [i, sku] of (it.skus ?? []).entries()) {
    await page.locator('input[name="sku_code"]').nth(i).fill(sku.code);
    if (sku.kind) await page.locator('select[name="sku_kind"]').nth(i).selectOption(sku.kind);
    if (sku.brand) await page.locator('input[name="sku_brand"]').nth(i).fill(sku.brand);
    if (sku.pack) await page.locator('input[name="sku_pack"]').nth(i).fill(sku.pack);
    if (sku.packUnit) await page.locator('select[name="sku_pack_unit"]').nth(i).selectOption(sku.packUnit);
  }
  await page.getByRole("button", { name: "Save item", exact: true }).click();
  await expect(page.locator(".flash-success")).toContainText("Added");
}

function row(page: Page, name: string) {
  return page.locator(".item-row").filter({ hasText: name });
}

// A figure on an item's Prices card: "Last", "Lowest" or "Average".
function priceFigure(page: Page, name: string) {
  return page.locator(`.price-figures dt:text-is("${name}") + dd`);
}

// lastPrice is the facts' Last price, which an item bought once has in place
// of the Prices card.
function lastPrice(page: Page) {
  return page.locator('.facts dt:text-is("Last price") + dd');
}

// buy adds a purchase on the item's page, which is open.
async function buy(page: Page, on: string, amount: string, total: string, shop: string) {
  const bought = page.locator("#panel-bought");
  await bought.getByLabel("Amount bought").fill(amount);
  await bought.getByLabel("Bought on").fill(on);
  await field(bought, "Total price (EUR)").fill(total);
  await bought.getByLabel("Shop").fill(shop);
  await bought.getByRole("button", { name: "Add to stock" }).click();
  await expect(page.locator(".flash-success")).toContainText("Bought");
}

// An item bought ten times at three shops, for the tests of every page and
// of the Prices card.
const PRICED = "Hose Clamp";
async function priced(page: Page): Promise<string> {
  await page.goto("/stock?q=" + encodeURIComponent(PRICED));
  return (await row(page, PRICED).getByRole("link").first().getAttribute("href"))!;
}

test("set up vehicles and the example inventory", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByText("Welcome to Pitbox")).toBeVisible();

  await addVehicle(page, "KTM 390", "11200", "2028-03-01");
  await addVehicle(page, "KTM 1290", "24500");

  const ktm390: ItemSpec[] = [
    { brand: "KTM", name: "Rear Brake Pads", qty: "1", vehicles: ["KTM 390"], skus: [{ code: "50113090000", brand: "KTM" }] },
    { brand: "KTM", name: "Fuel Filter", qty: "1", vehicles: ["KTM 390"] },
    { brand: "KTM", name: "Air Filter", qty: "1", vehicles: ["KTM 390"] },
    { brand: "KTM", name: "Oil Filter", qty: "1", min: "1", vehicles: ["KTM 390"], skus: [{ code: "50138015000", brand: "KTM" }] },
    { brand: "KTM", name: "Oil Screen 1 O-Ring", qty: "2", vehicles: ["KTM 390"] },
    { brand: "KTM", name: "Oil Screen 2 O-Ring", qty: "3", vehicles: ["KTM 390"] },
    {
      brand: "Silkolene", name: "15W50 PRO 4 XP", volume: true, qty: "525", qtyUnit: "ml", vehicles: ["KTM 390"], category: "Oil & Fluids",
      skus: [
        { code: "SK-80085", kind: "manufacturer", brand: "Silkolene", pack: "1", packUnit: "l" },
        { code: "SK-80086", kind: "manufacturer", brand: "Silkolene", pack: "4", packUnit: "l" },
        { code: "SK-80087", kind: "manufacturer", brand: "Silkolene", pack: "20", packUnit: "l" },
        { code: "SK-80088", kind: "manufacturer", brand: "Silkolene", pack: "60", packUnit: "l" },
      ],
    },
  ];
  const ktm1290: ItemSpec[] = [
    { brand: "KTM", name: "Rear Brake Pads (1290)", qty: "1", vehicles: ["KTM 1290"] },
    { brand: "Hiflofiltro", name: "Oil Filter", qty: "1", vehicles: ["KTM 1290"], skus: [{ code: "XF-650", kind: "manufacturer", brand: "Hiflofiltro" }] },
    { brand: "KTM", name: "Oil Screen 1+2 O-Ring", qty: "6", vehicles: ["KTM 1290"] },
    { brand: "Motorex", name: "10W50 Power Synt 4T", volume: true, qty: "1.5", qtyUnit: "l", vehicles: ["KTM 1290"] },
  ];
  const both: ItemSpec[] = [
    { brand: "KTM", name: "Oil Filter O-Ring", qty: "6", vehicles: ["KTM 390", "KTM 1290"] },
    { brand: "Motorex", name: "M3.0 Ready To Use", volume: true, qty: "640", qtyUnit: "ml", vehicles: ["KTM 390", "KTM 1290"] },
  ];
  for (const it of [...ktm390, ...ktm1290, ...both]) await addItem(page, it);

  await page.goto("/");
  await expect(page.locator(".tile").filter({ hasText: "Items" })).toContainText("13");
});

// A vehicle's distance unit (km to start) labels its distances, and the
// form's labels follow it as it is switched, before anything is saved.
test("a vehicle's distance unit relabels its form as it changes", async ({ page }, testInfo) => {
  await page.goto("/garage/new");
  await expect(page.locator('input[name="distance_unit"][value="km"]')).toBeChecked();
  await page.locator("label", { hasText: exact("Used or demo") }).click();
  await page.getByLabel("Has a warranty").check();
  const labels = (unit: string) => [`Odometer (${unit})`, `Odometer at purchase (${unit})`, `Warranty ends at (${unit})`];
  for (const name of labels("km")) await expect(page.getByRole("textbox", { name, exact: true })).toBeVisible();
  // A short form beside the example, where a keyboard can type one.
  const example = (plain: string, short: string) => (phone(testInfo) ? plain : `${plain} or ${short}`);
  await expect(page.getByRole("textbox", { name: "Odometer (km)", exact: true })).toHaveAttribute("placeholder", example("e.g. 12500", "12.5k"));
  await page.locator("label", { hasText: exact("mi") }).click();
  for (const name of labels("mi")) await expect(page.getByRole("textbox", { name, exact: true })).toBeVisible();
  // The examples follow: 7 800 mi, not 12 500.
  await expect(page.getByRole("textbox", { name: "Odometer (mi)", exact: true })).toHaveAttribute("placeholder", example("e.g. 7800", "7.8k"));
  await expect(page.getByRole("textbox", { name: "Warranty ends at (mi)", exact: true })).toHaveAttribute("placeholder", "e.g. 60000");
  // The section's note says it too ("from 0 mi"): the unit is generated text.
  const noteUnit = page.locator(".hint .unit").first();
  await expect.poll(() => noteUnit.evaluate((e) => getComputedStyle(e, "::before").content)).toBe('"mi"');
  await page.locator("label", { hasText: exact("km") }).click();
  for (const name of labels("km")) await expect(page.getByRole("textbox", { name, exact: true })).toBeVisible();
  // Log service names no unit until a vehicle is picked, then its own.
  await page.goto("/services/new");
  await expect(page.getByRole("textbox", { name: "Odometer", exact: true })).toBeVisible();
  await page.locator("#vehicle_id label.chip-toggle").first().click();
  await expect(page.getByRole("textbox", { name: "Odometer (km)", exact: true })).toBeVisible();
});

// A volume or weight is metric or US imperial, as the unit picked beside
// In stock says; the form's other unit pickers follow it, so an item keeps
// to one system (nothing is converted between them).
test("an item's units keep to one system", async ({ page }) => {
  await page.goto("/items/new");
  await page.locator("label", { hasText: exact("Volume") }).click();
  const qty = page.locator('select[name="quantity_unit"]');
  const min = page.locator('select[name="min_unit"]');
  await expect(qty.locator("option:not([hidden])")).toHaveText(["ml", "L", "fl oz", "qt", "gal"]);
  await qty.selectOption("qt");
  await expect(min).toHaveValue("floz");
  await min.selectOption("l");
  await expect(qty).toHaveValue("ml");
  // Shown in follows a new item's In stock unit: a US one is kept (5 qt
  // reads 5 qt, not 1.25 gal), a metric one is Auto (640 ml, then 1.64 L).
  // It offers Auto and In stock's system; picked by hand, it stays.
  const shown = page.locator("#shown_in");
  await expect(shown).toHaveValue("");
  await expect(shown.locator("option:not([hidden])")).toHaveText(["Auto", "ml", "L"]);
  // Its "?" gives a volume's examples, a weight's under Weight.
  const tipText = async () => page.locator("#shown-tip .float-box").evaluate((e) =>
    [...e.childNodes].filter((n) => n.nodeType === Node.TEXT_NODE || getComputedStyle(n as Element).display !== "none").map((n) => n.textContent).join(""));
  expect(await tipText()).toBe("Auto reads an amount in the largest unit that fits it: 640 ml, then 1.64 L. A unit picked here is kept, as on a US label: 32 fl oz stays 32 fl oz, not 1 qt.");
  await page.locator("label", { hasText: exact("Weight") }).click();
  expect(await tipText()).toBe("Auto reads an amount in the largest unit that fits it: 400 g, then 1.4 kg. A unit picked here is kept, as on a US label: 16 oz stays 16 oz, not 1 lb.");
  await page.locator("label", { hasText: exact("Volume") }).click();
  await qty.selectOption("qt");
  await expect(shown).toHaveValue("qt");
  await expect(shown.locator("option:not([hidden])")).toHaveText(["Auto", "fl oz", "qt", "gal"]);
  await qty.selectOption("gal");
  await expect(shown).toHaveValue("gal");
  await min.selectOption("l");
  await expect(qty).toHaveValue("ml");
  await expect(shown).toHaveValue("");
  await shown.selectOption("l");
  await qty.selectOption("ml");
  await qty.selectOption("l");
  await expect(shown).toHaveValue("l");
  await qty.selectOption("ml");
  // A new SKU's pack unit is the one above it.
  const packs = page.locator('select[name="sku_pack_unit"]');
  await packs.first().selectOption("qt");
  await page.locator('input[name="sku_code"]').first().fill("0-77");
  await expect(packs.nth(1)).toHaveValue("qt");
  // Pieces: one unit, so each box is locked: no chevron, nothing opens it,
  // out of the tab order, and still posted.
  await page.locator("label", { hasText: exact("Pieces") }).click();
  await expect(qty.locator("option:not([hidden])")).toHaveText(["pcs"]);
  await expect(qty.locator("hr")).toBeHidden();
  // Pieces read in pcs: no Shown in, which still posts Auto.
  await expect(shown).toBeHidden();
  await expect(shown).toHaveValue("");
  for (const sel of [qty, min, packs.first(), packs.nth(1)]) {
    await expect(sel).toHaveValue("pcs");
    await expect(sel).toHaveAttribute("aria-disabled", "true");
    await expect(sel).toHaveAttribute("tabindex", "-1");
    await expect(sel).toHaveCSS("background-image", "none");
    await expect(sel).toHaveCSS("pointer-events", "none");
  }
  await page.locator("label", { hasText: exact("Volume") }).click();
  await expect(qty).not.toHaveAttribute("aria-disabled");
  await expect(qty).not.toHaveAttribute("tabindex");

  // A saved volume item's edit form offers its units from the start, not
  // only after Counted in is clicked.
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/stock?q=15W50");
  await page.locator(".item-row a.item-name").first().click();
  await (await headAction(page, "link", "Edit", true)).click();
  await expect(qty.locator("option:not([hidden])")).toHaveText(["ml", "L", "fl oz", "qt", "gal"]);
  await expect(min.locator("option:not([hidden])")).toHaveText(["ml", "L", "fl oz", "qt", "gal"]);
  await expect(shown.locator("option:not([hidden])")).toHaveText(["Auto", "ml", "L"]);
  // Its lists are the themed ones (customizable select), not Chrome's own,
  // whose separator ignores the page's hairline.
  for (const sel of await page.locator("select.input").all()) {
    expect(await sel.evaluate((e) => getComputedStyle(e).appearance)).toBe("base-select");
  }

  // A typed number keeps its unit: a qt pack under 4 L doesn't make it
  // 4 fl oz (saving refuses the mix at In stock); an empty box follows.
  await page.goto("/items/new");
  await page.locator("label", { hasText: exact("Volume") }).click();
  await page.getByLabel("In stock").fill("4");
  await qty.selectOption("l");
  await packs.first().selectOption("qt");
  await expect(qty).toHaveValue("l");
  await expect(min).toHaveValue("floz");
  // A unit typed after the number is picked beside it, and the empty
  // boxes follow it.
  await field(page, "Keep at least").fill("");
  await page.getByLabel("In stock").fill("5 qt");
  await page.getByLabel("In stock").press("Tab");
  await expect(qty).toHaveValue("qt");
  await page.getByLabel("In stock").fill("2 L");
  await page.getByLabel("In stock").press("Tab");
  await expect(qty).toHaveValue("l");
  await expect(min).toHaveValue("ml");
  // Counted in keeps the system: fl oz becomes oz, not g.
  await qty.selectOption("floz");
  await page.locator("label", { hasText: exact("Weight") }).click();
  await expect(qty).toHaveValue("oz");
  expect(errors).toEqual([]);
});

// Bought decides what the purchase holds: nothing is picked to start, New
// was at 0 and registered when bought (no fields for them), Used or demo
// asks for both.
test("a vehicle's Bought shows the purchase reading and registration only when used", async ({ page }) => {
  await page.goto("/garage/new");
  const at = page.getByRole("textbox", { name: "Odometer at purchase (km)", exact: true });
  const reg = field(page, "First registered on");
  await expect(page.locator('input[name="bought"]:checked')).toHaveCount(0);
  // The type starts on Motorcycle.
  await expect(page.locator('input[name="kind"]:checked')).toHaveValue("motorcycle");
  await expect(at).toBeHidden();
  await expect(reg).toBeHidden();
  await field(page, "Name").fill("Bought test");
  await page.getByRole("button", { name: "Save vehicle" }).click();
  await expect(page.locator("#bought-err")).toHaveText("Choose New or Used or demo");
  await expect(page.locator("#kind-err")).toHaveCount(0);

  await page.locator("label", { hasText: exact("Used or demo") }).click();
  await expect(at).toBeVisible();
  await expect(reg).toBeVisible();
  await page.getByRole("button", { name: "Save vehicle" }).click();
  await expect(page.locator("#first_registered_on-err")).toHaveText("First registered on is required");
  await expect(page.locator('input[name="bought"][value="used"]')).toBeChecked();

  await page.locator("label", { hasText: exact("New") }).click();
  await expect(at).toBeHidden();
  await expect(reg).toBeHidden();
});

test("filter stock by vehicle and copy it as text", async ({ page, context }, testInfo) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/stock");
  await expect(page.locator(".section")).toHaveCount(3);

  await page.locator("#filters label.chip-toggle").filter({ hasText: exact("KTM 390") }).click();
  await expect(page).toHaveURL(/[?&]v=\d+/);
  await expect(page.locator(".section")).toHaveCount(2);
  await expect(page.locator(".section").first()).toContainText("Silkolene");
  await expect(page.locator(".section-shared")).toContainText("M3.0 Ready To Use");
  await expect(page.locator("#results")).not.toContainText("Hiflofiltro");
  await page.screenshot({ path: testInfo.outputPath("stock-ktm390.png"), fullPage: true });

  // A link to the text, which JS copies instead of opening.
  const copy = page.getByRole("link", { name: "Copy as text" });
  await copy.click();
  await expect(copy).toHaveAttribute("data-copied", /KTM 390\n-{12}\n/);
  await expect(page.locator(".toast")).toContainText("Copied to clipboard");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain("525 ml - Silkolene 15W50 PRO 4 XP");
  const text = await copy.getAttribute("data-copied");
  expect(text).toContain("525 ml - Silkolene 15W50 PRO 4 XP");
  expect(text).toContain("KTM 390 + KTM 1290\n------------------\n6 pcs - KTM Oil Filter O-Ring\n640 ml - Motorex M3.0 Ready To Use");
  expect(text).not.toContain("Hiflofiltro");

  // Ticking a second vehicle offers "fits all" without a reload.
  await expect(page.getByText("Fits all")).toHaveCount(0);
  await expect(page.locator("#filter-all")).not.toHaveClass(/active/);
  await page.locator("#filters label.chip-toggle").filter({ hasText: exact("KTM 1290") }).click();
  await page.getByText("Fits all").click();
  await expect(page).toHaveURL(/match=all/);
  await expect(page.locator(".item-row")).toHaveCount(2);
  await expect(page.locator(".section-shared")).toContainText("Oil Filter O-Ring");

  // Search by SKU, with or without the dash.
  await page.goto("/stock");
  await page.locator("#q").fill("xf650");
  await expect(page.locator(".item-row")).toHaveCount(1);
  await expect(page.locator(".item-row")).toContainText("Hiflofiltro");

  // Only two part numbers show in a row; "+2 more" reveals the rest in place.
  const silk = page.locator(".item-row").filter({ hasText: "Silkolene" });
  await page.goto("/stock");
  await expect(silk.locator(".sku:visible")).toHaveCount(2);
  await silk.getByRole("link", { name: "Show 2 more SKUs" }).click();
  await expect(page).toHaveURL(/\/stock$/);
  await expect(silk.locator(".sku:visible")).toHaveCount(4);
  await expect(silk.getByRole("link", { name: "SK-80087" })).toBeFocused();

  // The category tag sits on the row and links to the filtered stock.
  await silk.getByRole("link", { name: "Oil & Fluids" }).click();
  await expect(page).toHaveURL(/cat=Oil(\+|%20)%26(\+|%20)Fluids/);
  await expect(page.locator(".item-row")).toHaveCount(1);

  // So do the row's vehicle chips (shown in the list view), like the
  // sidebar's; and it stays a list, also after a refresh.
  await stockAs(page, "List");
  await silk.getByRole("link", { name: "KTM 390", exact: true }).click();
  await expect(page).toHaveURL(/\/stock\?v=\d+$/);
  await expect(page.locator("h1")).toHaveText("KTM 390 stock");
  await expect(silk).toBeVisible();
  const list = page.locator("#results").getByRole("button", { name: "List", exact: true });
  await expect(list).toHaveAttribute("aria-pressed", "true");
  await page.reload();
  await expect(list).toHaveAttribute("aria-pressed", "true");
});

test("quick adjust and record a purchase", async ({ page }) => {
  await page.goto("/stock");
  const oil = row(page, "15W50 PRO 4 XP");
  await expect(oil.locator(".qty")).toHaveText("525 ml");
  await oil.getByRole("button", { name: /^Add 100 ml of/ }).click();
  await expect(row(page, "15W50 PRO 4 XP").locator(".qty")).toHaveText("625 ml");
  await row(page, "15W50 PRO 4 XP").getByRole("button", { name: /^Use 100 ml of/ }).click();
  await expect(row(page, "15W50 PRO 4 XP").locator(".qty")).toHaveText("525 ml");

  await row(page, "15W50 PRO 4 XP").getByRole("link").first().click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Silkolene 15W50 PRO 4 XP");
  const bought = page.locator("#panel-bought");
  await bought.getByLabel("Amount bought").fill("1");
  await bought.locator('select[name="amount_unit"]').selectOption("l");
  await field(bought, "Total price (EUR)").fill("18,50");
  await bought.getByLabel("Shop").fill("Moto shop");
  await bought.getByRole("button", { name: "Add to stock" }).click();
  await expect(page.locator("#item-qty")).toHaveText("1\u202f525 ml");
  await expect(page.locator("#history").locator("table")).toContainText("Moto shop");
});

test("fix a wrong price in the history", async ({ page }) => {
  await page.goto("/stock");
  await row(page, "15W50 PRO 4 XP").getByRole("link").first().click();
  const history = page.locator("#history");
  await history.locator("tr").filter({ hasText: "Moto shop" }).getByRole("link", { name: /Edit the purchase/ }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Edit purchase");
  await expect(field(page, "Total price (EUR)")).toHaveValue("18.50");
  await field(page, "Total price (EUR)").fill("16,50");
  await page.getByRole("button", { name: "Save purchase" }).click();
  await expect(page.locator(".flash-success")).toContainText("Saved the purchase");
  await expect(page.locator("#item-qty")).toHaveText("1\u202f525 ml");
  await expect(lastPrice(page)).toHaveText(/^16\.50\s*EUR \/ L$/);
});

test("plan an oil service, shop for what is missing and log it", async ({ page }, testInfo) => {
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 390") }) }).click();
  // Without one there is no next service, and the way to it is there.
  await page.locator(".vehicle-top").getByRole("link", { name: "Add a kit with an interval" }).click();

  await field(page, "Name").fill("Oil Service");
  await page.getByRole("textbox", { name: "Distance (km)", exact: true }).fill("7500");
  await page.getByLabel("Time (months)", { exact: true }).fill("12");
  const items = page.locator('input[name="line_item_text"]');
  const qtys = page.locator('input[name="line_qty"]');
  // The list puts the vehicle's items first, under their heading.
  await items.nth(0).fill("oil filter");
  const mine = page.getByRole("listbox").getByRole("group").first();
  await expect(mine).toHaveAccessibleName("For KTM 390");
  await expect(mine.getByRole("option").first()).toContainText("KTM Oil Filter");
  await pickPart(items.nth(0), "KTM Oil Filter");
  await qtys.nth(0).fill("1");
  // One empty row to start with; choosing its item adds the next.
  await pickPart(items.nth(1), "Silkolene 15W50 PRO 4 XP");
  await qtys.nth(1).fill("1.7 L");
  await pickPart(items.nth(2), "KTM Oil Screen 1 O-Ring");
  await qtys.nth(2).fill("1");
  await page.getByRole("button", { name: "Save kit" }).click();

  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Oil Service");
  const top = page.locator(".kit-hero");
  await expect(top).toContainText("1 part missing");
  // Never done: it counts from the purchase, 12 months ago and more.
  await expect(top.getByRole("heading")).toHaveText(/^Overdue by /);
  // Each part's stock against what the kit needs is a <meter>, red when short.
  const meters = page.locator("meter.meter");
  await expect(meters).toHaveCount(3);
  await expect(page.locator("meter.meter.short")).toHaveCount(1);
  const short = page.locator("meter.meter.short");
  expect(Number(await short.getAttribute("value"))).toBeLessThan(Number(await short.getAttribute("max")));
  await page.screenshot({ path: testInfo.outputPath("kit-short.png"), fullPage: true });

  // Offered at the top, beside what is missing, and under the parts.
  await expect(page.getByRole("button", { name: "Add to shopping list" })).toHaveCount(2);
  await top.getByRole("button", { name: "Add to shopping list" }).click();
  await expect(page.locator(".flash-success")).toHaveText(/Added Silkolene 15W50 PRO 4 XP to the shopping list/);
  // Both buttons are gone: the top and the part's own row say so.
  await expect(page.getByRole("button", { name: "Add to shopping list" })).toHaveCount(0);
  await expect(top.getByRole("link", { name: "On shopping list" })).toBeVisible();
  await expect(page.locator(".kit-lines tr", { hasText: "Silkolene" }).getByRole("link", { name: "On shopping list" })).toBeVisible();
  // The badge is the table's widest word: it still fits every phone.
  if (phone(testInfo)) {
    const size = page.viewportSize()!;
    for (const width of [400, 393, 384, 375, 368, 360]) {
      await page.setViewportSize({ width, height: size.height });
      expect(await page.locator(".scroll-x:has(.kit-lines)").first().evaluate((w) => w.scrollWidth - w.clientWidth), `the parts at ${width}px`).toBe(0);
    }
    await page.setViewportSize(size);
  }
  await page.goto("/shopping");
  const entry = page.locator(".list li").filter({ hasText: "Silkolene" }).first();
  await expect(entry).toContainText("175 ml");
  await entry.getByRole("link", { name: "Bought" }).click();
  await page.getByLabel("Amount bought").fill("4");
  await page.locator('select[name="amount_unit"]').selectOption("l");
  await page.getByRole("button", { name: "Add to stock" }).click();
  // Silkolene is on Auto, set up as 525 ml: 4 000 ml reads 4 L.
  await expect(page.locator(".flash-success")).toContainText("Bought 4 L of Silkolene");

  await page.goto("/services");
  await page.getByRole("link", { name: /Oil Service/ }).first().click();
  await expect(page.locator(".kit-hero")).toContainText("Parts ready");
  await page.locator(".page-head").getByRole("link", { name: "Log service" }).click();
  await page.getByRole("textbox", { name: "Odometer (km)", exact: true }).fill("12000");
  await page.getByRole("button", { name: "Save service" }).click();

  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Oil Service");
  await expect(page.locator("main")).toContainText("1.7 L"); // 1 700 ml on Auto
  await expect(page.locator("main")).toContainText("12\u202f000 km");

  await page.goto("/stock");
  await expect(row(page, "15W50 PRO 4 XP").locator(".qty")).toHaveText("3\u202f825 ml");
  await expect(row(page, "KTM Oil Filter").filter({ hasNotText: "O-Ring" }).locator(".qty")).toHaveText("0 pcs");

  await page.goto("/");
  await expect(page.locator("main")).toContainText("in 7\u202f500 km");
  await page.screenshot({ path: testInfo.outputPath("dashboard.png"), fullPage: true });
});

test("buy something new from the shopping list", async ({ page }) => {
  await page.goto("/shopping");
  await field(page, "Item").fill("Chain lube");
  await page.getByLabel("Quantity").fill("2");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.locator(".list li").filter({ hasText: "Chain lube" }).getByRole("link", { name: "Bought" }).click();
  await page.getByRole("link", { name: "Add to stock as a new item" }).click();

  await expect(page.getByLabel("Name", { exact: true })).toHaveValue("Chain lube");
  await expect(page.getByLabel("In stock")).toHaveValue("2");
  await field(page, "Total price (EUR)").fill("59,80");
  await page.getByLabel("Shop").fill("Moto shop");
  await page.getByRole("button", { name: "Save item", exact: true }).click();
  await expect(page.locator(".flash-success")).toContainText("Added Chain lube to stock");
  await expect(page.locator(".list li").filter({ hasText: "Chain lube" })).toHaveCount(0);

  await page.goto("/stock");
  await row(page, "Chain lube").getByRole("link").first().click();
  await expect(page.locator("#item-qty")).toHaveText("2 pcs");
  await expect(lastPrice(page)).toHaveText(/^29\.90\s*EUR \/ piece$/);
  await expect(page.locator(".prices")).toHaveCount(0);
});

test("Shopping's Item suggests your stock, and the units and the badge follow it", async ({ page }) => {
  await page.goto("/shopping");
  const onList = page.locator("section.card").filter({ has: page.getByRole("heading", { name: "On the list" }) }).locator(".list li");
  await expect(onList.filter({ hasText: "KTM Fuel Filter" })).toHaveCount(0);
  const item = field(page, "Item");
  const form = page.locator('form[action="/shopping"]');
  const itemID = form.locator('input[name="item_id"]');
  const unit = form.locator('select[name="quantity_unit"]');
  // What the text is, at the end of the box: the item's stock badge, New,
  // or "2 matches" (a sentence for screen readers, and in its hint).
  const status = page.locator("[data-item-status]");
  const isNew = async () => {
    const badge = status.locator("[data-new-status]");
    await expect(badge).toBeVisible();
    await expect(badge.locator('[aria-hidden="true"]')).toHaveText("New");
    await expect(badge.locator(".sr-only")).toHaveText("Not in stock: added as something new");
    await expect(badge).toHaveAttribute("data-hint", "Not in stock: added as something new");
    // Hovered, it shows that hint: nothing over it takes the pointer.
    const r = (await badge.boundingBox())!;
    expect(await page.evaluate(([x, y]) => document.elementFromPoint(x, y)?.closest("[data-new-status]") !== null, [r.x + r.width / 2, r.y + r.height / 2])).toBe(true);
    await expect(badge).not.toHaveCSS("pointer-events", "none");
  };

  // Typing lists the stock items it matches, with their stock, then
  // "Something new".
  await item.pressSequentially("silko");
  const list = page.getByRole("listbox");
  const oil = list.getByRole("option", { name: /^Silkolene 15W50 PRO 4 XP/ });
  await expect(oil.locator(".badge")).toContainText("in stock");
  await expect(list.getByRole("option").last()).toHaveText("Something new: “silko”");
  await isNew();

  // Picked: that item, its units and its stock badge.
  await oil.click();
  await expect(list).toBeHidden();
  await expect(item).toHaveValue("Silkolene 15W50 PRO 4 XP");
  await expect(itemID).not.toHaveValue("");
  // It is on Auto: the first unit above its base, L.
  await expect(unit).toHaveValue("l");
  await expect(unit.locator('option[value="pcs"]')).toBeDisabled();
  await expect(status.locator("[data-stock-level]")).toContainText("in stock");
  await expect(status.locator("[data-new-status], [data-many-status]")).toHaveCount(2);
  await expect(status.locator("[data-new-status]")).toBeHidden();
  // Its whole name on hover while the box cuts it, in the box's hint (the
  // field's own would be read twice by a screen reader), not while its list
  // is open.
  const itemBox = item.locator("xpath=..");
  await expect(itemBox).toHaveAttribute("data-hint", "Silkolene 15W50 PRO 4 XP");
  await expect(item).not.toHaveAttribute("data-hint");
  const pageHint = page.locator("#page-hint .float-box");
  await page.locator("main h1").hover();
  await item.evaluate((el) => { el.style.maxWidth = "60px"; });
  await itemBox.hover();
  await expect(pageHint).toBeVisible();
  await expect(pageHint).toHaveText("Silkolene 15W50 PRO 4 XP");
  await page.locator("main h1").hover();
  await expect(pageHint).toBeHidden();
  await item.evaluate((el) => { el.style.maxWidth = ""; });

  // Changed: something new again, and the unit the item chose goes back.
  await item.pressSequentially(" synthetic");
  await expect(itemID).toHaveValue("");
  await isNew();
  await expect(unit.locator('option[value="pcs"]')).toBeEnabled();
  // Something new may be counted in any unit; there is no "unit" entry.
  await expect(unit).toHaveValue("pcs");
  await expect(unit.locator('option[value=""]')).toHaveCount(0);
  await expect(unit).not.toHaveAttribute("aria-disabled");
  // A unit typed after the number is picked beside it.
  const quantity = page.getByLabel("Quantity");
  await quantity.fill("1 gal");
  await quantity.press("Tab");
  await expect(unit).toHaveValue("gal");
  await quantity.fill("");
  await unit.selectOption("pcs");
  // A unit picked by hand stays.
  await item.fill("Silkolene 15W50 PRO 4 XP");
  await expect(unit).toHaveValue("l");
  await unit.selectOption("ml");
  await item.fill("Chain wax");
  await expect(unit).toHaveValue("ml");

  // A name two items have: neither, until one is picked.
  await item.fill("oil filter");
  await expect(itemID).toHaveValue("");
  const many = status.locator("[data-many-status]");
  await expect(many).toBeVisible();
  await expect(status.locator("[data-new-status]")).toBeHidden();
  await expect(many.locator('[aria-hidden="true"]')).toHaveText("2 matches");
  await expect(many.locator(".sr-only")).toHaveText("2 items have this name: pick one, or it's added as something new");
  await expect(many).toHaveAttribute("data-hint", "2 items have this name: pick one, or it's added as something new");
  // The whole list's items in the stock page's sections, so the two tell
  // apart by their vehicle.
  await item.fill("oil filter");
  expect(await listGroups(page)).toEqual(["Only KTM 390", "Only KTM 1290", "Shared KTM 390 + KTM 1290"]);
  await item.press("Escape");
  // A vehicle's part offers its items and the General ones, For it: there
  // the name is its own.
  await page.getByRole("group", { name: "Filter by vehicle" }).getByRole("link", { name: "KTM 390" }).click();
  await expect(page).toHaveURL(/\/shopping\?v=\d+$/);
  await item.fill("oil filter");
  expect(await listGroups(page)).toEqual(["For KTM 390"]);
  await expect(itemID).not.toHaveValue("");
  await expect(status.locator("[data-many-status]")).toBeHidden();
  await expect(page.getByRole("listbox").getByRole("option", { name: /^Hiflofiltro/ })).toHaveCount(0);
  await item.fill("chain lube");
  expect(await listGroups(page)).toEqual(["General"]);
  await item.press("Escape");
  await page.goto("/shopping");

  // An item's exact name is that item, picked or not.
  await item.fill("ktm fuel filter");
  await expect(itemID).not.toHaveValue("");
  await expect(unit).toHaveValue("pcs");
  // Pieces: nothing to choose, so the unit is locked.
  await expect(unit).toHaveAttribute("aria-disabled", "true");
  await expect(status.locator("[data-stock-level]")).toBeVisible();
  await expect(list.getByRole("option", { name: /^Something new/ })).toHaveCount(0);
  await page.getByLabel("Quantity").fill("1");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await expect(page.locator(".flash-success")).toContainText("Added KTM Fuel Filter to the shopping list");
  const entry = onList.filter({ hasText: "KTM Fuel Filter" });
  await expect(entry.getByRole("link", { name: "KTM Fuel Filter" })).toHaveAttribute("href", /^\/items\/\d+$/);
  await entry.getByRole("button", { name: "Remove KTM Fuel Filter" }).click();
  await expect(entry).toHaveCount(0);
});

test("edit and delete items", async ({ page }) => {
  await page.goto("/stock?q=Fuel");
  await page.locator(".item-row a.item-name").first().click();
  await (await headAction(page, "link", "Edit", true)).click();
  await page.getByLabel("Location").fill("Garage");
  await page.getByRole("button", { name: "Save item", exact: true }).click();
  await expect(page.locator(".flash-success")).toContainText("Saved");
  await expect(page.locator("main")).toContainText("Garage");

  await (await headAction(page, "button", "Delete")).click();
  await expect(page).toHaveURL(/\/stock$/);
  await expect(page.locator(".flash-success")).toContainText("Deleted KTM Fuel Filter");
  await expect(page.locator("#results")).not.toContainText("Fuel Filter");
});

test("archive an item that a service still refers to", async ({ page }) => {
  const filterRow = () => row(page, "KTM Oil Filter").filter({ hasNotText: "O-Ring" });
  await page.goto("/stock");
  await filterRow().getByRole("link").first().click();
  const itemURL = page.url();
  await expect(page.locator(".page-head").getByRole("button", { name: "Delete", includeHidden: true })).toHaveCount(0);
  await (await headAction(page, "button", "Archive")).click();
  await expect(page.locator(".flash-success")).toContainText("Archived KTM Oil Filter");
  await expect(page.locator(".page-head")).toContainText("Archived");

  await page.goto("/stock");
  await expect(filterRow()).toHaveCount(0);

  // The logged oil service still lists it.
  await page.goto(itemURL);
  await page.locator('main a[href^="/services/"]').first().click();
  await expect(page.locator("main")).toContainText("KTM Oil Filter");

  // So does its edit form, with Archived in a badge beside the stock's: from
  // the server, and still there when the script draws the row's badges again.
  await (await headAction(page, "link", "Edit", true)).click();
  const field = page.locator('input[name="part_item_text"]').first();
  await expect(field).toHaveValue(/KTM Oil Filter/);
  const badges = page.locator("[data-stock-badge]").first().locator(".badge");
  await expect(badges).toHaveCount(2);
  await expect(badges.last()).toHaveText("Archived");
  await page.locator('input[name="part_qty"]').first().fill("2");
  await expect(badges).toHaveCount(2);
  await expect(badges.first()).toHaveAttribute("data-stock-level", "short");
  await expect(badges.last()).toHaveText("Archived");

  await page.goto(itemURL);
  await (await headAction(page, "button", "Restore")).click();
  await expect(page.locator(".flash-success")).toContainText("Restored KTM Oil Filter");
  await page.goto("/stock");
  await expect(filterRow()).toHaveCount(1);
});

test("fix a logged service", async ({ page }) => {
  await page.goto("/activity?kind=service");
  await page.locator('main a[href^="/services/"]').first().click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Oil Service");
  await (await headAction(page, "link", "Edit", true)).click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Edit service");
  await page.getByLabel("Labour cost").fill("120");
  await page.getByRole("button", { name: "Save service" }).click();
  await expect(page.locator(".flash-success")).toContainText("Saved Oil Service");
  await expect(page.locator('dt:text-is("Labour cost") + dd')).toHaveText("120.00 EUR");
  await expect(page.locator("main")).toContainText("1.7 L"); // 1 700 ml on Auto
});

test("undo a deleted service", async ({ page }) => {
  await page.goto("/stock");
  const before = await row(page, "15W50 PRO 4 XP").locator(".qty").textContent();
  await page.goto("/activity?kind=service");
  await page.locator('main a[href^="/services/"]').first().click();
  await (await headAction(page, "button", /Delete/)).click();
  await expect(page.locator(".flash-success")).toContainText("Deleted Oil Service");
  await page.locator(".flash").getByRole("button", { name: "Undo" }).click();
  await expect(page.locator(".flash-success")).toContainText("Restored Oil Service");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Oil Service");
  await page.goto("/stock");
  await expect(row(page, "15W50 PRO 4 XP").locator(".qty")).toHaveText(before as string);
});

test("restore a shopping list entry from the trash", async ({ page }) => {
  await page.goto("/shopping");
  await field(page, "Item").fill("Zip ties");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByRole("button", { name: "Remove Zip ties" }).click();
  await expect(page.locator(".list li").filter({ hasText: "Zip ties" })).toHaveCount(0);
  // The sidebar's Trash (on a phone, under More).
  await (await sidebar(page)).getByRole("link", { name: /^Trash/ }).click();
  const entry = page.locator(".list li").filter({ hasText: "Shopping list: Zip ties" });
  await entry.getByRole("button", { name: "Restore" }).click();
  await expect(page.locator(".flash-success")).toContainText("Restored Zip ties to the shopping list");
  await expect(page.locator(".list li").filter({ hasText: "Zip ties" })).toHaveCount(1);
  await page.getByRole("button", { name: "Remove Zip ties" }).click();
});

test("a permanent delete asks in a dialog first", async ({ page }, testInfo) => {
  // The test above left Zip ties in the trash.
  await page.goto("/trash");
  const entry = page.locator(".list li").filter({ hasText: "Shopping list: Zip ties" });
  await expect(entry).toHaveCount(1);
  const ask = entry.getByRole("button", { name: /^Delete .*Zip ties permanently$/ });
  const dialog = page.getByRole("dialog", { name: /Zip ties permanently\?$/ });
  await expect(dialog).toBeHidden();

  // Its button opens it (no script), Cancel first, so Enter doesn't delete.
  await ask.click();
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText("It can't be restored after that.");
  await expect(dialog.getByRole("button", { name: "Cancel" })).toBeFocused();
  // Esc, Cancel and a click outside it each keep the entry.
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await ask.click();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  await ask.click();
  await expect(dialog).toBeVisible();
  await page.mouse.click(5, 5);
  await expect(dialog).toBeHidden();
  await expect(entry).toHaveCount(1);

  // Its name shows in a hint, not the browser's title: not for the focus
  // the dialog gave back, but once hovered (on a touch screen over it,
  // clear of the finger), and on a phone on a long press.
  const name = page.locator("#" + await ask.getAttribute("interestfor"));
  await expect(name).toHaveText("Delete permanently");
  await expect(ask).not.toHaveAttribute("title");
  await expect(ask).toHaveAccessibleName(/^Delete .*Zip ties permanently$/);
  await expect(ask).toBeFocused();
  await page.waitForTimeout(600);
  await expect(name).toBeHidden();
  await ask.hover();
  await expect(name).toBeVisible();
  // Measured until it holds: on a slow runner the hint can turn visible a
  // frame before its box has a size to read.
  const placed = (gap: string) => expect(async () => {
    const [b, h] = [await ask.boundingBox(), await name.locator(".float-box").boundingBox()];
    expect(b, "the button's box").not.toBeNull();
    expect(h, "the hint's box").not.toBeNull();
    const vw = page.viewportSize()!.width;
    expect(h!.height, "the hint's height").toBe(26);
    expect(h!.x >= 8 && h!.x + h!.width <= vw - 8, `hint ${JSON.stringify(h)} 8px inside ${vw}px`).toBe(true);
    expect(h!.x < b!.x + b!.width && h!.x + h!.width > b!.x, "the hint over or under its button").toBe(true);
    const coarse = await page.evaluate(() => matchMedia("(pointer: coarse)").matches);
    expect(coarse ? Math.round(b!.y - (h!.y + h!.height)) : Math.round(h!.y - (b!.y + b!.height)), gap).toBe(8);
  }).toPass({ timeout: 5_000 });
  await placed("8px from its button");
  await page.mouse.move(5, 5);
  await expect(name).toBeHidden();
  if (phone(testInfo)) {
    await ask.evaluate((b) => (b as HTMLElement).blur());
    const cdp = await page.context().newCDPSession(page);
    const b = (await ask.boundingBox())!;
    await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: b.x + b.width / 2, y: b.y + b.height / 2 }] });
    await expect(name).toBeVisible();
    await placed("8px over its button");
    await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await expect(name).toBeHidden();
    if (await dialog.isVisible()) await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
  }

  await ask.click();
  await dialog.getByRole("button", { name: "Delete permanently" }).click();
  await expect(page.locator(".flash-success")).toContainText("Permanently deleted");
  await expect(entry).toHaveCount(0);
});

test("part rows keep a quantity hint until an item is chosen", async ({ page }) => {
  await page.goto("/services/new");
  const items = page.locator('input[name="part_item_text"]');
  const qtys = page.locator('input[name="part_qty"]');
  // Then one in the unit picked beside it: the one the item is shown in,
  // or on Auto the first above its base (L).
  await expect(qtys.first()).toHaveAttribute("placeholder", "e.g. 2");
  await pickPart(items.first(), "Silkolene 15W50 PRO 4 XP");
  await expect(page.locator('select[name="part_unit"]').first()).toHaveValue("l");
  await expect(qtys.first()).toHaveAttribute("placeholder", "e.g. 1.5 L");
  await items.first().fill("");
  await expect(qtys.first()).toHaveAttribute("placeholder", "e.g. 2");
});

test("part rows offer the chosen item's units", async ({ page }) => {
  await page.goto("/services/new");
  const row = page.locator(".part-line:not(.row-head)").first();
  const unit = row.locator('select[name="part_unit"]');
  // Before an item, nothing to choose: a locked, muted "unit".
  const locked = async (value: string) => {
    await expect(unit).toHaveValue(value);
    await expect(unit).toHaveAttribute("aria-disabled", "true");
    await expect(unit).toHaveCSS("background-image", "none");
  };
  await locked("");
  await expect(unit.locator("option:not([hidden])")).toHaveText(["unit"]);
  expect(await unit.evaluate((e) => getComputedStyle(e).color)).toBe(await page.evaluate(() => {
    const p = document.createElement("p");
    p.style.color = "var(--muted)";
    document.body.append(p);
    const c = getComputedStyle(p).color;
    p.remove();
    return c;
  }));
  await pickPart(row.locator('input[name="part_item_text"]'), "KTM Oil Filter");
  await locked("pcs");
  await pickPart(row.locator('input[name="part_item_text"]'), "Silkolene 15W50 PRO 4 XP");
  await expect(unit).toHaveValue("l");
  await expect(unit).not.toHaveAttribute("aria-disabled");
  await expect(unit.locator("option:not([hidden])")).toHaveText(["ml", "L"]);
  await expect(row.locator("[data-stock-badge] .badge")).toContainText("in stock");
  // A unit picked by hand that no longer applies goes with the item.
  await unit.selectOption("ml");
  await row.locator('input[name="part_item_text"]').fill("");
  await locked("");
});

test("part rows find an item by typing, and refuse a name that is none", async ({ page }) => {
  await page.goto("/services/new");
  const row = page.locator("#part-lines .part-line:not(.row-head)").first();
  const item = row.locator('input[name="part_item_text"]');
  const id = row.locator('input[name="part_item"]');
  const unit = row.locator('select[name="part_unit"]');
  const badge = row.locator("[data-stock-badge] .badge");

  // Typing lists the matching items with their stock; no "Something new".
  await item.pressSequentially("silko");
  const list = page.getByRole("listbox");
  await expect(list.getByRole("option")).toHaveCount(1);
  await expect(list.getByRole("option").first().locator(".badge")).toContainText("in stock");
  // Enter with nothing highlighted closes the list and saves nothing.
  await page.keyboard.press("Enter");
  await expect(list).toBeHidden();
  await expect(page).toHaveURL(/\/services\/new$/);
  await expect(id).toHaveValue("");
  // ArrowDown opens it again on what was typed; Enter picks.
  await page.keyboard.press("ArrowDown");
  await expect(list.getByRole("option")).toHaveCount(1);
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await expect(item).toHaveValue("Silkolene 15W50 PRO 4 XP");
  await expect(id).not.toHaveValue("");
  await expect(unit).toHaveValue("l");
  await expect(badge).toContainText("in stock");

  // Changed: no item, no badge, and the item's unit goes back.
  await item.pressSequentially(" extra");
  await expect(id).toHaveValue("");
  await expect(badge).toHaveCount(0);
  await expect(unit).toHaveValue("");

  // Saved like that, the row says why.
  await pickVehicle(page, "KTM 390");
  await field(page, "Work performed").fill("Top up");
  await row.locator('input[name="part_qty"]').fill("100 ml");
  await page.getByRole("button", { name: "Save service" }).click();
  await expect(page.locator(".part-line.has-error")).toContainText("No item is called “Silkolene 15W50 PRO 4 XP extra”: pick one from the list");
  await expect(page.locator('input[name="part_item_text"]').first()).toHaveValue("Silkolene 15W50 PRO 4 XP extra");
});

test("part rows show the item's stock badge, red when the rows ask for more", async ({ page }) => {
  await page.goto("/services/new");
  const rows = page.locator("#part-lines .part-line:not(.row-head)");
  const badge = (i: number) => rows.nth(i).locator("[data-stock-badge] .badge");
  const first = rows.nth(0);
  await pickPart(first.locator('input[name="part_item_text"]'), "Silkolene 15W50 PRO 4 XP");
  const have = Number(await page.locator('#part-items option[value="Silkolene 15W50 PRO 4 XP"]').getAttribute("data-have-base"));
  expect(have).toBeGreaterThan(2);
  await expect(badge(0)).toHaveAttribute("data-stock-level", /^(ok|low)$/);

  // Half of it in ml is there; the same number in L isn't.
  const half = Math.floor(have / 2);
  await first.locator('select[name="part_unit"]').selectOption("ml");
  await first.locator('input[name="part_qty"]').fill(String(half));
  await expect(badge(0)).toHaveAttribute("data-stock-level", /^(ok|low)$/);
  await first.locator('select[name="part_unit"]').selectOption("l");
  await expect(badge(0)).toHaveAttribute("data-stock-level", "short");
  await expect(badge(0)).toHaveAttribute("data-hint", /^Need \d/);
  // Its hint shows on hover: the badge takes the pointer.
  await expect(badge(0)).not.toHaveCSS("pointer-events", "none");
  await first.locator('select[name="part_unit"]').selectOption("ml");
  await expect(badge(0)).toHaveAttribute("data-stock-level", /^(ok|low)$/);

  // Two rows of the same item count together, and removing one frees it.
  // (Choosing the first row's item added the second.)
  await expect(rows).toHaveCount(2);
  const second = rows.nth(1);
  await pickPart(second.locator('input[name="part_item_text"]'), "Silkolene 15W50 PRO 4 XP");
  await second.locator('select[name="part_unit"]').selectOption("ml");
  await second.locator('input[name="part_qty"]').fill(String(have - half + 1));
  await expect(badge(0)).toHaveAttribute("data-stock-level", "short");
  await expect(badge(1)).toHaveAttribute("data-stock-level", "short");
  await second.locator("[data-remove-row]").click();
  await expect(rows).toHaveCount(2);
  await expect(badge(0)).toHaveAttribute("data-stock-level", /^(ok|low)$/);
});

test("typing in the last row adds the next, and emptying it takes that one away", async ({ page }, testInfo) => {
  // The item form's SKUs: the code is what counts, not the rest of the row.
  await page.goto("/items/new");
  await expect(page.getByRole("button", { name: "Add SKU" })).toHaveCount(0);
  const skus = page.locator("#sku-rows .sku-line:not(.row-head)");
  const code = (i: number) => skus.nth(i).locator('input[name="sku_code"]');
  await expect(skus).toHaveCount(1);
  // Spaces are nothing typed, as when saving: no new row, and no ×.
  await code(0).fill("  ");
  await skus.nth(0).locator('input[name="sku_pack"]').fill(" ");
  await expect(skus).toHaveCount(1);
  await expect(skus.nth(0).locator("[data-remove-row]")).toBeHidden();
  await code(0).fill("");
  await skus.nth(0).locator('input[name="sku_pack"]').fill("1");
  await skus.nth(0).locator('input[name="sku_brand"]').fill("Motorex");
  await expect(skus).toHaveCount(1);
  await code(0).pressSequentially("7703");
  await expect(skus).toHaveCount(2); // one, however much is typed
  await expect(code(0)).toBeFocused();
  await expect(code(1)).toHaveValue("");
  // Emptied, the row it added goes: this one is the empty row again.
  await code(0).fill("");
  await expect(skus).toHaveCount(1);
  await code(0).fill("A1");
  await code(1).fill("B2");
  await expect(skus).toHaveCount(3);
  // Emptying a row higher up takes nothing away.
  await code(0).fill("");
  await expect(skus).toHaveCount(3);
  // An empty row under one that isn't is kept when that one is emptied.
  await skus.nth(2).locator('input[name="sku_pack"]').fill("4");
  await code(1).fill("");
  await expect(skus).toHaveCount(3);
  // The empty row at the end has no × (it keeps its place); typing in
  // any of its boxes shows it.
  const remove = (i: number) => skus.nth(i).locator("[data-remove-row]");
  await expect(remove(2)).toBeVisible();
  await skus.nth(2).locator('input[name="sku_pack"]').fill("");
  await expect(remove(2)).toBeHidden();
  await expect(remove(1)).toBeVisible();
  await code(1).fill("B2");
  // Each row's × has its own hint, 8px from it, also in a row added here,
  // and one row's never keeps the pointer from the next row's ×.
  if (!phone(testInfo)) {
    for (const i of [0, 1, 0]) {
      await remove(i).hover();
      const hint = page.locator(".float:popover-open > .hint-text");
      await expect(hint).toHaveText("Remove");
      await expect.poll(async () => { const h = await hint.boundingBox(), r = await remove(i).boundingBox(); return h && r ? Math.round(h.y - r.y - r.height) : null; }).toBe(8);
    }
  }
  // × keeps an empty row at the end, even when it removes the last one.
  await remove(0).click();
  await expect(skus).toHaveCount(2);
  await skus.nth(1).locator('input[name="sku_brand"]').fill("Motorex");
  await remove(1).click();
  await expect(skus).toHaveCount(2);
  await expect(code(0)).toHaveValue("B2");
  await expect(skus.nth(1).locator('input[name="sku_brand"]')).toHaveValue("");
  await expect(remove(1)).toBeHidden();
  await remove(0).click();
  await expect(skus).toHaveCount(1);
  await expect(code(0)).toHaveValue("");
  await expect(remove(0)).toBeHidden();

  // A kit's parts and halfway parts: the item is what counts.
  await page.goto("/kits/new");
  await expect(page.getByRole("button", { name: "Add part" })).toHaveCount(0);
  const lines = page.locator("#kit-lines .part-line:not(.row-head)");
  await lines.nth(0).locator('input[name="line_qty"]').fill("1");
  await expect(lines).toHaveCount(1);
  await pickPart(lines.nth(0).locator('input[name="line_item_text"]'), "KTM Oil Filter");
  await expect(lines).toHaveCount(2);
  await pickPart(lines.nth(1).locator('input[name="line_item_text"]'), "Silkolene 15W50 PRO 4 XP");
  await expect(lines).toHaveCount(3);
  await lines.nth(1).locator('input[name="line_item_text"]').fill("");
  await expect(lines).toHaveCount(2);
  await showBetween(page);
  const halfway = page.locator("#halfway-lines .part-line:not(.row-head)");
  await expect(halfway).toHaveCount(1);
  await halfway.nth(0).locator('input[name="halfway_line_item_text"]').pressSequentially("oil");
  await expect(halfway).toHaveCount(2);
  await expect(lines).toHaveCount(2);

  // Log service's parts.
  await page.goto("/services/new");
  await expect(page.getByRole("button", { name: "Add part" })).toHaveCount(0);
  const parts = page.locator("#part-lines .part-line:not(.row-head)");
  await pickPart(parts.nth(0).locator('input[name="part_item_text"]'), "KTM Oil Filter");
  await expect(parts).toHaveCount(2);
  await parts.nth(0).locator('input[name="part_item_text"]').fill("");
  await expect(parts).toHaveCount(1);
});

test("Log service offers the chosen vehicle's kits and keeps what was typed", async ({ page }) => {
  await page.goto("/services/new");
  const starts = page.locator("#kit-starts");
  // Its label has no unit until a vehicle is picked: found by its id.
  const odometer = page.locator("#odometer");
  await expect(starts).toBeHidden();
  await expect(odometer).toHaveAttribute("placeholder", "e.g. 15000");
  await pickVehicle(page, "KTM 390");
  await expect(starts).toBeVisible();
  // The odometer stays empty; the vehicle's last reading is its placeholder.
  await expect(odometer).toHaveValue("");
  await expect(odometer).toHaveAttribute("placeholder", /^Last reading \d/);
  const kit = starts.getByRole("link", { name: "Oil Service" });
  await expect(kit).toBeVisible();
  expect([...(await offGrid(page)), ...(await misaligned(page))]).toEqual([]);

  // Untouched, the kit's own link.
  await kit.click();
  await expect(page).toHaveURL(/\/services\/new\?kit=\d+(&back=[^&]+)?$/);
  await expect(page.locator("#kit-starts")).toHaveCount(0);

  // What was changed comes along: the workshop, date, odometer and labour.
  await page.goto("/services/new");
  await pickVehicle(page, "KTM 390");
  await field(page, "Workshop").fill("Moto24");
  await page.getByLabel("Done on", { exact: true }).fill("2026-10-05");
  await odometer.fill("12345");
  await page.getByLabel(/^Labour cost/).fill("80");
  await kit.click();
  await expect(page).toHaveURL(/\/services\/new\?kit=\d+&back=[^&]+&workshop=Moto24&performed_on=2026-10-05&odometer=12345&labor_cost=80$/);
  await expect(field(page, "Workshop")).toHaveValue("Moto24");
  await expect(page.getByLabel("Work performed")).toHaveValue(/^Oil Service/);
  await expect(page.getByLabel("Done on", { exact: true })).toHaveValue("2026-10-05");
  await expect(odometer).toHaveValue("12345");
  await expect(page.getByLabel(/^Labour cost/)).toHaveValue("80");
});

test("form hints open from the question mark", async ({ page }) => {
  await page.goto("/items/new");
  const hint = page.getByRole("tooltip", { name: "You get a low-stock warning below this." });
  await expect(hint).toBeHidden();
  // The input stays described by the hint for screen readers, and the "?"
  // says which field it is about.
  await expect(field(page, "Keep at least")).toHaveAccessibleDescription("You get a low-stock warning below this.");
  const help = page.getByRole("button", { name: "More about Keep at least" });

  // Hover shows it, as a popover in the top layer (no card clips it), 7px
  // under its "?".
  await help.hover();
  await expect(hint).toBeVisible();
  expect(await hint.evaluate((e) => e.matches(":popover-open"))).toBe(true);
  // Measured until it holds, as a hint's box can lag a frame behind it.
  await expect(async () => {
    const b = await help.boundingBox(), h = await hint.locator(".float-box").boundingBox();
    expect(b && h, "the button's and the hint's boxes").toBeTruthy();
    expect(Math.round(h!.y - (b!.y + b!.height)), "the hint's distance under its button").toBe(7);
  }).toPass({ timeout: 5_000 });
  await field(page, "Name").hover();
  await expect(hint).toBeHidden();

  // So does keyboard focus, for as long as it lasts.
  await help.focus();
  await expect(hint).toBeVisible();
  await field(page, "Keep at least").focus();
  await expect(hint).toBeHidden();

  // A click (or tap) keeps it open until Escape or a click elsewhere.
  await help.click();
  await field(page, "Name").hover();
  await expect(hint).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(hint).toBeHidden();
  await help.click();
  await expect(hint).toBeVisible();
  await page.locator("main h1").click();
  await expect(hint).toBeHidden();
});

test("a form's hints hang from their question mark, over the field's box and inside the card", async ({ page }) => {
  // Every hint on five pages, opened and closed: without their fades (as a
  // device set to reduce motion has them) it stays well inside the time
  // limit on CI's slower runners. Where a hint lands doesn't change.
  await page.emulateMedia({ reducedMotion: "reduce" });
  // Each project's window, then a 320px one (too narrow for a 340px hint
  // between the 4px steps: it narrows to fit between them).
  const pages = ["/settings", "/items/new", "/garage/new", "/services/new", "/shopping"];
  for (const path of [...pages, "narrow /settings"]) {
    if (path.startsWith("narrow ")) await page.setViewportSize({ width: 320, height: 754 });
    await page.goto(path.replace("narrow ", ""));
    const tips = page.locator(".tip-btn:visible");
    const n = await tips.count();
    expect(n, `${path} has hints`).toBeGreaterThan(0);
    for (let i = 0; i < n; i++) {
      const help = tips.nth(i);
      await help.evaluate((e) => e.scrollIntoView({ block: "center" }));
      await help.click();
      const hint = page.locator("#" + await help.getAttribute("popovertarget") + " .float-box");
      await expect(hint).toBeVisible();
      const m = await help.evaluate((e, id) => {
        const r = (b: DOMRect) => ({ left: b.left, right: b.right, top: b.top, bottom: b.bottom, width: b.width });
        const box = document.querySelector(`#${id} .float-box`)!, point = getComputedStyle(box, "::after");
        const input = e.closest(".field")?.querySelector(".input");
        return {
          q: r(e.getBoundingClientRect()), icon: r(e.querySelector("svg")!.getBoundingClientRect()), h: r(box.getBoundingClientRect()),
          card: r(e.closest(".card")!.getBoundingClientRect()), input: input ? r(input.getBoundingClientRect()) : null,
          inset: parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--inset")),
          // The point is fixed: its top, or its bottom from the window's.
          point: { left: parseFloat(point.left), width: parseFloat(point.width), height: parseFloat(point.height), top: parseFloat(point.top), bottom: innerHeight - parseFloat(point.bottom) },
        };
      }, await help.getAttribute("popovertarget"));
      const what = `${path} hint ${i + 1}`;
      const round = (x: number) => Math.round(x * 2) / 2;
      expect(m.h.width, `${what} at most 340px wide`).toBeLessThanOrEqual(340.5);
      // Starting 10px left of its "?", or ending 4px inside the fields'
      // right edge (the card's less its inset) where that would pass it.
      const limit = m.card.right - m.inset - 4;
      expect(m.h.right, `${what} 4px or more inside the fields' right edge`).toBeLessThanOrEqual(limit + .5);
      expect(m.h.left, `${what} 4px or more inside the fields' left edge`).toBeGreaterThanOrEqual(m.card.left + m.inset + 4 - .5);
      const start = round(m.h.left) === round(m.q.left - 10), end = round(m.h.right) === round(limit);
      expect(start || end, `${what} 10px left of its "?" (${m.h.left - m.q.left}), or at the fields' edge`).toBe(true);
      // Its point, 12 × 6px and a pixel into the hint, centred under (or
      // over) the "?", its tip 5px from the "?".
      expect([m.point.width, m.point.height], `${what}'s point's size`).toEqual([12, 7]);
      expect(round(m.point.left + 6), `${what}'s point under its "?"`).toBe(round((m.q.left + m.q.right) / 2));
      const under = round(m.h.top - m.q.bottom), over = round(m.q.top - m.h.bottom);
      if (under === 7) {
        // Under it: 4px down into the field's box, staggered over it.
        if (m.input) expect(round(m.h.top - m.input.top), `${what} 4px into the box`).toBe(4);
        expect(round(m.point.top - m.icon.bottom), `${what}'s point 5px under the "?"`).toBe(5);
        expect(round(m.point.top + m.point.height - m.h.top), `${what}'s point on its top edge`).toBe(1);
      } else {
        expect(over, `${what} 7px under or over its "?" (${under}, ${over})`).toBe(7);
        // Over it, the point turned down, its tip its bottom.
        expect(round(m.icon.top - m.point.bottom), `${what}'s point 5px over the "?"`).toBe(5);
        expect(round(m.h.bottom - (m.point.bottom - m.point.height)), `${what}'s point on its bottom edge`).toBe(1);
      }
      // Off its "?", which would show it again on hover.
      await page.keyboard.press("Escape");
      await page.mouse.move(1, 1);
      await expect(hint).toBeHidden();
    }
  }
});

// The screen's edges that popups stay inside: under the Working on bar and
// over the tab bar where they stay in view (a phone), else the window's.
async function popupEdges(page: Page) {
  return page.evaluate(() => {
    const box = (sel: string) => {
      const e = document.querySelector(sel);
      return e && e.getClientRects().length ? e.getBoundingClientRect() : null;
    };
    const bar = box(".working-on:not(.working-off)"), tabs = box(".tabbar");
    const sticky = bar && document.querySelector(".working-on") && getComputedStyle(document.querySelector(".working-on")!).position === "sticky";
    return { top: sticky ? bar!.bottom : 0, bottom: tabs ? tabs.top : window.innerHeight };
  });
}

// Scrolls the page so the element's bottom is `by` px over the bottom edge.
async function scrollOver(page: Page, el: Locator, edge: number, by: number) {
  await el.evaluate((e, [edge, by]) => window.scrollBy(0, e.getBoundingClientRect().bottom - edge + by), [edge, by]);
  const b = (await el.boundingBox())!;
  expect(Math.round(edge - (b.y + b.height)), "its distance over the bottom").toBe(by);
}

// Scrolls a popup that opened over its control 10px into the Working on
// bar, which stays in view on a phone: it no longer fits between the bars
// there, so the browser moves it under its control, `gap` px down, where
// there is room (Chrome checks an anchored box's placement again as the
// page scrolls), clear of the bar, which stays on top.
async function flipsAtTheBar(page: Page, box: Locator, anchor: Locator, barBottom: number, gap: number, what: string) {
  await box.evaluate((b, edge) => window.scrollBy(0, b.getBoundingClientRect().top - edge + 10), barBottom);
  // An anchored box follows the scroll a frame later.
  const under = async () => { const a = await anchor.boundingBox(), b = await box.boundingBox(); return a && b ? Math.round(b.y - (a.y + a.height)) : NaN; };
  await expect.poll(under, { message: `${what}'s distance under its control, scrolled into the bar` }).toBe(gap);
  const r = (await box.boundingBox())!;
  expect(r.y, `${what}'s top under the bar`).toBeGreaterThanOrEqual(barBottom);
  const at = (y: number) => page.evaluate(([x, y]) => {
    const e = document.elementFromPoint(x, y);
    return e?.closest(".working-on") ? "bar" : e?.closest(".float-box") ? "popup" : e?.tagName;
  }, [r.x + 10, y]);
  expect(await at(barBottom - 5), "the bar over the page").toBe("bar");
  expect(await at(r.y + 5), `${what} under the bar`).toBe("popup");
}

test("a hint near the screen's bottom opens above its question mark, between the bars", async ({ page, baseURL }) => {
  for (const working of [false, true]) {
    if (working) await workingCookie(page, baseURL!, "KTM 390");
    await page.goto("/settings");
    // A "?" 20px over the bottom of what the page shows (the phone's tab
    // bar covers the rest), as a field low on the screen has it: the first
    // one the page scrolls far enough to put there.
    const edges = await popupEdges(page);
    const index = await page.evaluate((edge) => {
      const most = document.documentElement.scrollHeight - window.innerHeight;
      return [...document.querySelectorAll(".tip-btn")].findIndex((e) => {
        const by = e.getBoundingClientRect().bottom + window.scrollY - edge + 20;
        return by >= 0 && by <= most;
      });
    }, edges.bottom);
    const help = page.locator(".tip-btn").nth(index);
    await scrollOver(page, help, edges.bottom, 20);
    await help.hover();
    const hint = page.locator("#" + await help.getAttribute("interestfor") + " .float-box");
    await expect(hint).toBeVisible();
    // 7px over its "?", as there is no room under it above the tab bar;
    // under the Working on bar, which stays in view on a phone. Measured
    // until it holds, as a hint's box can lag a frame behind it.
    await expect(async () => {
      const b = await help.boundingBox(), h = await hint.boundingBox(), vp = page.viewportSize()!;
      expect(b && h, "the button's and the hint's boxes").toBeTruthy();
      expect(Math.round(b!.y - (h!.y + h!.height)), `the hint's distance over its button${working ? " (working on)" : ""}`).toBe(7);
      expect(h!.y, "the hint's top under the top bar").toBeGreaterThanOrEqual(edges.top);
      expect(h!.x, "the hint's left on the screen").toBeGreaterThanOrEqual(0);
      expect(h!.x + h!.width, "the hint's right on the screen").toBeLessThanOrEqual(vp.width);
    }).toPass({ timeout: 5_000 });
    // Kept open and scrolled along with its "?" into the Working on bar,
    // it moves under its "?".
    if (edges.top > 0) {
      await help.click();
      await flipsAtTheBar(page, hint, help, edges.top, 7, "the hint");
      await page.keyboard.press("Escape");
    }
  }
  await page.context().clearCookies({ name: "working_on" });
});

test("the ⋯ menu near the screen's bottom opens above it, between the bars", async ({ page, baseURL }, testInfo) => {
  test.skip(!phone(testInfo), "only a phone's header puts its buttons in ⋯ on a vehicle's page");
  await workingCookie(page, baseURL!, "KTM 390");
  await page.goto("/garage");
  await expect(page).toHaveURL(/\/garage\/\d+$/);
  const head = page.locator(".page-head");
  const more = head.locator(".more-btn"), menu = head.locator(".head-more");
  await expect(more).toBeVisible();
  // The header pushed down (a header can't scroll that far) to put ⋯ 20px
  // over the tab bar, as a short window has it.
  const edges = await popupEdges(page);
  await more.evaluate((m, edge) => {
    const spacer = document.createElement("div");
    spacer.style.height = `${edge - 20 - m.getBoundingClientRect().bottom}px`;
    document.querySelector(".working-on")!.after(spacer);
  }, edges.bottom);
  const at = (await more.boundingBox())!;
  expect(Math.round(edges.bottom - (at.y + at.height)), "⋯'s distance over the tab bar").toBe(20);
  await more.click();
  await expect(menu).toBeVisible();
  // Done sliding in (app.css .head-more).
  const gap = async () => { const b = await more.boundingBox(), m = await menu.boundingBox(); return b && m ? Math.round(b.y - (m.y + m.height)) : NaN; };
  await expect.poll(gap, { message: "the menu's distance over ⋯" }).toBe(4);
  const m = (await menu.boundingBox())!;
  expect(m.y, "the menu's top under the Working on bar").toBeGreaterThanOrEqual(edges.top);
  // Scrolled along with ⋯ into the Working on bar, it moves under ⋯ (room
  // under the page to scroll that far).
  await page.evaluate(() => { document.querySelector("main")!.style.paddingBottom = "100vh"; });
  await flipsAtTheBar(page, menu, more, edges.top, 4, "the menu");
  await page.keyboard.press("Escape");
  await page.context().clearCookies({ name: "working_on" });
});

test("a form sent back names its errors at the fields", async ({ page }) => {
  await page.goto("/garage/new");
  const name = field(page, "Name");
  await expect(name).toHaveAttribute("required", "");
  await expect(name).toHaveAttribute("aria-invalid", "false");
  await page.getByLabel("Year").fill("soon");
  await page.getByRole("button", { name: "Save vehicle" }).click();
  // The server's answer: a summary up top (the sentence alone; each message
  // is only at its field), and the field marked, focused and described by
  // its own message (and still by its hint).
  await expect(page.locator(".error-summary")).toHaveText("Fix the fields marked below.");
  await expect(page.locator(".error-summary a")).toHaveCount(0);
  await expect(name).toBeFocused();
  await expect(name).toHaveAttribute("aria-invalid", "true");
  const msg = (await page.locator("#name-err").innerText()).trim();
  expect(msg).toMatch(/^[A-Z]/);
  await expect(name).toHaveAccessibleDescription(new RegExp(`^${msg.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}`));
  await expect(name).toHaveAccessibleDescription(/Keep it short/);
});

test("a form's sections have a line between them, and none above the first", async ({ page }, testInfo) => {
  // The line was "a section right after a section": hidden inputs between
  // the error banner and the fields (a service from a kit, a kit for the
  // vehicle worked on) dropped it, and the hidden "Start from a kit" put
  // one over the first section of Log service.
  const lines = () => page.evaluate(() => {
    const out: string[] = [];
    for (const form of document.querySelectorAll("form.card")) {
      const shown = [...form.querySelectorAll(":scope > .form-section")].filter((s) => s.getBoundingClientRect().height > 0);
      shown.forEach((s, i) => {
        const top = parseFloat(getComputedStyle(s).borderTopWidth);
        const what = (s.textContent ?? "").trim().replace(/\s+/g, " ").slice(0, 30);
        if (i === 0 && top !== 0) out.push(`a line over the first section ("${what}")`);
        if (i > 0 && top !== 1) out.push(`no line over section ${i + 1} ("${what}")`);
      });
    }
    return out;
  });
  const problems: string[] = [];
  await page.goto("/services/new");
  await expect(page.locator("#kit-starts")).toBeHidden();
  problems.push(...(await lines()).map((p) => `Log service: ${p}`));
  await pickVehicle(page, "KTM 390");
  await page.locator("#kit-starts").getByRole("link", { name: "Oil Service" }).click();
  await expect(page).toHaveURL(/\/services\/new\?kit=\d+(&back=[^&]+)?$/);
  await page.getByLabel("Done on", { exact: true }).fill("");
  await page.getByRole("button", { name: "Save service" }).click();
  await expect(page.locator(".error-summary")).toBeVisible();
  problems.push(...(await lines()).map((p) => `Log service from a kit, with errors: ${p}`));
  await workingCookie(page, testInfo.project.use.baseURL as string, "KTM 390");
  await page.goto("/kits/new");
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page.locator(".error-summary")).toBeVisible();
  problems.push(...(await lines()).map((p) => `Add kit working on a vehicle, with errors: ${p}`));
  expect(problems).toEqual([]);
});

test("a clicked field shows a 2px focus ring, red with an error, and an open select keeps it", async ({ page }) => {
  await page.goto("/shopping");
  const colour = (v: string) => page.evaluate((v) => {
    const probe = document.createElement("div");
    probe.style.color = `var(${v})`;
    document.body.append(probe);
    const c = getComputedStyle(probe).color;
    probe.remove();
    return c;
  }, v);
  const accent = await colour("--accent");
  // The border and a 1px shadow in the ring colour, then the pale glow.
  const ring = (c: string) => new RegExp(`^${c.replace(/[()]/g, "\\$&")} 0px 0px 0px 1px, `);

  // Item's box holds its text and status: the ring is the box's.
  const name = field(page, "Item");
  const box = name.locator("xpath=..");
  await expect(box).toHaveClass(/\bitem-box\b/);
  await name.click();
  await expect(box).toHaveCSS("border-top-color", accent);
  await expect(box).toHaveCSS("box-shadow", ring(accent));

  const unit = page.locator('select[name="quantity_unit"]');
  await unit.click();
  // Open (the themed list), it keeps the ring.
  await expect.poll(() => unit.evaluate((e) => e.matches(":open"))).toBe(true);
  await expect(unit).toHaveCSS("border-top-color", accent);
  await expect(unit).toHaveCSS("box-shadow", ring(accent));
  await page.keyboard.press("Escape");

  // A field with an error rings red, not purple around a red border.
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await expect(field(page.locator(".has-error"), "Item")).toBeVisible();
  await name.click();
  const danger = await colour("--danger");
  await expect(box).toHaveCSS("border-top-color", danger);
  await expect(box).toHaveCSS("box-shadow", ring(danger));
});

test("slash focuses search from any page", async ({ page }) => {
  await page.goto("/");
  await page.keyboard.press("/");
  await expect(page).toHaveURL(/\/stock$/);
  await expect(page.getByPlaceholder(/Search name/)).toBeFocused();

  await page.locator("main h1").click();
  await page.keyboard.press("/");
  await expect(page.getByPlaceholder(/Search name/)).toBeFocused();
});

test("a and l open Add item and Log service from any page", async ({ page }) => {
  await page.goto("/stock");
  await page.keyboard.press("a");
  await expect(page).toHaveURL(/\/items\/new$/);
  await page.goto("/");
  await page.keyboard.press("l");
  await expect(page).toHaveURL(/\/services\/new$/);

  // Typed in a field, they are just letters.
  await page.goto("/items/new");
  await page.getByLabel("Name", { exact: true }).pressSequentially("al");
  await expect(page).toHaveURL(/\/items\/new$/);

  // In an open select's list (focus on its option), they pick by typing.
  let asked = false;
  const onDialog = (d: Dialog) => { asked = true; void d.dismiss(); };
  page.on("dialog", onDialog);
  const kind = page.getByLabel("SKU type").first();
  await kind.click();
  await expect(page.getByRole("option", { name: "OEM" }).first()).toBeFocused();
  await page.keyboard.press("l");
  await page.keyboard.press("a");
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(/\/items\/new$/);
  expect(asked).toBe(false);
  page.off("dialog", onDialog);

  // With unsaved changes, leaving asks first; Cancel stays.
  await page.locator("main h1").click();
  page.once("dialog", (d) => d.dismiss());
  await page.keyboard.press("l");
  await expect(page).toHaveURL(/\/items\/new$/);
  await expect(page.getByLabel("Name", { exact: true })).toHaveValue("al");
  // So does "/", which leaves too where the page has no search.
  let said = "";
  page.once("dialog", (d) => { said = d.message(); void d.dismiss(); });
  await page.keyboard.press("/");
  await expect.poll(() => said).toContain("Leave this page?");
  await expect(page).toHaveURL(/\/items\/new$/);
});

test("what Back puts back in a form is unsaved again, unless it was saved", async ({ page }) => {
  // Chrome loads the page again here: Playwright turns its page cache off.
  const name = page.getByLabel("Name", { exact: true });
  let said = "";
  page.on("dialog", (d) => { said = d.message(); void d.accept(); });
  await page.goto("/items/new");
  await name.fill("Cable ties");
  await page.goto("/services");
  await page.goBack();
  await expect(name).toHaveValue("Cable ties");
  await page.locator("main h1").click();
  await page.keyboard.press("l");
  await expect(page).toHaveURL(/\/services\/new$/);
  expect(said).toContain("Leave this page?");

  // Refused, it is still unsaved; saved, it isn't.
  const save = page.getByRole("button", { name: "Save item", exact: true });
  await page.goto("/items/new");
  await name.fill("Cable ties (refused)");
  await page.getByLabel("In stock", { exact: true }).fill("lots");
  for (const refused of [true, false]) {
    if (!refused) await page.getByLabel("In stock", { exact: true }).fill("3");
    await save.click();
    if (refused) await expect(page.locator(".has-error").first()).toBeVisible();
    else await expect(page).toHaveURL(/\/items\/\d+$/);
    await page.goBack();
    await expect(name).toHaveValue("Cable ties (refused)");
    said = "";
    await page.locator("main h1").click();
    await page.keyboard.press(",");
    await expect(page).toHaveURL(/\/settings$/);
    expect(said !== "", refused ? "refused" : "saved").toBe(refused);
    await page.goBack();
  }

  // Untouched, a form asks nothing, its units and rows filled in by the page.
  said = "";
  await page.goto("/services");
  await page.goBack();
  await page.keyboard.press("Escape");
  await page.locator("main h1").click();
  await page.keyboard.press(",");
  await expect(page).toHaveURL(/\/settings$/);
  expect(said).toBe("");

  // Settings count what differs, as when it was picked.
  await page.locator("select[name=number_format]").selectOption({ index: 1 });
  const note = page.locator("[data-changed-note]");
  await expect(note).toHaveText("1 setting differs from its default");
  await page.goto("/services");
  await page.goBack();
  await expect(note).toHaveText("1 setting differs from its default");
  await page.goto("/settings");
  await expect(note).toHaveText("Every setting is at its default");
});

test("a new form keeps the focus on its first field when the script comes late", async ({ page }) => {
  await page.goto("/garage"); // for a known vehicle, the first field is Workshop
  const id = (await page.locator("a.vehicle-card").first().getAttribute("href"))!.split("/").pop();
  await page.route(/\/static\/app\.js/, async (route) => {
    await new Promise((r) => setTimeout(r, 600)); // painted, the field focused
    await route.continue();
  });
  await page.goto(`/services/new?vehicle=${id}`, { waitUntil: "commit" });
  const first = page.locator("#workshop");
  await expect(first).toBeFocused();
  await page.keyboard.type("Mo");
  await expect(page.locator(".combo #workshop")).toBeFocused();
  await page.keyboard.type("to");
  await expect(first).toHaveValue("Moto");
});

test("a button whose page never answers works again after a while", async ({ page, context }) => {
  await page.goto("/garage");
  const bike = await page.locator("a.vehicle-card").first().getAttribute("href");
  let posts = 0;
  await context.route("**/working-on", (route) => { posts++; return route.fulfill({ status: 204 }); }); // the page stays
  await page.clock.install();
  await page.goto(bike!);
  const send = () => page.locator(".work-on-offer button").first().evaluate((b: HTMLButtonElement) => b.click());
  await send();
  await expect.poll(() => posts).toBe(1);
  await send();
  await page.clock.runFor(1000);
  expect(posts).toBe(1);
  await page.clock.runFor(15_000);
  await send();
  await expect.poll(() => posts).toBe(2);
});

// Opens the Appearance panel (from the sidebar; on a phone, the More sheet)
// unless it is open.
async function appearance(page: Page) {
  const panel = page.locator("#appearance");
  if (!(await panel.evaluate((e) => e.matches(":popover-open")))) {
    await (await sidebar(page)).getByRole("button", { name: "Appearance" }).click();
  }
  await expect(panel).toBeVisible();
  return panel;
}

// Picks a theme in Appearance and waits until it is saved.
async function pickTheme(page: Page, name: "System" | "Light" | "Dark") {
  const saved = page.waitForResponse((r) => r.url().endsWith("/theme") && r.request().method() === "POST");
  await (await appearance(page)).getByRole("button", { name, exact: true }).click();
  expect((await saved).status()).toBe(204);
}

test("pick the theme in Appearance", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/");
  const html = page.locator("html");
  const bg = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  const light = await bg();
  const pressed = async () => (await appearance(page)).locator('.theme-pick button[aria-pressed="true"]');

  await expect(await pressed()).toHaveText("System");
  // At once, without a reload, and still after one.
  await page.evaluate(() => { (window as any).same = true; });
  await pickTheme(page, "Dark");
  await expect(html).toHaveAttribute("data-theme", "dark");
  expect(await bg()).not.toBe(light);
  expect(await page.evaluate(() => (window as any).same)).toBe(true);
  await expect(await pressed()).toHaveText("Dark");
  await page.reload();
  await expect(html).toHaveAttribute("data-theme", "dark");
  await expect(await pressed()).toHaveText("Dark");

  // Back to what the system shows: the choice is forgotten.
  await pickTheme(page, "System");
  await expect(html).not.toHaveAttribute("data-theme");
  expect(await bg()).toBe(light);
  await page.reload();
  await expect(html).not.toHaveAttribute("data-theme");
  await expect(await pressed()).toHaveText("System");
});

test("pick the accent in Appearance", async ({ page }) => {
  await page.goto("/");
  const html = page.locator("html");
  const accent = () => page.evaluate(() => {
    const probe = document.createElement("div");
    probe.style.color = "var(--accent)";
    document.body.append(probe);
    const c = getComputedStyle(probe).color;
    probe.remove();
    return c;
  });
  const violet = await accent();
  const saved = () => page.waitForResponse((r) => r.url().endsWith("/accent") && r.request().method() === "POST");
  const panel = await appearance(page);
  const name = panel.locator(".accent-name");
  const custom = panel.getByRole("checkbox", { name: "Custom colour" });
  const reset = panel.getByRole("button", { name: "Reset to default" });
  await expect(panel.getByRole("button", { name: "Violet", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(name).toHaveText("Violet · default");
  await expect(reset).toBeHidden();
  await expect(panel.getByRole("slider", { name: "Colour" })).toBeHidden();
  // The swatches keep to one row at any width: the default first, Custom
  // last, the presets that don't fit hidden.
  const oneRow = async () => {
    const tops = await panel.locator(".swatches > :is(.swatch, .swatch-custom):visible").evaluateAll((els) =>
      els.map((e) => Math.round(e.getBoundingClientRect().top + e.getBoundingClientRect().height / 2)));
    expect(new Set(tops).size).toBe(1);
  };
  await oneRow();
  await expect(panel.getByRole("button", { name: "Violet", exact: true })).toBeVisible();
  await expect(custom).toBeVisible();

  // A preset recolours the page at once and is remembered on this device.
  let done = saved();
  await panel.getByRole("button", { name: "Orchid", exact: true }).click();
  await done;
  await expect(html).toHaveAttribute("style", /--accent-h: 318; --accent-i: 80/);
  expect(await accent()).not.toBe(violet);
  await expect(panel.getByRole("button", { name: "Orchid", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(name).toHaveText("Orchid");
  await expect(reset).toBeVisible();
  await oneRow();
  await page.reload();
  await expect(html).toHaveAttribute("style", /--accent-h: 318; --accent-i: 80/);

  // Custom opens the sliders: any hue and intensity, saved once let go.
  await (await appearance(page)).getByRole("checkbox", { name: "Custom colour" }).check();
  await expect(panel.getByRole("slider", { name: "Colour" })).toHaveValue("318");
  done = saved();
  await panel.getByRole("slider", { name: "Colour" }).fill("150");
  await done;
  await expect(name).toHaveText("Custom");
  await page.reload();
  await expect(html).toHaveAttribute("style", /--accent-h: 150; --accent-i: 80/);
  await (await appearance(page)).locator(".accent-name").waitFor();
  await expect(panel.locator('.swatch[aria-pressed="true"]')).toHaveCount(0);
  await expect(custom).toBeChecked();
  await expect(name).toHaveText("Custom");

  // Reset to default forgets it, and Custom closes.
  done = saved();
  await reset.click();
  await done;
  expect(await accent()).toBe(violet);
  await expect(custom).not.toBeChecked();
  await expect(name).toHaveText("Violet · default");
  await page.reload();
  await expect(html).not.toHaveAttribute("style");
  expect((await page.context().cookies()).find((c) => c.name === "accent")).toBeUndefined();
});

test("Back shows the theme chosen on the next page", async ({ page }, testInfo) => {
  // Back shows the page as it was left, from the page cache or the HTTP
  // cache, with the theme it had then; it must switch to the one chosen.
  const check = async (p: Page, fromPageCache: boolean) => {
    await p.emulateMedia({ colorScheme: "light" });
    await p.goto("/stock");
    await p.evaluate(() => {
      window.addEventListener("pageshow", (e) => { (window as any).fromCache = e.persisted; });
    });
    await p.goto("/");
    await pickTheme(p, "Dark");
    await expect(p.locator("html")).toHaveAttribute("data-theme", "dark");
    await p.goBack({ waitUntil: "commit" });
    await expect(p).toHaveURL(/\/stock$/);
    if (fromPageCache) expect(await p.evaluate(() => (window as any).fromCache)).toBe(true);
    await expect(p.locator("html")).toHaveAttribute("data-theme", "dark");
    await expect(p.locator('meta[name="color-scheme"]')).toHaveAttribute("content", "dark");

    // And back to following the system.
    await p.goForward({ waitUntil: "commit" });
    await pickTheme(p, "System");
    await expect(p.locator("html")).not.toHaveAttribute("data-theme");
    await p.goBack({ waitUntil: "commit" });
    await expect(p.locator("html")).not.toHaveAttribute("data-theme");
  };
  await check(page, false);

  // Playwright turns Chromium's page cache off, and its headless shell
  // has none; this full Chromium has it on.
  const browser = await chromium.launch({ channel: "chromium", ignoreDefaultArgs: ["--disable-back-forward-cache"] });
  try {
    const context = await browser.newContext({ baseURL: testInfo.project.use.baseURL });
    await check(await context.newPage(), true);
  } finally {
    await browser.close();
  }
});

// Waits for an element's transitions (a sheet sliding in) to end.
async function settled(l: Locator) {
  await l.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)));
}

// The sidebar, for its buttons: on a phone, the sheet the tab bar's More
// opens (opened if it isn't).
async function sidebar(page: Page) {
  const sheet = page.locator("#more");
  const more = page.locator(".tabbar").getByRole("button", { name: "More" });
  if ((await more.isVisible()) && !(await sheet.evaluate((e) => e.matches(":popover-open")))) await more.click();
  return sheet;
}

// Taps a vehicle in the sidebar's Work on chips (on a phone, in the More
// sheet).
async function workOn(page: Page, name: string) {
  await page.goto("/");
  await (await sidebar(page)).locator(".work-on").getByRole("button", { name }).click();
}

// Shows the stock as Grouped or List, which the browser then remembers.
async function stockAs(page: Page, view: "Grouped" | "List") {
  await page.goto("/stock");
  const results = page.locator("#results");
  if ((await results.getAttribute("data-view")) !== view.toLowerCase()) await results.getByRole("button", { name: view, exact: true }).click();
  await expect(results).toHaveAttribute("data-view", view.toLowerCase());
}

// The vehicle worked on, as the working_on cookie wants it, for tests that
// look at pages while working on one.
async function workingCookie(page: Page, baseURL: string, name: string) {
  // The list is out of view while another vehicle is worked on.
  await page.context().clearCookies({ name: "working_on" });
  await page.goto("/garage");
  const href = (await page.locator("a.vehicle-card").filter({ hasText: name }).first().getAttribute("href")) as string;
  await page.context().addCookies([{ name: "working_on", value: href.split("/").pop() as string, url: baseURL }]);
}

test("work on a vehicle", async ({ page }, testInfo) => {
  await workOn(page, "KTM 390");
  const bar = page.locator(".working-on");
  await expect(bar).toContainText("Working on KTM 390");
  if (phone(testInfo)) {
    // Edge to edge at the top, a bottom border only (its rules once lost to
    // the desktop ones that come later in app.css).
    const box = await bar.boundingBox();
    const width = await page.evaluate(() => document.documentElement.clientWidth);
    expect(box && box.x === 0 && box.y === 0 && box.width === width, `bar at ${JSON.stringify(box)} in ${width}px`).toBe(true);
    await expect(bar).toHaveCSS("border-top-width", "0px");
    await expect(bar).toHaveCSS("border-bottom-width", "1px");
    // One row: the buttons in 5px padding, and the bottom border.
    const buttons = await bar.locator(".working-actions").boundingBox();
    expect(box?.height, "the bar wraps onto a second row").toBe((buttons?.height ?? 0) + 11);
  }
  await expect(page).toHaveURL(/\/\?v=\d+$/);
  // The bar names the vehicle; the title doesn't say it again.
  await expect(page.locator("main h1")).toHaveText("Dashboard");

  // The stock tab goes to the vehicle's stock, and says so in its address.
  await page.goto("/stock");
  await expect(page).toHaveURL(/\/stock\?general=1&v=\d+$/);
  await expect(page.locator("main h1")).toHaveText("Stock");
  await expect(page.locator("#results")).not.toContainText("Hiflofiltro");
  // The page's vehicle chips are hidden: the bar is the vehicle control.
  await expect(page.locator("#filter-all")).toHaveCount(0);
  // A search says what it finds in other vehicles.
  await page.getByPlaceholder(/Search name/).fill("Oil Filter");
  await expect(page.locator(".results-head h2")).toContainText(/^\s*Stock for .+ and General .*1 more in other vehicles$/);
  await expect(page).toHaveURL(/q=Oil/);
  await expect(page.locator("#results")).not.toContainText("Hiflofiltro");

  // Add item starts with the vehicle; Log service doesn't ask for one.
  await page.locator("main h1").click();
  await page.keyboard.press("a");
  await expect(page).toHaveURL(/\/items\/new$/);
  await expect(page.locator("label.chip-toggle").filter({ hasText: exact("KTM 390") }).locator("input")).toBeChecked();
  await expect(page.locator("label.chip-toggle").filter({ hasText: exact("KTM 1290") }).locator("input")).not.toBeChecked();
  await page.goto("/services/new");
  await expect(page.locator("#vehicle_id")).toHaveCount(0);

  // Switch, then Back: the page from before the switch shows the bar, and
  // its vehicle, as they are now. Desktop and phone switch in the
  // sidebar's Work on list (on a phone, in More): the bar only stops.
  await page.goto("/stock");
  await expect(page).toHaveURL(/v=\d+/);
  const k390 = new URL(page.url()).searchParams.get("v");
  await expect(bar.getByRole("button")).toHaveCount(1);
  await (await sidebar(page)).locator(".work-on").getByRole("button", { name: "KTM 1290" }).click();
  await expect(bar).toContainText("Working on KTM 1290");
  await expect(page.locator("main h1")).toHaveText("Stock");
  // Back brings the KTM 390's stock from before the switch: it reloads, and
  // with the bar on the KTM 1290 it shows the KTM 1290's.
  await page.goBack();
  await expect(bar).toContainText("Working on KTM 1290");
  await expect(page).not.toHaveURL(new RegExp(`v=${k390}(&|$)`));
  await expect(page.locator("main h1")).toHaveText("Stock");
  await expect(page.locator("#results")).toContainText("Hiflofiltro");

  // Shopping is the vehicle's part of the list, with no chips of its own,
  // and the Shop count is that part's.
  const shopCount = async () => {
    const badge = page.locator('.nav a[href="/shopping"] .count:visible, .tabbar a[href="/shopping"] .count:visible').first();
    return (await badge.count()) ? Number(await badge.innerText()) : 0;
  };
  await page.goto("/shopping");
  await expect(page).toHaveURL(/\/shopping\?v=\d+$/);
  await expect(page.locator("main h1")).toHaveText("Shopping");
  await expect(page.locator('[aria-label="Filter by vehicle"]')).toHaveCount(0);
  // An empty list has no count in its head, so its rows are counted.
  const onList = page.locator("section.card").filter({ has: page.getByRole("heading", { name: "On the list" }) }).locator(".list li");
  expect(await shopCount()).toBe(await onList.count());

  // All vehicles stops and keeps the search: every vehicle's matches.
  await page.goto("/stock");
  await page.getByPlaceholder(/Search name/).fill("Oil Filter");
  await expect(page).toHaveURL(/q=Oil/);
  // Its ×, hovered, stays in the vehicle's colour on a see-through disc of
  // it (red would say it deletes something).
  const stop = bar.getByRole("button", { name: "All vehicles" });
  await stop.hover();
  await expect.poll(() => stop.evaluate((b) => {
    const probe = document.createElement("i");
    probe.style.background = "alpha(from var(--chip-ink) / 18%)";
    b.append(probe);
    const want = getComputedStyle(probe).backgroundColor;
    probe.remove();
    return getComputedStyle(b).backgroundColor === want;
  })).toBe(true);
  await stop.click();
  await expect(page.locator(".working-on")).toHaveCount(0);
  await expect(page).toHaveURL(/\/stock\?q=Oil\+Filter$/);
  await expect(page.locator("#results")).toContainText("Hiflofiltro");
  await expect(page.locator("#filter-all")).toBeVisible();
  // Without one, Shopping is the whole list, and its chips filter it.
  await page.goto("/shopping");
  await expect(page).toHaveURL(/\/shopping$/);
  const filter = page.locator('[aria-label="Filter by vehicle"]');
  await filter.getByRole("link", { name: "KTM 1290" }).click();
  await expect(page).toHaveURL(/\/shopping\?v=\d+$/);
  await expect(page.locator("main h1")).toHaveText("KTM 1290 shopping");
  await filter.getByRole("link", { name: "All vehicles" }).click();
  await expect(page).toHaveURL(/\/shopping$/);
});

test("Back after switching vehicles shows the one worked on now", async ({ page }, testInfo) => {
  // Back may bring a page from before the switch out of the page cache,
  // which the server never sees: app.js compares the cookie with the page
  // and reloads it. Trash isn't narrowed, so only the bar tells.
  const base = testInfo.project.use.baseURL as string;
  const check = async (p: Page, fromPageCache: boolean) => {
    await p.addInitScript(() => {
      window.addEventListener("pageshow", (e) => { if (e.persisted) sessionStorage.setItem("restored", "1"); });
    });
    await workingCookie(p, base, "KTM 390");
    await p.goto("/trash");
    await expect(p.locator(".working-on")).toContainText("Working on KTM 390");
    await workingCookie(p, base, "KTM 1290"); // another page, then the switch
    await p.goBack();
    await expect(p).toHaveURL(/\/trash$/);
    await expect(p.locator(".working-on")).toContainText("Working on KTM 1290");
    if (fromPageCache) expect(await p.evaluate(() => sessionStorage.getItem("restored"))).toBe("1");
  };
  await check(page, false);

  // Playwright turns Chromium's page cache off; this full Chromium has it.
  const browser = await chromium.launch({ channel: "chromium", ignoreDefaultArgs: ["--disable-back-forward-cache"] });
  try {
    const context = await browser.newContext({ baseURL: base });
    await check(await context.newPage(), true);
  } finally {
    await browser.close();
  }
});

test("the nav's Vehicle opens the vehicle worked on, and a phone's More holds the sidebar", async ({ page }, testInfo) => {
  await workingCookie(page, testInfo.project.use.baseURL as string, "KTM 390");
  await page.goto("/shopping");
  const sheet = page.locator("#more");
  const mobile = phone(testInfo);
  if (mobile) {
    await expect(sheet).toBeHidden();
    await sidebar(page);
    await expect(sheet).toBeVisible();
    // It holds what the tab bar hasn't: Activity, the theme, Work on.
    await expect(sheet.getByRole("link", { name: "Activity" })).toBeVisible();
    await expect(sheet.getByRole("link", { name: "Stock", exact: true })).toBeHidden();
    await expect(sheet.locator(".work-on")).toBeVisible();
    // A tap outside closes it.
    await page.mouse.click(10, 10);
    await expect(sheet).toBeHidden();
  }
  await (await sidebar(page)).getByRole("link", { name: "Vehicle", exact: true }).click();
  await expect(page).toHaveURL(/\/garage\/\d+$/);
  await expect(page.locator("main h1")).toHaveText("KTM 390");
  if (mobile) {
    await expect(sheet).toBeHidden();
    const current = page.locator(".tabbar .current");
    await expect(current).toHaveText("More");
    // Still while Appearance is open in More's place: the page is the same.
    await appearance(page);
    await expect(current).toHaveText("More");
    await expect(current.locator(".icon")).not.toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await expect(sheet).toBeHidden();
  }
  // The bar's name is no link, on any page.
  await expect(page.locator(".working-on a.working-name")).toHaveCount(0);
  // The list and the other vehicles are out of view meanwhile: no way to
  // them from its page, and an old link opens the vehicle worked on.
  await expect(page.locator(".page-head").getByRole("link", { name: "Garage", exact: true })).toHaveCount(0);
  await page.goto("/garage");
  await expect(page).toHaveURL(/\/garage\/\d+$/);
  await expect(page.locator("main h1")).toHaveText("KTM 390");
  // Nor elsewhere: the nav's Vehicle opens it.
  await page.goto("/shopping");
  await expect(page.locator(".working-on a.working-name")).toHaveCount(0);
  await (await sidebar(page)).locator("a.nav-vehicle").click();
  await expect(page.locator("main h1")).toHaveText("KTM 390");
  // Switching on its page opens the one now worked on.
  await (await sidebar(page)).locator(".work-on").getByRole("button", { name: "KTM 1290" }).click();
  await expect(page).toHaveURL(/\/garage\/\d+$/);
  await expect(page.locator("main h1")).toHaveText("KTM 1290");
  // The dashboard leaves out its Garage card meanwhile.
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Garage", exact: true })).toHaveCount(0);
  // Stopping on a vehicle's page lists them all.
  await page.goto("/garage");
  await page.locator(".working-on").getByRole("button", { name: "All vehicles" }).click();
  await expect(page).toHaveURL(/\/garage$/);
  await expect(page.locator(".working-on")).toHaveCount(0);
  await expect(page.locator("a.vehicle-card").filter({ hasText: "KTM 390" })).toBeVisible();
});

test("a phone's More sheet greys the page, and Appearance takes its place", async ({ page }, testInfo) => {
  test.skip(!phone(testInfo), "More is a phone's");
  await workingCookie(page, testInfo.project.use.baseURL as string, "KTM 390");
  await page.goto("/shopping");
  // Taps in the middle of what a selector finds. The grey (the popover's
  // ::backdrop) takes a tap and only closes it; what isn't grey works.
  const tap = async (selector: string) => {
    const b = (await page.locator(selector).first().boundingBox())!;
    await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
  };
  const more = page.locator(".tabbar").getByRole("button", { name: "More" });
  const sheet = page.locator("#more");
  const panel = page.locator("#appearance");
  const stockTab = page.locator(".tabbar a[href='/stock']");
  const width = await page.evaluate(() => document.documentElement.clientWidth);
  const height = await page.evaluate(() => window.innerHeight);

  // The tab bar is on the screen's bottom edge, edge to edge.
  const tabs = (await page.locator(".tabbar").boundingBox())!;
  expect(tabs.x === 0 && tabs.width === width && tabs.y + tabs.height === height, `tab bar at ${JSON.stringify(tabs)} in ${width}×${height}`).toBe(true);
  // Its icons (and the current one's soft box) sit on whole pixels, which
  // the whole-pixel test doesn't see: it skips what is inside an <svg>, and
  // only lines icons up with text beside them.
  const tabIcons = await page.locator(".tabbar .icon").evaluateAll((els) => els.map((e) => e.getBoundingClientRect().y));
  expect(tabIcons.filter((y) => y !== Math.round(y)), "tab icons off whole pixels").toEqual([]);

  // More: the sheet rests on the tab bar, edge to edge, rounded at the top
  // (design.md#6-layout); measured once it has slid into place.
  await more.click();
  await expect(sheet).toBeVisible();
  await settled(sheet);
  const sh = (await sheet.boundingBox())!;
  expect(sh.y + sh.height, "the sheet's bottom").toBe(tabs.y);
  expect(sh.x === 0 && sh.width === width, `sheet at ${JSON.stringify(sh)} in ${width}px`).toBe(true);
  await expect(sheet).toHaveCSS("border-radius", "26px 26px 0px 0px");
  // The build isn't in it: it is the logo's title (and /healthz).
  await expect(sheet.locator(".sidebar-foot")).toBeHidden();
  // The tab bar's highlight says where you are: Shop stays lit, and More
  // isn't for being open, as a tab that isn't current (Stock).
  const look = (l: Locator) => l.evaluate((e) => `${getComputedStyle(e).color} ${getComputedStyle(e.querySelector(".icon")!).backgroundColor}`);
  expect(await look(more), "More while open").toBe(await look(stockTab));
  expect(await look(page.locator(".tabbar a[href='/shopping']")), "Shop while More is open").not.toBe(await look(stockTab));
  // The bar under the grey only closes it.
  await tap(".working-on .close-btn"); // would stop working on it
  await expect(sheet).toBeHidden();
  await expect(page).toHaveURL(/\/shopping\?v=\d+$/);
  await expect(page.locator(".working-on")).toBeVisible();
  // The tab bar isn't grey: More again closes it, another tab opens.
  await more.click();
  await expect(sheet).toBeVisible();
  await more.click();
  await expect(sheet).toBeHidden();
  await more.click();
  await tap(".tabbar a[href='/stock']");
  await expect(page).toHaveURL(/\/stock\?/);
  await page.goto("/shopping");
  await expect(stockTab).toBeVisible();

  // The grey stops at the tab bar, which stays as it is.
  const grey = (popover: Locator) => popover.evaluate((e) => {
    const s = getComputedStyle(e, "::backdrop");
    return s.visibility === "hidden" ? "none" : `${s.backgroundColor} to ${Math.round(window.innerHeight - parseFloat(s.bottom))}`;
  });
  const scrim = await grey(sheet);
  expect(scrim, "More's grey").toMatch(new RegExp(` to ${Math.round(tabs.y)}$`));
  // Appearance, from the sheet's palette button, takes the sheet's place:
  // the sheet is out of sight under it, its grey taken over by
  // Appearance's own, the same.
  await more.click();
  await sheet.getByRole("button", { name: "Appearance" }).click();
  await expect(panel).toBeVisible();
  await settled(panel);
  const ap = (await panel.boundingBox())!;
  expect(ap.y + ap.height, "Appearance's bottom").toBe(tabs.y);
  expect(ap.x === 0 && ap.width === width, `Appearance at ${JSON.stringify(ap)} in ${width}px`).toBe(true);
  await expect(sheet.locator(".nav")).toBeHidden();
  expect(await grey(sheet), "More's grey under Appearance").toBe("none");
  expect(await grey(panel), "Appearance's grey").toBe(scrim);
  // Out of reach: a tap on the page closes both, and opens nothing.
  await tap(".working-on .close-btn"); // would stop working on it
  await expect(panel).toBeHidden();
  await expect(sheet).toBeHidden();
  await expect(page).toHaveURL(/\/shopping\?v=\d+$/);
  await expect(page.locator(".working-on")).toBeVisible();
  // Back to More, by ‹, by the tab bar's More (a tap or a key) and by Esc: the sheet again,
  // and its grey. The two swap at once: nothing of Appearance lingers in
  // or out (a fade shows the page through it; its grey left on More's is
  // twice as dark).
  const lingers = () => panel.evaluate((e) => e.getAnimations().map((a) => (a as CSSTransition).transitionProperty ?? a.id));
  await more.click();
  for (const back of [
    () => panel.getByRole("button", { name: "Back to More" }).click(),
    () => more.click(),
    async () => { await more.focus(); await page.keyboard.press("Enter"); },
    () => page.keyboard.press("Escape"),
  ]) {
    await sheet.getByRole("button", { name: "Appearance" }).click();
    expect(await lingers(), "Appearance fading in").toEqual([]);
    // Focus goes to ‹ (the palette button is out of sight with the sheet).
    await expect(panel.getByRole("button", { name: "Back to More" })).toBeFocused();
    await back();
    expect(await lingers(), "Appearance fading out").toEqual([]);
    await expect(panel).toBeHidden();
    await expect(sheet.locator(".nav")).toBeVisible();
    expect(await grey(sheet), "More's grey again").toBe(scrim);
  }
  // From ‹, focus is back on the palette button.
  await sheet.getByRole("button", { name: "Appearance" }).click();
  await panel.getByRole("button", { name: "Back to More" }).click();
  await expect(sheet.getByRole("button", { name: "Appearance" })).toBeFocused();
  // Then Esc, or More, closes it.
  await page.keyboard.press("Escape");
  await expect(sheet).toBeHidden();
  await more.click();
  await more.click();
  await expect(sheet).toBeHidden();
  // The bar has no Switch: the sheet's Work on list switches.
  await expect(page.locator(".working-on").getByRole("button")).toHaveCount(1);
});

test("Ctrl-click or middle-click on Copy as text opens the text", async ({ page, context }) => {
  await page.goto("/stock");
  const copy = page.getByRole("link", { name: "Copy as text" });
  // app.js must leave a modified or middle click to the browser, which then
  // opens the link like any other. Opening the tab is the browser's part:
  // waiting for it from a real Ctrl-click timed out now and then in
  // headless Chromium on CI. So: does app.js take the click over (a window
  // listener runs after the document's, sees, and stops the navigation)?
  const takenOver = (init: MouseEventInit) => copy.evaluate((a, init) => {
    let seen: boolean | undefined;
    window.addEventListener("click", (e) => { seen = e.defaultPrevented; e.preventDefault(); }, { once: true });
    a.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, ...init }));
    return seen;
  }, init);
  for (const init of [{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }, { button: 1 }]) {
    expect(await takenOver(init), JSON.stringify(init)).toBe(false);
  }
  await expect(page).toHaveURL(/\/stock$/);
  await expect(copy).not.toHaveAttribute("data-copied");

  // What the opened tab shows: the link's own URL, the text.
  const tab = await context.newPage();
  await tab.goto((await copy.getAttribute("href"))!);
  expect(tab.url()).toContain("/stock/export.txt");
  await expect(tab.locator("body")).toContainText("Silkolene 15W50 PRO 4 XP");
  await tab.close();

  // A plain click is app.js's to copy. (This one, made by a script, may not
  // write the clipboard, and then the page shows the text: so it comes last.)
  expect(await takenOver({})).toBe(true);
});

test("replaced photos show their thumbnails in the trash", async ({ page, isMobile }) => {
  // Three photos of one item, in different colours.
  const png = async (color: string) => Buffer.from(await page.evaluate((c) => {
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = 64;
    const g = canvas.getContext("2d")!;
    g.fillStyle = c;
    g.fillRect(0, 0, 64, 64);
    return canvas.toDataURL("image/png").split(",")[1];
  }, color), "base64");
  await page.goto("/stock");
  await page.locator(".item-row a.item-name").filter({ hasText: "Hiflofiltro" }).click();
  const item = page.url();
  // Take opens the camera, on a phone only; Browse, the photos or files.
  const take = page.getByLabel("Take a photo"), browse = page.getByLabel("Browse for a photo");
  await expect(take).toHaveAttribute("capture", "environment");
  if (isMobile) await expect(page.locator(".photo-take label")).toBeVisible();
  else await expect(page.locator(".photo-take")).toBeHidden();
  for (const [i, color] of ["#d32f2f", "#388e3c", "#1976d2"].entries()) {
    const file = { name: `p${i}.png`, mimeType: "image/png", buffer: await png(color) };
    await page.evaluate(() => { (window as any).before = true; });
    await (isMobile && i === 2 ? take : browse).setInputFiles(file); // sends itself
    await page.waitForFunction(() => !(window as any).before); // the page after the upload
    await expect(page).toHaveURL(item);
    await expect(page.locator(".flash-success")).toContainText(i === 0 ? "Saved the photo" : "Replaced the photo");
  }
  // Undo the last replace: the second photo is back, the third in the trash.
  await page.locator(".flash").getByRole("button", { name: "Undo" }).click();
  await expect(page.locator(".flash-success")).toContainText("Restored the photo of Hiflofiltro Oil Filter. The newer photo is in the trash.");

  await page.goto("/trash");
  const photos = page.locator("li").filter({ hasText: "Photo: Hiflofiltro Oil Filter" }).filter({ hasText: "Replaced today" });
  await expect(photos).toHaveCount(2);
  const thumbs = photos.locator("img.thumb");
  await expect(thumbs).toHaveCount(2);
  const colours = [];
  for (const img of await thumbs.all()) {
    await expect(img).toHaveJSProperty("complete", true);
    expect(await img.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0);
    colours.push(await img.evaluate((el: HTMLImageElement) => {
      const c = document.createElement("canvas");
      c.width = c.height = 1;
      c.getContext("2d")!.drawImage(el, 0, 0, 1, 1);
      return Array.from(c.getContext("2d")!.getImageData(0, 0, 1, 1).data.slice(0, 3));
    }));
  }
  // Newest first: the third (blue), then the first (red).
  expect(colours[0][2]).toBeGreaterThan(colours[0][0]);
  expect(colours[1][0]).toBeGreaterThan(colours[1][2]);
});

// A w x h RGB PNG, a gradient, made here so the test needs no files.
function gradientPNG(w: number, h: number): Buffer {
  const raw = Buffer.alloc((w * 3 + 1) * h);
  for (let y = 0; y < h; y++) {
    const row = y * (w * 3 + 1); // each row starts with filter type 0
    for (let x = 0; x < w; x++) raw.set([(x * 255) / w, (y * 255) / h, 128], row + 1 + x * 3);
  }
  const chunk = (type: string, data: Buffer) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const body = Buffer.concat([Buffer.from(type, "latin1"), data]);
    const crc = Buffer.alloc(4);
    crc.writeUInt32BE(zlib.crc32(body));
    return Buffer.concat([len, body, crc]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0);
  ihdr.writeUInt32BE(h, 4);
  ihdr.set([8, 2, 0, 0, 0], 8); // 8-bit RGB, not interlaced
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr), chunk("IDAT", zlib.deflateSync(raw)), chunk("IEND", Buffer.alloc(0)),
  ]);
}

// The width and height in a JPEG's or PNG's header.
function imageSize(b: Buffer): { type: string; w: number; h: number } {
  if (b.subarray(1, 4).toString("latin1") === "PNG") return { type: "png", w: b.readUInt32BE(16), h: b.readUInt32BE(20) };
  for (let i = 2; i + 9 < b.length; ) {
    const marker = b[i + 1];
    if (marker >= 0xc0 && marker <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(marker)) {
      return { type: "jpeg", h: b.readUInt16BE(i + 5), w: b.readUInt16BE(i + 7) };
    }
    i += 2 + b.readUInt16BE(i + 2);
  }
  throw new Error("not a JPEG or PNG");
}

// The photo file in a multipart upload.
function uploadedPhoto(req: Request): Buffer {
  const body = req.postDataBuffer()!;
  const boundary = "--" + /boundary=(.+)$/.exec(req.headers()["content-type"])![1];
  const start = body.indexOf("\r\n\r\n", body.indexOf('name="photo"')) + 4;
  return body.subarray(start, body.indexOf("\r\n" + boundary, start));
}

test("a large photo is shrunk in the browser, and the server shrinks an original", async ({ page }) => {
  const big = gradientPNG(2400, 1800);
  await page.goto("/stock");
  await page.locator(".item-row a.item-name").filter({ hasText: "Hiflofiltro" }).click();
  const item = new URL(page.url()).pathname;
  const sent: Buffer[] = [];
  await page.route("**/items/*/photo", (route) => {
    if (route.request().method() === "POST") sent.push(uploadedPhoto(route.request()));
    return route.continue();
  });
  await page.evaluate(() => { (window as any).before = true; });
  await page.getByLabel("Browse for a photo").setInputFiles({ name: "big.png", mimeType: "image/png", buffer: big });
  await page.waitForFunction(() => !(window as any).before);
  await expect(page.locator(".flash-success")).toContainText("Replaced the photo");
  expect(sent).toHaveLength(1);
  expect(imageSize(sent[0])).toEqual({ type: "jpeg", w: 1600, h: 1200 });
  expect(sent[0].length).toBeLessThan(big.length);

  // The server never relies on the browser: sent as it is (when the browser
  // can't decode it, say), the PNG is shrunk there.
  const res = await page.request.post(item + "/photo", { multipart: { photo: { name: "big.png", mimeType: "image/png", buffer: big } } });
  expect(res.ok()).toBe(true);
  const photo = await page.request.get(item + "/photo");
  expect(imageSize(await photo.body())).toEqual({ type: "jpeg", w: 1600, h: 1200 });
});

test("the photo opens larger on the page, and Close, Esc or a tap outside closes it", async ({ page, context }) => {
  await page.goto("/stock");
  await page.locator(".item-row a.item-name").filter({ hasText: "Hiflofiltro" }).click();
  const item = page.url();
  const open = page.getByRole("button", { name: "Show the photo larger" });
  const viewer = page.locator("dialog#photo-view");
  await expect(viewer).toBeHidden();

  // Close: the photo fills the window (within the page's margin), focus is back on the photo.
  await open.click();
  await expect(viewer).toBeVisible();
  await expect(viewer.getByRole("img")).toHaveJSProperty("complete", true);
  const shown = (await viewer.boundingBox())!;
  const win = page.viewportSize()!;
  expect(Math.max(shown.width / win.width, shown.height / win.height)).toBeGreaterThan(.8);
  expect(shown.width).toBeLessThanOrEqual(win.width);
  expect(shown.height).toBeLessThanOrEqual(win.height);
  // Hovered, its × turns red on the same frosted disc.
  const close = viewer.getByRole("button", { name: "Close" });
  const colours = () => close.evaluate((b) => [getComputedStyle(b).backgroundColor, getComputedStyle(b).color]);
  const atRest = await colours();
  await close.hover();
  const red = await close.evaluate((b) => {
    const probe = document.createElement("i");
    probe.style.color = "var(--danger)";
    b.append(probe);
    const c = getComputedStyle(probe).color;
    probe.remove();
    return c;
  });
  await expect.poll(colours).toEqual([atRest[0], red]);
  await close.click();
  await expect(viewer).toBeHidden();
  await expect(open).toBeFocused();

  // Esc.
  await open.click();
  await expect(viewer).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(viewer).toBeHidden();

  // A tap outside it (the photo is 4:3, so the top-left corner is outside on any of the projects).
  await open.click();
  await expect(viewer).toBeVisible();
  await page.mouse.click(2, 2);
  await expect(viewer).toBeHidden();

  // The page behind doesn't scroll, over the backdrop or over the photo
  // (made tall enough to scroll on every screen); closed, it does.
  await page.evaluate(() => { document.body.style.minHeight = "300vh"; });
  await open.click();
  await expect(viewer).toBeVisible();
  const before = await page.evaluate(() => window.scrollY);
  const box = (await viewer.boundingBox())!;
  for (const [x, y] of [[2, 2], [box.x + box.width / 2, box.y + box.height / 2]]) {
    await page.mouse.move(x, y);
    await page.mouse.wheel(0, 600);
  }
  await page.waitForTimeout(300);
  expect(await page.evaluate(() => window.scrollY)).toBe(before);
  await page.keyboard.press("Escape");
  await expect(viewer).toBeHidden();
  await page.mouse.wheel(0, 600);
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(before);

  // All on the same page: no new tab, no navigation.
  expect(context.pages()).toHaveLength(1);
  expect(page.url()).toBe(item);
});

// Bought once an item has its price in the facts, twice the Prices card with
// a line, and at a second shop the card has the switch to Shops.
test("an item's prices grow into a graph, then a row for each shop", async ({ page }) => {
  await addItem(page, { name: PRICED, qty: "0", vehicles: [] });
  await page.goto(await priced(page));
  const card = page.locator(".prices"), dots = card.locator(".graph-plot .price-dot");
  await expect(card).toHaveCount(0);
  await expect(lastPrice(page)).toHaveCount(0);

  await buy(page, "2023-02-11", "2", "4,80", "Moto24");
  await expect(lastPrice(page)).toHaveText(/^2\.40\s*EUR \/ piece$/);
  await expect(card).toHaveCount(0);

  await buy(page, "2023-08-02", "1", "2,60", "moto24");
  await expect(dots).toHaveCount(2);
  await expect(lastPrice(page)).toHaveCount(0);
  await expect(card.getByRole("heading")).toHaveText(/Prices\s*· 2 purchases$/);
  await expect(card).toHaveClass(/\blaid\b/);
  await expect(card.locator(".view-switch, .price-shops")).toHaveCount(0);
  await expect(priceFigure(page, "Lowest")).toHaveText(/^2\.40/);

  await buy(page, "2024-01-15", "1", "2,30", "Louis");
  await expect(card.locator(".view-switch button")).toHaveText(["Timeline", "Shops"]);
  for (const [on, total, shop] of [["2024-06-30", "2,65", "FC-Moto"], ["2024-09-12", "2,80", "Moto24"], ["2025-03-29", "2,75", "Louis"],
    ["2025-06-14", "2,90", "FC-Moto"], ["2025-06-14", "2,85", "Moto24"], ["2026-03-08", "2,95", "Louis"], ["2026-10-17", "3,05", "Moto24"]]) await buy(page, on, "1", total, shop);
  // A gift isn't a price.
  await buy(page, "2026-10-18", "1", "0", "Louis");
  await expect(card.getByRole("heading")).toHaveText(/· 10 purchases$/);
  await expect(dots).toHaveCount(10);
  await expect(card.locator(".price-figures")).toHaveText(/^\s*Last\s*3\.05\s*EUR \/ piece\s*Lowest\s*2\.30\s*EUR \/ piece\s*Average\s*2\.\d\d\s*EUR \/ piece\s*$/);
  // A third of the card each, a line between them and none at its edge.
  const thirds = await card.locator(".card").evaluate((c) => {
    const box = c.getBoundingClientRect();
    return { third: Math.floor(box.width / 3), lines: [...c.querySelectorAll(".price-figures > div")].map((d) => d.getBoundingClientRect().left - box.left) };
  });
  expect(thirds.lines).toEqual([-1, thirds.third - 1, 2 * thirds.third - 1]);
  await expect(page.locator("#history tbody tr")).toHaveCount(11);

  // Delete the last one paid for: its dot goes, and Undo brings it back.
  await page.locator("#history tr").filter({ hasText: "17 Oct 2026" }).getByRole("link", { name: /Edit the purchase/ }).click();
  await (await headAction(page, "button", "Delete")).click();
  await page.goto(await priced(page));
  await expect(dots).toHaveCount(9);
  await expect(priceFigure(page, "Last")).toHaveText(/^2\.95/);
  await page.goto("/trash");
  await page.getByRole("listitem").filter({ hasText: PRICED }).getByRole("button", { name: "Restore" }).first().click();
  await expect(page.locator(".flash-success")).toBeVisible();
  await page.goto(await priced(page));
  await expect(dots).toHaveCount(10);
  await expect(priceFigure(page, "Last")).toHaveText(/^3\.05/);
});

test("no page scrolls sideways", async ({ page }) => {
  const paths = ["/", "/stock", "/stock?sort=expiry&dir=desc", "/activity?sort=price", "/garage", "/services", "/shopping", "/activity", "/trash", "/items/new", "/kits/new", "/services/new", "/settings"];
  // Also every detail page linked from the stock list and vehicles.
  await page.goto("/stock");
  paths.push(await page.locator(".item-row a.item-name").first().getAttribute("href") as string);
  await page.goto("/garage");
  paths.push(await page.locator("a.vehicle-card").first().getAttribute("href") as string);
  await page.goto("/activity");
  paths.push(await page.locator('a[href^="/movements/"]').first().getAttribute("href") as string);
  paths.push(await priced(page));
  const overflows = async (p: string) => {
    await page.goto(p);
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow, `horizontal overflow on ${p}`).toBeLessThanOrEqual(0);
  };
  for (const p of paths) await overflows(p);
  await stockAs(page, "List");
  await overflows("/stock");
  await stockAs(page, "Grouped");
  // The bar while working on a vehicle.
  await workingCookie(page, test.info().project.use.baseURL as string, "KTM 1290");
  for (const p of ["/", "/stock", "/services", "/activity", "/shopping"]) await overflows(p);
});

// The item names of the table's rows, with repeats next to each other
// counted once.
async function columnRuns(page: Page, col: number) {
  const cells = await page.locator(`table.table tbody tr td:nth-child(${col})`).allInnerTexts();
  return cells.map((c) => c.trim()).filter((c, i, all) => i === 0 || c !== all[i - 1]);
}

test("sort the activity by clicking its headers", async ({ page }) => {
  await page.goto("/activity");
  const th = (name: string) => page.locator("table.table thead th").filter({ hasText: name });
  await expect(th("Date")).toHaveAttribute("aria-sort", "descending");
  await expect(th("Item")).not.toHaveAttribute("aria-sort");

  await th("Item").getByRole("link").click();
  await expect(page).toHaveURL(/\/activity\?sort=item$/);
  await expect(th("Item")).toHaveAttribute("aria-sort", "ascending");
  await expect(th("Date")).not.toHaveAttribute("aria-sort");
  const az = await columnRuns(page, 2);
  expect(az.length).toBeGreaterThan(2);

  await th("Item").getByRole("link").click();
  await expect(page).toHaveURL(/\/activity\?dir=desc&sort=item$/);
  await expect(th("Item")).toHaveAttribute("aria-sort", "descending");
  expect(await columnRuns(page, 2)).toEqual([...az].reverse());
  const sortItem = th("Item").getByRole("link");
  await expect(page.locator("#" + await sortItem.getAttribute("interestfor"))).toHaveText("Sort by Item, ascending");
  await expect(sortItem).toHaveAccessibleDescription("Sort by Item, ascending");

  // A kind chip keeps the sort.
  await page.locator(".chips").getByRole("link", { name: "Bought" }).click();
  await expect(page).toHaveURL(/dir=desc&kind=bought&sort=item/);
  await expect(th("Item")).toHaveAttribute("aria-sort", "descending");

  // Keyboard: the headers are links, with a visible focus ring.
  await th("Price").getByRole("link").focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/kind=bought&sort=price/);
  await expect(th("Price")).toHaveAttribute("aria-sort", "descending");
  const cells = await page.locator("table.table tbody tr td:nth-child(5)").allInnerTexts();
  const prices = cells.filter((c) => c.trim()).map((p) => parseFloat(p.replace(/[^\d.]/g, "")));
  expect(prices.length).toBeGreaterThan(1);
  expect(prices).toEqual([...prices].sort((a, b) => b - a));
  // Purchases without a price come last.
  expect(cells.slice(prices.length).every((c) => !c.trim())).toBe(true);
});

test("pick a year on the Activity page", async ({ page }) => {
  await page.goto("/activity?kind=bought");
  const year = page.getByLabel("Year");
  const thisYear = await year.locator('option:not([value=""])').first().getAttribute("value");
  expect(thisYear).toBeTruthy();
  await year.selectOption(thisYear!);
  // The page reloads for that year and keeps the kind.
  await expect(page).toHaveURL(new RegExp(`\\?kind=bought&year=${thisYear}$`));
  await expect(year).toHaveValue(thisYear!);
  await expect(page.getByText(`What you bought in ${thisYear}`)).toBeVisible();
  await expect(page.locator("table.table tbody tr").first()).toBeVisible();
  await year.selectOption({ label: "All years" });
  await expect(page).toHaveURL(/\?kind=bought&year=$/);
  await expect(year).toHaveValue("");
  // Back shows the year of the page it goes to, not the last one picked.
  await page.goBack();
  await expect(page).toHaveURL(new RegExp(`year=${thisYear}$`));
  await expect(year).toHaveValue(thisYear!);
  await page.goBack();
  await expect(page).toHaveURL(/\?kind=bought$/);
  await expect(year).toHaveValue("");
});

test("Back to Activity from Chrome's page cache shows that page's year", async ({ baseURL }, testInfo) => {
  test.skip(testInfo.project.name !== "laptop", "Chrome's page cache is the same on every screen");
  const browser = await chromium.launch({ channel: "chromium", ignoreDefaultArgs: ["--disable-back-forward-cache"] });
  try {
    const page = await browser.newPage({ baseURL });
    await page.addInitScript(() => {
      window.addEventListener("pageshow", (e) => { (window as any).fromCache = e.persisted; });
    });
    await page.goto("/activity?kind=bought");
    const year = page.getByLabel("Year");
    const thisYear = await year.locator('option:not([value=""])').first().getAttribute("value");
    await year.selectOption(thisYear!);
    await expect(page).toHaveURL(new RegExp(`year=${thisYear}$`));
    await page.evaluate(() => history.back());
    await expect(page).toHaveURL(/\?kind=bought$/);
    await expect.poll(() => page.evaluate(() => (window as any).fromCache)).toBe(true);
    await expect(year).toHaveValue("");
    // So the same year can be picked again.
    await year.selectOption(thisYear!);
    await expect(page).toHaveURL(new RegExp(`year=${thisYear}$`));
  } finally {
    await browser.close();
  }
});

test("Back from Chrome's page cache comes with no card open", async ({ baseURL }, testInfo) => {
  test.skip(testInfo.project.name !== "laptop", "Chrome's page cache is the same on every screen");
  const browser = await chromium.launch({ channel: "chromium", ignoreDefaultArgs: ["--disable-back-forward-cache"] });
  try {
    const page = await browser.newPage({ baseURL });
    await page.addInitScript(() => {
      window.addEventListener("pageshow", (e) => { (window as any).fromCache = e.persisted; });
    });
    await page.goto("/settings");
    await page.locator("main").locator(".tip-btn").first().click();
    await expect(page.locator(":popover-open")).toHaveCount(1);
    await page.waitForTimeout(300); // the hover's own delay, which would open it on the way back
    await page.evaluate(() => { location.href = "/stock"; });
    await expect(page).toHaveURL(/\/stock$/);
    await page.mouse.move(0, 0); // off the "?", which would open it again
    await page.evaluate(() => history.back());
    await expect(page).toHaveURL(/\/settings$/);
    await expect.poll(() => page.evaluate(() => (window as any).fromCache)).toBe(true);
    await expect(page.locator(":popover-open")).toHaveCount(0);
  } finally {
    await browser.close();
  }
});

// The × of a row, by its key: the focus goes to the row now in its place,
// not to the top of the page.
test("a row removed by its key leaves the focus on the next", async ({ page }) => {
  await page.goto("/items/new");
  const codes = page.locator('#sku-rows input[name="sku_code"]');
  await codes.nth(0).fill("A-1");
  await codes.nth(1).fill("B-2");
  const removes = page.locator("#sku-rows").getByRole("button", { name: "Remove SKU" });
  await removes.nth(0).focus();
  await page.keyboard.press("Enter");
  await expect(codes.nth(0)).toHaveValue("B-2");
  await expect(removes.nth(0)).toBeFocused();
  // The last one with something in it: the empty row's box.
  await page.keyboard.press("Enter");
  await expect(codes).toHaveCount(1);
  await expect(codes.nth(0)).toHaveValue("");
  await expect(codes.nth(0)).toBeFocused();
});

// A refused form's red: a choice with nothing picked has it too, and the
// form starts at the pack size when that is what is wrong.
test("a refused choice and a refused pack size are marked", async ({ page }) => {
  await page.goto("/garage/new");
  await page.getByRole("button", { name: "Save vehicle" }).click();
  const red = await page.locator(".has-error input").first().evaluate(() => {
    const probe = document.body.appendChild(document.createElement("i"));
    probe.style.color = "var(--danger)";
    const c = getComputedStyle(probe).color;
    probe.remove();
    return c;
  });
  const choices = page.locator(".has-error .segmented");
  expect(await choices.count()).toBeGreaterThan(0);
  await expect(choices.first().locator("label").first()).toHaveCSS("border-top-color", red);
  await page.goto("/items/new");
  await page.getByRole("textbox", { name: "Name", exact: true }).fill("Refused");
  await page.locator('input[name="sku_code"]').first().fill("A-1");
  const pack = page.locator('input[name="sku_pack"]').first();
  await pack.fill("lots");
  await page.keyboard.press("Control+Enter");
  await expect(page.getByText("Check the highlighted rows")).toBeVisible();
  await expect(pack).toBeFocused();
});

test("sort the stock with Sort by and its direction", async ({ page }) => {
  await stockAs(page, "List");
  const names = () => page.locator("#results .item-row .item-name").allInnerTexts();
  const az = await names();
  const sort = page.getByLabel("Sort by");
  await expect(sort).toHaveValue("name");
  const asc = page.locator("#sort-dir label").first();
  const desc = page.locator("#sort-dir label").last();
  await expect(asc).toHaveText("A–Z");
  await expect(page.locator("#dir-asc")).toBeChecked();

  // The direction flips the list, without a reload, and the address keeps it.
  await page.evaluate(() => { (window as any).same = true; });
  await desc.click();
  await expect(page).toHaveURL(/\/stock\?dir=desc$/);
  await expect.poll(names).toEqual([...az].reverse());
  await expect(page.locator("#dir-desc")).toBeChecked();
  expect(await page.evaluate(() => (window as any).same)).toBe(true);

  // Another key starts in its own direction, with its own labels.
  await sort.selectOption("recent");
  await expect(page).toHaveURL(/\/stock\?sort=recent$/);
  await expect(page.locator("#dir-desc")).toBeChecked();
  await expect(desc).toHaveText("Newest first");
  await expect(asc).toHaveText("Oldest first");
  // The item changed last comes first, and last the other way round.
  const screen = "Oil Screen 2 O-Ring";
  const before = await row(page, screen).locator(".qty").innerText();
  await row(page, screen).getByRole("button", { name: /^Add / }).click();
  await expect(row(page, screen).locator(".qty")).not.toHaveText(before);
  await page.reload();
  await expect(page.locator("#results .item-row").first()).toContainText(screen);
  await asc.click();
  await expect(page).toHaveURL(/\/stock\?dir=asc&sort=recent$/);
  await expect(page.locator("#results .item-row").last()).toContainText(screen);
  await row(page, screen).getByRole("button", { name: /^Use / }).click();
  await expect(row(page, screen).locator(".qty")).toHaveText(before);

  // Sorting isn't a filter, and the other links keep it.
  await expect(page.locator("#results")).not.toContainText("Clear filters");
  await page.locator("#results").getByRole("button", { name: "Grouped" }).click();
  await expect(page.locator("#results")).toHaveAttribute("data-view", "grouped");
  await expect(page).toHaveURL(/\/stock\?dir=asc&sort=recent$/);
  await expect(page.getByLabel("Sort by")).toHaveValue("recent");
});

// The switch loads the page again in its own place in the history, so Back
// leads where it did; and a page Back brings from before a switch shows the
// view chosen since.
test("Stock's Grouped or List stays as chosen, Back too", async ({ baseURL }) => {
  const browser = await chromium.launch({ channel: "chromium", ignoreDefaultArgs: ["--disable-back-forward-cache"] });
  try {
    const page = await browser.newPage({ baseURL });
    const view = page.locator("#results");
    await page.goto("/stock");
    await expect(view).toHaveAttribute("data-view", "grouped");
    await page.goto("/stock?low=1");
    const entries = await page.evaluate(() => history.length);
    await view.getByRole("button", { name: "List" }).click();
    await expect(view).toHaveAttribute("data-view", "list");
    await expect(page).toHaveURL(/\/stock\?low=1$/);
    expect(await page.evaluate(() => history.length)).toBe(entries);
    // The filters keep it, and so does the switch they swap in.
    await page.getByLabel("Low stock").uncheck();
    await expect(page).toHaveURL(/\/stock$/);
    await expect(view).toHaveAttribute("data-view", "list");
    await page.goBack({ waitUntil: "commit" });
    await expect(page).toHaveURL(/\/stock\?low=1$/);
    await expect(view).toHaveAttribute("data-view", "list");
    await page.goBack({ waitUntil: "commit" });
    await expect(page).toHaveURL(/\/stock$/);
    await expect(view).toHaveAttribute("data-view", "list");
    // Not saved: it says so, and works once it can be.
    await page.route("**/stock-view", (r) => r.abort());
    await view.getByRole("button", { name: "Grouped" }).click();
    await expect(page.locator(".toast").last()).toHaveText("Can't reach the server.");
    await expect(view).toHaveAttribute("data-view", "list");
    await page.unroute("**/stock-view");
    await page.route("**/stock-view", (r) => r.fulfill({ status: 500 }));
    await view.getByRole("button", { name: "Grouped" }).click();
    await expect(page.locator(".toast").last()).toHaveText("Pitbox hit an error. Try again.");
    await expect(view).toHaveAttribute("data-view", "list");
    await page.unroute("**/stock-view");
    await view.getByRole("button", { name: "Grouped" }).click();
    await expect(view).toHaveAttribute("data-view", "grouped");
  } finally {
    await browser.close();
  }
});

// Boxes that don't start and end on whole CSS pixels (docs/design.md):
// the browser snaps text to whole pixels but not icons or borders, so text
// on a fraction moves against its icon from row to row, and a border on one
// is drawn blurred across two. Icons, images and inline text are skipped,
// and so is what is hidden from sight (.sr-only, or clipped away like it,
// as the Working on bar's button names).
async function offGrid(page: Page) {
  return page.evaluate(() => {
    const clipped = (el: Element) => { const cs = getComputedStyle(el); return cs.clip === "rect(0px, 0px, 0px, 0px)" || cs.clipPath === "inset(50%)"; };
    const frac = (v: number) => Math.abs(v - Math.round(v)) > 0.01;
    const out: string[] = [];
    for (const el of document.querySelectorAll("body *")) {
      if (el.closest("svg") || el.closest(".sr-only") || clipped(el) || ["IMG", "SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE", "OPTION", "BR"].includes(el.tagName)) continue;
      const display = getComputedStyle(el).display;
      if (display === "inline" || display === "none" || display === "contents") continue;
      const r = el.getBoundingClientRect();
      if (!r.width || !r.height) continue;
      const top = r.top + window.scrollY;
      if (frac(top) || frac(r.height)) {
        out.push(`${el.tagName.toLowerCase()}${[...el.classList].map((c) => "." + c).join("")} top ${top.toFixed(2)} height ${r.height.toFixed(2)}`);
      }
    }
    return out;
  });
}

// Text that doesn't line up: an icon against the capitals of the text
// beside it, and the capitals of things side by side in a centred row (a
// table row, a list row, a toolbar), on the same line and one line tall
// each, by more than 1px; the capitals against the middle of their own box
// (a button, chip, badge, nav link, table header or heading bar) by more
// than .3px, since past that the space above them is a whole pixel more
// than below (Chrome puts the baseline on a whole pixel, so only some font
// sizes can be centred: docs/design.md#text-centred-in-its-box). Chips and
// badges are 24px tall, chips you pick or tap 30px. The capitals' middle is
// the baseline (the text box's top plus Manrope's ascent, 1.066em, rounded)
// less half their height (.735em). Monospace text (SKUs) is left out.
async function misaligned(page: Page) {
  return page.evaluate(() => {
    const vis = (el: Element) => {
      const r = el.getBoundingClientRect();
      const cs = getComputedStyle(el);
      return r.width > 0 && r.height > 0 && cs.visibility !== "hidden" && cs.opacity !== "0" && !el.closest(".sr-only") && cs.clip !== "rect(0px, 0px, 0px, 0px)" && cs.clipPath !== "inset(50%)";
    };
    const mono = (el: Element) => /mono|Menlo|Consolas/i.test(getComputedStyle(el).fontFamily);
    const caps = (t: Text) => {
      const fs = parseFloat(getComputedStyle(t.parentElement!).fontSize);
      const rg = document.createRange();
      rg.selectNodeContents(t);
      const r = rg.getClientRects()[0];
      return r.top + Math.round(1.066 * fs) - (0.735 * fs) / 2;
    };
    // An element's own text: direct, or inside its inline children.
    const ownText = (el: Element) => {
      const out: Text[] = [];
      const walk = (n: Node) => {
        for (const c of n.childNodes) {
          if (c.nodeType === Node.TEXT_NODE) { if ((c as Text).data.trim()) out.push(c as Text); }
          else if (c instanceof HTMLElement && getComputedStyle(c).display === "inline" && !mono(c)) walk(c);
        }
      };
      walk(el);
      return out;
    };
    const lines = (el: Element) => {
      const t = ownText(el)[0];
      if (!t) return 0;
      const rg = document.createRange();
      rg.selectNodeContents(t);
      return new Set([...rg.getClientRects()].map((r) => Math.round(r.top))).size;
    };
    // How tall everything inside an element is, icons and text included.
    const extent = (k: Element) => {
      let top = Infinity, bottom = -Infinity;
      const add = (r: DOMRect) => { if (r.height) { top = Math.min(top, r.top); bottom = Math.max(bottom, r.bottom); } };
      for (const n of k.querySelectorAll("*")) if (!(n instanceof SVGElement) || n.matches("svg.icon")) add(n.getBoundingClientRect());
      const tw = document.createTreeWalker(k, NodeFilter.SHOW_TEXT);
      for (let x = tw.nextNode(); x; x = tw.nextNode()) {
        if (!(x as Text).data.trim()) continue;
        const rg = document.createRange();
        rg.selectNodeContents(x);
        for (const r of rg.getClientRects()) add(r);
      }
      return [top, bottom];
    };
    const name = (el: Element) => el.tagName.toLowerCase() + [...el.classList].map((c) => "." + c).join("");
    const out: string[] = [];
    for (const svg of document.querySelectorAll("svg.icon")) {
      const el = svg.parentElement!;
      const t = ownText(el)[0];
      if (!vis(svg) || !t || mono(el) || getComputedStyle(el).flexDirection === "column") continue;
      const r = svg.getBoundingClientRect(), d = r.top + r.height / 2 - caps(t);
      if (Math.abs(d) > 1) out.push(`icon in ${name(el)} ${d.toFixed(2)}px off its text`);
    }
    const middle = (el: Element) => {
      const cs = getComputedStyle(el), r = el.getBoundingClientRect();
      return (r.top + parseFloat(cs.borderTopWidth) + r.bottom - parseFloat(cs.borderBottomWidth)) / 2;
    };
    // A kit start's status stands on the button name's baseline instead,
    // on purpose (docs/design.md, Status & State Badges).
    for (const el of document.querySelectorAll(".btn, .chip, .badge:not(.kit-start .badge), .nav a, .toggle, .segmented :is(label, a, button), .kbd, .count, .flash, .sort-link, .tile .label, :is(.table, .schedule) thead th, .ring b")) {
      const t = ownText(el)[0];
      if (!vis(el) || !t || mono(el) || lines(el) !== 1) continue;
      const d = caps(t) - middle(el);
      if (Math.abs(d) > 0.3) out.push(`text of ${name(el)} ${d.toFixed(2)}px off its middle`);
    }
    // A heading bar's heading, while the bar is one row.
    for (const bar of document.querySelectorAll(".card-head, .section-head")) {
      const h = bar.querySelector(":scope > h2");
      const t = h && ownText(h)[0];
      if (!h || !t || !vis(bar) || lines(h) !== 1) continue;
      const hr = h.getBoundingClientRect();
      if ([...bar.children].some((k) => vis(k) && k.getBoundingClientRect().top >= hr.bottom)) continue;
      const d = caps(t) - middle(bar);
      if (Math.abs(d) > 0.3) out.push(`heading of ${name(bar)} ${d.toFixed(2)}px off its middle`);
    }
    // Chips you pick (the filter bars) are a small button's height; the
    // sidebar's Work on and Stock by vehicle are list rows, as tall as the
    // nav's (design.md#10-chips-vs-badges).
    const tap = ".chip-toggle, .work-on .chip, .nav-vehicles .chip";
    for (const el of document.querySelectorAll(`.chip:not(${tap}), .badge:not(.kit-start .badge)`)) {
      const h = el.getBoundingClientRect().height;
      if (vis(el) && h !== 24) out.push(`${name(el)} ${h}px tall, not 24px`);
    }
    // A vehicle's chip is written as a badge is, and is a key tag: a point
    // at its front (Chrome reads a bevel back as superellipse(0)), no
    // outline (design.md#10-chips-vs-badges).
    for (const el of document.querySelectorAll(`.chip:not(${tap})`)) {
      const cs = getComputedStyle(el);
      const look = [cs.textTransform, cs.fontSize, cs.fontWeight, cs.borderTopWidth, cs.cornerTopLeftShape, cs.borderTopLeftRadius, cs.cornerBottomLeftShape, cs.borderBottomLeftRadius].join(" ");
      if (look !== "uppercase 10.4px 650 0px superellipse(0) 9px 50% superellipse(0) 9px 50%") out.push(`${name(el)} is no key tag: ${look}`);
    }
    for (const el of document.querySelectorAll(`:is(${tap}):not(.sidebar .chip)`)) {
      const h = el.getBoundingClientRect().height;
      if (vis(el) && h !== 30) out.push(`${name(el)} ${h}px tall, not 30px`);
    }
    for (const el of document.querySelectorAll("body *")) {
      if (!vis(el) || el instanceof SVGElement) continue;
      const cs = getComputedStyle(el);
      const centred = cs.alignItems === "center" && ((cs.display.includes("flex") && !cs.flexDirection.startsWith("column")) || cs.display.includes("grid"));
      if (!centred && el.tagName !== "TR") continue;
      const kids = [...(el instanceof HTMLTableRowElement ? el.cells : el.children)].filter((k) => vis(k) && !(k instanceof SVGElement));
      const ms: [Element, number, number, number][] = [];
      for (const k of kids) {
        const t = ownText(k)[0];
        const kcs = getComputedStyle(k);
        // A kit's part rows are centred on purpose, name and stock meter as one
        // block, so the name sits above the amounts: those rows aren't compared.
        if (!t || mono(k) || lines(k) !== 1 || (el.tagName === "TR" && (kcs.verticalAlign !== "middle" || el.querySelector(".meter")))) continue;
        const [top, bottom] = extent(k);
        if (bottom - top <= 1.5 * parseFloat(kcs.lineHeight)) ms.push([k, caps(t), top, bottom]);
      }
      // Only what shares a line: a wrapped row is several.
      ms.sort((a, b) => a[2] - b[2]);
      const groups: { ms: typeof ms; bottom: number }[] = [];
      for (const m of ms) {
        const g = groups[groups.length - 1];
        if (g && m[2] < g.bottom) { g.ms.push(m); g.bottom = Math.max(g.bottom, m[3]); }
        else groups.push({ ms: [m], bottom: m[3] });
      }
      for (const g of groups) {
        const v = g.ms.map((m) => m[1]);
        const spread = Math.max(...v) - Math.min(...v);
        if (g.ms.length > 1 && spread > 1) out.push(`text in ${name(el)}: ${g.ms.map((m) => name(m[0])).join(", ")} ${spread.toFixed(2)}px apart`);
      }
    }
    return out;
  });
}

// KTM 390 was bought on 1 Mar 2024 and its oil service first logged long
// after that year: ticked Required by the warranty, the warranty is lost.
// The vehicle page says what in a red card under its top card, naming the
// limit (was due by 1 Mar 2025), never the grace, and its top card's Warranty
// ends says lost. It stays lost, so the page-wide tests below measure the card
// too.
test("a missed service the warranty asks for shows in a red card", async ({ page }) => {
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 390") }) }).click();
  const vehicle = page.url();
  await expect(page.locator("#warranty-lost")).toHaveCount(0);
  await page.locator("a.tile", { hasText: "Services" }).click();
  await page.locator("a.kit-row").filter({ hasText: "Oil Service" }).click();
  await (await headAction(page, "link", "Edit", true)).click();
  await page.getByLabel("Required by the warranty").check();
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page.locator(".flash-success")).toBeVisible();

  await page.goto(vehicle);
  await expect(page.locator(".page-head .badge-danger")).toHaveText("Warranty lost");
  const card = page.locator("#warranty-lost");
  await expect(card.getByRole("heading", { name: "Warranty lost" })).toBeVisible();
  await expect(card.locator("li")).toHaveCount(1);
  // One kind of service (no halfway, no break-in): named alone.
  await expect(card.locator("li .title")).toHaveText("Oil Service");
  // Missed by its date only: the reading, not passed, isn't named.
  await expect(card.locator("li")).toContainText("Was due by 1 Mar 2025");
  await expect(card.locator("li")).not.toContainText("at the latest");
  await expect(card.locator("li")).not.toContainText("1 Apr 2025");
  // Right under the top card, over the vehicle's lists.
  await expect(page.locator(".vehicle-top + #warranty-lost + .tiles")).toHaveCount(1);
  // The top card's Warranty ends says lost, in red.
  const ends = page.locator(".vehicle-top .hero-facts > div").filter({ hasText: /Warranty ends / });
  await expect(ends.locator(".hero-state.overdue")).toHaveText("Lost");
});

// The top of a vehicle's page: the reading in a dial of how much of the next
// service's interval is used, 160px, or 112px beside its text on a phone. The
// reading stands in its middle, and is changed there: a click turns it into
// its box, in place, and the pencil that says so shows only under the
// pointer. (The page-wide tests below measure the card's edges and text.)
test("a vehicle's page starts with its reading in a dial", async ({ page }, info) => {
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 390") }) }).click();
  const phone = info.project.name === "mobile";
  const top = page.locator(".vehicle-top");
  const got = await top.evaluate((card) => {
    const box = (sel: string) => card.querySelector(sel)!.getBoundingClientRect();
    const dial = box(".dial"), figure = box(".dial strong"), facts = box(".hero-facts"), reading = box(".dial-reading");
    return {
      size: [dial.width, dial.height],
      off: [Math.abs(figure.left + figure.right - dial.left - dial.right) <= 1, reading.top + reading.bottom - dial.top - dial.bottom],
      beside: facts.left >= dial.right && facts.top < dial.bottom && facts.bottom > dial.top,
      inside: figure.width < dial.width * .82,
    };
  });
  expect(got).toEqual({ size: phone ? [112, 112] : [160, 160], off: [true, 0], beside: true, inside: true });
  // Its next service is the first of its kits on Services, and opens it.
  const vehicle = page.url();
  await page.goto("/services?v=" + vehicle.split("/").pop());
  const next = page.locator("a.kit-row").first();
  const [title, href, used] = [await next.locator(".title").textContent(), await next.getAttribute("href"), await next.locator(".ring").getAttribute("aria-label")];
  await page.goto(vehicle);
  await expect(top.locator(".hero-facts a")).toHaveText(title!);
  await expect(top.locator(".hero-facts a")).toHaveAttribute("href", href!);
  await expect(top.locator(".dial-used")).toHaveAccessibleName(used!);

  const dial = top.locator(".dial-open"), box = top.locator('input[name="odometer"]'), was = await box.inputValue();
  const pencil = dial.locator(".icon").first(), middle = (l: Locator) => l.evaluate((e) => {
    const r = e.getBoundingClientRect();
    return [r.left + r.right, r.top + r.bottom].map((n) => Math.round(n));
  });
  await page.mouse.move(0, 0);
  await expect(pencil).toHaveCSS("opacity", "0");
  if (!phone) {
    await dial.hover();
    await expect(pencil).toHaveCSS("opacity", "1");
    await expect(dial).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
  }
  // The number and its unit stay where they stood.
  const stood = [await middle(dial.locator("strong")), await middle(dial.locator(".dial-unit"))];
  await dial.click();
  await expect(box).toBeFocused();
  await expect(dial).toBeHidden();
  expect([await middle(box), await middle(top.locator(".dial-form .dial-unit"))]).toEqual(stood);
  // Esc puts it back, typed in or not, and the focus with it; leaving it as
  // it was too, but not with something typed.
  await box.fill("1");
  await box.press("Escape");
  await expect(dial).toBeFocused();
  await expect(box).toHaveValue(was);
  await dial.press("Enter");
  await expect(box).toBeFocused();
  const aside = page.locator(".vehicle-top .hero-foot dt").first();
  await aside.click();
  await expect(dial).toBeVisible();
  await dial.click();
  await box.fill("+7");
  await top.locator(".dial-form .dial-unit").click(); // beside the box
  await expect(box).toBeFocused();
  await expect(box).toHaveValue("+7");
  await top.getByRole("button", { name: "Save odometer" }).click(); // written out as it is saved
  const reading = async () => (await top.locator(".dial strong").textContent())!.replace(/\D/g, "");
  await expect.poll(reading).toBe(String(Number(was) + 7));
  await dial.click();
  await box.fill(String(Number(was) + 8));
  await aside.click();
  await expect(box).toBeVisible();
  await top.getByRole("button", { name: "Save odometer" }).click();
  await expect.poll(reading).toBe(String(Number(was) + 8));
  await expect(box).toBeHidden();
  // Refused, it is still in its box, to correct.
  await dial.click();
  await box.fill("0");
  await box.press("Enter");
  await expect(page.locator(".flash-error")).toBeVisible();
  await expect(box).toBeFocused();
  await expect(box).toHaveValue("0");
  await expect(box).toHaveAttribute("aria-invalid", "true");
  // Put back, it is the reading again, with nothing wrong. A double click
  // opens it as a click does: its second one saves nothing, and leaves it open.
  await box.press("Escape");
  const at = (await dial.boundingBox())!;
  await page.mouse.dblclick(at.x + at.width / 2, at.y + at.height - 12);
  await expect(box).toBeFocused();
  await expect(box).toHaveValue(String(Number(was) + 8));
  await expect(box).not.toHaveAttribute("aria-invalid");
  await expect(top.locator(".has-error")).toHaveCount(0);
  await expect(page.locator(".flash-error")).toBeVisible(); // the page it was
  await box.fill(was);
  await box.press("Enter");
  await expect.poll(reading).toBe(was); // saved: the box alone would say it before that
});

// A vehicle's page links to its lists instead of repeating them: the
// dashboard's tiles, six in a row, or on a phone two by two. Kits opens
// Services at its kits: beside the history they are at the top, so the page
// keeps its header in view; on a phone they are under it.
test("a vehicle's page links to its lists", async ({ page }, info) => {
  const size = () => page.locator("a.tile").evaluateAll((all) => all.map((a) => { const r = a.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; }));
  await page.goto("/");
  const dashboard = await size();
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 390") }) }).click();
  const vehicle = page.url(), id = vehicle.split("/").pop();
  const tiles = page.locator("a.tile");
  await expect(tiles.locator(".label")).toHaveText(["Services", "Kits", "Items", "Low stock", "Shopping list", "Activity"].map((l) => new RegExp(`^\\s*${l}$`)));
  const boxes = await size();
  // But for its last two: money is smaller, and on a phone so is their row.
  expect(boxes.slice(0, 4).map((b) => [b.x, b.w, b.h]), "the dashboard's tiles").toEqual(dashboard.slice(0, 4).map((b) => [b.x, b.w, b.h]));
  expect(new Set(boxes.map((b) => b.y)).size).toBe(phone(info) ? 3 : 1);
  await expect(page.locator(".kit-row, .item-row, li.service, .movements")).toHaveCount(0);
  // What needs doing beside a figure makes no tile taller, and stays in it.
  const tall = await tiles.nth(1).evaluate((t) => {
    const v = t.querySelector(".value")!, h = t.getBoundingClientRect().height;
    v.innerHTML = '19 <span class="tile-notes"><span class="danger">12 over</span> <span class="warn">10 due</span></span>';
    // Where a line of text stands: the bottom of an empty box put in it.
    const base = (e: Element) => {
      const probe = document.createElement("span");
      probe.style.display = "inline-block";
      e.append(probe);
      const y = probe.getBoundingClientRect().bottom;
      probe.remove();
      return y;
    };
    const figure = document.createElement("span");
    figure.append(v.firstChild!);
    v.prepend(figure);
    return [t.getBoundingClientRect().height - h, Math.max(0, v.scrollWidth - v.clientWidth), base(v.querySelector(".tile-notes")!.lastElementChild!) - base(figure)];
  });
  expect(tall, "the tile's growth, what sticks out of it, and its last note off the figure's line").toEqual([0, 0, 0]);
  await page.goto(vehicle);
  for (const [name, path, rows] of [["Services", `services\\?v=${id}`, ""], ["Kits", `services\\?v=${id}#kits`, "#kits .kit-row"], ["Items", `stock\\?v=${id}`, ".item-row"],
    ["Low stock", `stock\\?low=1&v=${id}`, ".item-row"], ["Shopping list", `shopping\\?v=${id}`, ""], ["Activity", `activity\\?v=${id}`, ".main tbody tr"]]) {
    const tile = tiles.filter({ hasText: name }), counted = parseInt((await tile.locator(".value").textContent())!);
    await tile.click();
    await expect(page).toHaveURL(new RegExp(`/${path}$`));
    if (rows) await expect(page.locator(rows)).toHaveCount(counted);
    if (name === "Kits") {
      await expect(page.locator("#kits .card-head")).toBeInViewport({ ratio: 1 });
      if (!phone(info)) await expect(page.locator(".page-head h1")).toBeInViewport({ ratio: 1 });
    }
    await page.goto(vehicle);
  }
});

// A service dated before the vehicle was bought is from the service book:
// Log service's line says so, a kit's starts without the kit's parts, and
// it takes parts and labour from the
// previous owner's invoice like the user's own (the parts bought first, on
// the invoice's day). It is listed in a Previous owners card under Service
// history on the vehicle's services, with its own labour total, and not on the services page for every vehicle. KTM 1290 is first registered two years before it was
// bought here, so the book has room (the later tests measure its pages with
// it).
test("a service from before the purchase is logged from the service book", async ({ page }) => {
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 1290") }) }).click();
  const vehicle = page.url();
  await (await headAction(page, "link", "Edit", true)).click();
  await field(page, "First registered on").fill("2022-03-01");
  await page.getByRole("button", { name: "Save vehicle" }).click();
  await expect(page.locator(".flash-success")).toBeVisible();

  // The invoice's O-ring, bought on its day: the service takes it, so the
  // stock ends where it was.
  await page.goto("/stock");
  await row(page, "Oil Screen 1+2 O-Ring").getByRole("link").first().click();
  const oRing = page.url();
  await expect(page.locator("#item-qty")).toHaveText("6 pcs");
  const bought = page.locator("#panel-bought");
  await bought.getByLabel("Amount bought").fill("1");
  await bought.getByLabel("Bought on").fill("2023-03-10");
  await field(bought, "Total price (EUR)").fill("4,20");
  await bought.getByLabel("Shop").fill("KTM dealer");
  await bought.getByRole("button", { name: "Add to stock" }).click();
  await expect(page.locator("#item-qty")).toHaveText("7 pcs");

  // Log service from a kit: a previous owner's starts without the kit's
  // parts (bought first, on the invoice's day), which come back once the
  // date is after the purchase. The kit goes again, so the later tests see
  // the same kits.
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 1290");
  await field(page, "Name").fill("Screen Clean");
  await page.getByRole("textbox", { name: "Distance (km)", exact: true }).fill("15000");
  await pickPart(page.locator('input[name="line_item_text"]').first(), "KTM Oil Screen 1+2 O-Ring");
  await page.locator('input[name="line_qty"]').first().fill("2");
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page).toHaveURL(/\/kits\/\d+$/);
  const screenKit = page.url();
  await page.goto("/services/new?kit=" + screenKit.split("/").pop());
  const picked = () => page.locator('#part-lines input[name="part_item"]').evaluateAll((l) => l.filter((i) => (i as HTMLInputElement).value).length);
  await expect.poll(picked).toBe(1);
  await field(page, "Done on").fill("2023-03-10");
  await expect.poll(picked).toBe(0);
  await expect(page.locator('#part-lines input[name="part_item_text"]')).toHaveCount(1);
  await field(page, "Done on").fill("2024-03-02");
  await expect.poll(picked).toBe(1);
  await expect(page.locator('#part-lines input[name="part_qty"]').first()).toHaveValue("2");
  await page.goto(screenKit);
  await (await headAction(page, "button", "Delete")).click();
  await expect(page.locator(".flash-success")).toContainText("Deleted");

  await page.goto("/services/new");
  await pickVehicle(page, "KTM 1290");
  const parts = page.getByRole("heading", { name: "Parts used" });
  const labour = page.locator("#labor_cost");
  // The header's line: the user's own, or the book's (the other hidden).
  const ownLine = page.locator(".page-head [data-own-line]");
  const bookLine = page.locator(".page-head [data-book-line]");
  // Workshop's "?" too: empty is your own work, or on the book unknown.
  const ownTip = page.locator("#workshop-tip [data-own-line]");
  const bookTip = page.locator("#workshop-tip [data-book-line]");
  await expect(ownTip).not.toHaveAttribute("hidden");
  await expect(bookTip).toHaveAttribute("hidden");
  await expect(parts).toBeVisible();
  await expect(ownLine).toBeVisible();
  await expect(ownLine).toHaveText("The parts below are taken from stock when you save.");
  await expect(bookLine).toBeHidden();
  await field(page, "Work performed").fill("Service book stamp");
  await field(page, "Done on").fill("2023-03-10");
  // The book: the line says so; parts and labour stay, as on the user's own.
  await expect(bookLine).toBeVisible();
  await expect(bookLine).toHaveText("Before you bought it: a previous owner's service. Its parts are taken from stock too, so add them as Bought on the invoice's day first.");
  await expect(ownLine).toBeHidden();
  await expect(bookTip).not.toHaveAttribute("hidden");
  await expect(bookTip).toHaveText("Who did the work. Leave it empty if you don't know.");
  await expect(ownTip).toHaveAttribute("hidden");
  await expect(parts).toBeVisible();
  await expect(labour).toBeEnabled();
  // Back after the purchase, the user's own line; then the book again.
  await field(page, "Done on").fill("2024-03-02");
  await expect(ownLine).toBeVisible();
  await expect(bookLine).toBeHidden();
  await expect(ownTip).not.toHaveAttribute("hidden");
  await expect(bookTip).toHaveAttribute("hidden");
  await field(page, "Done on").fill("2023-03-10");
  await expect(bookLine).toBeVisible();
  await page.getByRole("textbox", { name: "Odometer (km)", exact: true }).fill("15000");
  await labour.fill("95");
  await pickPart(page.locator('input[name="part_item_text"]').first(), "KTM Oil Screen 1+2 O-Ring");
  await page.locator('input[name="part_qty"]').first().fill("1");
  await page.getByRole("button", { name: "Save service" }).click();
  await expect(page.locator(".flash-success")).toBeVisible();
  await page.goto(oRing);
  await expect(page.locator("#item-qty")).toHaveText("6 pcs");

  await page.goto(`/services?v=${vehicle.split("/").pop()}`);
  const history = page.locator("section.card").filter({ has: page.getByRole("heading", { name: "Service history" }) });
  const book = page.locator("section.card").filter({ has: page.getByRole("heading", { name: "Previous owners" }) });
  await expect(book).toHaveCount(1);
  await expect(book.locator(".card-head use")).toHaveAttribute("href", "#i-book-open");
  await expect(book.getByText("Service book stamp")).toBeVisible();
  await expect(history.getByText("Service book stamp")).toHaveCount(0);
  // Its labour is the card's total, not Service history's.
  await expect(book.locator(".card-foot .total")).toHaveText(/Labour in total\s*95\.00 EUR/);
  await expect(history.getByText("95.00 EUR")).toHaveCount(0);
  // Right under Service history, in its column.
  const [h, b] = [await history.boundingBox(), await book.boundingBox()];
  expect(b!.x).toBe(h!.x);
  expect(b!.width).toBe(h!.width);
  expect(b!.y).toBeGreaterThan(h!.y + h!.height);
  expect([...(await offGrid(page)), ...(await misaligned(page))]).toEqual([]);
  await page.goto("/services");
  await expect(page.getByRole("heading", { name: "Previous owners" })).toHaveCount(0);
  await expect(page.getByText("Service book stamp")).toHaveCount(0);
});

test("every box sits on whole pixels and its text lines up", async ({ page }) => {
  // Every page's offenders, so one run shows them all.
  const problems: string[] = [];
  const check = async (where: string) => {
    // Once what slides or fades in (a flash, a sheet) has come to rest; a
    // transition cut short (the sheet hidden as Appearance takes its place)
    // is at rest too, and one that follows a scroll (a graph's edges) never ends.
    await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a.timeline === document.timeline && a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {}))));
    for (const box of await offGrid(page)) problems.push(`${where}: ${box}`);
    for (const text of await misaligned(page)) problems.push(`${where}: ${text}`);
  };
  const link = async (url: string, selector: string) => {
    await page.goto(url);
    return (await page.locator(selector).first().getAttribute("href", { timeout: 5_000 })) as string;
  };
  const item = await link("/stock?q=Silkolene", ".item-row a.item-name");
  const vehicle = await link("/garage", "a.vehicle-card");
  const kit = await link("/services", "a.kit-row");
  const service = await link("/services", 'a.title[href^="/services/"]');
  const movement = await link("/activity", 'a[href^="/movements/"]');
  // Something on the shopping list, and the flash that says so.
  await page.goto("/shopping");
  if ((await page.locator('a[href$="/bought"]').count()) === 0) {
    await field(page, "Item").fill("Chain wax");
    await page.getByLabel("Quantity").fill("1");
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await expect(page.locator(".flash")).toBeVisible();
    await check("/shopping with a flash");
  }
  const bought = await link("/shopping", 'a[href$="/bought"]');
  const paths = ["/", "/stock", "/stock?low=1", "/stock?archived=1", "/stock?sort=expiry&dir=desc", item, "/items/new", item + "/edit",
    "/garage", "/garage?archived=1", vehicle, "/garage/new", vehicle + "/edit", "/services", "/services?archived=1", service, "/services/new", service + "/edit",
    "/services?v=" + vehicle.split("/").pop(), kit, kit + "?sort=missing", "/kits/new", kit + "/edit", "/shopping", "/shopping?v=" + vehicle.split("/").pop(), bought, "/activity", "/activity?sort=price",
    "/activity?kind=bought&year=2026", movement, "/trash", "/settings", "/no-such-page", await priced(page)];
  await stockAs(page, "List");
  await check("/stock as a list");
  await stockAs(page, "Grouped");
  for (const p of paths) {
    await page.goto(p);
    await check(p);
  }
  // The last one's prices by shop.
  await page.locator(".prices").getByRole("button", { name: "Shops" }).click();
  await check("an item's prices by shop");
  await page.locator(".prices").getByRole("button", { name: "Timeline" }).click();
  // An open hint, and a form sent back with its errors.
  await page.goto("/items/new");
  await page.getByRole("button", { name: "More about Keep at least" }).click();
  await check("/items/new with a hint open");
  await page.getByRole("button", { name: "Save item", exact: true }).click();
  await expect(page.locator(".error-summary")).toBeVisible();
  await check("/items/new with errors");
  // The kit form with its halfway service and its parts.
  await page.goto(kit + "/edit");
  await showBetween(page);
  await check(kit + "/edit with a halfway service");
  await between(page, "Inspections");
  await check(kit + "/edit with inspections");
  // Working on a vehicle: the bar on every page.
  await workingCookie(page, test.info().project.use.baseURL as string, "KTM 390");
  for (const p of ["/", "/stock", "/stock?v=all", "/services", "/activity", "/shopping", item]) {
    await page.goto(p);
    await check(`${p} working on a vehicle`);
  }
  if (await page.locator(".tabbar").isVisible()) {
    // A phone's More sheet, and Appearance in its place, working on a
    // vehicle and not.
    await page.goto("/shopping");
    await sidebar(page);
    await check("the More sheet open");
    await appearance(page);
    await check("Appearance open in the More sheet");
    await page.context().clearCookies({ name: "working_on" });
    await page.goto("/shopping");
    await sidebar(page);
    await check("the More sheet open, no vehicle worked on");
  }
  expect(problems).toEqual([]);
});

test("every page header has the same spacing", async ({ page }, testInfo) => {
  // Every page header is the same grid (design.md#7-page-headers): the
  // heading and the buttons share a row at least a button (36px) tall, the
  // heading centred in it, and the line under it (Archived, chips, badges,
  // then text) runs the full width, under the buttons too: 4px under the
  // row. In a main column under 680px (a phone, a narrow window) the heading
  // is at the top, the line 4px below, then the buttons 12px below that.
  // What follows starts 18px under the header. The item page once centred
  // its heading against its buttons, 3px lower than the rest, with its
  // badges 15px below; nine pages wrote the line as a <p>, whose margin put
  // 30px under the header instead of 18. layout.html now writes the header
  // (TestPageHeads keeps pages from writing their own).
  const link = async (url: string, selector: string) => {
    await page.goto(url);
    return (await page.locator(selector).first().getAttribute("href", { timeout: 5_000 })) as string;
  };
  const maybe = async (url: string, selector: string) => {
    await page.goto(url);
    const l = page.locator(selector).first();
    return (await l.count()) ? ((await l.getAttribute("href")) as string) : null;
  };
  const item = await link("/stock?q=Silkolene", ".item-row a.item-name");
  // Archived records only when earlier tests left some (the Go tests cover Archived leading the line).
  const archivedItem = await maybe("/stock?archived=1", ".item-row a.item-name");
  const vehicle = await link("/garage", "a.vehicle-card");
  const kit = await link("/services", "a.kit-row");
  const service = await link("/services", 'a.title[href^="/services/"]');
  const movement = await link("/activity", 'a[href^="/movements/"]');
  const purchase = await maybe("/activity?kind=bought", 'a[href^="/movements/"]');
  const archivedVehicle = await maybe("/garage?archived=1", "a.vehicle-card");
  const paths = ["/", "/stock", "/stock?archived=1", item, "/items/new", item + "/edit",
    "/garage", "/garage?archived=1", vehicle, "/garage/new", vehicle + "/edit", "/services", "/services?archived=1", service, "/services/new", service + "/edit",
    kit, "/kits/new", kit + "/edit", "/shopping", "/activity", movement, "/trash", "/settings", "/no-such-page", ...[purchase, archivedItem, archivedVehicle].filter((p): p is string => !!p)];
  const problems: string[] = [];
  // And the pages that show the Working on bar: the header starts below it.
  const working = ["/", "/stock", "/services", "/activity", "/shopping", item];
  const pages = [...paths, ...working.map((p) => "working " + p)];
  let cookie = false;
  for (const entry of pages) {
    const p = entry.replace(/^working /, "");
    if (entry !== p && !cookie) {
      await workingCookie(page, testInfo.project.use.baseURL as string, "KTM 390");
      cookie = true;
    }
    await page.goto(p);
    const m = await page.evaluate(() => {
      const main = document.querySelector(".main") as HTMLElement;
      const narrow = main.clientWidth - parseFloat(getComputedStyle(main).paddingLeft) - parseFloat(getComputedStyle(main).paddingRight) < 680;
      const bar = document.querySelector(".working-on");
      const contentTop = bar
        ? bar.getBoundingClientRect().bottom + parseFloat(getComputedStyle(bar).marginBottom)
        : main.getBoundingClientRect().top + parseFloat(getComputedStyle(main).paddingTop);
      const heads = document.querySelectorAll(".page-head");
      const head = heads[0];
      const h1 = head?.querySelector(":scope > h1");
      if (!head || !h1) return null;
      const r = h1.getBoundingClientRect();
      const sub = head.querySelector(":scope > .sub");
      // Settings' take no room until there is something to save.
      const buttons = head.querySelector(":scope > .actions"), actions = buttons?.getClientRects().length ? buttons : null;
      // The line's order: Archived 0, chips 1, other badges 2, text 3.
      const rank = (el: Element) => {
        if (el.classList.contains("badge") && /^\s*Archived/.test(el.textContent ?? "")) return 0;
        if (el.matches(".chip, .chips")) return 1;
        if (el.matches(".badge")) return 2;
        return 3;
      };
      const ranks = sub ? [...sub.children].map(rank) : [];
      // The first box after the header that takes up room.
      let next = head.nextElementSibling;
      while (next && (getComputedStyle(next).display === "none" || !next.getClientRects().length)) next = next.nextElementSibling;
      const above = sub ?? h1;
      return {
        narrow,
        // The heading row is a button tall: the heading's line (32px)
        // centred in 36px; a heading of two lines is taller than the row.
        // A phone's smaller heading starts the column.
        want: narrow ? { top: 0, gap: 4 } : { top: Math.max(0, (36 - Math.round(r.height)) / 2), gap: 4 + Math.max(0, (36 - Math.round(r.height)) / 2) },
        count: heads.length,
        inMain: head.parentElement === main,
        top: Math.round(r.top - contentTop),
        gap: sub ? Math.round(sub.getBoundingClientRect().top - r.bottom) : null,
        ordered: ranks.every((x, i) => i === 0 || ranks[i - 1] <= x),
        ranks: ranks.join(""),
        // Text on the line is in a <span>, so it lines up with the chips.
        bareText: sub ? [...sub.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.textContent?.trim()) : false,
        under: next ? { name: next.className || next.tagName.toLowerCase(), gap: Math.round(next.getBoundingClientRect().top - head.getBoundingClientRect().bottom) } : null,
        underButtons: sub && actions ? Math.round(sub.getBoundingClientRect().right) >= Math.round(actions.getBoundingClientRect().right) : null,
        buttonsGap: actions ? Math.round(actions.getBoundingClientRect().top - above.getBoundingClientRect().bottom) : null,
        // The buttons (design.md#header-buttons): one row, none squeezed
        // under its own padding, and ⋯ only with something in its menu,
        // which holds only buttons marked to go there.
        ...(() => {
          const row = actions ? [...actions.children].filter((el) => !el.matches(".float, dialog") && el.getClientRects().length) : [];
          const menu = actions?.querySelector(":scope > #head-more > .head-more");
          const more = actions?.querySelector(":scope > .more-btn") as HTMLElement | null;
          const squeezed = row.flatMap((el) => {
            const b = el.matches(".btn") ? el : el.querySelector(".btn");
            if (!b) return [];
            const range = document.createRange();
            range.selectNodeContents(b);
            const cs = getComputedStyle(b);
            const need = range.getBoundingClientRect().width + parseFloat(cs.paddingLeft) + parseFloat(cs.paddingRight) + parseFloat(cs.borderLeftWidth) + parseFloat(cs.borderRightWidth);
            return need > b.getBoundingClientRect().width + 0.5 ? [b.textContent?.trim() || "⋯"] : [];
          });
          return {
            squeezed,
            rows: new Set(row.map((el) => Math.round(el.getBoundingClientRect().top))).size,
            moreShown: more ? !more.hidden : null,
            menuItems: menu ? menu.children.length : 0,
            menuUnmarked: menu ? [...menu.children].filter((el) => !el.hasAttribute("data-more")).length : 0,
          };
        })(),
      };
    });
    if (!m) {
      problems.push(`${entry}: no .page-head h1`);
      continue;
    }
    if (m.count !== 1 || !m.inMain) problems.push(`${entry}: ${m.count} page headers${m.inMain ? "" : ", not in .main"}; want the layout's one`);
    if (m.top !== m.want.top) problems.push(`${entry}: the heading is ${m.top}px below the top of the content, not ${m.want.top}`);
    if (m.gap !== null && m.gap !== m.want.gap) problems.push(`${entry}: the line under the heading is ${m.gap}px below it, not ${m.want.gap}`);
    if (!m.ordered) problems.push(`${entry}: the line is out of order (${m.ranks}; want Archived 0, chips 1, badges 2, text 3)`);
    if (m.bareText) problems.push(`${entry}: text on the line outside a <span>`);
    if (m.under && m.under.gap !== 18) problems.push(`${entry}: ${m.under.name} is ${m.under.gap}px under the header, not 18`);
    if (!m.narrow && m.underButtons === false) problems.push(`${entry}: the line stops short of the buttons instead of running under them`);
    if (m.narrow && m.buttonsGap !== null && m.buttonsGap !== 12) problems.push(`${entry}: in a narrow column the buttons are ${m.buttonsGap}px under the line, not 12`);
    if (m.squeezed.length) problems.push(`${entry}: ${m.squeezed.join(", ")} squeezed under its padding instead of going into ⋯`);
    if (m.rows > 1) problems.push(`${entry}: the header's buttons are on ${m.rows} rows, not one`);
    if (m.moreShown !== null && m.moreShown !== m.menuItems > 0) problems.push(`${entry}: ⋯ ${m.moreShown ? "shown" : "hidden"} with ${m.menuItems} buttons in it`);
    if (m.menuUnmarked) problems.push(`${entry}: ${m.menuUnmarked} buttons in ⋯ without data-more`);
  }
  expect(problems).toEqual([]);
});

test("every page's spacing follows the scale", async ({ page }, testInfo) => {
  // docs/design.md#5-spacing. The page had twice the space under it as
  // above (and a section's margin on top of that), stock sections were 20px
  // apart and tiles 12px while other cards were 16px, card parts sat 18 or
  // 19px in (13px for a phone's stock rows), the item's Activity table was
  // wider than its card, and a heading bar grew with a button or shrank
  // without chips. "desktop" is the sidebar's shell (desktop and laptop).
  const desktop = !phone(testInfo);
  const link = async (url: string, selector: string) => {
    await page.goto(url);
    return (await page.locator(selector).first().getAttribute("href", { timeout: 5_000 })) as string;
  };
  const item = await link("/stock?q=Silkolene", ".item-row a.item-name");
  const vehicle = await link("/garage", "a.vehicle-card");
  const kit = await link("/services", "a.kit-row");
  const service = await link("/services", 'a.title[href^="/services/"]');
  const movement = await link("/activity", 'a[href^="/movements/"]');
  const paths = ["/", "/stock", "/stock?low=1", "/stock?archived=1", item, "/items/new", item + "/edit",
    "/garage", "/garage?archived=1", vehicle, "/garage/new", vehicle + "/edit", "/services", "/services?archived=1", "/services?v=" + vehicle.split("/").pop(),
    service, "/services/new", service + "/edit", kit, "/kits/new", kit + "/edit", "/shopping", "/activity", movement, "/trash", "/settings", "/no-such-page", await priced(page), "list /stock"];
  const working = ["/", "/stock", "/services", "/activity", "/shopping", item];
  const problems: string[] = [];
  let cookie = false;
  for (const entry of [...paths, ...working.map((p) => "working " + p)]) {
    const p = entry.replace(/^(working|list) /, "");
    if (entry.startsWith("working ") && !cookie) {
      await stockAs(page, "Grouped");
      await workingCookie(page, testInfo.project.use.baseURL as string, "KTM 390");
      cookie = true;
    }
    if (entry.startsWith("list ")) await stockAs(page, "List");
    else await page.goto(p);
    const found = await page.evaluate((desktop) => {
      const out: string[] = [];
      const root = getComputedStyle(document.documentElement);
      const gap = parseFloat(root.getPropertyValue("--gap"));
      const inset = parseFloat(root.getPropertyValue("--inset"));
      const px = (el: Element, prop: string) => parseFloat(getComputedStyle(el).getPropertyValue(prop)) || 0;
      const shown = (el: Element) => {
        const s = getComputedStyle(el);
        return s.display !== "none" && s.position !== "fixed" && s.position !== "absolute" && el.getBoundingClientRect().height > 0;
      };
      const name = (el: Element) => el.tagName.toLowerCase() + [...el.classList].map((c) => "." + c).join("");
      const main = document.querySelector(".main") as HTMLElement;
      // The same space on the page's sides and under it as above it (and
      // on a phone the tab bar's space: its height, the safe area in it),
      // and nothing at the end adding a margin: the main column
      // fitted to its content, its last box ends at its padding.
      const pt = px(main, "padding-top"), pb = px(main, "padding-bottom");
      const tabbar = desktop ? 0 : Math.round(window.innerHeight - document.querySelector(".tabbar")!.getBoundingClientRect().top);
      if (pb !== pt + tabbar) out.push(`the page has ${pb}px under it and ${pt}px above (and the tab bar's ${tabbar}px)`);
      const pl = px(main, "padding-left"), pr = px(main, "padding-right");
      if (pl !== pt || pr !== pt) out.push(`the page has ${pl}px on the left and ${pr}px on the right, ${pt}px above`);
      // It fills the width: no empty space beyond its padding on a wide window.
      const right = Math.round(main.getBoundingClientRect().right);
      if (right !== document.documentElement.clientWidth) out.push(`the page ends at ${right}px in a ${document.documentElement.clientWidth}px window`);
      main.style.alignSelf = "start";
      const kids = [...main.children].filter(shown);
      const end = Math.max(...kids.map((k) => k.getBoundingClientRect().bottom));
      const left = Math.round(main.getBoundingClientRect().bottom - pb - end);
      main.style.alignSelf = "";
      if (left !== 0) out.push(`${left}px of margin under the last box (${name(kids[kids.length - 1])})`);
      // A page that is a form stops at --form-width (or the page's width).
      const form = document.querySelector(".main > .page-form");
      if (form) {
        const want = Math.min(parseFloat(root.getPropertyValue("--form-width")), main.clientWidth - pt * 2);
        const w = Math.round(form.getBoundingClientRect().width);
        if (w !== want) out.push(`the form is ${w}px wide, not ${want}`);
      }
      // Cards, sections, tiles and columns side by side or one under the
      // other are --gap apart.
      const block = ".card, .split > *, .grid > *, .tiles > *, .stack > *";
      // A results heading ("13 items" and its buttons) sits evenly between
      // the boxes around it: --gap above it and below.
      for (const h of document.querySelectorAll(".results-head")) {
        const above = h.previousElementSibling, below = h.nextElementSibling, r = h.getBoundingClientRect();
        if (above && shown(above) && Math.round(r.top - above.getBoundingClientRect().bottom) !== gap)
          out.push(`a results heading is ${Math.round(r.top - above.getBoundingClientRect().bottom)}px below ${name(above)}, not ${gap}`);
        if (below && shown(below) && Math.round(below.getBoundingClientRect().top - r.bottom) !== gap)
          out.push(`${name(below)} is ${Math.round(below.getBoundingClientRect().top - r.bottom)}px below its results heading, not ${gap}`);
      }
      for (const b of document.querySelectorAll(block)) {
        const a = b.previousElementSibling;
        if (!a || !a.matches(block) || !shown(a) || !shown(b) || a.matches(".results-head") || b.matches(".results-head")) continue;
        const ra = a.getBoundingClientRect(), rb = b.getBoundingClientRect();
        let d: number | null = null;
        if (rb.top >= ra.bottom - 1 && rb.left < ra.right && ra.left < rb.right) d = rb.top - ra.bottom;
        else if (rb.left >= ra.right - 1 && rb.top < ra.bottom && ra.top < rb.bottom) d = rb.left - ra.right;
        if (d !== null && Math.round(d) !== gap) out.push(`${name(a)} and ${name(b)} are ${Math.round(d)}px apart, not ${gap}`);
      }
      // Each part of a card starts and ends --inset inside its border:
      // its own padding, or the table's first and last cells.
      const part = [".card-head", ".section-head", ".card-body", ".card-pad", ".form-section", ".filters", ".list > li", ".kit-row", ".item-row",
        ".card > .pager", ".card-foot", ".tabs", ".vehicle-card > .body", ".kit-hero", ".vehicle-top > .hero-top", ".schedule-warranty"].join(", ");
      for (const el of document.querySelectorAll(part)) {
        const card = el.closest(".card");
        if (!card || !shown(el) || el.matches(".tile")) continue;
        const outer = el.parentElement?.closest(part);
        if (outer && card.contains(outer)) continue; // counted with the part it is in
        const rc = card.getBoundingClientRect(), r = el.getBoundingClientRect();
        const l = Math.round(r.left + px(el, "padding-left") + px(el, "border-left-width") - rc.left - px(card, "border-left-width"));
        const rr = Math.round(rc.right - px(card, "border-right-width") - (r.right - px(el, "padding-right") - px(el, "border-right-width")));
        if (l !== inset || rr !== inset) out.push(`${name(el)} is ${l}px in on the left and ${rr}px on the right, not ${inset}`);
      }
      // Except the item's photo, which fills its card's top edge to edge.
      for (const el of document.querySelectorAll(".card > .photo")) {
        const card = el.parentElement!, rc = card.getBoundingClientRect(), r = el.getBoundingClientRect();
        const l = Math.round(r.left - rc.left - px(card, "border-left-width")), t = Math.round(r.top - rc.top - px(card, "border-top-width"));
        const rr = Math.round(rc.right - px(card, "border-right-width") - r.right);
        if (l !== 0 || rr !== 0 || t !== 0) out.push(`the photo is ${l}px in on the left, ${rr}px on the right and ${t}px from the top, not edge to edge`);
      }
      for (const table of document.querySelectorAll(".card :is(.table, .schedule)")) {
        const card = table.closest(".card")!;
        const wrap = table.closest(".scroll-x") ?? table;
        // A table fits a card 660px wide or more; in a narrower one
        // Activity's keeps 640px and scrolls inside (design.md#6-layout), a
        // kit's parts always fit.
        const rc = card.getBoundingClientRect();
        if ((rc.width >= 660 || table.matches(".kit-lines")) && wrap.scrollWidth > wrap.clientWidth) out.push(`a table is ${wrap.scrollWidth - wrap.clientWidth}px wider than its ${Math.round(rc.width)}px card`);
        for (const row of table.querySelectorAll("tr")) {
          const cells = [...row.children];
          if (cells.length === 0) continue;
          const first = cells[0], last = cells[cells.length - 1];
          const l = Math.round(first.getBoundingClientRect().left + px(first, "padding-left") - rc.left - px(card, "border-left-width"));
          if (l !== inset) out.push(`a table's first column is ${l}px in, not ${inset}`);
          if (wrap.scrollWidth <= wrap.clientWidth) {
            const rr = Math.round(rc.right - px(card, "border-right-width") - (last.getBoundingClientRect().right - px(last, "padding-right")));
            if (rr !== inset) out.push(`a table's last column is ${rr}px in, not ${inset}`);
          }
          break; // one row tells
        }
      }
      // Heading bars are one height, whatever they hold, unless they wrap.
      for (const sel of [".card-head", ".section-head"]) {
        const heights = new Map<number, string>();
        for (const h of document.querySelectorAll(sel)) {
          if (!shown(h)) continue;
          const tops = [...h.children].filter(shown).map((c) => c.getBoundingClientRect().top);
          const bottoms = [...h.children].filter(shown).map((c) => c.getBoundingClientRect().bottom);
          if (tops.length && Math.min(...bottoms) <= Math.max(...tops)) continue; // wrapped onto two lines
          heights.set(Math.round(h.getBoundingClientRect().height), (h.textContent ?? "").trim().slice(0, 30));
        }
        if (heights.size > 1) out.push(`${sel} bars of ${[...heights].map(([hh, t]) => `${hh}px ("${t}")`).join(", ")}`);
      }
      // The sidebar head's buttons (Appearance, Settings) are nav rows'
      // boxes: as tall, and the last one's hover ends on the same edge as
      // the nav's.
      const tools = [...document.querySelectorAll(".sidebar-head .icon-btn")].filter((b) => b.getBoundingClientRect().width > 0);
      const navLink = document.querySelector(".sidebar .nav a");
      if (desktop && tools.length && navLink) {
        const n = navLink.getBoundingClientRect();
        for (const b of tools) {
          const t = b.getBoundingClientRect();
          if (Math.round(t.height) !== Math.round(n.height))
            out.push(`the ${b.getAttribute("aria-label")} button is ${Math.round(t.height)}px tall, the nav's rows ${Math.round(n.height)}px`);
        }
        const last = tools[tools.length - 1].getBoundingClientRect();
        if (Math.round(last.right) !== Math.round(n.right))
          out.push(`the sidebar head's last button ends at ${Math.round(last.right)}px, the nav's rows at ${Math.round(n.right)}px`);
      }
      // The sidebar's logo is level with the page heading's row, a control
      // (36px) tall, unless a bar (Working on, or its offer on a vehicle's
      // page) pushes the header down.
      const mark = document.querySelector(".sidebar .app-brand-mark");
      const head = document.querySelector(".page-head");
      if (desktop && mark && head && !document.querySelector(".working-on")) {
        const m = mark.getBoundingClientRect(), h = head.getBoundingClientRect();
        const off = Math.round((m.top + m.height / 2) - (h.top + 18));
        if (off !== 0) out.push(`the logo is ${off}px off the heading's row`);
      }
      return out;
    }, desktop);
    for (const f of found) problems.push(`${entry}: ${f}`);
  }
  expect(problems).toEqual([]);
});

test("a form's gaps are 10px or 17px as you see them", async ({ page }, testInfo) => {
  // docs/design.md#6-layout (Forms, Spacing). A line of text keeps about
  // 5px above its capitals and under its letters, so one CSS gap looked
  // 17px above a box and 22px above a label: Vehicles' chips sat closer to
  // their note than Purchase's fields to theirs, a heading was 14px from
  // its note, and a field's error pushed the next field 5px further away.
  // Measured from what you see (a box's edge, a line's capitals or
  // baseline): 10px from a thing to what belongs to it (a label to its
  // box, a box to its error or note, the rows' heading to the rows, an
  // error over the rows), 17px to the next (a heading to what follows it,
  // a section's note to its fields, a field's error to the field under
  // it). With errors too, at every width.
  const link = async (url: string, selector: string) => {
    await page.goto(url);
    return (await page.locator(selector).first().getAttribute("href", { timeout: 5_000 })) as string;
  };
  const item = await link("/stock?q=Silkolene", ".item-row a.item-name");
  const vehicle = await link("/garage", "a.vehicle-card");
  const kit = await link("/services", "a.kit-row");
  const service = await link("/services", 'a.title[href^="/services/"]');
  const movement = await link("/activity", 'a[href^="/movements/"]');
  const submit = (name: string) => async () => { await page.getByRole("button", { name, exact: true }).first().click(); };
  const pages: [string, string, (() => Promise<void>)?][] = [
    ["/items/new", "Add item"], ["/items/new", "Add item with errors", submit("Save item")], [item + "/edit", "Edit item"],
    ["/garage/new", "Add vehicle"], ["/garage/new", "Add vehicle with errors", submit("Save vehicle")],
    ["/garage/new", "Add vehicle under warranty", async () => { await page.locator("#has_warranty").check(); }],
    ["/garage/new", "Add vehicle under warranty with errors", async () => { await page.locator("#has_warranty").check(); await submit("Save vehicle")(); }], [vehicle + "/edit", "Edit vehicle"], [vehicle, "a vehicle's page"],
    ["/kits/new", "Add kit", async () => { await showBetween(page); }],
    ["/kits/new", "Add kit with inspections", async () => { await showBetween(page); await between(page, "Inspections"); }], ["/kits/new", "Add kit with errors", submit("Save kit")], [kit + "/edit", "Edit kit"],
    ["/services/new", "Log service", async () => { await pickVehicle(page, "KTM 390"); }], [service + "/edit", "Edit service"],
    ["/services/new", "Log service with a part that names no item", async () => {
      await pickVehicle(page, "KTM 390");
      const rows = page.locator("#part-lines .part-line:not(.row-head)");
      await rows.nth(0).locator('input[name="part_item_text"]').fill("No such part");
      await rows.nth(0).locator('input[name="part_qty"]').fill("1");
      await page.getByRole("button", { name: "Save service" }).click();
      await expect(rows.nth(0).locator(".field-error")).toBeVisible();
    }],
    ["/shopping", "Shopping"], ["/shopping", "Shopping with errors", submit("Add")],
    [item, "an item's Bought"], [item, "an item's Used", async () => { await page.getByRole("tab", { name: "Used" }).click(); }],
    [item, "an item's Adjust", async () => { await page.getByRole("tab", { name: "Adjust" }).click(); }], [movement, "a stock change's edit form"],
    ["/settings", "Settings"],
    ["/settings", "Settings with errors", async () => { await page.locator("#activity_page_size").fill("lots"); await submit("Save settings")(); }],
    // Changed fields show their ↺ in the label row: the boxes stay level.
    ["/settings", "Settings with changes", async () => {
      for (const [id, v] of [["currency", "LEI"], ["warranty_grace_percent", "15"], ["sku_search_prefix", "site:ro"]]) await page.locator("#" + id).fill(v);
    }],
  ];
  const problems: string[] = [];
  for (const width of widths(testInfo)) {
    if (width) await page.setViewportSize({ width, height: 900 });
    for (const [url, name, before] of pages) {
      await page.goto(url);
      if (before) await before();
      const found = await page.evaluate(() => {
        const out: string[] = [];
        const shown = (el: Element) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== "hidden"; };
        const cv = document.createElement("canvas").getContext("2d")!;
        const TEXT = "h2, h3, p, label, legend, .label-row, .row-head, .field-error";
        const BOX = ".input, .item-box, .combo, .chips, .step-chips, .toggle, .segmented, .btn, select, textarea, .qty-input";
        // Where a line's capitals start and its letters stand, from the top
        // of its box (Manrope's metrics, the element's own line height).
        const lines = (el: Element) => {
          const t = el.matches(".label-row") ? el.querySelector("label, .label")! : el.matches(".flex") ? el.querySelector("h2, h3")! : el;
          const cs = getComputedStyle(t);
          cv.font = `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
          const m = cv.measureText("H");
          const lh = parseFloat(cs.lineHeight);
          const half = (lh - m.fontBoundingBoxAscent - m.fontBoundingBoxDescent) / 2;
          return { lh, cap: half + m.fontBoundingBoxAscent - m.actualBoundingBoxAscent, base: half + m.fontBoundingBoxAscent };
        };
        const isText = (el: Element) => el.matches(TEXT) && !el.matches(".btn, .toggle");
        // The bottom you see: a box's edge, or the last line's letters.
        const bottom = (el: Element) => { const r = el.getBoundingClientRect(); if (!isText(el) && !el.matches(".flex")) return r.bottom; const l = lines(el); return r.bottom - l.lh + l.base; };
        // The top you see of a block: its highest box edge or capitals.
        const top = (el: Element): number => {
          const cands = [el, ...el.querySelectorAll(`${TEXT}, ${BOX}`)].filter((c) => shown(c) && (c.matches(TEXT) || c.matches(BOX)));
          let best = Infinity;
          for (const c of cands) {
            const r = c.getBoundingClientRect();
            const y = isText(c) ? r.top + lines(c).cap : r.top;
            if (y < best) best = y;
          }
          return best;
        };
        const next = (el: Element) => { let n = el.nextElementSibling; while (n && !shown(n)) n = n.nextElementSibling; return n; };
        const say = (el: Element) => (el.textContent ?? "").trim().replace(/\s+/g, " ").slice(0, 32) || el.getAttribute("aria-label") || el.className;
        const check = (a: Element, b: Element | null, want: number, what: string) => {
          if (!b) return;
          const t = top(b);
          if (!Number.isFinite(t)) return;
          const gap = t - bottom(a);
          if (Math.abs(gap - want) > 1) out.push(`${what}: "${say(a)}" → "${say(b)}" is ${Math.round(gap * 10) / 10}px as you see it, not ${want}px`);
        };
        for (const sec of document.querySelectorAll(".form-section:not(.form-actions)")) {
          if (!shown(sec)) continue;
          // Its headings (a heading beside a button is their row), notes and
          // errors over rows, wherever they are in it but inside a field.
          for (const h of sec.querySelectorAll("h2, h3")) {
            const head = h.parentElement?.matches(".flex") ? h.parentElement : h;
            if (shown(head)) check(head, next(head), 17, "under a heading");
          }
          for (const note of sec.querySelectorAll("p.hint:not(.req-note)")) if (shown(note) && !note.closest(".field")) check(note, next(note), 17, "under a section's note");
          for (const err of sec.querySelectorAll(".field-error")) if (shown(err) && !err.closest(".field, .row-line")) check(err, next(err), 10, "an error over its rows");
        }
        // Row to row: what you see between two rows is the rows' own gap
        // (boxes: 8px on one line, 12px on two), an error in a row too.
        for (const rows of document.querySelectorAll(".rows")) {
          const rowEls = [...rows.querySelectorAll(":scope > .row-line:not(.row-head)")].filter(shown);
          const want = parseFloat(getComputedStyle(rows).rowGap);
          const edge = (row: Element, side: "top" | "bottom") => {
            let best = side === "top" ? Infinity : -Infinity;
            for (const c of row.querySelectorAll(`${TEXT}, ${BOX}`)) {
              if (!shown(c) || c.closest(".item-box, .qty-input") !== null && !c.matches(".item-box, .qty-input")) continue;
              const r = c.getBoundingClientRect();
              const y = side === "top" ? (isText(c) ? r.top + lines(c).cap : r.top) : (isText(c) ? r.bottom - lines(c).lh + lines(c).base : r.bottom);
              best = side === "top" ? Math.min(best, y) : Math.max(best, y);
            }
            return best;
          };
          for (let i = 0; i + 1 < rowEls.length; i++) {
            const gap = edge(rowEls[i + 1], "top") - edge(rowEls[i], "bottom");
            if (Math.abs(gap - want) > 1) out.push(`between rows: "${say(rowEls[i])}" → "${say(rowEls[i + 1])}" is ${Math.round(gap * 10) / 10}px as you see it, not ${want}px`);
          }
        }
        for (const field of document.querySelectorAll(".field")) {
          if (!shown(field)) continue;
          const kids = [...field.children].filter((c) => shown(c) && c.tagName !== "DATALIST");
          for (let i = 0; i + 1 < kids.length; i++) check(kids[i], kids[i + 1], 10, "in a field");
          // A field's error to the field under it, in the same column.
          const err = field.querySelector(":scope > .field-error");
          const grid = field.parentElement;
          if (err && shown(err) && grid?.matches(".form-grid")) {
            const fr = field.getBoundingClientRect();
            const below = [...grid.children].filter((c) => c !== field && shown(c))
              .map((c) => ({ c, r: c.getBoundingClientRect() }))
              .filter(({ r }) => r.top >= fr.bottom - 6 && r.left < fr.right - 1 && r.right > fr.left + 1)
              .sort((x, y) => x.r.top - y.r.top)[0];
            if (below) check(err, below.c, 17, "under a field's error");
          }
        }
        for (const head of document.querySelectorAll(".row-head")) {
          if (!shown(head)) continue;
          check(head, next(head), 10, "under the rows' heading");
        }
        return [...new Set(out)];
      });
      for (const f of found) problems.push(`${width ? width + "px" : "the window"} ${name}: ${f}`);
    }
  }
  expect(problems).toEqual([]);
});

test("a form's rows keep its columns", async ({ page }, testInfo) => {
  // docs/design.md#6-layout (Forms). A SKU's or a part's boxes stood
  // between the fields above them: the rows had columns of their own, an
  // extra one for the remove button on two lines, and the fields went
  // three a row, which four boxes can't line up with. Every field of the
  // form starts and ends on a line of the rows' columns, and so does every
  // box of a row: boxes closer than the gap are one (quantity and unit,
  // Type and its ×); a remove button alone ends its box. A part's item is
  // its box (.item-box, the stock badge inside); on two lines its quantity
  // ends where that box does, the × beside both. The projects' windows
  // give four columns or a phone's one; 1100px and 900px give the two in
  // between.
  const link = async (url: string, selector: string) => {
    await page.goto(url);
    return (await page.locator(selector).first().getAttribute("href", { timeout: 5_000 })) as string;
  };
  const item = await link("/stock?q=Silkolene", ".item-row a.item-name");
  const kit = await link("/services", "a.kit-row");
  const service = await link("/services", 'a.title[href^="/services/"]');
  const paths = ["/items/new", item + "/edit", "/kits/new", kit + "/edit", "/services/new", service + "/edit"];
  const problems: string[] = [];
  for (const width of widths(testInfo)) {
    if (width) await page.setViewportSize({ width, height: 900 });
    for (const p of paths) {
      await page.goto(p);
      await showBetween(page);
      const found = await page.evaluate(() => {
        const out = new Set<string>();
        const shown = (el: Element) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
        for (const form of document.querySelectorAll("form.page-form")) {
          for (const row of form.querySelectorAll(".row-line:not(.row-head)")) {
            if (!shown(row)) continue;
            const what = row.matches(".sku-line") ? "a SKU" : "a part";
            const cs = getComputedStyle(row), rr = row.getBoundingClientRect(), gap = parseFloat(cs.columnGap);
            const lines: number[] = [];
            let x = rr.left;
            for (const t of cs.gridTemplateColumns.split(" ").map(parseFloat)) { lines.push(x, x + t); x += t + gap; }
            const at = (v: number) => Math.round(v - rr.left);
            const on = (v: number) => lines.some((l) => Math.abs(l - v) < 0.5);
            const cols = `its columns' lines at ${lines.map(at).join(", ")}px`;
            for (const f of form.querySelectorAll(".form-grid > .field")) {
              if (!shown(f)) continue;
              const fr = f.getBoundingClientRect();
              const name = (f.querySelector("label, legend")?.textContent ?? "").trim();
              if (!on(fr.left) || !on(fr.right)) out.add(`the field "${name}" runs ${at(fr.left)}–${at(fr.right)}px, off ${what} row's columns (${cols})`);
            }
            // Its boxes, line by line (two lines under four fields a row).
            const pieces = [...row.querySelectorAll(".item-box, input:not([type=hidden]), select, .row-remove")]
              .filter((el) => shown(el) && !el.matches(".item-box > *"))
              .map((el) => ({ el, r: el.getBoundingClientRect() }));
            const itemBox = row.querySelector(".item-box")?.getBoundingClientRect();
            const byLine = new Map<number, typeof pieces>();
            for (const pc of pieces) {
              const key = [...byLine.keys()].find((k) => Math.abs(k - pc.r.top) < 12) ?? pc.r.top;
              byLine.set(key, [...(byLine.get(key) ?? []), pc]);
            }
            for (const line of byLine.values()) {
              line.sort((a, b) => a.r.left - b.r.left);
              const boxes: (typeof pieces)[] = [];
              for (const pc of line) {
                const last = boxes[boxes.length - 1];
                if (last && pc.r.left - last[last.length - 1].r.right < gap - 0.5) last.push(pc);
                else boxes.push([pc]);
              }
              for (const box of boxes) {
                const l = box[0].r.left, r = box[box.length - 1].r.right;
                const removeOnly = box.length === 1 && box[0].el.matches(".row-remove");
                const name = (el: Element) => (el.matches(".item-box") ? el.querySelector("input") : el)?.getAttribute("aria-label") ?? el.tagName.toLowerCase();
                const label = removeOnly ? "its remove button" : `a box (${box.map((b) => name(b.el)).join(" + ")})`;
                const underItem = itemBox && box[0].r.top > itemBox.bottom && Math.abs(r - itemBox.right) < 0.5;
                if (!removeOnly && !on(l)) out.add(`${what} row: ${label} starts at ${at(l)}px, not on ${cols}`);
                if (!on(r) && !underItem) out.add(`${what} row: ${label} ends at ${at(r)}px, not on ${cols}`);
              }
            }
            // Its heading, when shown: one line, each label on a column.
            const head = row.parentElement?.querySelector(":scope > .row-head");
            if (head && shown(head)) {
              const labels = [...head.children].filter(shown);
              if (new Set(labels.map((l) => Math.round(l.getBoundingClientRect().top))).size > 1) out.add(`${what} row's heading takes more than one line`);
              for (const l of labels) {
                const x = l.getBoundingClientRect().left;
                if (!on(x)) out.add(`${what} row's heading "${(l.textContent ?? "").trim()}" starts at ${at(x)}px, not on ${cols}`);
              }
            }
          }
        }
        return [...out];
      });
      for (const f of found) problems.push(`${width ? width + "px" : "the window"} ${p}: ${f}`);
    }
  }
  expect(problems).toEqual([]);
});

test("an edit saved in another tab first is not overwritten", async ({ page, context }) => {
  await page.goto("/stock");
  await row(page, "KTM Rear Brake Pads").getByRole("link").first().click();
  const edit = page.url() + "/edit";
  await page.goto(edit);

  const other = await context.newPage();
  await other.goto(edit);
  await other.getByLabel("Notes").fill("From the other tab");
  await other.getByRole("button", { name: "Save item", exact: true }).click();
  await expect(other.locator(".flash-success")).toContainText("Saved");

  // The first tab is refused, keeps what was typed, and offers a reload.
  await page.getByLabel("Notes").fill("From this tab");
  await page.getByRole("button", { name: "Save item", exact: true }).click();
  await expect(page.locator(".error-summary")).toContainText("This item was changed since you opened it");
  await expect(page.getByLabel("Notes")).toHaveValue("From this tab");
  await page.getByRole("link", { name: "Reload" }).click();
  await expect(page.getByLabel("Notes")).toHaveValue("From the other tab");

  // Deleted and undone in the other tab: the form opened before is stale.
  await other.goto(edit.replace(/\/edit$/, ""));
  const archive = other.locator(".page-head").getByRole("button", { name: "Archive", includeHidden: true });
  if (await archive.count()) {
    await (await headAction(other, "button", "Archive")).click();
    await (await headAction(other, "button", "Restore")).click();
  } else {
    await (await headAction(other, "button", "Delete")).click();
    await other.locator(".flash").getByRole("button", { name: "Undo" }).click();
  }
  await expect(other.locator(".flash-success")).toContainText("Restored");
  await page.getByLabel("Notes").fill("");
  await page.getByRole("button", { name: "Save item", exact: true }).click();
  await expect(page.locator(".error-summary")).toContainText("was changed since you opened it");
  await page.getByRole("link", { name: "Reload" }).click();
  await page.getByLabel("Notes").fill("");
  await page.getByRole("button", { name: "Save item", exact: true }).click();
  await expect(page.locator(".flash-success")).toContainText("Saved");
  await other.close();
});

test("a save that seems stuck can be tried again, and saves once", async ({ page, context }) => {
  test.setTimeout(60_000); // "try again" comes after 15 s, waited for real
  // Chromium holds DevTools commands to a page while it navigates, so the
  // form is opened in a window of this page, which watches it and clicks
  // its button while the save is held.
  await page.goto("/services");
  const [form] = await Promise.all([
    context.waitForEvent("page"),
    page.evaluate(() => { (window as any).held = window.open("/services/new"); }),
  ]);
  await form.waitForLoadState();
  await form.locator("#vehicle_id label.chip-toggle").filter({ hasText: exact("KTM 390") }).click();
  await form.getByLabel("Work performed").fill("Chain clean (retried)");
  // At the vehicle's last reading, which the box shows as its placeholder.
  const odometer = form.getByRole("textbox", { name: "Odometer (km)", exact: true });
  await expect(odometer).toHaveAttribute("placeholder", /^Last reading \d/);
  await odometer.fill(await lastReading(odometer));

  // The first save is held on its way to the server. Once let go it is
  // saved, and only then does the retry arrive, as after a slow network.
  let release = () => {};
  const released = new Promise<void>((r) => (release = r));
  let firstSaved = () => {};
  const saved = new Promise<void>((r) => (firstSaved = r));
  let posts = 0;
  await context.route("**/services", async (route) => {
    if (route.request().method() !== "POST") return route.continue();
    if (++posts === 1) {
      await released;
      // The browser gave up on it for the retry; it arrives anyway.
      await page.request.fetch(route.request(), { maxRedirects: 0 });
      firstSaved();
      await route.abort().catch(() => {});
      return;
    }
    await saved;
    await route.continue();
  });

  const save = 'form[action="/services"] button.btn-primary';
  const label = () => page.evaluate((s) => (window as any).held.document.querySelector(s).textContent.trim(), save);
  const click = () => page.evaluate((s) => (window as any).held.document.querySelector(s).click(), save);
  await click();
  await expect.poll(label).toBe("Saving…");
  await expect.poll(label, { timeout: 20_000 }).toBe("Still saving… try again");
  await click();
  await expect.poll(label).toBe("Saving…");
  release();

  await expect(form).toHaveURL(/\/services\/\d+$/);
  await expect(form.locator(".flash-info")).toContainText("This was saved already");
  expect(posts).toBe(2);
  await context.unroute("**/services");
  await form.close();
  await page.goto("/services");
  // Saved once: its link, in a visit (closed) with the day's other work.
  await expect(page.getByRole("link", { name: "Chain clean (retried)", includeHidden: true })).toHaveCount(1);
});

// Last, so the item it adds doesn't change what the tests above see.
test("Enter in the new item form saves the item", async ({ page }) => {
  await page.goto("/items/new");
  await page.getByLabel("Name", { exact: true }).fill("Brake cleaner");
  await page.getByLabel("Name", { exact: true }).press("Enter");
  await expect(page).toHaveURL(/\/items\/\d+$/);
  await expect(page.locator("h1")).toContainText("Brake cleaner");
});

test("a kit's break-in shows with a distance, its halfway service with a distance or time, and while they hold something", async ({ page }) => {
  await page.goto("/kits/new");
  const breakIn = page.locator("#break-in-field"), betweenSection = page.locator("#between-section");
  const breakInBy = page.locator("#break-in-by-field");
  await expect(breakIn).toBeHidden();
  await expect(breakInBy).toBeHidden();
  await expect(betweenSection).toBeHidden();
  // A time alone: the halfway service (halfway through the time),
  // not the break-in (a reading, before the distance).
  await page.locator("#interval_months").fill("48");
  await expect(betweenSection).toBeVisible();
  await expect(breakIn).toBeHidden();
  await page.locator("#interval_months").fill("");
  await expect(betweenSection).toBeHidden();
  await page.locator("#interval_distance").fill("8000");
  // Break-in at and by follow Distance and Time in the Interval row: four
  // across or two by two, they share a row whenever those two do (one a
  // row on a phone).
  await expect(breakInBy).toBeVisible();
  const [distance, time, at, by] = await page.locator(".field:has(#interval_distance), .field:has(#interval_months), #break-in-field, #break-in-by-field")
    .evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
  if (distance === time) expect(at).toBe(by);
  else expect([time > distance, at > time, by > at]).toEqual([true, true, true]);
  await page.locator("#break_in_at").fill("1000");
  await page.locator("#break_in_months").fill("6");
  await between(page, "Halfway");
  // The distance cleared: they stay, so they can be cleared too.
  await page.locator("#interval_distance").fill("");
  await expect(breakIn).toBeVisible();
  await expect(breakInBy).toBeVisible();
  await expect(betweenSection).toBeVisible();
  // Inspections ask how many, and take no parts of their own.
  const howMany = page.locator("#inspections-field"), halfwayLines = page.locator("#halfway-lines");
  await expect(howMany).toBeHidden();
  await expect(halfwayLines).toBeVisible();
  await between(page, "Inspections");
  await expect(howMany).toBeVisible();
  await expect(halfwayLines).toBeHidden();
  await between(page, "Halfway");
  await expect(howMany).toBeHidden();
  await page.locator("#break_in_at").fill("");
  await between(page, "None");
  // Break-in by still holds 6: both stay until it is cleared too.
  await expect(breakIn).toBeVisible();
  await page.locator("#break_in_months").fill("");
  await expect(breakIn).toBeHidden();
  await expect(breakInBy).toBeHidden();
  await expect(betweenSection).toBeHidden();
});

// Inspection every: a chip per step the interval divides into, rebuilt
// as it is typed, the same steps the server offers on the form it sends
// back; a step picked stays picked while it is offered.
test("a kit's Inspection every offers the steps its interval divides into", async ({ page }) => {
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 390");
  const chips = page.locator("#inspections-field .step-chips label");
  const read = () => chips.evaluateAll((ls) => ls.map((l) => `${(l.querySelector("input") as HTMLInputElement).value}: ${l.textContent}`));
  const intervals: [string, string, number][] = [["", "240", 11], ["120000", "72", 6], ["40000", "", 7], ["", "90", 7]];
  for (const [distance, months, n] of intervals) {
    await page.locator("#interval_distance").fill(distance);
    await page.locator("#interval_months").fill(months);
    await between(page, "Inspections");
    await expect(chips).toHaveCount(n);
    const typed = await read();
    // No name: refused, and sent back with the server's chips.
    await page.getByRole("button", { name: "Save kit" }).click();
    await expect(page.locator("#name-err")).toBeVisible();
    expect(await read()).toEqual(typed);
  }
  // A time over the "“Months” up to" setting reads in years, unless a tenth
  // of a year isn't exact.
  expect((await chips.allTextContents()).slice(0, 3)).toEqual(["45 months", "2.5 years", "18 months"]);
  // 240 months, every 2 years (9): picked, counted, and kept while the
  // interval still divides into 10 steps of 6 months or more.
  await page.locator("#interval_distance").fill("");
  await page.locator("#interval_months").fill("240");
  const legend = page.locator("#inspections-field legend");
  await chips.filter({ hasText: exact("2 years") }).click();
  await expect(legend).toHaveText("Inspection every · 9 between full services");
  await page.locator("#interval_months").fill("60");
  await expect(page.locator('#inspections-field input[value="9"]')).toBeChecked();
  await expect(chips.filter({ has: page.locator(":checked") })).toHaveText("6 months");
  await page.locator("#interval_months").fill("50");
  await expect(page.locator("#inspections-field input:checked")).toHaveCount(0);
  await expect(legend).toHaveText("Inspection every");
  await page.locator("#interval_months").fill("5");
  await expect(chips).toHaveCount(0);
  await expect(page.locator("[data-steps-none]")).toBeVisible();
});

test("a kit's halfway service comes between its full ones", async ({ page }) => {
  await page.goto("/services");
  await page.locator("a.kit-row").first().click();
  await (await headAction(page, "link", "Edit", true)).click();

  // Its parts show once Halfway is picked (every 3 750 km of the 7 500).
  await expect(page.locator("#halfway-lines")).toBeHidden();
  await showBetween(page);
  await expect(page.locator("#halfway-lines")).toBeVisible();
  const halfwayItems = page.locator('input[name="halfway_line_item_text"]');
  const halfwayQtys = page.locator('input[name="halfway_line_qty"]');
  await pickPart(halfwayItems.nth(0), "Silkolene 15W50 PRO 4 XP");
  await halfwayQtys.nth(0).fill("1.7 L");
  await page.getByRole("button", { name: "Save kit" }).click();

  // Because a full service was logged at 12 000 km, the next service is Halfway at 15 750 km.
  await expect(page.locator(".kit-hero").getByRole("heading")).toHaveText(/^Halfway /);
  await expect(page.locator("main")).toContainText("Full parts");
  await expect(page.locator("main")).toContainText("Halfway parts");
  await expect(page.locator(".schedule tr.next td").last()).toContainText("15\u202f750 km");

  // Clicking "Log service" on the kit pre-selects Halfway and pre-fills the halfway parts and title.
  await page.locator(".page-head").getByRole("link", { name: "Log service" }).click();
  await expect(page.getByLabel("Work performed")).toHaveValue("Oil Service (Halfway)");
  await expect(page.locator('input[name="kit_tier"][value="halfway"]')).toBeChecked();

  // The header names the vehicle (a chip) and the kit (a badge), as plain labels.
  await expect(page.locator(".page-head .chip")).toHaveCount(1);
  await expect(page.locator(".page-head .badge")).toHaveText("Oil Service");
  await expect(page.locator(".page-head a")).toHaveCount(0);
  await expect(page.locator("#vehicle_id")).toHaveCount(0);

  // The halfway parts are filled in; change one.
  const partItem = page.locator('#part-lines input[name="part_item_text"]').first();
  const partQty = page.locator('#part-lines input[name="part_qty"]').first();
  await expect(partItem).toHaveValue("Silkolene 15W50 PRO 4 XP");
  await partQty.fill("1.5 L");

  // Toggling to Full in the browser switches the title and parts to Full;
  // back to Halfway brings the rows back as they were typed.
  await page.locator(".segmented label").filter({ hasText: "Full" }).click();
  await expect(page.getByLabel("Work performed")).toHaveValue("Oil Service");
  await expect(partQty).not.toHaveValue("1.5");
  await page.locator(".segmented label").filter({ hasText: "Halfway" }).click();
  await expect(page.getByLabel("Work performed")).toHaveValue("Oil Service (Halfway)");
  await expect(partItem).toHaveValue("Silkolene 15W50 PRO 4 XP");
  await expect(partQty).toHaveValue("1.5"); // the L typed is picked beside it
  await expect(page.locator('#part-lines select[name="part_unit"]').first()).toHaveValue("l");
});

// After the kit above has halfway services, so Log service from it
// shows its Schedule row.
test("every form follows the Forms rules", async ({ page }, testInfo) => {
  // docs/design.md#6-layout (Forms), the rules every form keeps, new ones
  // too (add a new form's page to the list below). The forms had grown
  // apart: one first section with a heading ("What is it?"), questions for
  // headings, hints under the fields, Notes inside a section, a date
  // labelled "Date". Fields went three a row (thirds, off the columns of
  // the sections around them, and a fourth field alone on the next row),
  // and Labour cost, a purchase's Note and a use's Note were left alone on
  // a second row. So: a page form's first section has no heading, every
  // later one but Notes has one, never a question; a section's hint comes
  // before its fields; Notes is the last section; a date's label says what
  // happened on it ("Bought on"), or is Best before. Every form's grid has
  // four columns, two or one, all as wide, and no row ends with one field
  // alone (a field in a grid of its own, like Counted in, is a row of its
  // own on purpose).
  const link = async (url: string, selector: string) => {
    await page.goto(url);
    return (await page.locator(selector).first().getAttribute("href", { timeout: 5_000 })) as string;
  };
  const item = await link("/stock?q=Silkolene", ".item-row a.item-name");
  const vehicle = await link("/garage", "a.vehicle-card");
  const kit = await link("/services", "a.kit-row");
  const service = await link("/services", 'a.title[href^="/services/"]');
  const fromKit = await link(kit, '.page-head a[href^="/services/new?kit="]');
  // Log service for a day before KTM 1290 was bought (the service book).
  const v1290 = await link("/garage", 'a.vehicle-card:has(.name:text-is("KTM 1290"))');
  const fromBook = `/services/new?vehicle=${v1290.split("/").pop()}&performed_on=2023-03-10`;
  await page.goto("/activity");
  const movements = [...new Set(await page.locator('a[href^="/movements/"]').evaluateAll((as) => as.map((a) => a.getAttribute("href") as string)))].slice(0, 8);
  // [path, the item page's tab to open first]
  const pages: [string, string?][] = [["/items/new"], [item + "/edit"], ["/garage/new"], [vehicle + "/edit"], ["/kits/new"], [kit + "/edit"],
    ["/services/new"], [service + "/edit"], [fromKit], [fromBook], ["/shopping"], [item], [item, "Used"], [item, "Adjust"], ["/settings"], ...movements.map((m): [string] => [m])];
  const problems: string[] = [];
  for (const width of widths(testInfo)) {
    if (width) await page.setViewportSize({ width, height: 900 });
    for (const [p, tab] of pages) {
      await page.goto(p);
      if (tab) await page.getByRole("tab", { name: tab }).click();
      if (p === "/services/new") await pickVehicle(page, "KTM 390");
      const found = await page.evaluate(() => {
        const out: string[] = [];
        const shown = (el: Element) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
        const label = (f: Element) => (f.querySelector("label, legend, .label")?.textContent ?? "").trim();
        const text = (el: Element) => (el.textContent ?? "").trim().replace(/\s+/g, " ").slice(0, 30);
        for (const form of document.querySelectorAll("form.page-form")) {
          // Its sections, leaving out the buttons and a band that only
          // holds an error.
          const sections = [...form.querySelectorAll(":scope > .form-section:not(.form-actions)")]
            .filter((sec) => shown(sec) && sec.querySelector("input:not([type=hidden]), select, textarea, a, .hint"));
          sections.forEach((sec, i) => {
            const h = sec.querySelector(":scope > h2, :scope > .flex > h2");
            const notes = !!sec.querySelector("textarea[name=notes]");
            if (i === 0 && h) out.push(`the first section has a heading ("${text(h)}")`);
            if (i > 0 && !h && !notes) out.push(`section ${i + 1} has no heading ("${text(sec)}")`);
            if (h && /\?$/.test(text(h))) out.push(`the heading "${text(h)}" is a question`);
            if (notes && i !== sections.length - 1) out.push("Notes isn't the last section");
            for (const hint of sec.querySelectorAll(":scope > p.hint")) {
              let before = hint.previousElementSibling;
              while (before && !before.matches(".form-grid, .rows, .chips, .toggle, .field, .toggled-fields")) before = before.previousElementSibling;
              if (before) out.push(`the hint "${text(hint)}" comes after the fields of its section`);
            }
          });
        }
        for (const input of document.querySelectorAll<HTMLInputElement>("form .field input[type=date]")) {
          if (!shown(input)) continue;
          const name = (document.querySelector(`label[for="${input.id}"]`)?.textContent ?? "").trim();
          if (!/ on$/.test(name) && name !== "Best before") out.push(`a date labelled "${name}", not what happened on it ("Bought on")`);
        }
        for (const grid of document.querySelectorAll(".card .form-grid")) {
          if (!shown(grid)) continue;
          const tracks = getComputedStyle(grid).gridTemplateColumns.split(" ").map(parseFloat).filter((t) => t > 0.5);
          const fields = [...grid.children].filter((c) => c.matches(".field") && shown(c));
          const names = fields.map(label).join(", ");
          if (tracks.length === 3) out.push(`three a row (${names})`);
          if (Math.max(...tracks) - Math.min(...tracks) > 1) out.push(`columns of ${tracks.map(Math.round).join(", ")}px (${names})`);
          const rows = new Map<number, Element[]>();
          for (const f of fields) {
            const top = Math.round(f.getBoundingClientRect().top);
            rows.set(top, [...(rows.get(top) ?? []), f]);
          }
          const last = [...rows.entries()].sort((a, b) => a[0] - b[0]).at(-1)?.[1] ?? [];
          if (tracks.length > 1 && rows.size > 1 && last.length === 1 && last[0].getBoundingClientRect().width < tracks[0] * 1.5)
            out.push(`"${label(last[0])}" alone on its row (${names})`);
        }
        return out;
      });
      for (const f of found) problems.push(`${width ? width + "px" : "the window"} ${p}${tab ? " (" + tab + ")" : ""}: ${f}`);
    }
  }
  expect(problems).toEqual([]);
});

test("a vehicle's page offers Work on in the bar's place", async ({ page }) => {
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ hasText: "KTM 390" }).first().click();
  const offer = page.locator(".working-off");
  await expect(offer).toHaveText(/^\s*Work on KTM 390\s*$/);
  await expect(page.locator(".working-on:not(.working-off)")).toHaveCount(0);
  const before = await offer.boundingBox();
  await offer.click();
  // Working on it, on its page: the bar is where the offer was, as tall.
  await expect(page).toHaveURL(/\/garage\/\d+$/);
  const bar = page.locator(".working-on");
  await expect(bar).toContainText("Working on KTM 390");
  await expect(page.locator(".working-off")).toHaveCount(0);
  const after = await bar.boundingBox();
  expect([after?.y, after?.height]).toEqual([before?.y, before?.height]);
  await bar.getByRole("button", { name: "All vehicles" }).click();
  await expect(page).toHaveURL(/\/garage$/);
  await expect(page.locator(".working-on")).toHaveCount(0);
});

test("header buttons go into ⋯ only when they don't fit", async ({ page }, testInfo) => {
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ hasText: "KTM 1290" }).first().click();
  const head = page.locator(".page-head");
  const more = head.locator(".more-btn");
  const menu = head.locator(".head-more");
  const row = () => head.locator(":scope > .actions > :not(.float, .more-btn)").allInnerTexts();
  const original = page.viewportSize();
  if (!phone(testInfo)) {
    // Room for them all, in their order.
    await expect(more).toBeHidden();
    expect((await row()).map((t) => t.trim())).toEqual(["Edit", "Log service", "Add item", expect.stringMatching(/^(Archive|Delete)$/)]);
    await page.setViewportSize({ width: 430, height: original?.height ?? 900 });
  }
  // A phone's column: the least used go into ⋯, Archive or Delete first,
  // then Edit; the main button stays.
  await expect(more).toBeVisible();
  expect((await row()).map((t) => t.trim())).toEqual(["Log service", "Add item"]);
  await expect(menu.getByRole("link", { name: "Edit", includeHidden: true })).toHaveCount(1);
  // Pressed, ⋯ keeps its size (other buttons shrink a little): the menu,
  // anchored to it, opened 1px off and slid back as it grew again.
  const mb = (await more.boundingBox())!;
  await page.mouse.move(mb.x + mb.width / 2, mb.y + mb.height / 2);
  await page.mouse.down();
  await page.waitForTimeout(150);
  await expect(more).toHaveCSS("scale", "none");
  await page.mouse.up();
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("button", { name: /^(Archive|Delete)$/ })).toBeVisible();
  // Under ⋯, 4px down, ending at its right edge, once it has slid in.
  await expect.poll(async () => {
    const [b, mb] = [await more.boundingBox(), await menu.boundingBox()];
    return [Math.round((mb?.y ?? 0) - ((b?.y ?? 0) + (b?.height ?? 0))), Math.round((mb?.x ?? 0) + (mb?.width ?? 0) - ((b?.x ?? 0) + (b?.width ?? 0)))];
  }).toEqual([4, 0]);
  // Its rows, which fade in one after another, all end shown.
  await expect.poll(() => menu.evaluate((m) => m.children.length > 0 && [...m.children].every((c) => getComputedStyle(c).opacity === "1"))).toBe(true);
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
  if (!phone(testInfo) && original) {
    // Back in the row, in order, once there is room again.
    await page.setViewportSize(original);
    await expect(more).toBeHidden();
    expect((await row()).map((t) => t.trim())).toEqual(["Edit", "Log service", "Add item", expect.stringMatching(/^(Archive|Delete)$/)]);
    await page.setViewportSize({ width: 430, height: original.height });
    await expect(more).toBeVisible();
  }
  // What is in ⋯ works from there.
  await (await headAction(page, "link", "Edit", true)).click();
  await expect(page).toHaveURL(/\/garage\/\d+\/edit$/);
});

test("duplicate a kit for another vehicle", async ({ page }, testInfo) => {
  await page.goto("/services");
  await page.locator('a[href^="/kits/"]:not([href^="/kits/new"])').first().click();
  const name = (await page.locator(".page-head h1").innerText()).trim();
  await (await headAction(page, "link", "Duplicate")).click();
  await expect(page).toHaveURL(/\/kits\/new\?from=\d+$/);
  await expect(page.locator("main h1")).toHaveText("Add kit");
  await expect(field(page, "Name")).toHaveValue(name);
  await expect(page.locator('#vehicle_id input[name="vehicle_id"]:checked')).toHaveCount(0);
  const rows = page.locator("#kit-lines .part-line:not(.row-head)");
  const shown = rows.locator("visible=true");
  const parts = await page.locator('input[name="line_item"]').evaluateAll((l) => l.filter((i) => (i as HTMLInputElement).value).length);
  expect(parts).toBeGreaterThan(0);
  // With no vehicle picked, the list is the stock page's sections. (The
  // empty row by its place: typing in it adds another after it.)
  const empty = rows.nth(parts).locator('input[name="line_item_text"]');
  await empty.fill("e");
  expect(await listGroups(page)).toEqual(["Only KTM 390", "Only KTM 1290", "Shared KTM 390 + KTM 1290", "General"]);
  await empty.press("Escape");
  await empty.fill("");
  // Its parts are KTM 390's: for KTM 1290 they are put aside (not sent),
  // and the list offers KTM 1290's items and the General ones.
  const aside = page.locator("#kit-lines + .put-aside");
  await expect(aside).toBeHidden();
  await pickVehicle(page, "KTM 1290");
  await expect(shown).toHaveCount(1);
  await expect(aside).toHaveText(/^KTM Oil Filter.* for KTM 1290, so (it's|they're) left out\.$/);
  const left = shown.first().locator('input[name="line_item_text"]');
  await expect(left).toHaveValue("");
  await left.fill("e");
  expect(await listGroups(page)).toEqual(["For KTM 1290", "General"]);
  const offered = (name: string) => page.getByRole("listbox").getByRole("option").filter({ has: page.locator(".combo-text", { hasText: exact(name) }) });
  await expect(offered("KTM Oil Filter")).toHaveCount(0); // KTM 390's
  await expect(offered("Hiflofiltro Oil Filter")).toHaveCount(1);
  await expect(offered("KTM Oil Filter O-Ring")).toHaveCount(1); // shared
  await left.press("Escape");
  await left.fill("");
  // Back to KTM 390: they come back as they were.
  await pickVehicle(page, "KTM 390");
  await expect(shown).toHaveCount(parts + 1);
  await expect(aside).toBeHidden();
  await expect(page.locator('#kit-lines input[name="line_item"]:not(:disabled)')).toHaveCount(parts + 1);
  // For KTM 1290 they stay out of what is saved.
  await pickVehicle(page, "KTM 1290");
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page).toHaveURL(/\/kits\/\d+$/);
  await expect(page.locator(".page-head h1")).toHaveText(name);
  await expect(page.locator(".page-head .chip")).toHaveText("KTM 1290");
  await expect(page.locator("meter.meter")).toHaveCount(0);
  // The copy goes again, so the pages stay as they were.
  await (await headAction(page, "button", "Delete")).click();
  const flash = page.locator(".flash-success");
  await expect(flash).toContainText("Deleted");
  // The header is 18px under the flash, and the flash 18px under the bar
  // (here the vehicle page's offer), as every band; on a phone the bar
  // keeps its edge-to-edge spacing.
  // (Once it has slid in.)
  const gaps = () => flash.evaluate((f) => {
    const r = f.getBoundingClientRect(), bar = document.querySelector(".working-on");
    return {
      head: Math.round((document.querySelector(".page-head")?.getBoundingClientRect().top ?? 0) - r.bottom),
      bar: bar ? Math.round(r.top - bar.getBoundingClientRect().bottom) : null,
    };
  });
  const barGap = (await gaps()).bar === null ? null : phone(testInfo) ? 14 : 18;
  await expect.poll(gaps).toEqual({ head: 18, bar: barGap });
});

test("a part row moves to the picked vehicle's item of its name", async ({ page }) => {
  // One name, an item for each bike (last in the file: the tests before
  // keep their data).
  for (const v of ["KTM 390", "KTM 1290"]) await addItem(page, { brand: "KTM", name: "Spark Plug", qty: "2", vehicles: [v] });
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 390");
  const row = page.locator("#kit-lines .part-line:not(.row-head)").first();
  const id = row.locator('input[name="line_item"]');
  await pickPart(row.locator('input[name="line_item_text"]'), "KTM Spark Plug");
  const k390 = await id.inputValue();
  expect(k390).not.toBe("");
  // KTM 1290 has an item of that name: the row takes it, and stays.
  await pickVehicle(page, "KTM 1290");
  await expect(row).toBeVisible();
  await expect(id).not.toHaveValue(k390);
  await expect(id).not.toHaveValue("");
  await expect(row.locator('input[name="line_item_text"]')).toHaveValue("KTM Spark Plug");
  // And back.
  await pickVehicle(page, "KTM 390");
  await expect(id).toHaveValue(k390);
});

test("Back to a kit's form keeps its rows with the vehicle picked", async ({ page }) => {
  // Not from the page cache (Playwright's Chrome has none): the browser
  // loads the page again and fills in its fields, without an event.
  await page.goto("/services");
  await page.locator('a[href^="/kits/"]:not([href^="/kits/new"])').first().click();
  await (await headAction(page, "link", "Duplicate")).click();
  const shown = page.locator("#kit-lines .part-line:not(.row-head)").locator("visible=true");
  const aside = page.locator("#kit-lines + .put-aside");
  await pickVehicle(page, "KTM 1290");
  await expect(aside).toBeVisible();
  const [rows, said] = [await shown.count(), await aside.innerText()];
  await page.goto("/stock");
  await page.goBack();
  await expect(page.locator("#vehicle_id label.chip-toggle").filter({ hasText: exact("KTM 1290") }).locator("input")).toBeChecked();
  await expect(aside).toHaveText(said);
  await expect(shown).toHaveCount(rows);
  await pickVehicle(page, "KTM 390");
  await expect(aside).toBeHidden();
  // With a row removed, each amount is still its own part's.
  const amounts = () => page.locator("#kit-lines .part-line:not(.row-head)").evaluateAll((rows) =>
    rows.map((r) => ["line_item_text", "line_qty", "line_unit"].map((n) => (r.querySelector(`[name="${n}"]`) as HTMLInputElement).value).join(" ")));
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 390");
  const first = page.locator("#kit-lines .part-line:not(.row-head)");
  await pickPart(first.nth(0).locator('input[name="line_item_text"]'), "KTM Spark Plug");
  await first.nth(0).locator('input[name="line_qty"]').fill("3");
  await pickPart(first.nth(1).locator('input[name="line_item_text"]'), "Silkolene 15W50 PRO 4 XP");
  await first.nth(1).locator('input[name="line_qty"]').fill("400");
  await first.nth(1).locator('select[name="line_unit"]').selectOption("ml");
  await field(page, "Name").fill("Back and forth");
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page.locator(".flash-success")).toBeVisible();
  const kit = page.url();
  await page.goto(kit + "/edit");
  const saved = await amounts();
  expect(saved.join()).toContain("400 ml");
  await first.nth(0).getByRole("button", { name: "Remove row" }).click();
  await page.goto("/stock");
  await page.goBack();
  expect(await amounts()).toEqual(saved);
  await page.goto(kit);
  await (await headAction(page, "button", "Delete")).click();
  await expect(page.locator(".flash-success")).toBeVisible();
  // So do the steps its inspections can take.
  await page.goto("/kits/new");
  await page.locator("#interval_distance").fill("12000");
  await between(page, "Inspections");
  const steps = page.locator(".step-chips label");
  const offered = await steps.allInnerTexts();
  expect(offered.length).toBeGreaterThan(1);
  await page.goto("/stock");
  await page.goBack();
  await expect(page.locator("#interval_distance")).toHaveValue("12000");
  expect(await steps.allInnerTexts()).toEqual(offered);
});

test("a part row moved to an item of the other system keeps its number's unit", async ({ page }) => {
  // The same lube for each bike, one bought in litres, one in quarts.
  await addItem(page, { brand: "Motul", name: "Chain lube", volume: true, qty: "1", qtyUnit: "l", vehicles: ["KTM 390"] });
  await addItem(page, { brand: "Motul", name: "Chain lube", volume: true, qty: "1", qtyUnit: "qt", vehicles: ["KTM 1290"] });
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 390");
  const row = page.locator("#kit-lines .part-line:not(.row-head)").first();
  const unit = row.locator('select[name="line_unit"]');
  await pickPart(row.locator('input[name="line_item_text"]'), "Motul Chain lube");
  await row.locator('input[name="line_qty"]').fill("500");
  await unit.selectOption("ml");
  // KTM 1290's lube is counted in fl oz: 500 ml must not read 500 qt. The
  // unit stays, open to change, and saving says why it can't be used.
  await pickVehicle(page, "KTM 1290");
  await expect(row.locator('input[name="line_qty"]')).toHaveValue("500");
  await expect(unit).toHaveValue("ml");
  await expect(unit).not.toHaveAttribute("aria-disabled");
  await field(page, "Name").fill("Chain care");
  await page.getByLabel("Time (months)", { exact: true }).fill("12");
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page.locator("#kit-lines .part-line.has-error")).toContainText(/use ml for/);
  await expect(page.locator('#kit-lines select[name="line_unit"]').first()).toHaveValue("ml");
});

test("an item in qt reads in qt, and its quick steps keep it there", async ({ page }) => {
  await addItem(page, { brand: "Valvoline", name: "Motor oil 10W40", volume: true, qty: "5", qtyUnit: "qt", vehicles: ["KTM 1290"] });
  await stockAs(page, "List");
  await page.goto("/stock?q=Valvoline");
  const oil = row(page, "Motor oil 10W40");
  // 5 qt, not 1.25 gal; the steps are 8 fl oz, a quarter of a qt.
  await expect(oil.locator(".qty")).toHaveText("5 qt");
  const use = oil.getByRole("button", { name: /^Use / });
  await expect(page.locator("#" + await use.getAttribute("interestfor"))).toHaveText("Use 8 fl oz");
  await oil.getByRole("button", { name: /^Use / }).click();
  await expect(oil.locator(".qty")).toHaveText("4.75 qt");
  await oil.getByRole("button", { name: /^Add / }).click();
  await expect(oil.locator(".qty")).toHaveText("5 qt");
  // A part row picks qt for it, with a number for qt as its hint.
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 1290");
  const part = page.locator("#kit-lines .part-line:not(.row-head)").first();
  await pickPart(part.locator('input[name="line_item_text"]'), "Valvoline Motor oil 10W40");
  await expect(part.locator('select[name="line_unit"]')).toHaveValue("qt");
  await expect(part.locator('input[name="line_qty"]')).toHaveAttribute("placeholder", "e.g. 1 qt");
});

test("settings mark what differs from the default, and ↺ puts it back", async ({ page }) => {
  // Nothing is saved: the pages after keep the defaults.
  await page.goto("/settings");
  const field = page.locator(".field", { has: page.locator("#warranty_grace_percent") });
  const reset = field.locator("[data-reset]");
  const count = page.locator("[data-settings-section]", { has: page.locator("#warranty_grace_percent") }).locator("[data-changed-count]");
  const note = page.locator("[data-changed-note]");
  await expect(field).not.toHaveClass(/\bchanged\b/);
  await expect(reset).toBeHidden();
  await expect(count).toBeHidden();
  await expect(note).toHaveText("Every setting is at its default");

  await page.locator("#warranty_grace_percent").fill("15");
  await expect(field).toHaveClass(/\bchanged\b/);
  await expect(reset).toBeVisible();
  await expect(reset).toHaveText("10%");
  await expect(page.locator("#" + await reset.getAttribute("interestfor"))).toHaveText("Reset to 10%");
  await expect(count).toHaveText("1 changed");
  await expect(note).toHaveText("1 setting differs from its default");
  // The box is tinted: not the plain field's background.
  const bg = (sel: string) => page.locator(sel).evaluate((el) => getComputedStyle(el).backgroundColor);
  expect(await bg("#warranty_grace_percent")).not.toBe(await bg("#warranty_grace_cap_days"));

  // A list counts by its lines: a blank line and spaces change nothing.
  const cats = page.locator("#categories");
  await cats.fill((await cats.inputValue()).replace("Brakes", "  Brakes  ") + "\n\n");
  await expect(note).toHaveText("1 setting differs from its default");

  await reset.click();
  await expect(page.locator("#warranty_grace_percent")).toHaveValue("10");
  await expect(page.locator("#warranty_grace_percent")).toBeFocused();
  await expect(field).not.toHaveClass(/\bchanged\b/);
  await expect(reset).toBeHidden();
  await expect(count).toBeHidden();
  await expect(note).toHaveText("Every setting is at its default");

  // Reset all fills every box with its default, and asks nothing: nothing
  // is saved until Save settings.
  const resetAll = page.getByRole("button", { name: "Reset all" });
  await expect(resetAll).toBeHidden();
  await page.locator("#currency").fill("LEI");
  await page.locator("#warranty_grace_cap_days").fill("45");
  await expect(resetAll).toBeVisible();
  await expect(note).toHaveText("2 settings differ from their defaults");
  await resetAll.click();
  await expect(page.locator("#currency")).toHaveValue("EUR");
  await expect(page.locator("#warranty_grace_cap_days")).toHaveValue("30");
  await expect(note).toHaveText("Every setting is at its default");
  await expect(resetAll).toBeHidden();
  // It comes and goes without moving the form, and leaves the page where
  // it is; from the keyboard the focus goes on to the first box.
  const at = () => page.evaluate(() => [scrollY, Math.round(document.querySelector(".settings-form")!.getBoundingClientRect().top + scrollY)]);
  await page.evaluate(() => scrollTo(0, 0));
  const before = await at();
  await page.locator("#days_ago").evaluate((b: HTMLInputElement) => { b.value = "7"; b.dispatchEvent(new Event("input", { bubbles: true })); });
  await expect(resetAll).toBeVisible();
  expect(await at()).toEqual(before);
  await resetAll.click();
  await expect(resetAll).toBeHidden();
  expect(await at()).toEqual(before);
  await page.locator("#days_ago").evaluate((b: HTMLInputElement) => { b.value = "7"; b.dispatchEvent(new Event("input", { bubbles: true })); });
  await resetAll.focus();
  await page.keyboard.press("Enter");
  await expect(page.locator("#currency")).toBeFocused();
  expect(await at()).toEqual(before);
});

test("a setting's label stands on one line with its reset link", async ({ page }, testInfo) => {
  const size = page.viewportSize()!;
  await page.goto("/settings");
  for (const width of phone(testInfo) ? [size.width, 360] : [size.width, 1100, 900, 820]) {
    await page.setViewportSize({ width, height: size.height });
    const tall = await page.evaluate(() => [...document.querySelectorAll("[data-setting]")].filter((f) => {
      f.querySelector<HTMLElement>("[data-reset]")!.hidden = false;
      return f.querySelector(".label-row > label")!.getClientRects().length > 1 || f.querySelector(".label-row")!.getBoundingClientRect().height > 24;
    }).map((f) => f.querySelector("label")!.textContent));
    expect(tall, `${width}px`).toEqual([]);
  }
});

test("Stock's heading wraps as one text on a phone, and ⋯ shows its hint after a press beside it", async ({ page }) => {
  // Without what the stock is worth, which fills a phone's line.
  const unpriced = () => page.locator("#stock-worth").evaluate((e) => e.replaceChildren());
  await page.goto("/stock?q=e");
  await unpriced();
  // Clear filters stands on the heading's baseline.
  const [count, clear] = await page.evaluate(() => [".results-title h2 .muted", ".results-title .reset-link"].map((sel) => {
    const text = document.createRange(), foot = document.createElement("span");
    text.selectNodeContents([...document.querySelector(sel)!.childNodes].find((n) => n.textContent!.trim())!);
    foot.style.cssText = "display: inline-block; width: 0; height: 0"; // its foot is the baseline
    const word = document.createElement("span");
    text.surroundContents(word);
    word.append(foot);
    return foot.getBoundingClientRect().bottom;
  }));
  expect(Math.abs(count - clear)).toBeLessThan(0.5);
  await page.goto("/stock?q=e");
  // A · halfway between the two, and none before a link on its own line.
  const dot = () => page.locator(".results-title").evaluate((title) => {
    const link = title.querySelector(".reset-link")!, l = link.getBoundingClientRect(), own = getComputedStyle(link, "::before");
    const count = title.querySelector(".muted")!.getBoundingClientRect(), from = l.left + parseFloat(own.left);
    // The clip keeps 4px at the left; the · is in the middle of its box, up to 4px wide.
    const kept = getComputedStyle(title).clipPath === "inset(-4px -4px -5px)" ? 4 : Infinity;
    return { text: own.content, same: l.top < count.bottom, from: from - count.right, width: l.left - from, shown: (from + l.left) / 2 + 2 > title.getBoundingClientRect().left - kept };
  });
  const priced = await dot();
  expect(priced.same === priced.shown, "the · shows only beside the count, what it is worth said too").toBe(true);
  await unpriced();
  const beside = await dot();
  expect(beside.text).toContain("·");
  expect(beside.same && beside.shown).toBe(true);
  expect(beside.width).toBe(16);
  expect(Math.abs(beside.from)).toBeLessThan(1);
  await page.locator(".results-head h2").evaluate((h) => { h.querySelector("span")!.firstChild!.textContent = "Stock for a vehicle with quite a long name and General "; });
  await page.setViewportSize({ width: 360, height: 800 });
  const box = await page.locator(".results-head h2").evaluate((h) => {
    const count = h.querySelector(".muted")!.getClientRects(), name = h.querySelector("span")!.getBoundingClientRect();
    return { top: count[0].top - name.top, right: Math.round(h.getBoundingClientRect().right - document.querySelector("#results")!.getBoundingClientRect().right) };
  });
  expect(box.top, "the count goes on after the name's last word").toBeGreaterThan(10);
  expect(box.right).toBeLessThanOrEqual(0);
  const under = await dot();
  expect(under.same || under.shown, "the · of a link on its own line is cut off").toBe(false);

  await page.goto("/garage");
  await page.goto((await page.locator("a.vehicle-card").first().getAttribute("href"))!);
  const more = page.locator(".page-head .actions > .more-btn");
  await expect(more).toBeVisible();
  // Focused by a pointer that let go beside it, as a script's focus after a click is.
  await page.locator("main h1").click();
  await page.evaluate(() => { const b = [...document.querySelectorAll<HTMLElement>(".page-head .actions > *")].filter((e) => e.matches(".btn:not(.more-btn)") && e.getClientRects().length).pop()!; b.focus({ focusVisible: false } as FocusOptions); });
  await more.hover();
  const hint = page.locator("#" + (await more.getAttribute("interestfor")));
  await expect(hint).toBeVisible();
});

// A button with a hint had lost the press effect the one beside it has,
// and Copy as text stood 12px from List and 8px from CSV.
test("Stock's buttons stand evenly and shrink when pressed, hint or not", async ({ page }) => {
  await page.goto("/stock");
  const all = page.locator(".results-head > .flex > :is(.segmented, .btn)");
  await expect(all).toHaveCount(3);
  const gaps = await all.evaluateAll((els) => {
    const r = els.map((e) => e.getBoundingClientRect());
    return r.slice(1).flatMap((b, i) => (b.top === r[i].top ? [b.left - r[i].right] : [])); // a phone wraps them
  });
  expect(new Set([...gaps, 8])).toEqual(new Set([8]));
  // Pressed only: no copy, no download.
  await page.evaluate(() => addEventListener("click", (e) => { e.preventDefault(); e.stopImmediatePropagation(); }, true));
  for (const name of [/Copy as text/, /CSV/]) {
    const button = page.locator(".results-head").getByRole("link", { name });
    await button.hover();
    await page.mouse.down();
    await expect(button).toHaveCSS("scale", "0.98");
    await page.mouse.up();
  }
  // Faded (buttons, not links) they are as wide: the browser gives a
  // <button> no word space of its own, which made Copy as text 2px narrower.
  const widths = () => page.locator(".results-head .btn").evaluateAll((els) => els.map((e) => (e as HTMLElement).offsetWidth)); // whatever its scale
  const live = await widths();
  await page.goto("/stock?q=nothing-has-this");
  await expect(page.locator(".results-head .btn:disabled")).toHaveCount(2);
  expect(await widths()).toEqual(live);
});

// Its name in the heading and in the empty list ran past a phone's screen.
test("a vehicle's long unbroken name wraps on its page and on Stock", async ({ page }) => {
  await page.goto("/garage/new");
  await field(page, "Name").fill("M" + "o".repeat(74) + "ped");
  await page.getByRole("textbox", { name: "Odometer (km)", exact: true }).fill("100");
  await field(page, "Purchased on").fill("2024-03-01");
  await page.locator("label", { hasText: exact("New") }).click();
  await page.getByRole("button", { name: "Save vehicle" }).click();
  await expect(page).toHaveURL(/\/garage\/\d+$/);
  const own = page.url();
  for (const path of [own, "/stock?v=" + own.match(/garage\/(\d+)/)![1]]) {
    await page.goto(path);
    if (path !== own) await expect(page.locator(".empty h3", { hasText: "Nothing in stock for" })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), path).toBeLessThanOrEqual(0);
  }
  await page.goto(own); // the tests after this one start without it
  await page.locator('.page-head form[action$="/delete"]').evaluate((f: HTMLFormElement) => f.requestSubmit());
  await expect(page).toHaveURL(/\/garage$/);
  // Its message keeps Undo on the screen.
  await expect(page.locator(".flash")).toContainText("Deleted Mooo");
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  const undo = (await page.getByRole("button", { name: "Undo" }).boundingBox())!;
  expect(undo.x + undo.width).toBeLessThanOrEqual(page.viewportSize()!.width);
});

// One word as long as a name may be (a German part, a link pasted in) ran
// under a stock row's buttons, off a service's parts and the page's line.
test("a name of one long word wraps in every place that says it", async ({ page }, testInfo) => {
  const word = "Getriebe" + "ausgangswellen".repeat(4) + "ring";
  if (phone(testInfo)) await page.setViewportSize({ width: 360, height: 800 });
  await page.goto("/services");
  const service = (await page.locator('.list a.title[href^="/services/"]').filter({ hasText: "Oil" }).first().getAttribute("href"))!;
  await stockAs(page, "List");
  const past = (names: string, within: string) => page.locator(names).evaluateAll((all, [word, within]) => all.map((name) => {
    name.textContent = word;
    const text = document.createRange();
    text.selectNodeContents(name);
    return Math.max(0, Math.round(text.getBoundingClientRect().right - name.closest(within)!.getBoundingClientRect().right), document.documentElement.scrollWidth - innerWidth);
  }), [word, within]);
  for (const [url, names, within] of [["/stock", ".item-name > span", ".item-main"], [service, "table.table td a", "td"], ["/activity", ".page-head .sub > span", ".page-head"]]) {
    await page.goto(url);
    const got = await past(names, within);
    expect(got.length, url).toBeGreaterThan(0);
    expect(Math.max(...got), url).toBe(0);
  }
  await page.goto(service);
  expect(await page.locator("table.table").evaluate((t) => t.getBoundingClientRect().right - t.closest(".card")!.getBoundingClientRect().right)).toBeLessThanOrEqual(0);
});

test("the dashboard's money fits its tile with a long currency and in the millions", async ({ page }, testInfo) => {
  for (const width of phone(testInfo) ? [page.viewportSize()!.width, 320] : [page.viewportSize()!.width, 1000, 900]) {
    await page.setViewportSize({ width, height: 800 });
    await page.goto("/");
    const over = await page.locator(".tile .money").evaluateAll((all) => all.flatMap((v) => [["299.84", "Lei (RON)"], ["1\u202f234\u202f567.84", "HUF"], ["1\u202f234\u202f567.84", "Lei (RON)"], ["123\u202f456.78", "EUR"]].map(([amount, currency]) => {
      const notes = v.querySelector(".tile-notes")!, style = (v as HTMLElement).style;
      v.firstChild!.textContent = amount;
      notes.firstElementChild!.textContent = currency;
      style.setProperty("--n", String(amount.length));
      style.setProperty("--c", String(currency.length));
      const r = document.createRange();
      r.selectNode(v.firstChild!);
      // The amount keeps clear of its currency, and both of the edge.
      return Math.max(0, v.scrollWidth - v.clientWidth, r.getBoundingClientRect().right + 4 - notes.getBoundingClientRect().left);
    })));
    expect(over, `at ${width}px`).toEqual(over.map(() => 0));
  }
});

// The line under Stock's title says what the filters leave: a longer one
// wrapped on a phone, and the filters moved under the finger.
test("Stock's filters stay in place whatever the line over them says", async ({ page }, testInfo) => {
  if (phone(testInfo)) await page.setViewportSize({ width: 360, height: 800 });
  await page.goto("/stock");
  const vehicles = await page.locator('#filters input[name="v"]').evaluateAll((all) => all.map((v) => "v=" + (v as HTMLInputElement).value));
  const top = () => page.locator("#filters").evaluate((f) => f.getBoundingClientRect().top + scrollY);
  const at = await top();
  const some = vehicles.slice(0, 2).join("&");
  for (const query of ["q=a", "low=1", "general=1", "general=1&" + vehicles[0], some, some + "&match=all", some + "&match=all&general=1", some + "&general=1"]) {
    await page.goto("/stock?" + query);
    expect(await top(), query).toBe(at);
  }
});

// Across a whole wide card, a long one left one word on its second line.
test("an empty list's text has even lines, in the middle of its card", async ({ page }) => {
  await page.goto("/stock?q=nothing-has-this");
  const text = page.locator(".empty p");
  const box = await text.evaluate((p) => {
    p.textContent = "A kit lists the parts of a recurring job (oil service, brake pads…). It shows what you have and what is missing, and can remind you when the job is due.";
    const range = document.createRange(), own = p.getBoundingClientRect(), card = p.closest(".card")!.getBoundingClientRect();
    range.selectNodeContents(p);
    return { lines: [...range.getClientRects()].map((r) => r.width), width: own.width, off: own.left - card.left - (card.right - own.right), left: own.left };
  });
  expect(box.width).toBeLessThanOrEqual(521);
  expect(Math.abs(box.off)).toBeLessThanOrEqual(1);
  expect(box.left % 1).toBe(0);
  expect(box.lines.length).toBeGreaterThan(1);
  expect(Math.min(...box.lines) / Math.max(...box.lines)).toBeGreaterThan(0.8);
});

// One button stood 24px under the text and two 12px, some on half pixels.
test("an empty list's buttons stand 12px under the text, on whole pixels", async ({ page }) => {
  for (const [path, buttons] of [["/stock?q=nothing-has-this", 1], ["/stock?q=5901234123457", 2], ["/services?page=99", 1]] as const) {
    await page.goto(path);
    const got = await page.locator(".empty").first().evaluate((e) => ({
      gap: e.querySelector(".btn")!.getBoundingClientRect().top - e.querySelector("p")!.getBoundingClientRect().bottom,
      lefts: [...e.querySelectorAll(".btn")].map((b) => b.getBoundingClientRect().left % 1),
    }));
    expect(got, path).toEqual({ gap: 12, lefts: Array(buttons).fill(0) });
  }
});

// A button's hint lay over the one under it in the menu.
test("the ⋯ menu's buttons show no hints", async ({ page }, testInfo) => {
  test.skip(phone(testInfo), "a hint of the mouse and the keyboard");
  await page.setViewportSize({ width: 320, height: 800 });
  await page.goto("/services");
  await page.goto((await page.locator("a.kit-row").first().getAttribute("href"))!);
  await page.locator(".page-head .actions > .more-btn").click();
  const menu = page.locator("#head-more");
  await menu.evaluate((m) => Promise.all(m.getAnimations({ subtree: true }).map((a) => a.finished))); // no hint opens over a moving button
  // A link's hint stays in the header when the link moves in, a form's moves with it.
  await expect(menu.getByRole("link", { name: "Duplicate" })).toBeVisible();
  for (const button of await menu.locator("[interestfor]").all()) {
    const hint = page.locator("#" + (await button.getAttribute("interestfor")));
    await button.hover();
    await expect.poll(() => hint.evaluate((h) => h.matches(":popover-open")), "the browser still opens it").toBe(true);
    await expect(hint).toBeHidden();
  }
});

// Clicked before its hint had shown, the button's hint came .4s later over
// the menu the click had opened.
test("no hint lies over the menu its button has just opened", async ({ page }, testInfo) => {
  test.skip(phone(testInfo), "a hint of the mouse");
  const quiet = async (button: Locator, menu: Locator) => {
    const hint = page.locator("#" + (await button.getAttribute("interestfor")));
    await button.click();
    await expect(menu).toBeVisible();
    await expect.poll(() => hint.evaluate((h) => h.matches(":popover-open")), "the browser still opens it").toBe(true);
    await expect(hint).toBeHidden();
    await page.keyboard.press("Escape");
    await expect(menu).toBeHidden();
  };
  await page.goto("/");
  await quiet(page.getByRole("button", { name: "Appearance", exact: true }), page.locator("#appearance"));
  await page.setViewportSize({ width: 480, height: 800 });
  await page.goto("/services");
  await page.goto((await page.locator("a.kit-row").first().getAttribute("href"))!);
  await quiet(page.locator(".page-head .actions > .more-btn"), page.locator("#head-more"));
});

// The hint opened, but the rule that hides one while a dialog's opener has
// the focus back hid the one before any focused control: :popover-open
// alone says nothing of what is seen.
test("every part number shows its hint once the hidden ones are shown", async ({ page }, testInfo) => {
  test.skip(phone(testInfo), "a hint of the mouse");
  await page.goto("/stock");
  const row = page.locator(".item-row:has([data-reveal-skus]), li:has(> * [data-reveal-skus])").first();
  if (!(await row.count())) {
    await page.goto("/items/new");
    await page.getByLabel("Name", { exact: true }).fill("Many codes");
    for (const [i, code] of ["AAA-1", "BBB-2", "CCC-3", "DDD-4"].entries()) await page.locator('input[name="sku_code"]').nth(i).fill(code);
    await page.getByRole("button", { name: "Save item" }).first().click();
    await page.goto("/stock?q=Many+codes");
  }
  const more = page.locator("[data-reveal-skus]").first();
  const id = await page.locator("li").filter({ has: more }).first().locator('a[href^="/items/"]').first().getAttribute("href");
  await more.click();
  const links = page.locator("li").filter({ has: page.locator(`a[href="${id}"]`) }).first().locator(".sku-link");
  expect(await links.count()).toBeGreaterThan(2);
  for (const link of await links.all()) {
    await link.hover();
    await expect(page.locator("#" + (await link.getAttribute("interestfor")))).toBeVisible();
    await page.mouse.move(2, 2);
  }
});

test("the gear beside Appearance opens Settings, and so does the , key", async ({ page }, testInfo) => {
  await page.goto("/");
  if (phone(testInfo)) await page.locator(".tabbar").getByRole("button", { name: "More" }).click();
  await page.getByRole("link", { name: "Settings" }).click();
  await expect(page).toHaveURL(/\/settings$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Settings");
  await page.goto("/stock");
  await page.keyboard.press(",");
  await expect(page).toHaveURL(/\/settings$/);
});

test("a scan fills a Barcode row, opens its item, or offers a new one", async ({ page }, testInfo) => {
  test.skip(!phone(testInfo), "only a phone reads barcodes (no detector on the desktop's Chrome)");
  const scanner = page.locator("dialog#scanner");
  // Whether every camera the page opened is off again.
  const cameraOff = () => page.evaluate(() => ((window as any).streams ?? [])
    .flatMap((s: MediaStream) => s.getTracks()).every((t: MediaStreamTrack) => t.readyState === "ended"));
  const scan = async (button: Locator, code: string) => {
    await page.evaluate(() => { (window as any).scanCode = ""; });
    await button.click();
    await expect(scanner).toBeVisible();
    await page.evaluate((c) => { (window as any).scanCode = c; }, code);
  };

  // On the item form, a SKU row has the button only while its Type is Barcode.
  await page.goto("/items/new");
  const sku = page.locator(".sku-line:not(.row-head)").first();
  const button = sku.getByRole("button", { name: "Scan a barcode" });
  await expect(button).toBeHidden();
  await sku.locator('select[name="sku_kind"]').selectOption("barcode");
  await expect(button).toBeVisible();
  await scan(button, "4006381333931");
  await expect(scanner).toBeHidden(); // read twice, then closed
  await expect(sku.locator('input[name="sku_code"]')).toHaveValue("4006381333931");
  // Read like typed: it adds the next row.
  await expect(page.locator(".sku-line:not(.row-head)")).toHaveCount(2);
  expect(await cameraOff()).toBe(true);
  await page.getByLabel("Name", { exact: true }).fill("Scanned Grease");
  await page.getByLabel("In stock").fill("1");
  await page.getByRole("button", { name: "Save item", exact: true }).click();
  await expect(page.locator(".flash-success")).toContainText("Added");
  const item = new URL(page.url()).pathname;

  // Close stops the camera, before anything is read.
  await page.goto("/stock");
  const search = page.locator("search").getByRole("button", { name: "Scan a barcode" });
  await search.click();
  await expect(scanner).toBeVisible();
  await expect.poll(() => page.evaluate(() => ((window as any).streams ?? []).length)).toBe(1); // the camera is on
  expect(await cameraOff()).toBe(false);
  await scanner.getByRole("button", { name: "Close" }).click();
  await expect(scanner).toBeHidden();
  expect(await cameraOff()).toBe(true);

  // In the stock search, a scan opens the item that has it…
  await scan(search, "4006381333931");
  await expect(page).toHaveURL(new RegExp(item + "$"));

  // …and one nothing has offers a new item with it.
  await page.goto("/stock");
  await scan(search, "5901234123457");
  await expect(page).toHaveURL(/\/stock\?q=5901234123457$/);
  await page.getByRole("link", { name: "Add item with this barcode" }).click();
  const first = page.locator(".sku-line:not(.row-head)").first();
  await expect(first.locator('input[name="sku_code"]')).toHaveValue("5901234123457");
  await expect(first.locator('select[name="sku_kind"]')).toHaveValue("barcode");

  // A camera Chrome won't give says so.
  await page.evaluate(() => { navigator.mediaDevices.getUserMedia = () => Promise.reject(new DOMException("denied", "NotAllowedError")); });
  await first.getByRole("button", { name: "Scan a barcode" }).click();
  await expect(scanner.locator(".scanner-msg")).toContainText("can't use the camera");
  await page.keyboard.press("Escape");
  await expect(scanner).toBeHidden();
});

// Last, so the kit it adds is in no earlier test's lists.
test("a kit's inspections come between its full ones", async ({ page }) => {
  // The manual's grid: replaced every 60 000 km or 36 months, inspected at
  // the two visits in between (every 20 000 km or 12 months).
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 390");
  await field(page, "Name").fill("Air Filter");
  await page.locator("#interval_distance").fill("60000");
  await page.locator("#interval_months").fill("36");
  await between(page, "Inspections");
  await page.locator("#inspections-field .step-chips label").filter({ has: page.locator('input[value="2"]') }).click();
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page).toHaveURL(/\/kits\/\d+$/);
  const kit = new URL(page.url()).pathname;
  const inspection = page.locator(".schedule tr").filter({ hasText: "Inspection" });
  await expect(inspection.locator("td").first()).toHaveText("1 year20\u202f000 km"); // one over the other

  // Log its first full service today.
  await page.locator(".page-head").getByRole("link", { name: "Log service" }).click();
  await page.locator(".segmented label").filter({ hasText: exact("Full") }).click();
  const odometer = page.getByLabel("Odometer", { exact: true });
  await odometer.fill(await lastReading(odometer));
  await page.getByRole("button", { name: "Save service" }).click();
  await expect(page.locator(".error-summary")).toHaveCount(0);

  // After it, an inspection, a step on.
  await page.goto(kit);
  await expect(page.locator(".kit-hero").getByRole("heading")).toHaveText(/^Inspection in /);
  await expect(page.locator(".kit-hero")).toContainText("No parts needed");
  await expect(inspection).toHaveClass(/\bnext\b/);
  await expect(inspection.locator("td").nth(1)).toHaveText("Not done yet");

  // Log service from the kit picks Inspection: no parts from the kit,
  // and the note says so; Full brings back the hint.
  await page.locator(".page-head").getByRole("link", { name: "Log service" }).click();
  await expect(page.locator('input[name="kit_tier"][value="inspection"]')).toBeChecked();
  await expect(page.getByLabel("Work performed")).toHaveValue("Air Filter (Inspection)");
  await expect(page.locator(".inspection-hint")).toBeVisible();
  await expect(page.locator(".parts-hint")).toBeHidden();
  const items = page.locator('#part-lines input[name="part_item_text"]');
  expect(await items.evaluateAll((l) => l.filter((i) => (i as HTMLInputElement).value).length)).toBe(0);
  await page.locator(".segmented label").filter({ hasText: exact("Full") }).click();
  await expect(page.getByLabel("Work performed")).toHaveValue("Air Filter");
  await expect(page.locator(".inspection-hint")).toBeHidden();
  await page.locator(".segmented label").filter({ hasText: exact("Inspection") }).click();
  await expect(page.getByLabel("Work performed")).toHaveValue("Air Filter (Inspection)");
});

test("a visit's services are one row that opens to them", async ({ page }) => {
  // Two services today at one workshop are one visit (late, so no earlier
  // test sees them): a row saying what was done, the day, the reading,
  // the workshop, the labour and how many, closed at first.
  for (const [title, labour] of [["Coolant change", "90"], ["Valve clearance check", "60"]]) {
    await page.goto("/services/new");
    await pickVehicle(page, "KTM 1290");
    await field(page, "Work performed").fill(title);
    await page.locator("#workshop").fill("Moto24");
    const odometer = page.getByRole("textbox", { name: "Odometer (km)", exact: true });
    await expect(odometer).toHaveAttribute("placeholder", /Last reading/);
    await odometer.fill(await lastReading(odometer));
    await page.locator("#labor_cost").fill(labour);
    await page.getByRole("button", { name: "Save service" }).click();
    await expect(page.locator(".flash-success")).toBeVisible();
  }
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 1290") }) }).click();
  const k1290 = page.url().split("/").pop();
  for (const where of [`/services?v=${k1290}`, "/services"]) {
    await page.goto(where);
    const history = page.locator("section.card").filter({ has: page.getByRole("heading", { name: "Service history" }) });
    const visit = history.locator("li.visit").filter({ hasText: "Coolant change, Valve clearance check" });
    await expect(visit).toHaveCount(1);
    await expect(visit.locator("summary .meta")).toContainText(/ · Moto24 · 150\.00 EUR labour · 2 services\s*$/);
    const rows = visit.locator("details > .list > li");
    await expect(rows).toHaveCount(2);
    await expect(rows.first()).toBeHidden();
    expect([...(await offGrid(page)), ...(await misaligned(page))]).toEqual([]);
    // Open: its services in the order they were logged, a line each on a
    // tree, with their own labour only (the visit has the rest).
    await visit.locator("summary").click();
    await expect(rows.first()).toBeVisible();
    await expect(rows.locator("a.title")).toHaveText(["Coolant change", "Valve clearance check"]);
    await expect(rows.first()).toHaveText("Coolant change · 90.00 EUR labour");
    const heights = await rows.evaluateAll((ls) => ls.map((l) => l.getBoundingClientRect().height));
    expect(heights[0]).toBe(heights[1]); // one line each, with or without its facts
    await expect(rows.first().locator("a.title")).toHaveAttribute("href", /^\/services\/\d+$/);
    expect([...(await offGrid(page)), ...(await misaligned(page))]).toEqual([]);
    // Every vehicle's: each row's chip is 8px after its title, a visit's as
    // a single service's.
    if (where === "/services") {
      const gaps = await history.locator(".list .title-row:has(.chip)").evaluateAll((rs) => rs.map((r) => Math.round(r.querySelector(".chip")!.getBoundingClientRect().left - r.querySelector(".title")!.getBoundingClientRect().right)));
      expect(gaps.length).toBeGreaterThan(1);
      expect([...new Set(gaps)]).toEqual([8]);
    } else {
      await expect(visit.locator(".chip")).toHaveCount(0);
    }
    await visit.locator("summary").click();
    await expect(rows.first()).toBeHidden();
    // Printed, it is open: every service with its own facts.
    await page.emulateMedia({ media: "print" });
    await expect(rows.first()).toBeVisible();
    await expect(rows.last()).toHaveText("Valve clearance check · 60.00 EUR labour");
    await page.emulateMedia({ media: "screen" });
    await expect(rows.first()).toBeHidden();
  }
});

test("a list's rows fit their card, light under the pointer and open from anywhere on them", async ({ page }) => {
  // A third service today at Moto24 joins the visit the test before made,
  // and its long title makes the visit's wider than a phone's
  // column (its rows ran off the card: the list's column grew to it).
  // One without a workshop (your own work) is a visit of its own: a
  // single service's row.
  const valves = "Shim replacement on both cylinders after the valve clearance check";
  for (const [title, workshop] of [[valves, "Moto24"], ["Chain clean", ""]]) {
    await page.goto("/services/new");
    await pickVehicle(page, "KTM 1290");
    await field(page, "Work performed").fill(title);
    await page.locator("#workshop").fill(workshop);
    const odometer = page.getByRole("textbox", { name: "Odometer (km)", exact: true });
    await expect(odometer).toHaveAttribute("placeholder", /Last reading/);
    await odometer.fill(await lastReading(odometer));
    await page.getByRole("button", { name: "Save service" }).click();
    await expect(page.locator(".flash-success")).toBeVisible();
  }
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 1290") }) }).click();
  const vehicle = page.url(), one = "/services?v=" + vehicle.split("/").pop();
  const history = page.locator("section.card").filter({ has: page.getByRole("heading", { name: "Service history" }) });
  for (const where of [one, "/services"]) {
    await page.goto(where);
    // Every row ends inside the card: the visit's title ends in …, its
    // meta wraps and its count shows.
    const visit = history.locator("li.visit").filter({ hasText: valves });
    await expect(visit.locator("summary .meta")).toContainText("3 services");
    const card = (await history.boundingBox())!;
    const rights = await history.locator(".list > li, .list > li .meta").evaluateAll((es) => es.map((e) => e.getBoundingClientRect().right));
    expect(rights.filter((r) => r > card.x + card.width + 0.5)).toEqual([]);
    // Its chevron is where a kit's is, 16px in its card's inset, and points
    // down, up once open; the vehicle's chip, on Services, is by the title.
    await expect(visit.locator("summary > .go use")).toHaveAttribute("href", "#i-chevron-down");
    await expect(visit.locator("summary > .go")).toHaveCSS("rotate", "none");
    await visit.locator("summary").click();
    await expect(visit.locator("summary > .go")).toHaveCSS("rotate", "180deg");
    await visit.locator("summary").click();
    await expect(visit.locator("summary > .go")).toHaveCSS("rotate", "none"); // done turning, or its box is wider
    const go = (await visit.locator("summary > .go").boundingBox())!;
    const inset = await visit.locator("summary").evaluate((s) => parseFloat(getComputedStyle(s).paddingRight));
    expect(Math.abs(go.x + go.width - (card.x + card.width - inset))).toBeLessThanOrEqual(0.5);
    for (const row of [visit, history.locator("li.service").first()]) {
      if (where === one) { await expect(row.locator(".chip")).toHaveCount(0); continue; }
      const title = (await row.locator(".title-row .title").boundingBox())!, chip = (await row.locator(".title-row .chip").boundingBox())!;
      expect(Math.round(chip.x - title.x - title.width)).toBe(8);
      expect(Math.abs(chip.y + chip.height / 2 - title.y - title.height / 2)).toBeLessThanOrEqual(1);
      expect(chip.x + chip.width).toBeLessThanOrEqual(card.x + card.width - inset + 0.5);
    }
    if (phone(test.info())) { // a narrow column
      expect(await visit.locator("summary .title").evaluate((t) => t.scrollWidth > t.clientWidth)).toBe(true);
    }
    expect([...(await offGrid(page)), ...(await misaligned(page))]).toEqual([]);
  }

  // The colour a title turns: --accent-strong, as the browser works it out.
  const accent = await page.goto("/").then(() => page.evaluate(() => {
    const probe = document.createElement("span");
    probe.style.color = "var(--accent-strong)";
    document.body.append(probe);
    const c = getComputedStyle(probe).color;
    probe.remove();
    return c;
  }));
  const color = (l: Locator) => l.evaluate((e) => getComputedStyle(e).color);
  // A spot in a row's padding, away from its title: the title's link
  // covers the row there (Playwright's hover would refuse the meta itself).
  const spot = { position: { x: 8, y: 8 } };
  const background = (l: Locator) => l.evaluate((e) => getComputedStyle(e).backgroundColor);
  // A single service: the row lights, its title turns purple with the
  // pointer away from it, and a click there opens the service.
  await page.goto(one);
  const single = history.locator(".list > li.service").filter({ hasText: "Chain clean" });
  const title = single.locator("a.title");
  const href = await title.getAttribute("href");
  const rest = await background(single);
  await single.hover(spot);
  await expect.poll(() => background(single)).not.toBe(rest);
  await expect.poll(() => color(title)).toBe(accent);
  await single.click(spot);
  await expect(page).toHaveURL(new RegExp(`${href}$`));

  // A visit: its summary lights (as before) and its title turns purple.
  await page.goto(one);
  const visit = history.locator("li.visit").first();
  await visit.locator("summary .meta").hover();
  await expect.poll(() => color(visit.locator("summary .title"))).toBe(accent);
  expect(await color(visit.locator("summary > .go")), "its chevron").toBe(accent);
  // Open, each of its services opens from anywhere on its line.
  await visit.locator("summary").click();
  const line = visit.locator("details > .list > li").first();
  const lineHref = await line.locator("a.title").getAttribute("href");
  await line.hover(spot);
  await expect.poll(() => color(line.locator("a.title"))).toBe(accent);
  await line.click(spot);
  await expect(page).toHaveURL(new RegExp(`${lineHref}$`));

  // A kit row, wholly a link already: its title turns purple too.
  await page.goto("/services");
  const kit = page.locator("a.kit-row").first();
  await kit.locator(".meta").hover();
  await expect.poll(() => color(kit.locator(".title"))).toBe(accent);
  expect(await color(kit.locator(".go")), "its chevron").toBe(accent);

  // A row with a button of its own: the dashboard's vehicle. The row opens
  // the vehicle (its title in the vehicle's colour, as its icon), and its
  // Stock stays its own link.
  await page.goto("/");
  const row = page.locator("section.card").filter({ has: page.getByRole("heading", { name: "Garage", exact: true }) }).locator(".list > li").filter({ hasText: "KTM 1290" });
  const name = row.locator("a.title");
  const restName = await color(name);
  await row.hover(spot);
  await expect.poll(() => color(name)).not.toBe(restName);
  await expect.poll(() => name.evaluate((e) => {
    const probe = document.createElement("span");
    probe.style.color = "var(--chip-ink)";
    e.append(probe);
    const same = getComputedStyle(probe).color === getComputedStyle(e).color;
    probe.remove();
    return same;
  })).toBe(true);
  await row.getByRole("link", { name: "Stock", exact: true }).click();
  await expect(page).toHaveURL(/\/stock\?v=\d+$/);
  await page.goto("/");
  await row.click(spot);
  await expect(page).toHaveURL(vehicle);
});

// A vehicle's page draws its odometer over time as an item's prices are: a
// dot a day on one line, none touching, whose card opens the service or, on a
// day of several, lists them.
test("a vehicle's history is a dot for each day it was serviced", async ({ page }, info) => {
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 1290") }) }).click();
  const vehicle = page.url(), card = page.locator(".history.laid");
  await expect(card.getByRole("heading", { name: "History" })).toBeVisible();
  const look = await card.evaluate((c) => {
    const dots = [...c.querySelectorAll<HTMLElement>(".graph-dot")].map((d) => { const r = d.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2, r: r.width / 2 }; });
    const line = getComputedStyle(c.querySelector(".graph-lines path:not(.grid)")!);
    return { apart: dots.slice(1).map((d, i) => Math.hypot(d.x - dots[i].x, d.y - dots[i].y) - d.r - dots[i].r), service: 2 * dots.at(-2)!.r, line: line.strokeWidth, paths: c.querySelectorAll(".graph-lines path:not(.grid)").length };
  });
  expect(Math.min(...look.apart)).toBeGreaterThanOrEqual(2);
  expect([look.service, look.line]).toEqual([12, "4px"]);
  await expect(card.locator(".graph-mark.now .graph-name")).toHaveText(/^Now [\d\u202f]+ km$/);

  // Today's services, logged by the tests before this one.
  const day = card.locator("button.service-dot").last(), jobs = day.locator("+ .float");
  if (phone(info)) await day.tap(); else await day.hover();
  await expect(jobs).toBeVisible();
  await expect(jobs.getByRole("link")).toHaveText([/^Coolant change/, /^Valve clearance check/, /^Shim replacement/, /^Chain clean/]);
  const box = (await jobs.locator(".graph-card").boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize()!.width);
  const chain = jobs.getByRole("link", { name: "Chain clean" });
  if (phone(info)) await chain.tap(); else await chain.click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Chain clean");

  // The keyboard gets there too: from the dot, its card's links are next.
  await page.goto(vehicle);
  await day.focus();
  await expect(jobs).toBeVisible();
  await page.keyboard.press("Tab");
  await expect(jobs.getByRole("link").first()).toBeFocused();
  expect([...(await offGrid(page)), ...(await misaligned(page))]).toEqual([]);
});

test("the Garage's spending goes by the year picked, at the same place", async ({ page }) => {
  await page.goto("/garage");
  const card = page.locator("#spending"), year = card.getByLabel("Year"), total = card.locator("tfoot td").last();
  await expect(year).toHaveValue("");
  const all = await total.innerText();
  const thisYear = String(new Date().getFullYear());
  await year.selectOption(thisYear);
  await expect(page).toHaveURL(new RegExp(`/garage\\?year=${thisYear}#spending$`));
  await expect(year).toHaveValue(thisYear);
  await expect(card).toBeInViewport();
  await expect(total).toHaveText(/\d\.\d\d$/);
  expect([...(await offGrid(page)), ...(await misaligned(page))]).toEqual([]);
  // The dashboard's tile is that total, and opens it here.
  const spent = await total.innerText();
  await page.goto("/");
  const tile = page.locator("a.tile").filter({ hasText: `Spent in ${thisYear}` });
  await expect(tile.locator(".value")).toHaveText(`${spent} EUR`);
  await tile.click();
  await expect(page).toHaveURL(new RegExp(`/garage\\?year=${thisYear}#spending$`));
  await expect(card).toBeInViewport();
  await page.goBack();
  await page.goBack();
  // Back: every year again, the picker too.
  await page.goBack();
  await expect(year).toHaveValue("");
  await expect(total).toHaveText(all);
  // A vehicle's name opens its page, which says the same total.
  const first = card.locator("tbody tr").first(), sum = await first.locator("td").last().innerText();
  await first.getByRole("link").click();
  await expect(page.locator("#spending tfoot td").last()).toHaveText(sum);
});

test("htmx's answers: a toast, never an error page, the focus kept and Back", async ({ page }, testInfo) => {
  await stockAs(page, "List");
  const oil = () => row(page, "15W50 PRO 4 XP");
  const qty = await oil().locator(".qty").innerText();
  const toast = page.locator(".toast").last();

  // A quick + swaps the row in, and its toast (HX-Trigger) still shows,
  // though the form that asked is gone with the old row.
  await oil().getByRole("button", { name: /^Add 100 ml of/ }).click();
  await expect(toast).toContainText("Adjusted Silkolene 15W50 PRO 4 XP");
  const added = await oil().locator(".qty").innerText();
  expect(added).not.toBe(qty);

  // An error page (a 5xx) is never swapped into the row: the row stays as
  // it was, and a toast says so.
  await page.route("**/items/*/adjust", (r) => r.fulfill({ status: 500, contentType: "text/html", body: '<div id="boom">Broken</div>' }));
  await oil().getByRole("button", { name: /^Use 100 ml of/ }).click();
  await expect(toast).toHaveText("Pitbox hit an error. Try again.");
  await expect(page.locator("#boom")).toHaveCount(0);
  await expect(oil().locator(".qty")).toHaveText(added);
  // No answer at all: the server can't be reached.
  await page.unroute("**/items/*/adjust");
  await page.route("**/items/*/adjust", (r) => r.abort());
  await oil().getByRole("button", { name: /^Use 100 ml of/ }).click();
  await expect(toast).toHaveText("Can't reach the server.");
  await page.unroute("**/items/*/adjust");
  await oil().getByRole("button", { name: /^Use 100 ml of/ }).click();
  await expect(oil().locator(".qty")).toHaveText(qty);

  // Two taps on a row, the second while the first is on its way (on the
  // same button or the other one): the second is dropped, and the row
  // shows what is in stock.
  await page.route("**/items/*/adjust", async (r) => {
    await new Promise((f) => setTimeout(f, 400));
    await r.continue();
  });
  for (const second of [/^Add 100 ml of/, /^Use 100 ml of/]) {
    const answer = page.waitForResponse((r) => r.url().includes("/adjust"));
    await oil().getByRole("button", { name: /^Add 100 ml of/ }).click();
    await oil().getByRole("button", { name: second }).click();
    await answer;
    await expect(oil().locator(".qty")).not.toHaveText(qty);
    const shown = await oil().locator(".qty").innerText();
    await page.waitForTimeout(800); // what a second request would have done by now
    await page.reload();
    await expect(oil().locator(".qty")).toHaveText(shown);
    await page.unroute("**/items/*/adjust");
    await oil().getByRole("button", { name: /^Use 100 ml of/ }).click();
    await expect(oil().locator(".qty")).toHaveText(qty);
    await page.route("**/items/*/adjust", async (r) => {
      await new Promise((f) => setTimeout(f, 400));
      await r.continue();
    });
  }
  await page.unroute("**/items/*/adjust");

  // The direction changed from the keyboard keeps the focus: its control
  // is swapped in after the results, as an out-of-band part.
  await page.locator("#dir-asc").focus();
  await page.keyboard.press("ArrowRight");
  await expect(page).toHaveURL(/\/stock\?dir=desc$/);
  await expect(page.locator("#dir-desc")).toBeChecked();
  await expect(page.locator("#dir-desc")).toBeFocused();
  await page.keyboard.press("ArrowLeft");
  await expect(page).toHaveURL(/\/stock$/);
  await expect(page.locator("#dir-asc")).toBeFocused();

  // A search pushes its address; Back brings the whole list again.
  const all = await page.locator("#results .item-row").count();
  await page.locator("#q").fill("15W50");
  await expect(page).toHaveURL(/q=15W50/);
  await expect(page.locator("#results .item-row")).toHaveCount(1);
  await page.goBack();
  await expect(page).toHaveURL(/\/stock$/);
  await expect(page.locator("#results .item-row")).toHaveCount(all);
  await expect(page.locator("#q")).toHaveValue("");
  // All of the page works after it: a button's hint still opens, and a
  // quick button used by its key keeps the focus, as its row is swapped.
  const add = oil().getByRole("button", { name: /^Add 100 ml of/ }), use = oil().getByRole("button", { name: /^Use 100 ml of/ });
  await use.focus();
  await page.keyboard.press("Tab");
  await expect(add).toBeFocused();
  await expect(page.locator(".float:popover-open")).toHaveText(/^Add 100 ml/);
  // What the heading says the stock is worth follows, too.
  const worth = page.locator(".results-head #stock-worth"), was = (await worth.textContent())!;
  expect(was).toMatch(/^ · worth [\d\u202f]+\.\d\d EUR$/);
  await page.keyboard.press("Enter");
  await expect(oil().locator(".qty")).not.toHaveText(qty);
  await expect(worth).not.toHaveText(was);
  await expect(worth).toHaveText(/ · worth .+ EUR$/);
  await expect(add).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Enter");
  await expect(oil().locator(".qty")).toHaveText(qty);
  await expect(worth).toHaveText(was);
  await expect(use).toBeFocused();
  // Asked twice, the last isn't kept waiting for a slow first answer, which
  // never takes its place.
  let asked = 0;
  await page.route("**/stock/worth?*", async (r) => {
    if (asked++ > 0) return r.continue();
    const old = await r.fetch();
    await new Promise((f) => setTimeout(f, 2000));
    await r.fulfill({ response: old }).catch(() => {}); // given up by then
  });
  await add.click();
  await expect(oil().locator(".qty")).not.toHaveText(qty);
  await expect.poll(() => asked).toBe(1);
  await use.click();
  await expect(oil().locator(".qty")).toHaveText(qty);
  await expect.poll(() => asked, { timeout: 1200 }).toBe(2);
  await page.waitForTimeout(2000); // the first answer would be here by now
  await expect(worth).toHaveText(was);
  await page.unroute("**/stock/worth?*");
  // It can't be asked: the + was saved, so nothing says to try again. And
  // its answer leaves alone the hint the pointer has moved on to.
  await page.route("**/stock/worth?*", (r) => r.fulfill({ status: 500, contentType: "text/html", body: "Broken" }));
  let answered = page.waitForResponse(/\/stock\/worth/);
  await add.click();
  await answered;
  await page.waitForTimeout(200);
  await expect(toast).toContainText("Adjusted Silkolene 15W50 PRO 4 XP");
  await expect(worth).toHaveText(was);
  await page.unroute("**/stock/worth?*");
  await page.route("**/stock/worth?*", async (r) => {
    await new Promise((f) => setTimeout(f, 150));
    await r.continue();
  });
  answered = page.waitForResponse(/\/stock\/worth/);
  const hinted = page.locator(".results-head h2 .icon"); // no badge here has one
  await hinted.evaluate((e) => e.setAttribute("data-hint", "Best before"));
  await use.click();
  await expect(oil().locator(".qty")).toHaveText(qty);
  if (!phone(testInfo)) await hinted.hover();
  await answered;
  if (!phone(testInfo)) await expect(page.locator("#page-hint:popover-open")).toHaveText("Best before");
  await expect(worth).toHaveText(was);
  await page.unroute("**/stock/worth?*");
  // A + once a search is in: leaving the box mustn't send the
  // search again, whose list took the row away before the + was answered.
  await page.locator("#q").fill("15W50");
  await expect(page.locator("#results .item-row")).toHaveCount(1);
  await expect(page).toHaveURL(/q=15W50/);
  await add.click();
  await expect(oil().locator(".qty")).not.toHaveText(qty);
  await use.click();
  await expect(oil().locator(".qty")).toHaveText(qty);
  await page.goBack(); // once: the search is one step
  await expect(page).toHaveURL(/\/stock$/);
  await expect(page.locator("#results .item-row")).toHaveCount(all);
  await use.focus();
  // Moved on before the answer, the focus stays where it went.
  await page.route("**/items/*/adjust", async (r) => {
    await new Promise((f) => setTimeout(f, 300));
    await r.continue();
  });
  await page.keyboard.press("Enter");
  await page.locator("#q").focus();
  await expect(oil().locator(".qty")).not.toHaveText(qty);
  await expect(page.locator("#q")).toBeFocused();
  await add.focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Shift+Tab");
  await expect(oil().locator(".qty")).toHaveText(qty);
  await expect(use).toBeFocused();
  await page.unroute("**/items/*/adjust");
  // At 0 the − is off, and leaves it to the +.
  const last = page.locator(".item-row").filter({ has: page.locator(".qty", { hasText: /^1\spcs$/ }) }).first();
  const id = await last.getAttribute("id");
  await last.locator(`#${id}-add`).focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Enter");
  await expect(page.locator(`#${id} .qty`)).toHaveText(/^0\spcs$/);
  await expect(page.locator(`#${id}-add`)).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.locator(`#${id} .qty`)).toHaveText(/^1\spcs$/);

  // The service form's Add to shopping list (a post with no swap) takes one tap at
  // a time too: a second while the first is on its way isn't sent.
  await page.goto("/services/new");
  await pickVehicle(page, "KTM 390");
  await page.getByLabel("Work performed").fill("Oil top-up");
  const odometer = page.getByRole("textbox", { name: "Odometer (km)", exact: true });
  await odometer.fill(await lastReading(odometer));
  await pickPart(page.locator('input[name="part_item_text"]').first(), "Silkolene 15W50 PRO 4 XP");
  await page.locator('input[name="part_qty"]').first().fill("100");
  await page.getByRole("button", { name: "Save service" }).click();
  const missing = page.getByRole("button", { name: "Add to shopping list" });
  await expect(missing).toBeVisible();
  let posts = 0;
  await page.route("**/shopping/suggestions", async (r) => {
    posts++;
    await new Promise((f) => setTimeout(f, 400));
    await r.continue();
  });
  await missing.click();
  await missing.click();
  await expect(page.locator(".toast").last()).toContainText("shopping list");
  await page.waitForTimeout(800); // what a second post would have done by now
  expect(posts).toBe(1);
  await page.unroute("**/shopping/suggestions");
});

// A break-in past its time (Break-in by) and its grace was missed: the kit
// page says the Full is next in its place, and Log service starts on Full
// saying so, a note that goes while Break-in is picked (a backfill). The
// kit is deleted after, so the kits' order stays as the tests above left it.
test("a missed break-in is said on the kit page and in Log service", async ({ page }) => {
  // KTM 390: registered and bought used on 1 Mar 2024 at 11 200, so the
  // break-in was due by 1 Sep 2024. (Not the KTM 1290: the service book
  // test registers it in 2022, so it was bought past its break-in's time
  // and has none.)
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 390");
  await field(page, "Name").fill("Gearbox oil");
  await page.locator("#interval_distance").fill("50000");
  await page.locator("#interval_months").fill("48");
  await page.locator("#break_in_at").fill("30000");
  await page.locator("#break_in_months").fill("6");
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Gearbox oil" })).toBeVisible();
  await expect(page.locator(".kit-hero")).toContainText("The break-in was missed, so the full service takes its place.");
  const breakIn = page.locator(".schedule tr").filter({ hasText: "Break-in" });
  await expect(breakIn.locator("td").first()).toHaveText("6 months30\u202f000 km"); // one over the other
  await expect(breakIn.locator("td").nth(1)).toHaveText("Missed");

  await (await headAction(page, "link", "Log service")).click();
  const note = page.getByText("In place of the break-in, missed on 1 Sep 2024.");
  await expect(note).toBeVisible();
  await expect(page.locator('input[name="kit_tier"][value="full"]')).toBeChecked();
  await page.locator("label", { hasText: exact("Break-in") }).click();
  await expect(note).toBeHidden();

  await page.goBack();
  await (await headAction(page, "button", "Delete")).click();
  await expect(page.locator(".flash-success")).toContainText("Deleted Gearbox oil");
});

// A unit typed after a number ("2 L", "2L") leaves the box for the picker
// beside it, so the picker is what saving reads, also when another unit is
// picked after. A unit typed before the picker offers it is taken once it
// does. The item made here is deleted after (never bought, so not archived).
test("a unit typed after a number moves to the picker beside it", async ({ page }) => {
  const box = page.getByLabel("In stock");
  const unit = page.locator('select[name="quantity_unit"]');
  await page.goto("/items/new");
  await page.locator("label", { hasText: exact("Volume") }).click();
  for (const typed of ["2L", "2 L", "2l", "2 litres"]) {
    await unit.selectOption("ml");
    await box.fill(typed);
    await box.press("Tab");
    await expect(unit).toHaveValue("l");
    await expect(box).toHaveValue("2");
  }
  // Another unit picked after is the one saved: 2 ml, not 2 L.
  await unit.selectOption("ml");
  await field(page, "Name").fill("Typed unit fluid");
  await page.getByRole("button", { name: "Save item", exact: true }).click();
  await expect(page.locator("#item-qty")).toHaveText("2 ml");
  // Enter straight after typing saves what was typed.
  await page.locator("#tab-adjusted").click();
  const now = page.locator("#amount-adjusted");
  await page.locator("#panel-adjusted select[name=amount_unit]").selectOption("ml");
  await now.fill("1,5L");
  await now.press("Enter");
  await expect(page.locator("#item-qty")).toHaveText("1.5 L");

  // A part's quantity typed before its item: the item's units come with
  // it, and the typed one is picked, not the one the item is shown in.
  await page.goto("/kits/new");
  const part = page.locator("#kit-lines .part-line:not(.row-head)").first();
  const qty = part.locator('input[name="line_qty"]');
  const partUnit = part.locator('select[name="line_unit"]');
  await qty.fill("500 ml");
  await qty.press("Tab");
  await expect(qty).toHaveValue("500 ml");
  await pickPart(part.locator('input[name="line_item_text"]'), "Typed unit fluid");
  await expect(partUnit).toHaveValue("ml");
  await expect(qty).toHaveValue("500");

  await page.goto("/stock?q=Typed+unit+fluid");
  await page.locator(".item-row a.item-name").first().click();
  await (await headAction(page, "button", "Delete")).click();
  await expect(page.locator(".flash-success")).toContainText("Deleted Typed unit fluid");

  // In stock typed before Counted in, and one the item can't take, which
  // stays for saving to refuse.
  await page.goto("/items/new");
  await box.fill("5 L");
  await box.press("Tab");
  await expect(box).toHaveValue("5 L");
  await page.locator("label", { hasText: exact("Weight") }).click();
  await expect(box).toHaveValue("5 L");
  await page.locator("label", { hasText: exact("Volume") }).click();
  await expect(unit).toHaveValue("l");
  await expect(box).toHaveValue("5");
});

// A unit typed where the picker already shows it was still chosen: an item
// of the other system can't turn 2 L into 2 qt.
test("a typed unit the picker already shows stays with its number", async ({ page }) => {
  await addItem(page, { name: "Metric lube", volume: true, qty: "1", qtyUnit: "l", vehicles: [] });
  await addItem(page, { name: "Quart lube", volume: true, qty: "1", qtyUnit: "qt", vehicles: [] });
  await page.goto("/kits/new");
  const part = page.locator("#kit-lines .part-line:not(.row-head)").first();
  const text = part.locator('input[name="line_item_text"]');
  const qty = part.locator('input[name="line_qty"]');
  const unit = part.locator('select[name="line_unit"]');
  await pickPart(text, "Metric lube");
  await expect(unit).toHaveValue("l");
  await qty.fill("2 L");
  await qty.press("Tab");
  await expect(qty).toHaveValue("2");
  await pickPart(text, "Quart lube");
  await expect(qty).toHaveValue("2");
  await expect(unit).toHaveValue("l");
  for (const name of ["Metric lube", "Quart lube"]) {
    await page.goto("/stock?q=" + name.replace(" ", "+"));
    await page.locator(".item-row a.item-name").first().click();
    await (await headAction(page, "button", "Delete")).click();
    await expect(page.locator(".flash-success")).toContainText("Deleted " + name);
  }
});

// "20k" is written out as 20000 once its box is left, in number boxes only,
// and what follows the box reads it as it is typed. Nothing is saved but
// the odometer, to what it was.
test("20k becomes 20000 in every number box, and only there", async ({ page }) => {
  const leave = async (box: Locator, typed: string, want: string) => {
    await box.fill(typed);
    await box.press("Tab");
    await expect(box).toHaveValue(want);
  };
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 390");
  const distance = page.locator("#interval_distance");
  await distance.fill("20k");
  await between(page, "Inspections"); // leaves the box
  await expect(distance).toHaveValue("20000");
  await expect(page.locator("#inspections-field .step-chips label").first()).toHaveText(/^10\s000 km$/);
  // The steps follow while it is still being typed.
  await distance.fill("40k");
  await expect(page.locator("#inspections-field .step-chips label").first()).toHaveText(/^20\s000 km$/);
  for (const [typed, want] of [["7.5k", "7500"], ["7,5 K", "7500"], ["12.500k", "12500"], ["1.2345k", "1.2345k"], ["20k km", "20000"], ["10 000", "10 000"]]) {
    await leave(distance, typed, want);
  }
  await leave(page.locator("#break_in_at"), "1k", "1000");
  // Beside a unit: the k and the unit both go where they belong.
  const part = page.locator("#kit-lines .part-line:not(.row-head)").first();
  await leave(part.locator('input[name="line_qty"]'), "1.5k", "1500");
  // Text keeps it.
  await leave(field(page, "Name"), "20k", "20k");
  await leave(page.locator("#notes"), "20k", "20k");

  await page.goto("/items/new");
  await page.locator("label", { hasText: exact("Volume") }).click();
  const unit = page.locator('select[name="quantity_unit"]');
  await leave(page.getByLabel("In stock"), "2k L", "2000");
  await expect(unit).toHaveValue("l");
  await leave(page.getByLabel("In stock"), "1,5kml", "1500");
  await expect(unit).toHaveValue("ml");
  await leave(page.locator("#total_price"), "1.2k", "1200");
  await leave(page.locator('input[name="sku_code"]').first(), "10K", "10K");
  // A weight's kg is a unit, not a thousand grams' k.
  await page.locator("label", { hasText: exact("Weight") }).click();
  await leave(page.getByLabel("In stock"), "2kg", "2");
  await expect(unit).toHaveValue("kg");

  // Settings: typed as its default, it isn't marked as changed.
  await page.goto("/settings");
  const soon = page.locator("#warranty_soon_km");
  await leave(soon, "2k", "2000");
  await expect(page.locator("[data-changed-note]")).toHaveText("1 setting differs from its default");
  await leave(soon, "1k", "1000");
  await expect(page.locator("[data-changed-note]")).toHaveText("Every setting is at its default");

  // Enter straight after typing sends what the box reads. The odometer goes
  // up by the next whole thousand, then back.
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 390") }) }).click();
  const odometer = page.locator('input[name="odometer"]');
  const was = await odometer.inputValue();
  const next = Math.ceil((Number(was) + 1) / 1000);
  await page.locator(".dial-open").click();
  await odometer.fill(next + "k");
  await odometer.press("Enter");
  await expect(page.locator(".flash-success")).toContainText("odometer to");
  await expect(odometer).toHaveValue(String(next * 1000));
  await page.locator(".dial-open").click();
  await odometer.fill(was);
  await odometer.press("Enter");
  await expect(odometer).toHaveValue(was);
});

// The receipt's line with its TVA, a distance with its unit, years and
// sums: each is written out as its box is left, and what can't be saved
// stays for saving to say why. The examples show the short forms where a
// keyboard can type them.
test("sums, years and units are worked out as a box is left", async ({ page }, testInfo) => {
  const leave = async (box: Locator, typed: string, want: string) => {
    await box.fill(typed);
    await box.press("Tab");
    await expect(box).toHaveValue(want);
  };
  const example = (plain: string, short: string) => (phone(testInfo) ? plain : `${plain} or ${short}`);
  await page.goto("/items/new");
  const price = page.locator("#total_price");
  await expect(price).toHaveAttribute("placeholder", example("e.g. 24.90", "2*9.50"));
  for (const [typed, want] of [["1*9.0909+21%", "11"], ["2*17.3554+21%", "42"], ["2*17.3554+7.29", "42"], ["2 x 17,36", "34.72"], ["17.355*2", "17.355*2"], ["4*", "4*"]]) {
    await leave(price, typed, want);
  }
  const stock = page.getByLabel("In stock");
  const unit = page.locator('select[name="quantity_unit"]');
  await expect(stock).toHaveAttribute("placeholder", "e.g. 4");
  await leave(stock, "2*4", "8");
  await leave(stock, "1/2", "1/2"); // half a piece
  await page.locator("label", { hasText: exact("Volume") }).click();
  await expect(stock).toHaveAttribute("placeholder", "e.g. 1.5 L");
  await leave(stock, "4*1.5 L", "6");
  await expect(unit).toHaveValue("l");
  await leave(stock, "1/3", "1/3");

  await page.goto("/kits/new");
  const distance = page.locator("#interval_distance");
  const months = page.locator("#interval_months");
  await expect(months).toHaveAttribute("placeholder", example("e.g. 12", "1y"));
  await leave(distance, "2000 km", "2000 km"); // no vehicle to say it is right
  await pickVehicle(page, "KTM 390");
  await expect(distance).toHaveValue("2000");
  await leave(distance, "2000 mi", "2000 mi");
  await leave(months, "1.5y", "18");
  await leave(months, "2 years", "24");
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page.locator("#interval_distance-err")).toHaveText("This vehicle is in km");
  await expect(distance).toHaveValue("2000 mi");
});

// "+350" is the last reading and 350 more: typed before or after its
// vehicle is picked, and in the vehicle page's dial, which holds it.
test("a trip typed as +350 adds to the last reading", async ({ page }) => {
  await page.goto("/services/new");
  const odometer = page.locator("#odometer");
  await odometer.fill("+350");
  await odometer.press("Tab");
  await expect(odometer).toHaveValue("+350");
  await pickVehicle(page, "KTM 390");
  await expect(odometer).not.toHaveValue("+350");
  const reading = Number(await odometer.inputValue()) - 350;
  await odometer.fill("");
  await expect(odometer).toHaveAttribute("placeholder", /^Last reading [\d\s]+ km$/);
  expect(await lastReading(odometer)).toBe(String(reading));
  for (const [typed, want] of [["-50", reading - 50], ["+ 20 km", reading + 20], [`${reading}+350`, reading + 350]] as const) {
    await odometer.fill(typed);
    await odometer.press("Tab");
    await expect(odometer).toHaveValue(String(want));
  }
  // The vehicle's page, there and back.
  await page.goto("/garage");
  await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 390") }) }).click();
  const box = page.locator('input[name="odometer"]');
  await page.locator(".dial-open").click();
  await box.fill("+350");
  await box.press("Enter");
  await expect(page.locator(".flash-success")).toContainText("odometer to");
  await expect(box).toHaveValue(String(reading + 350));
  await page.locator(".dial-open").click();
  await box.fill(String(reading));
  await box.press("Enter");
  await expect(box).toHaveValue(String(reading));
});

// Ctrl+Enter saves the form from any of its boxes, once, with what was
// typed in it written out.
test("Ctrl+Enter saves the form", async ({ page }) => {
  await page.goto("/items/new");
  await field(page, "Name").fill("Keyed item");
  await page.getByLabel("In stock").fill("3");
  await page.locator("#notes").fill("saved from here");
  let posts = 0;
  page.on("request", (r) => { if (r.method() === "POST") posts++; });
  await page.locator("#notes").press("Control+Enter");
  await expect(page.locator("#item-qty")).toHaveText("3 pcs");
  expect(posts).toBe(1);
  // The open tab's form, with a sum still being typed.
  await page.locator("#tab-used").click();
  await page.locator("#amount-used").fill("1+1");
  await page.locator("#amount-used").press("Control+Enter");
  await expect(page.locator("#item-qty")).toHaveText("1 pcs");
  // An open list's highlighted suggestion is picked first, as by Enter.
  await page.goto("/items/new");
  const picked = page.locator("#category");
  await picked.fill("Filt");
  await picked.press("ArrowDown");
  await picked.press("Control+Enter");
  await expect(picked).toHaveValue("Filters");
  expect(posts).toBe(2);
  await page.goBack();
  // From a box whose suggestions are open.
  await (await headAction(page, "link", "Edit")).click();
  const category = page.locator("#category");
  await category.click();
  await category.fill("Filt");
  await category.press("Control+Enter");
  await expect(page.locator("#item-qty")).toHaveText("1 pcs");
  expect(posts).toBe(3);
  await (await headAction(page, "button", "Delete")).click();
  await expect(page.locator(".flash-success")).toContainText("Deleted Keyed item");
});

// In a date box t is today and y yesterday, and a typed date still works.
test("t and y fill in a date", async ({ page }) => {
  await page.goto("/services/new");
  const day = page.locator("#performed_on");
  const today = await day.inputValue(); // what the form starts with
  const before = new Date(Date.parse(today) - 864e5).toISOString().slice(0, 10);
  await day.fill("2026-02-03");
  await day.press("t");
  await expect(day).toHaveValue(today);
  await day.press("y");
  await expect(day).toHaveValue(before);
  await day.focus();
  await day.pressSequentially("03022026");
  await expect(day).toHaveValue(/^2026-0[23]-0[23]$/);
  // In a tab left open past midnight, the day it is now.
  await page.evaluate(() => { document.body.dataset.dayEnds = String(Date.now() - 36e5); });
  await day.press("y");
  await expect(day).toHaveValue(today);
});

// A pick-one option's hint says its label, so it shows only while the label
// is cut, and under the option it is about, whichever was hovered before.
test("an option's hint shows only while its label is cut", async ({ page }) => {
  await page.goto("/items/new");
  const hint = page.locator("#page-hint");
  const option = (name: string) => page.locator("label", { hasText: exact(name) });
  await option("Weight").hover();
  await page.waitForTimeout(700); // longer than a hint takes
  await expect(hint).toBeHidden();
  await page.locator(".seg-text").evaluateAll((all) => all.forEach((t) => { (t as HTMLElement).style.maxWidth = "20px"; }));
  const middle = async (box: Locator) => { const b = await box.boundingBox(); return b ? b.x + b.width / 2 : NaN; };
  for (const name of ["Weight", "Pieces"]) {
    await page.locator("h1").hover();
    await expect(hint).toBeHidden();
    await option(name).hover();
    await expect(hint).toBeVisible();
    await expect(hint).toHaveText(name);
    await expect.poll(async () => Math.abs((await middle(hint.locator(".float-box"))) - (await middle(option(name))))).toBeLessThan(25);
  }
});

// A kit's History graph (app.js layGraph): the marks in order of day with
// some of the line between them, however close their days, on the timeline
// and by distance; now in view; the choice kept; and a tap on a phone shows
// a service's card, which opens it, where a click opens it at once.
test("a kit's history graph keeps its marks apart and its choice", async ({ page }, testInfo) => {
  await page.goto("/garage/new");
  await field(page, "Name").fill("Graph bike");
  await page.locator("#odometer").fill("30000");
  await page.locator("label", { hasText: exact("New") }).click();
  await page.locator("#purchased_on").fill("2020-03-01");
  await page.getByRole("button", { name: "Save vehicle" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Graph bike");
  const vehicle = page.url().split("/").pop();
  await page.goto("/kits/new?vehicle=" + vehicle);
  await field(page, "Name").fill("Graph kit");
  await page.locator("#interval_distance").fill("15000");
  await page.locator("#interval_months").fill("12");
  await showBetween(page);
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page).toHaveURL(/\/kits\/\d+$/);
  const kit = page.url();
  // Two two days apart, and the last ones months from the others.
  for (const [day, odometer, tier] of [["2020-04-10", "900", "Full"], ["2020-04-12", "1000", "Halfway"], ["2021-03-20", "9000", "Full"], ["2024-06-02", "21000", "Halfway"]]) {
    await page.goto("/services/new?kit=" + kit.split("/").pop());
    await page.locator(".segmented label").filter({ hasText: exact(tier) }).click();
    await page.locator("#performed_on").fill(day);
    await page.locator("#odometer").fill(odometer);
    await page.getByRole("button", { name: "Save service" }).click();
    await expect(page.locator(".flash-success")).toBeVisible();
  }
  await page.goto(kit);
  const graph = page.locator(".history");
  const check = async (view: string) => {
    await expect(graph).toHaveAttribute("data-view", view);
    await expect(graph).toHaveClass(/\blaid\b/);
    const got = await graph.evaluate((card) => {
      const byDistance = (card as HTMLElement).dataset.view === "distance";
      const scroll = card.querySelector(".graph-scroll")!.getBoundingClientRect();
      const marks = [...card.querySelectorAll<HTMLElement>(".graph-mark")].map((m) => {
        const dot = m.querySelector(".graph-dot")!.firstElementChild!.getBoundingClientRect();
        return { kind: m.className, x: dot.x + dot.width / 2, y: dot.y + dot.height / 2, r: +m.dataset.radius!, height: +m.dataset.height! };
      });
      const readings = [...card.querySelectorAll<HTMLElement>(".graph-axis > span")].map((t) => ({ y: t.getBoundingClientRect().y, height: +t.dataset.height! }));
      // Of two at different readings, the higher one is drawn higher.
      const climbs = (at: { y: number; height: number }[]) => at.every((a) => at.every((b) => a.height <= b.height + .02 || a.y < b.y));
      const now = marks.find((m) => m.kind.includes("now"))!;
      return {
        marks: marks.length,
        gap: Math.min(...marks.slice(1).map((m, i) => Math.hypot(m.x - marks[i].x, m.y - marks[i].y) - m.r - marks[i].r)),
        // Oldest on the left: by distance two of nearly the same day may be
        // one over the other.
        ordered: marks.every((m, i) => !i || (byDistance ? m.x >= marks[i - 1].x - .5 : m.x > marks[i - 1].x)),
        climbs: !byDistance || climbs(marks) && readings.length > 1 && climbs(readings),
        lines: [...card.querySelectorAll<SVGPathElement>(".graph-lines path")].some((p) => p.getTotalLength() > 100),
        // The line runs into its marks in both views, no gap cut round one.
        discs: [...card.querySelectorAll(".graph-dot > :not(.own-mark)")].filter((m) => getComputedStyle(m).backgroundColor !== "rgba(0, 0, 0, 0)" || getComputedStyle(m).boxShadow !== "none").length,
        nowInView: now.x > scroll.left && now.x < scroll.right,
        sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      };
    });
    expect(got.marks, view).toBe(7); // bought, four services, due and now
    expect(got.gap, view + ": the line left between two marks").toBeGreaterThanOrEqual(3.5);
    expect({ ordered: got.ordered, climbs: got.climbs, lines: got.lines, discs: got.discs, nowInView: got.nowInView, sideways: got.sideways }, view).toEqual({ ordered: true, climbs: true, lines: true, discs: 0, nowInView: true, sideways: 0 });
  };
  // The choice is saved before the page is loaded again.
  const show = async (view: string) => {
    const saved = page.waitForResponse((r) => r.url().endsWith("/history-view"));
    await graph.getByRole("button", { name: view }).click();
    await saved;
  };
  await check("timeline");
  await show("Distance");
  await check("distance");

  // The two names never run into each other or the other's mark, however
  // steeply the line climbs to the next one: [day, height] of now and of it.
  for (const [now, due] of [[[2123, .6], [2152, .84]], [[2123, .66], [2137, .84]], [[2123, .73], [2139, .93]], [[2123, .5], [2130, .62]], [[2123, .5], [2600, .52]]]) {
    await graph.evaluate((card, [now, due]) => {
      (card as HTMLElement).dataset.state = "ok"; // not overdue, when it is always under
      for (const [m, at] of [[".now", now], [".due", due]] as const) Object.assign(card.querySelector<HTMLElement>(".graph-mark" + m)!.dataset, { day: at[0], height: at[1] });
      // In order of day, whatever the seed's kit was: now, then the next one.
      card.querySelector(".graph-mark.now + .float")!.after(card.querySelector(".graph-mark.due")!, card.querySelector(".graph-mark.due + .float")!);
    }, [now, due]);
    await show("Timeline");
    await show("Distance");
    const meet = await graph.evaluate((card) => {
      const box = (s: string) => card.querySelector(s)!.getBoundingClientRect();
      const hit = (a: DOMRect, b: DOMRect) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1;
      const now = box(".now .graph-name"), due = box(".due .graph-name");
      return { names: hit(now, due), nowOnDue: hit(now, box(".due .tier-mark .shape")), dueOnNow: hit(due, box(".now .own-mark")) };
    });
    expect(meet, `now ${now}, next ${due}`).toEqual({ names: false, nowOnDue: false, dueOnNow: false });
  }
  await page.reload();
  await check("distance");

  // As much room over the timeline's names as under them; and the scrollbar
  // is on the card's edge in both views, as a table's.
  const foot = () => graph.evaluate((card) => {
    const scroll = card.querySelector(".graph-scroll")!.getBoundingClientRect(), c = card.querySelector(".card")!.getBoundingClientRect();
    return Math.round(c.bottom - scroll.bottom);
  });
  expect(await foot(), "the distance graph's scroller to the card's edge").toBe(0);
  await show("Timeline");
  await check("timeline");
  expect(await foot(), "the timeline's scroller to the card's edge").toBe(0);
  const [over, under] = await graph.evaluate((card) => {
    const scroll = card.querySelector(".graph-scroll")!, r = scroll.getBoundingClientRect(), line = card.querySelector(".graph-lines")!.getBoundingClientRect(), names = [...card.querySelectorAll(".graph-label")].map((l) => l.getBoundingClientRect());
    return [Math.min(...names.map((n) => n.top)) - r.top, r.top + scroll.clientHeight - Math.max(...names.map((n) => n.bottom)), line.top];
  });
  expect(Math.abs(over - under), `${over}px over the timeline's names, ${under}px under`).toBeLessThanOrEqual(4);
  await page.reload();
  await check("timeline");

  // Now's card says its name only when, without room on its own side, it
  // covers the name: with the mark near the top of the window and near its
  // foot, one of them does.
  const now = graph.locator(".graph-mark.now");
  const nowCard = graph.locator(".graph-mark.now + .float");
  const covers: boolean[] = [];
  for (const place of ["top", "foot"]) {
    await page.reload();
    await expect(graph).toHaveClass(/\blaid\b/);
    await now.evaluate((m, [place, bars]) => {
      document.querySelector("main")!.style.paddingBlock = "100vh";
      const box = m.getBoundingClientRect();
      scrollBy({ top: box.y - (place === "top" ? 25 + bars : innerHeight - 45 - bars), behavior: "instant" });
    }, [place, phone(testInfo) ? 45 : 0] as const);
    const dot = now.locator(".graph-dot");
    if (phone(testInfo)) await dot.tap();
    else await dot.hover();
    await expect(nowCard).toBeVisible();
    const got = await nowCard.evaluate((float) => {
      const card = float.querySelector(".graph-card")!.getBoundingClientRect();
      const label = float.previousElementSibling!.querySelector(".graph-label")!.getBoundingClientRect();
      return { covers: card.top < label.bottom && label.top < card.bottom, says: getComputedStyle(float.querySelector(".beside")!).display !== "none" };
    });
    expect(got.says, place).toBe(got.covers);
    covers.push(got.covers);
  }
  expect(covers.sort()).toEqual([false, true]);
  await page.reload();

  const last = graph.locator("a.graph-mark").last();
  // Its own times, long enough to reach Open service with the mouse.
  expect(await last.evaluate((m) => getComputedStyle(m).getPropertyValue("interest-delay-end"))).toBe("0.22s");
  const card = page.locator(`[id="${await last.getAttribute("interestfor")}"]`);
  if (phone(testInfo)) {
    await last.tap();
    await expect(card).toBeVisible();
    await expect(page).toHaveURL(kit);
    await card.getByRole("link", { name: "Open service" }).tap();
  } else {
    await last.hover();
    await expect(card).toBeVisible();
    await expect(card).toContainText("after the full service");
    // Its point takes the link's shade while it is right under the link.
    const point = () => card.locator(".graph-card").evaluate((c) => { const s = getComputedStyle(c, "::after"); return { color: s.backgroundColor, down: s.getPropertyValue("--point") === "down" }; });
    const rest = await point();
    await card.getByRole("link", { name: "Open service" }).hover();
    if (rest.down) await expect.poll(async () => (await point()).color).not.toBe(rest.color);
    else expect((await point()).color).toBe(rest.color);
    await last.click();
  }
  await expect(page).toHaveURL(/\/services\/\d+$/);
  await expect(page.locator("main")).toContainText("21\u202f000 km");
});

// A vehicle's name can have 80 letters, and a note can hold a link without
// a break in it: both wrap inside what they are in.
test("a long name or link never runs out of its row, and a tile shows its focus", async ({ page }, testInfo) => {
  const long = "The Long Distance Expedition Motorhome Of The Whole Family And Its Dog For Winter";
  const size = page.viewportSize()!;
  await page.goto("/services");
  const service = (await page.locator('.list a.title[href^="/services/"]').first().getAttribute("href"))!;
  for (const width of phone(testInfo) ? [size.width, 360] : [size.width, 1024, 820]) {
    await page.setViewportSize({ width, height: size.height });
    await page.goto("/services");
    const chips = await page.locator(".kit-row .chip, li:is(.service, .visit) > :not(.list) .title-row > .chip").evaluateAll((all, long) => all.map((chip) => {
      const before = chip.getBoundingClientRect().height;
      chip.lastChild!.textContent = long;
      return { before, past: Math.max(0, Math.round(chip.getBoundingClientRect().right - chip.closest(".grow")!.getBoundingClientRect().right)) };
    }), long);
    expect(chips.length).toBeGreaterThan(0);
    for (const chip of chips) expect(chip, `a chip at ${width}px`).toEqual({ before: 24, past: 0 });
    // On the shopping list, before the amount and the buttons.
    await page.goto("/shopping");
    const past = await page.locator("main .list > li .grow").first().evaluate((entry, long) => {
      const note = document.createElement("span"), chip = document.createElement("span");
      [note.className, note.textContent] = ["meta", "https://example.com/" + "manual".repeat(20)];
      [chip.className, chip.textContent] = ["chip", long];
      entry.append(note);
      entry.querySelector(".title-row")!.append(chip);
      const words = document.createRange();
      words.selectNodeContents(note);
      return [chip, words].map((c) => Math.max(0, Math.round(c.getBoundingClientRect().right - entry.getBoundingClientRect().right)));
    }, long);
    expect(past, `the shopping list at ${width}px`).toEqual([0, 0]);
    // A filter never makes the page scroll, nor does an item's long name the
    // Activity table, on a card its columns fit.
    await page.goto("/activity");
    const over = await page.evaluate((long) => {
      const chips = document.querySelectorAll(".chip-toggle"), names = document.querySelectorAll("table.changes td:nth-child(2) a");
      const before = [...chips].map((c) => c.getBoundingClientRect().height).filter((h) => h !== 30);
      chips[1].lastChild!.textContent = names[0].textContent = long;
      // And a long type beside it, a supplier's or a service's title.
      names[0].closest("td")!.nextElementSibling!.textContent = long;
      const wrap = document.querySelector(".scroll-x")!;
      return { before, page: document.documentElement.scrollWidth - document.documentElement.clientWidth, table: wrap.clientWidth >= 760 ? wrap.scrollWidth - wrap.clientWidth : 0 };
    }, long);
    expect(over, `Activity at ${width}px`).toEqual({ before: [], page: 0, table: 0 });
    // The chips and the category of an item's page and of a stock row.
    for (const url of [(await page.locator("table.changes td:nth-child(2) a").first().getAttribute("href"))!, "/stock"]) {
      if (url === "/stock") await stockAs(page, "List");
      else await page.goto(url);
      const wide = await page.locator(":is(.chips, .item-meta, .page-head .sub) > :is(.chip, .badge):not(.chip-toggle)").evaluateAll((all, long) => {
        for (const chip of all) chip.lastChild!.textContent = long;
        const past = all.map((c) => Math.round(c.getBoundingClientRect().right - c.closest(".card, .page-head, .sidebar")!.getBoundingClientRect().right));
        return Math.max(0, document.documentElement.scrollWidth - document.documentElement.clientWidth, ...past);
      }, long);
      expect(wide, `${url} at ${width}px`).toBe(0);
    }
    // A vehicle's card cuts the kit's name, never how far off it is.
    await page.goto("/garage");
    const cut = await page.locator(".card-foot:has(> .what):has(> .when)").evaluateAll((feet, long) => feet.map((foot) => {
      foot.querySelector(".what")!.textContent = long;
      const when = foot.querySelector(".when")!, words = document.createRange();
      words.selectNodeContents(when);
      return words.getBoundingClientRect().width - when.getBoundingClientRect().width;
    }).filter((w) => w > .02), long);
    expect(cut, `a vehicle's card at ${width}px`).toEqual([]);
    await page.goto(service);
    const got = await page.evaluate((long) => {
      document.querySelector(".page-head .sub > :is(.chip, .badge)")!.lastChild!.textContent = long;
      const notes = document.createElement("p");
      notes.className = "notes";
      notes.textContent = "https://example.com/" + "manual".repeat(20);
      document.querySelector("main .card")!.append(notes);
      return [document.documentElement.scrollWidth - document.documentElement.clientWidth, notes.scrollWidth - notes.clientWidth];
    }, long);
    expect(got, `a service at ${width}px`).toEqual([0, 0]);
  }
  await page.setViewportSize(size);
  // On paper Activity is a real table, whose headings Chrome repeats on
  // every sheet.
  await page.goto("/activity");
  await page.emulateMedia({ media: "print" });
  expect(await page.locator("table.changes, table.changes thead").evaluateAll((all) => all.map((t) => getComputedStyle(t).display))).toEqual(["table", "table-header-group"]);
  // And no row is cut between two sheets.
  expect(await page.locator("table.changes tbody tr").first().evaluate((row) => getComputedStyle(row).breakInside)).toBe("avoid");
  // The Garage's Spending says its year, which its picker shows on screen.
  await page.goto("/garage");
  const spending = page.locator("#spending-h");
  const year = await page.locator("#year option").nth(1).getAttribute("value");
  await page.goto(`/garage?year=${year}`);
  await expect(spending.getByText(year!)).toBeVisible();
  await page.emulateMedia({ media: "screen" });
  await expect(spending.getByText(year!)).toBeHidden();
  // A card that is a link has the buttons' ring from the keyboard.
  if (phone(testInfo)) return;
  await page.goto("/");
  await page.locator("a.tile").first().focus();
  await page.keyboard.press("Tab");
  expect(await page.locator("a.tile").nth(1).evaluate((t) => [t.matches(":focus-visible"), getComputedStyle(t).outlineWidth])).toEqual([true, "2px"]);
});

// Whatever a device asks for (less motion once left the graph blank), the
// graph is drawn; and the Schedule fits its card in every column it can be in.
test("a kit's page fits and draws its graph at every width", async ({ browser, baseURL }, testInfo) => {
  const { viewport, defaultBrowserType, ...device } = testInfo.project.use;
  const context = await browser.newContext({ ...device, baseURL, viewport, reducedMotion: "reduce" });
  const page = await context.newPage();
  await page.goto("/services");
  // The widest Schedule, with inspections, and the graph with the most on it.
  for (const name of ["Air Filter", "Graph kit"]) {
    const kit = (await page.locator("a.kit-row").filter({ hasText: name }).first().getAttribute("href"))!;
    for (const width of phone(testInfo) ? [viewport!.width, 393, 360] : [viewport!.width, 1340, 1140, 1040, 1020, 960, 820, 700]) {
      await page.setViewportSize({ width, height: viewport!.height });
      await page.goto(kit);
      const over = await page.locator(".schedule").evaluate((t) => t.getBoundingClientRect().width - t.parentElement!.clientWidth);
      expect(over, `${kit} at ${width}px: the Schedule is wider than its card`).toBeLessThanOrEqual(0);
      // None in smaller text than the one beside it, and full size in any
      // window from 412px on.
      const sizes = await page.locator(".schedule, .kit-lines").evaluateAll((all) => [...new Set(all.map((t) => getComputedStyle(t).fontSize))]);
      expect(sizes, `${kit} at ${width}px`).toEqual([width < 412 ? "12px" : "13.44px"]);
      const wraps = await page.locator(".scroll-x:not(.graph-scroll)").evaluateAll((all) => all.map((w) => w.scrollWidth - w.clientWidth));
      expect(Math.max(...wraps), `${kit} at ${width}px: a table scrolls`).toBe(0);
      await expect(page.locator(".history"), `${kit} at ${width}px`).toHaveClass(/\blaid\b/);
    }
    await page.goto("/services");
  }
  await context.close();
});

// All that says more about something has one look: a button's hint, a
// badge's (app.js), a "?" and the card of a mark on the graph.
test("every hint has one look, its point on what it is about", async ({ page }, testInfo) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/services");
  const kit = (await page.locator("a.kit-row").filter({ hasText: "Graph kit" }).first().getAttribute("href"))!;
  const looks: Record<string, unknown> = {};
  const look = async (name: string, about: Locator, box: Locator) => {
    // Keyboard focus shows one on every device; a badge, which takes none,
    // is hovered, and pressed on a phone.
    await expect(box).toBeVisible();
    await expect(async () => {
      const got = await box.evaluate((e) => {
        const s = getComputedStyle(e), p = getComputedStyle(e, "::after"), b = e.getBoundingClientRect();
        const left = parseFloat(p.left), top = parseFloat(p.top);
        return {
          look: { background: s.backgroundColor, radius: s.borderRadius, border: s.borderTopWidth, shadow: s.boxShadow, point: [p.width, p.height, p.backgroundColor] },
          box: { left: b.left, right: b.right, top: b.top, bottom: b.bottom }, point: { left, right: left + 12, middle: left + 6, top, bottom: top + 7 }, vw: innerWidth,
        };
      });
      const a = (await about.boundingBox())!;
      expect(Math.abs(got.point.middle - (a.x + a.width / 2)), `${name}'s point is on its middle`).toBeLessThanOrEqual(1);
      expect(got.point.left >= got.box.left + 5 && got.point.right <= got.box.right - 5, `${name}'s point is clear of the corners`).toBe(true);
      expect(got.box.left >= 7.5 && got.box.right <= got.vw - 7.5, `${name} is inside the screen`).toBe(true);
      const under = got.box.top > a.y;
      expect(Math.round(under ? got.point.bottom - got.box.top : got.box.bottom - got.point.top), `${name}'s point is joined to it`).toBe(1);
      looks[name] = got.look;
    }).toPass({ timeout: 5_000 });
    await page.keyboard.press("Escape");
  };
  const float = async (el: Locator, attr: string) => page.locator(`[id="${await el.getAttribute(attr)}"] .float-box`);

  await page.goto(kit);
  await expect(page.locator(".history")).toHaveClass(/\blaid\b/);
  const mark = page.locator("a.graph-mark").last();
  if (phone(testInfo)) await mark.locator(".graph-dot").tap();
  else await mark.locator(".graph-dot").hover();
  await look("the graph's card", mark.locator(".graph-dot"), await float(mark, "interestfor"));
  await page.mouse.move(1, 1);

  await page.goto(await priced(page));
  await expect(page.locator(".prices")).toHaveClass(/\blaid\b/);
  const dot = page.locator(".graph-plot .price-dot").last();
  if (phone(testInfo)) await dot.tap();
  else await dot.hover();
  await look("a price's card", dot.locator(".graph-dot"), await float(dot, "interestfor"));
  await page.mouse.move(1, 1);

  await page.goto("/settings");
  const tip = page.locator(".tip-btn:visible").first();
  await tip.click();
  await look('a "?" hint', tip, await float(tip, "popovertarget"));

  if (!phone(testInfo)) {
    await page.goto(kit);
    const archive = page.locator(".page-head").getByRole("button", { name: "Archive" });
    await archive.hover();
    await look("a button's hint", archive, await float(archive, "interestfor"));
    await page.mouse.move(1, 1);
    const badge = page.locator(".schedule .tier-mark").first();
    await badge.evaluate((e) => e.setAttribute("data-hint", "What app.js shows for anything that can't open a hint"));
    await badge.hover();
    await look("a badge's hint", badge, page.locator("#page-hint .float-box"));
    // Straight on to another one, its hint comes too.
    const next = page.locator(".schedule .tier-mark").last();
    await next.evaluate((e) => e.setAttribute("data-hint", "The next one's"));
    await badge.evaluate((e) => e.setAttribute("data-hint", "The first one's"));
    await page.mouse.move(1, 1);
    await page.waitForTimeout(200); // the one Esc closed is let go .1s after
    await badge.hover();
    await expect(page.locator("#page-hint")).toBeVisible();
    await expect(page.locator("#page-hint")).toHaveText("The first one's");
    await next.hover();
    await expect(page.locator("#page-hint")).toHaveText("The next one's");
    await expect(page.locator("#page-hint")).toBeVisible();

    // A long graph brings the mark reached with Tab wholly into view, clear
    // of the fade at its edge.
    const size = page.viewportSize()!;
    await page.setViewportSize({ width: 380, height: size.height });
    for (const view of ["Timeline", "Distance"]) {
      await page.locator(".history").getByRole("button", { name: view }).click();
      await page.locator(".history").getByRole("button", { name: "Distance" }).focus();
      const scroll = page.locator(".graph-scroll"), marks = await page.locator("a.graph-mark, button.graph-mark").count();
      expect(await scroll.evaluate((s) => s.scrollWidth > s.clientWidth), `${view} scrolls`).toBe(true);
      for (let i = 0, tabs = 0; i < marks; i++) {
        do { // past the open card's Open service
          await page.keyboard.press("Tab");
          expect(++tabs).toBeLessThan(marks * 3);
        } while (!await page.evaluate(() => document.activeElement!.matches(".graph-mark")));
        const [left, right, more] = await scroll.evaluate((s) => {
          const dot = document.activeElement!.querySelector(".graph-dot")!.getBoundingClientRect(), r = s.getBoundingClientRect();
          return [dot.left - r.left, r.right - dot.right, s.scrollWidth - s.clientWidth - s.scrollLeft];
        });
        expect(left, `mark ${i}, ${view}`).toBeGreaterThanOrEqual(0);
        expect(right, `mark ${i}, ${view}`).toBeGreaterThanOrEqual(more > 1 ? 36 : 0);
      }
    }
    await page.locator(".history").getByRole("button", { name: "Timeline" }).click();
    await page.setViewportSize(size);
  }
  const all = Object.entries(looks);
  expect(all.length).toBe(phone(testInfo) ? 3 : 5);
  for (const [name, one] of all) expect(one, `${name} looks as ${all[0][0]}`).toEqual(all[0][1]);
});

test("the History switch is the Stock page's, over its card, and Schedule's rows are centred", async ({ page }) => {
  const shape = (group: Locator) => group.evaluate((g) => {
    const of = (e: Element) => { const s = getComputedStyle(e); return [e.getBoundingClientRect().height, s.backgroundColor, s.color, s.borderTopColor, s.fontSize, s.fontWeight, s.paddingLeft]; };
    return { first: of(g.children[0]), last: of(g.children[g.children.length - 1]), radius: getComputedStyle(g.children[0]).borderRadius };
  });
  await page.emulateMedia({ reducedMotion: "reduce" }); // no colour halfway to its own
  await page.goto("/stock");
  const stock = await shape(page.locator(".results-head .segmented"));
  await page.goto("/services");
  const head = (table: string) => page.locator(`${table} thead th`).first().evaluate((th) => { const s = getComputedStyle(th); return [s.fontSize, s.fontWeight, s.textTransform, s.letterSpacing, s.color]; });
  await page.goto((await page.locator("a.kit-row").filter({ hasText: "Oil Service" }).first().getAttribute("href"))!);
  const parts = await head(".kit-lines");
  // One hero size: the circle's figure and the sentence are an item's quantity.
  const big = (sel: string) => page.locator(sel).first().evaluate((e) => { const s = getComputedStyle(e); return [s.fontSize, s.fontWeight, s.letterSpacing, s.lineHeight]; });
  const heroes = [await big(".ring-lg b"), await big(".kit-hero-next")];
  await page.goto("/stock");
  await page.goto((await page.locator('a[href^="/items/"]:not([href="/items/new"])').first().getAttribute("href"))!);
  for (const hero of heroes) expect(hero).toEqual(await big(".big-qty"));
  await page.goto("/services");
  for (const name of ["Graph kit", "Air Filter"]) {
    await page.goto((await page.locator("a.kit-row").filter({ hasText: name }).first().getAttribute("href"))!);
    const view = page.locator(".history .results-head .segmented");
    await expect(view).toBeVisible();
    await view.getByRole("button", { name: "Timeline" }).click();
    await expect(page.locator(".history")).toHaveAttribute("data-view", "timeline");
    await page.mouse.move(1, 1);
    await expect.poll(() => shape(view)).toEqual(stock);
    expect(await misaligned(page)).toEqual([]);
    // An overdue circle has a mark in it, no figure, in its very middle, the
    // big one and the small; and no green is left in it.
    const late = page.locator(".ring.overdue");
    await expect(late).toHaveCount(name === "Graph kit" ? 3 : 0);
    for (const ring of await late.all()) {
      await expect(ring).toHaveAccessibleName("Overdue");
      await expect(ring).toHaveText("");
      await ring.scrollIntoViewIfNeeded();
      const [off, seen, circles, colours] = await ring.evaluate((r) => {
        const c = r.getBoundingClientRect(), i = r.querySelector(".icon")!.getBoundingClientRect(), m = getComputedStyle(r.querySelector("circle")!);
        const of = (v: string) => { const p = document.createElement("i"); p.style.color = v; r.append(p); const got = getComputedStyle(p).color; p.remove(); return got; };
        return [[i.left + i.right - c.left - c.right, i.top + i.bottom - c.top - c.bottom], !!document.elementFromPoint((c.left + c.right) / 2, (c.top + c.bottom) / 2)?.closest(".icon"), r.querySelectorAll("circle").length, [m.stroke === of("color-mix(in oklab, var(--danger) 55%, var(--surface))"), m.fill === of("var(--danger-soft)"), getComputedStyle(r.querySelector(".icon")!).color === of("var(--danger)")]] as const;
      });
      expect([off, seen, circles, colours]).toEqual([[0, 0], true, 1, [true, true, true]]); // seen: over the fill, not under it
    }
    // The icon of a kit with one limit, where two have circles, is as tall
    // as the two lines beside it.
    expect(await page.locator(".kit-limit").first().evaluate((l) => {
      const ring = l.querySelector(".ring");
      const icon = ring ? document.querySelector(".history .results-head h2 .icon")!.cloneNode(true) as Element : l.querySelector(".icon")!;
      ring?.replaceWith(icon);
      const got = [icon.getBoundingClientRect().height, l.querySelector("span:last-child")!.getBoundingClientRect().height];
      if (ring) icon.replaceWith(ring);
      return got;
    })).toEqual([40, 40]);
    // What acts on a card is never in its heading bar, which stays 45px.
    await expect(page.locator(".card-head :is(button, form, .btn, .segmented)")).toHaveCount(0);
    for (const h of await page.locator(".card-head").evaluateAll((hs) => hs.map((h) => h.getBoundingClientRect().height))) expect(h).toBe(45);
    const off = await page.locator(".schedule tbody tr").evaluateAll((rows) => rows.flatMap((row) => {
      const r = row.getBoundingClientRect(), line = parseFloat(getComputedStyle(row.children[0]).borderTopWidth);
      return [...row.children].map((cell) => {
        const seen = [...cell.querySelectorAll(".sr-only")].map((e) => [e, e.nextSibling, e.parentNode] as const);
        seen.forEach(([e]) => e.remove()); // only what is seen
        const range = document.createRange();
        range.selectNodeContents(cell);
        const c = range.getBoundingClientRect();
        seen.forEach(([e, next, parent]) => parent!.insertBefore(e, next));
        return Math.abs((c.top + c.bottom) / 2 - (r.top + line + r.bottom) / 2);
      });
    }));
    expect(off.length).toBeGreaterThan(0);
    expect(Math.max(...off), "how far a cell's content is off its row's middle").toBeLessThanOrEqual(1);
    // Its headers are the parts table's, and its rows light as every table's.
    expect(await head(".schedule")).toEqual(parts);
    const row = page.locator(".schedule tbody tr").first(), fill = () => row.evaluate((r) => [...r.children].map((c) => getComputedStyle(c).backgroundColor).join());
    const rest = await fill();
    await row.hover();
    await expect.poll(fill).not.toBe(rest);
    await page.goto("/services");
  }
  // A kit's row lights the same with a link and without one (a kit of another
  // vehicle than the one worked on), and its focus ring is inside the card.
  await page.locator("a.kit-row").first().evaluate((a) => { const div = document.createElement("div"); div.className = "kit-row"; div.append(...[...a.cloneNode(true).childNodes]); a.after(div); });
  for (const row of [page.locator("a.kit-row").first(), page.locator("div.kit-row").first()]) {
    await page.mouse.move(1, 1);
    const fill = () => row.evaluate((r) => getComputedStyle(r).backgroundColor), rest = await fill();
    await row.hover();
    await expect.poll(fill).not.toBe(rest);
  }
  await page.keyboard.press("Tab");
  await page.locator("a.kit-row").first().focus();
  expect(await page.locator("a.kit-row").first().evaluate((a) => getComputedStyle(a).outlineOffset)).toBe("-2px");
});

// The names are placed by their width, which changes when their font comes
// after the graph was laid out (a first visit).
test("the History graph's names keep their place when the font comes late", async ({ browser, baseURL, page }) => {
  await page.goto("/services");
  const kit = (await page.locator("a.kit-row").filter({ hasText: "Graph kit" }).first().getAttribute("href"))!;
  const context = await browser.newContext({ baseURL, viewport: page.viewportSize() });
  await context.addCookies([{ name: "history_view", value: "distance", url: baseURL! }]);
  const fresh = await context.newPage();
  let arrive = () => {};
  const held = new Promise<void>((done) => { arrive = done; });
  await fresh.route(/\.woff2/, async (route) => { await held; await route.continue(); });
  await fresh.goto(kit, { waitUntil: "domcontentloaded" });
  await expect(fresh.locator(".history")).toHaveClass(/\blaid\b/);
  arrive();
  const places = () => fresh.locator(".graph-name:visible").evaluateAll((ns) => ns.map((n) => Math.round(n.getBoundingClientRect().left)));
  await expect.poll(() => fresh.evaluate(() => document.fonts.status)).toBe("loaded");
  await fresh.waitForTimeout(100);
  const got = await places();
  expect(got.length).toBeGreaterThan(0);
  await fresh.locator(".history").getByRole("button", { name: "Distance" }).click(); // lays it out again
  expect(await places()).toEqual(got);
  await context.close();
});

// The marks of the view before stood past the timeline's foot as it was laid
// out, and the scrollbar they brought (which Playwright hides) took 10px of
// its width: a refresh moved the marks.
test("the History graph's marks are where a refresh puts them after its view changes", async ({ page, baseURL }) => {
  await page.goto("/services");
  const kit = (await page.locator("a.kit-row").filter({ hasText: "Graph kit" }).first().getAttribute("href"))!;
  const browser = await chromium.launch({ channel: "chromium", ignoreDefaultArgs: ["--hide-scrollbars"] });
  try {
    const wide = await browser.newPage({ baseURL, viewport: { width: 1360, height: 900 } });
    await wide.goto(kit);
    const graph = wide.locator(".history");
    const places = async () => {
      await expect(graph).toHaveClass(/\blaid\b/);
      await wide.evaluate(() => document.fonts.ready.then(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)))));
      return graph.locator(".graph-mark").evaluateAll((ms) => ms.map((m) => (m as HTMLElement).style.left));
    };
    for (const view of ["Distance", "Timeline"]) {
      const saved = wide.waitForResponse((r) => r.url().endsWith("/history-view"));
      await graph.getByRole("button", { name: view }).click();
      await saved;
      const switched = await places();
      await wide.reload();
      expect(await places(), view).toEqual(switched);
    }
  } finally {
    await browser.close();
  }
});

// On paper nothing scrolls: the whole graph and every column are on it, in
// the light colours, and the page is as it was afterwards.
test("a kit's page prints whole", async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: "theme", value: "dark", url: baseURL! }]);
  await page.goto("/services");
  const kits = await Promise.all(["Graph kit", "Oil Service"].map(async (name) => (await page.locator("a.kit-row").filter({ hasText: name }).first().getAttribute("href"))!));
  for (const kit of kits) for (const view of ["Timeline", "Distance"]) {
    await page.goto(kit);
    const graph = page.locator(".history");
    const drawn = await graph.count() > 0;
    if (drawn) await graph.getByRole("button", { name: view }).click();
    const place = () => page.evaluate(() => [...document.querySelectorAll<HTMLElement>(".graph-mark")].map((m) => m.style.left + " " + m.style.top).join() + document.querySelector(".graph-scroll")?.scrollLeft);
    const before = await place();
    const size = page.viewportSize()!;
    // A mark's card is open when Ctrl+P is pressed with the mouse on it.
    if (drawn) await page.locator(".graph-mark + .float").first().evaluate((f: HTMLElement) => f.showPopover());
    // As the browser does: laid out for the paper (A4 with its margins), told
    // so first.
    await page.evaluate(() => dispatchEvent(new Event("beforeprint")));
    await page.emulateMedia({ media: "print" });
    await page.setViewportSize({ width: 718, height: 1047 });
    const out = await page.evaluate(() => {
      const inside = (sel: string) => [...document.querySelectorAll(sel)].filter((e) => {
        const card = e.closest(".card")!.getBoundingClientRect(), b = e.getBoundingClientRect();
        return b.width === 0 || b.left < card.left - .5 || b.right > card.right + .5 || b.right > innerWidth;
      }).map((e) => e.textContent!.trim());
      const lines = document.querySelector(".graph-lines")?.getBoundingClientRect(), card = document.querySelector(".graph")?.closest(".card")!.getBoundingClientRect();
      return {
        marks: inside(".graph-mark .graph-dot"), names: inside(document.querySelector('[data-view="distance"]') ? ".graph-name" : ".graph-label"), cells: inside("table :is(th, td)"),
        fills: lines ? lines.width / card!.width : 1, light: getComputedStyle(document.documentElement).colorScheme, wide: document.documentElement.scrollWidth,
        clear: [...document.querySelectorAll(".graph-name")].filter((n) => getComputedStyle(n).printColorAdjust !== "exact").length,
        shown: [...document.querySelectorAll(".view-switch, .sidebar, .tabbar, .float")].filter((e) => e.getClientRects().length).length,
      };
    });
    expect({ ...out, fills: out.fills > .75 && out.fills <= 1 }, `${kit}, ${view}`).toEqual({ marks: [], names: [], cells: [], fills: true, light: "light", wide: 718, clear: 0, shown: 0 });
    await page.emulateMedia({ media: "screen" });
    await page.setViewportSize(size);
    await page.evaluate(() => dispatchEvent(new Event("afterprint")));
    await expect.poll(place, { message: "the marks after printing" }).toBe(before);
  }
  // One column only where a table needs the paper's width, and nothing after
  // the last card that could take one more sheet.
  await page.emulateMedia({ media: "print" });
  await page.setViewportSize({ width: 718, height: 1047 });
  const columns = () => page.locator(".split").first().evaluate((s) => getComputedStyle(s).gridTemplateColumns.split(" ").length);
  await page.goto(kits[1]);
  expect(await columns(), "a kit's page").toBe(1);
  // An item without a photo prints no empty box for one.
  await page.goto("/stock");
  await page.goto((await page.locator('a[href^="/items/"]:not([href="/items/new"])').first().getAttribute("href"))!);
  expect(await columns(), "an item's page").toBe(1);
  await expect(page.locator(".photo-card:not(:has(img))")).toBeHidden();
  await page.goto("/services");
  expect(await columns(), "Services").toBe(2);
  expect(await page.locator("a.kit-row").first().evaluate((r) => [getComputedStyle(r).breakInside, getComputedStyle(document.querySelector(".list > li.service")!).breakInside, getComputedStyle(document.querySelector(".main")!).paddingBottom])).toEqual(["avoid", "avoid", "0px"]);
  // A card with many rows goes on over the next sheet, each row whole; kept
  // whole, it left the first sheet nearly empty. A short one is whole.
  let longest = 0;
  for (const [path, card, row] of [["/services", ".card:has(.list > li)", ".list > li"], ["/stock", ".card:has(.item-list)", ".item-list > li"], ["/activity", ".card:has(table)", "tbody tr"]]) {
    await page.goto(path);
    const got = await page.locator(card).evaluateAll((cards, row) => cards.map((c) => ({
      // A visit's own services aren't the list's rows.
      rows: Math.max(...[...c.querySelectorAll(row)].map((r) => r.parentElement!.children.length)), card: getComputedStyle(c).breakInside, row: getComputedStyle(c.querySelector(row)!).breakInside,
    })), row);
    longest = Math.max(longest, ...got.map((c) => c.rows));
    for (const c of got) expect(c, path).toEqual({ rows: c.rows, card: c.rows >= 8 ? "auto" : "avoid", row: "avoid" });
  }
  expect(longest).toBeGreaterThanOrEqual(8);
  await page.goto(kits[1]);
  expect(await page.locator(".card:has(> .scroll-x > .schedule)").evaluate((c) => getComputedStyle(c).breakInside), "Schedule").toBe("avoid");
  await context.clearCookies({ name: "theme" });
});

test("a code has the size and weight of the text around it", async ({ page }) => {
  await page.goto("/garage/new");
  await field(page, "Name").fill("Code bike");
  await page.locator("#odometer").fill("100");
  await page.locator("label", { hasText: exact("New") }).click();
  await page.locator("#purchased_on").fill("2026-03-01");
  await page.locator("#plate").fill("B 100 ODO");
  await page.locator("#vin").fill("VBK00000WMWMWM000"); // the widest letters: a mono font doesn't care
  const type = (l: Locator) => l.evaluate((e) => { const s = getComputedStyle(e); return [s.fontSize, s.fontWeight]; });
  const mono = (l: Locator) => l.evaluate((e) => getComputedStyle(e).fontFamily.includes("monospace"));
  const name = await type(page.locator("#name"));
  for (const box of ["#plate", "#vin"]) {
    expect(await type(page.locator(box)), box).toEqual(name);
    expect(await mono(page.locator(box)), box).toBe(true);
  }
  await page.getByRole("button", { name: "Save vehicle" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Code bike");
  const facts = page.locator(".hero-foot dd");
  const plain = await type(facts.filter({ hasText: "1 Mar 2026" }));
  // A code's font stands higher in its line: on one baseline all the same.
  const baselines = await page.locator(".hero-foot").evaluate((foot) => [...foot.querySelectorAll(":scope > div")].map((pair) => [...pair.children].map((e) => {
    const probe = document.createElement("span");
    probe.style.cssText = "display: inline-block; width: 0; height: 0";
    e.append(probe);
    const y = probe.getBoundingClientRect().bottom;
    probe.remove();
    return y;
  })));
  expect(baselines).toHaveLength(3);
  for (const [label, value] of baselines) expect(value).toBeCloseTo(label, 1);
  for (const code of ["B 100 ODO", "VBK00000WMWMWM000"]) {
    const dd = facts.filter({ hasText: exact(code) });
    expect(await type(dd), code).toEqual(plain);
    expect(await mono(dd), code).toBe(true);
    // On one line, on a phone too.
    expect(await dd.evaluate((e) => { const r = document.createRange(); r.selectNodeContents(e); return r.getClientRects().length; }), code).toBe(1);
  }
  await (await headAction(page, "button", "Delete")).click();
  await expect(page.locator(".flash-success")).toContainText("Deleted");

  await page.goto("/items/new");
  expect(await type(page.locator('#sku-rows [name="sku_code"]').first())).toEqual(await type(page.locator('#sku-rows [name="sku_brand"]').first()));
  await page.goto("/stock");
  const sku = page.locator(".sku-link").first();
  expect(await type(sku)).toEqual(await type(sku.locator("xpath=..")));
  expect(await mono(sku)).toBe(true);
});

// Neither the green of a finished save nor an error's red.
test("a message that nothing was done is blue", async ({ page }) => {
  await page.goto("/trash");
  await page.request.post("/trash/999999/restore", { maxRedirects: 0 }); // as Undo pressed in an old tab
  await page.goto("/trash");
  const flash = page.locator(".flash");
  await expect(flash).toHaveText("That was restored or permanently deleted already");
  await expect(flash).toHaveClass("flash flash-info");
  await expect(flash.locator("use")).toHaveAttribute("href", "#i-info");
  const drawn = await flash.evaluate((f) => {
    const probe = document.body.appendChild(document.createElement("i"));
    probe.style.cssText = "color: var(--info); background: var(--info-soft)";
    const [want, got] = [probe, f].map((e) => { const s = getComputedStyle(e); return [s.color, s.backgroundColor]; });
    probe.remove();
    return { want, got, height: f.getBoundingClientRect().height };
  });
  expect(drawn.got).toEqual(drawn.want);
  expect(drawn.height).toBe(42);
});

// The boxes with suggestions are rebuilt as the page loads, which took the
// focus from the field to correct and gave it to the form's first.
test("Log service sent back starts at the field to correct", async ({ page }) => {
  await page.goto("/services/new");
  await pickVehicle(page, "KTM 1290");
  const title = field(page, "Work performed"), odometer = page.locator("#odometer");
  const reading = await lastReading(odometer);
  await title.fill("   ");
  await odometer.fill(reading);
  await page.getByRole("button", { name: "Save service" }).click();
  await expect(page.locator(".error-summary")).toBeVisible();
  await expect(title).toBeFocused();
  await expect(page.getByRole("listbox")).toHaveCount(0); // its suggestions wait for a key
  // A part's amount when that is what is wrong, not the part.
  await title.fill("Chain clean");
  const row = page.locator("#part-lines .part-line:not(.row-head)").first();
  await pickPart(row.locator("input[data-item-pick]"), "KTM Spark Plug");
  await row.locator("input[data-part-qty]").fill("lots");
  await page.getByRole("button", { name: "Save service" }).click();
  await expect(page.locator(".error-summary")).toBeVisible();
  const wrong = page.locator("#part-lines .part-line.has-error").first();
  await expect(wrong.locator("input[data-part-qty]")).toBeFocused();
  // And the part, when it isn't one in stock.
  await wrong.locator("input[data-item-pick]").fill("No such part");
  await page.getByRole("button", { name: "Save service" }).click();
  await expect(page.locator(".error-summary")).toBeVisible();
  await expect(page.locator("#part-lines .part-line.has-error input[data-item-pick]").first()).toBeFocused();
});

test("a long amount and a long vehicle name keep to their place", async ({ page }, testInfo) => {
  const size = page.viewportSize()!;
  for (const width of phone(testInfo) ? [size.width, 360] : [size.width, 1200, 900]) {
    await page.setViewportSize({ width, height: size.height });
    // Six digits with cents and a currency, in every tile.
    await page.goto("/");
    const tiles = await page.locator(".tiles").evaluate((t) => {
      t.querySelectorAll<HTMLElement>(".value.money").forEach((v) => { v.firstChild!.textContent = "888\u202f888.88"; v.style.setProperty("--n", "10"); });
      const main = document.querySelector(".main")!, right = main.getBoundingClientRect().right - parseFloat(getComputedStyle(main).paddingRight);
      return {
        money: t.querySelectorAll(".value.money").length, wide: document.documentElement.scrollWidth - innerWidth,
        out: [...t.querySelectorAll(".tile")].filter((e) => e.getBoundingClientRect().right > right + .5).length,
        cut: [...t.querySelectorAll(".value")].filter((v) => { const r = document.createRange(); r.selectNodeContents(v); return r.getBoundingClientRect().right > v.closest(".tile")!.getBoundingClientRect().right - 3; }).length,
      };
    });
    expect(tiles.money).toBeGreaterThan(0);
    expect({ ...tiles, money: 0 }, `the dashboard at ${width}px`).toEqual({ money: 0, wide: 0, out: 0, cut: 0 });
    // A stock row's amount pushes its name aside instead of running into it.
    await page.goto("/stock");
    const [gap, wide, usual] = await page.locator(".item-row").first().evaluate((row) => {
      const qty = row.querySelector(".qty")!, main = row.querySelector(".item-main")!, starts = () => main.getBoundingClientRect().left - row.getBoundingClientRect().left;
      const was = qty.textContent;
      qty.textContent = "1 pc";
      const usual = starts();
      qty.textContent = "250\u202f000 pcs";
      const r = document.createRange();
      r.selectNodeContents(qty);
      const gap = main.getBoundingClientRect().left - r.getBoundingClientRect().right, wide = row.scrollWidth - row.clientWidth;
      qty.textContent = was;
      return [gap, wide, usual];
    });
    const narrow = await page.locator(".item-row").first().evaluate((r) => r.clientWidth < 540);
    expect(gap, `a stock row at ${width}px`).toBeGreaterThanOrEqual(narrow ? 10 : 14);
    expect(wide).toBe(0);
    expect(usual).toBe(narrow ? 14 + 60 + 10 : 16 + 80 + 14); // every other name starts where it did
  }
  await page.setViewportSize(size);
  // Three lines of a name in the sidebar (the phone's More), each from the left.
  if (phone(testInfo)) await page.locator(".tabbar").getByRole("button", { name: "More" }).click();
  const chip = page.locator(".sidebar .work-on .chip").first();
  const lefts = await chip.evaluate((c) => {
    const name = [...c.childNodes].reverse().find((n) => n.textContent!.trim())!;
    name.textContent = "Grandfather's touring motorcycle with the long name that nobody ever says in full anywhere";
    const r = document.createRange();
    r.selectNodeContents(name);
    return [...r.getClientRects()].map((l) => Math.round(l.left));
  });
  expect(lefts.length).toBeGreaterThan(1);
  expect(new Set(lefts).size, `the lines start at ${lefts}`).toBe(1);
});

test("what scrolls sideways fades at an edge only while there is more past it", async ({ page }, testInfo) => {
  await page.goto("/services");
  const kit = (await page.locator("a.kit-row").filter({ hasText: "Graph kit" }).first().getAttribute("href"))!;
  const size = page.viewportSize()!;
  for (const [url, which] of [[kit, ".graph-scroll"], [await priced(page), ".graph-scroll"], ["/activity", ".scroll-x:has(> .changes)"]] as const) {
    await page.goto(url);
    const box = page.locator(which);
    // How far its start and its end fade, and what is on the card's edge.
    const fade = () => box.evaluate((s) => [s.scrollWidth > s.clientWidth, ...["--fade-start", "--fade-end"].map((f) => Math.round(parseFloat(getComputedStyle(s).getPropertyValue(f))))]);
    const to = (x: number) => box.evaluate((s, x) => { s.scrollLeft = x < 0 ? s.scrollWidth : x; }, x);
    if (!phone(testInfo)) await page.setViewportSize({ width: 380, height: size.height });
    // Again until it stays: made narrower, a graph goes to its end first.
    await expect.poll(async () => { await to(0); return fade(); }, { message: `${url} at its start` }).toEqual([true, 0, 36]);
    await to(60);
    await expect.poll(fade, { message: `${url} on its way` }).toEqual([true, 36, expect.any(Number)]);
    await to(-1);
    await expect.poll(fade, { message: `${url} at its end` }).toEqual([true, 36, 0]);
    // Its bar is never faded, and is on the card's edge.
    expect(await box.evaluate((s) => {
      const card = s.closest(".card")!.getBoundingClientRect(), next = s.nextElementSibling?.getBoundingClientRect();
      return Math.round((next?.top ?? card.bottom) - s.getBoundingClientRect().bottom);
    }), url).toBe(0);
    if (phone(testInfo)) continue;
    await page.setViewportSize({ width: 1360, height: size.height });
    await expect.poll(async () => (await fade()).slice(1), { message: `${url} once all of it fits` }).toEqual([0, 0]);
    await page.setViewportSize(size);
  }
  // By distance the readings stay in view, over what goes under them.
  if (!phone(testInfo)) return;
  await page.goto(kit);
  const saved = page.waitForResponse((r) => r.url().endsWith("/history-view"));
  await page.locator(".history").getByRole("button", { name: "Distance" }).click();
  await saved;
  const axis = () => page.locator(".graph-axis").evaluate((a) => Math.round(a.getBoundingClientRect().left - a.closest(".card")!.getBoundingClientRect().left));
  await page.locator(".graph-scroll").evaluate((s) => { s.scrollLeft = 0; });
  const at = await axis();
  await page.locator(".graph-scroll").evaluate((s) => { s.scrollLeft = 200; });
  expect(await axis()).toBe(at);
  const back = page.waitForResponse((r) => r.url().endsWith("/history-view"));
  await page.locator(".history").getByRole("button", { name: "Timeline" }).click();
  await back;
});

// The spare width of a wide card is shared out between a table's columns:
// left to one of them, the others huddle at the far right (design.md,
// Tables). A new table is checked too: every one these pages have.
test("a table's columns stand 20px apart, a wide card's spare width shared between them", async ({ page }, testInfo) => {
  await page.goto("/services");
  const kit = (await page.locator("a.kit-row").filter({ hasText: "Oil Service" }).first().getAttribute("href"))!;
  const service = (await page.locator('.list a.title[href^="/services/"]').first().getAttribute("href"))!;
  await page.goto("/stock");
  const item = (await page.locator('a[href^="/items/"]:not([href="/items/new"])').first().getAttribute("href"))!;
  const withCode = (await page.locator("li, tr, article").filter({ has: page.locator(".sku-link") }).locator('a[href^="/items/"]').first().getAttribute("href"))!;
  await page.goto("/garage");
  const bike = (await page.locator("a.vehicle-card").filter({ has: page.locator(".name", { hasText: exact("KTM 390") }) }).getAttribute("href"))!;
  let checked = 0;
  for (const url of [kit, service, item, withCode, "/activity", bike, "/garage"]) {
    await page.goto(url);
    const got = await page.locator(".card table.table").evaluateAll((all) => all.map((t) => {
      const table = t as HTMLTableElement, heads = [...table.tHead!.rows[0].cells];
      const between = [...new Set(heads.slice(1).map((h, i) => parseFloat(getComputedStyle(heads[i]).paddingRight) + parseFloat(getComputedStyle(h).paddingLeft)))];
      // How much each place a column starts moved, of 200px more: in equal
      // steps, the last one (all of it) at the card's edge.
      const starts = () => heads.map((h) => h.getBoundingClientRect().left - table.getBoundingClientRect().left);
      const ends = () => heads.map((h) => h.getBoundingClientRect().right - table.getBoundingClientRect().left);
      table.style.width = "1800px"; // room for every name on one line
      const [a, b] = [starts(), ends()];
      table.style.width = "2000px";
      const moved = starts().map((x, i) => x - a[i]), steps = moved.slice(1).map((m, i) => m - moved[i]);
      const last = ends()[heads.length - 1] - b[heads.length - 1];
      table.style.width = "";
      return { name: table.className, between, last: Math.round(last), widest: Math.max(...steps, last - moved[heads.length - 1]) };
    }));
    checked += got.length;
    for (const t of got) {
      expect(t.between, `${url}: ${t.name}`).toEqual([phone(testInfo) && t.name.includes("kit-lines") ? 10 : 20]);
      expect(t.last, `${url}: ${t.name}`).toBe(200);
      // SKUs have two places between three columns. A kit's parts go by the
      // card's width, below.
      if (!t.name.includes("kit-lines")) expect(t.widest, `${url}: ${t.name}: one column took it`).toBeLessThanOrEqual(110);
    }
  }
  expect(checked).toBeGreaterThanOrEqual(7);
  // A vehicle's Spending stands beside its History, or under it on a phone,
  // and never needs to scroll.
  await page.goto(bike);
  const [history, spending] = [(await page.locator(".split > .history").boundingBox())!, (await page.locator(".split > #spending").boundingBox())!];
  expect(phone(testInfo) ? [spending.x, spending.y] : [spending.y, spending.x]).toEqual(phone(testInfo) ? [history.x, history.y + history.height + 12] : [history.y, history.x + history.width + 12]);
  expect(await page.locator(".scroll-x:has(> .spending)").evaluate((e) => e.scrollWidth - e.clientWidth)).toBe(0);
  // No table is in smaller text than the one beside it, however narrow its
  // card, nor a note than its row: an item's Activity and SKUs.
  await page.goto("/stock");
  const coded = (await page.locator("li, tr, article").filter({ has: page.locator(".sku-link") }).locator('a[href^="/items/"]').first().getAttribute("href"))!;
  await page.goto(coded);
  // An item's quantity and its button share a line, at the card's edges.
  expect(await page.locator(".card-body > .flex.between").first().evaluate((r) => {
    const body = r.parentElement!, s = getComputedStyle(r), left = body.getBoundingClientRect().left + parseFloat(getComputedStyle(body).paddingLeft);
    return [s.display, s.justifyContent, r.firstElementChild!.getBoundingClientRect().left - left];
  })).toEqual(["flex", "space-between", 0]);
  const size = page.viewportSize()!;
  for (const width of phone(testInfo) ? [size.width, 360] : [size.width, 1260, 1100, 960]) {
    await page.setViewportSize({ width, height: size.height });
    const sizes = await page.locator(".card table.table").evaluateAll((all) => all.map((t) => [...new Set([t, ...t.querySelectorAll("td, td .small")].map((c) => getComputedStyle(c).fontSize))].join()));
    expect(sizes, `${coded} at ${width}px`).toEqual([width < 412 ? "12px" : "13.44px", width < 412 ? "12px" : "13.44px"]);
    // A part number with hyphens stays on one line while there is room
    // beside it; one longer than the card wraps in it.
    const [lines, over] = await page.locator("table.skus").evaluate((table) => {
      const code = table.querySelector<HTMLElement>(".sku-link")!, type = code.closest("tr")!.cells[1], was = type.textContent;
      const say = (s: string) => { code.textContent = s; code.style.setProperty("--n", String(s.length)); };
      // The type beside it wraps first, whatever its brand.
      type.textContent = "Manufacturer · Hiflofiltro Premium Racing";
      say("77038005044-90132015");
      const words = document.createRange();
      words.selectNodeContents(code);
      const lines = words.getClientRects().length;
      type.textContent = was;
      say("X".repeat(60));
      return [lines, table.scrollWidth - table.clientWidth];
    });
    if (width === size.width) expect(lines, `${coded}'s part number at ${width}px`).toBe(1);
    expect(over, `${coded}'s long part number at ${width}px`).toBe(0);
  }
  await page.setViewportSize(size);
  // A kit's three figures take what they need on a narrow card and are
  // spread evenly over a wide one, never huddled at its far right.
  await page.goto(kit);
  for (const width of phone(testInfo) ? [size.width] : [2560, 1920, 1100]) {
    await page.setViewportSize({ width, height: size.height });
    const [card, ...cols] = await page.locator(".kit-lines").first().evaluate((t: HTMLTableElement) => [t, ...t.tHead!.rows[0].cells].map((e) => e.getBoundingClientRect().width));
    const [name, need, have, missing] = cols;
    if (width >= 1920) {
      expect([have, missing], `${width}px`).toEqual([need, need]);
      expect(need, `${width}px`).toBeGreaterThan(card * 0.15);
      expect(name, `${width}px`).toBeGreaterThan(need);
    } else expect(Math.max(need, have, missing), `${width}px`).toBeLessThan(110);
  }
  await page.setViewportSize(size);
  // The parts' bars fill their column, whatever the names over them.
  for (const [bar, room] of await page.locator("meter.meter").evaluateAll((all) => all.map((m) => { const td = m.closest("td")!, s = getComputedStyle(td); return [m.getBoundingClientRect().width, td.getBoundingClientRect().width - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight)]; }))) expect(bar).toBeCloseTo(room, 1);
  if (!phone(testInfo)) return;
  for (const width of [412, 360]) {
    await page.setViewportSize({ width, height: 800 });
    expect(await page.locator(".scroll-x:has(> table)").first().evaluate((w) => w.scrollWidth - w.clientWidth), `${width}px`).toBe(0);
  }
});

test("one green, one amber and one blue, wherever a state shows", async ({ page }) => {
  await page.goto("/services");
  for (const theme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme: theme });
    const of = await page.evaluate(() => {
      const colour = (html: string, css = "color") => {
        const box = document.createElement("div");
        box.innerHTML = html;
        document.querySelector("main")!.append(box);
        const c = getComputedStyle(box.querySelector("[data-it]")!).getPropertyValue(css);
        box.remove();
        return c;
      };
      const probe = (v: string) => colour(`<i data-it style="color: var(${v})">x</i>`);
      const ring = (c: string) => colour(`<svg class="ring"><circle class="${c}" data-it /></svg>`, "stroke");
      const line = (c: string) => colour(`<svg class="graph-lines"><path class="${c}" data-it /></svg>`, "stroke");
      const badge = (c: string) => colour(`<span class="badge ${c}" data-it>x</span>`);
      return {
        ok: [probe("--ok"), ring("ring-fill"), line("ok"), badge("badge-ok")], warn: [probe("--warn"), ring("ring-fill soon"), line("soon"), badge("badge-warn")],
        info: [probe("--info"), badge("badge-info")],
      };
    });
    for (const [name, all] of Object.entries(of)) expect(new Set(all).size, `${theme} ${name}: ${all.join(" ")}`).toBe(1);
  }
});

test("a legend's ? stands beside its words, a refused setting is red, and a phone's Settings has no empty row", async ({ page }, testInfo) => {
  for (const url of ["/garage/new", "/settings"]) {
    await page.goto(url);
    const off = await page.locator("main legend:has(.tip)").evaluateAll((all) => all.filter((l) => l.getClientRects().length).map((l) => {
      const words = document.createRange(), tip = l.querySelector(".tip")!.getBoundingClientRect();
      words.selectNodeContents(l.firstChild!);
      const w = words.getBoundingClientRect();
      return Math.abs(w.top + w.height / 2 - tip.top - tip.height / 2);
    }));
    for (const o of off) expect(o, url).toBeLessThanOrEqual(1);
  }
  const head = page.locator(".page-head .actions");
  await expect(head).toBeHidden(); // at the defaults there is nothing to press
  const box = page.locator("#expiring_days");
  await box.fill("99999");
  await page.getByRole("button", { name: "Save settings" }).first().click();
  await expect(page.locator(".field.has-error:has(#expiring_days)")).toHaveClass(/changed/);
  const [border, background] = await box.evaluate((b) => [getComputedStyle(b).borderTopColor, getComputedStyle(b).backgroundColor]);
  const probe = (v: string) => page.evaluate((v) => { const i = document.createElement("i"); i.style.color = `var(${v})`; document.body.append(i); const c = getComputedStyle(i).color; i.remove(); return c; }, v);
  expect(border).toBe(await probe("--danger"));
  expect(background).not.toBe(await probe("--accent-soft"));
  if (phone(testInfo)) await expect(page.locator("h1")).toBeVisible();
});

test("a printout has no buttons, filters or forms", async ({ page }) => {
  await page.goto("/services");
  const kit = (await page.locator("a.kit-row").first().getAttribute("href"))!;
  const service = (await page.locator('.list a.title[href^="/services/"]').first().getAttribute("href"))!;
  await page.goto("/garage");
  const vehicle = (await page.locator("a.vehicle-card").first().getAttribute("href"))!;
  await page.goto("/stock");
  const item = (await page.locator('a[href^="/items/"]:not([href="/items/new"])').first().getAttribute("href"))!;
  const prices = await priced(page);
  await page.emulateMedia({ media: "print" });
  for (const url of ["/", "/stock", "/shopping", "/activity", "/services", "/garage", "/trash", kit, service, vehicle, item, prices]) {
    await page.goto(url);
    const got = await page.evaluate(() => {
      // A graph's marks and a vehicle's dial are buttons that show what they
      // say: on paper, only that.
      const shown = (sel: string) => [...document.querySelectorAll(sel)].filter((e) => e.getClientRects().length).map((e) => e.className + " " + e.textContent!.trim().slice(0, 30));
      return { controls: shown("main :is(button, .btn, .icon-btn, .tabs, .pager, .chip-toggle, .filters, select, textarea):not(.graph-mark, .graph-mark *, .dial-open)"), empty: [...document.querySelectorAll("main .card")].filter((c) => c.getClientRects().length && !(c as HTMLElement).innerText.trim() && !c.querySelector("img, svg")).length, rows: document.querySelector<HTMLElement>("main")!.innerText.length };
    });
    expect({ ...got, rows: got.rows > 20 }, url).toEqual({ controls: [], empty: 0, rows: true });
    // A chip's dot is on the paper, or its place is empty.
    expect(await page.locator("main .chip .dot").evaluateAll((all) => all.filter((d) => getComputedStyle(d).printColorAdjust !== "exact").length), url).toBe(0);
    // A column starts at its top, also where the photo's empty card is gone.
    expect(await page.locator(".split > .stack").evaluateAll((all) => all.map((col) => [...col.children].find((c) => c.getClientRects().length)!.getBoundingClientRect().top - col.getBoundingClientRect().top).filter((gap) => gap !== 0)), url).toEqual([]);
  }
  // The grey of a part's bar is on the paper too, or one with none in
  // stock has no bar; and a form starts on the first sheet, each field
  // whole.
  await page.goto(kit);
  expect(await page.locator(".meter").evaluateAll((all) => all.filter((m) => getComputedStyle(m).printColorAdjust !== "exact").length)).toBe(0);
  for (const url of ["/settings", "/items/new", kit + "/edit"]) {
    await page.goto(url);
    expect(await page.evaluate(() => {
      const inside = (sel: string) => [...document.querySelectorAll(sel)].map((e) => getComputedStyle(e).breakInside);
      return [...new Set(inside(".page-form")), ...new Set(inside(".page-form :is(.field, .row-line)"))];
    }), url).toEqual(["auto", "avoid"]);
  }
  // An item's part numbers are whole without an Activity table to make the
  // page one column.
  await page.emulateMedia({ media: "screen" });
  await page.goto("/stock");
  const coded = (await page.locator("li, tr, article").filter({ has: page.locator(".sku-link") }).locator('a[href^="/items/"]').first().getAttribute("href"))!;
  await page.goto(coded);
  await page.locator(".scroll-x").evaluateAll((all) => all.forEach((e) => e.remove()));
  await page.emulateMedia({ media: "print" });
  await page.setViewportSize({ width: 718, height: 1047 });
  expect(await page.locator(".split").first().evaluate((s) => getComputedStyle(s).gridTemplateColumns.split(" ").length)).toBe(1);
});

test("a vehicle's card is 400px or wider, but for one a row", async ({ page }, testInfo) => {
  const size = page.viewportSize()!;
  await page.goto("/garage");
  for (const width of phone(testInfo) ? [size.width, 360] : [size.width, 1360, 1180, 1090, 1024, 820]) {
    await page.setViewportSize({ width, height: size.height });
    const rows = await page.locator(".vehicle-card").evaluateAll((all) => {
      const row = getComputedStyle(all[0].parentElement!).gridTemplateColumns.split(" ").map(parseFloat);
      return { row, room: all[0].parentElement!.clientWidth, over: document.documentElement.scrollWidth - document.documentElement.clientWidth };
    });
    if (rows.row.length > 1) expect(Math.min(...rows.row), `${width}px`).toBeGreaterThanOrEqual(400);
    else expect(rows.row[0], `${width}px: one a row fills it`).toBe(rows.room);
    // As many as fit.
    expect(rows.room, `${width}px`).toBeLessThan((rows.row.length + 1) * 400 + rows.row.length * 30);
    expect(rows.over, `${width}px`).toBe(0);
  }
  if (!phone(testInfo)) {
    await page.setViewportSize({ width: 1360, height: 900 });
    expect(await page.locator(".vehicle-card").first().evaluate((c) => getComputedStyle(c.parentElement!).gridTemplateColumns.split(" ").length), "two a row on a laptop").toBe(2);
  }
});

test("a kit's notes are beside what is next, or under it, and the app has one red", async ({ page }, testInfo) => {
  const long = "Drain it warm, then let it drip for ten minutes.\n\nDrain plug 20 Nm, a new seal each time. " + "Fill in two goes and check the glass between them. ".repeat(14) + "https://example.com/" + "manual".repeat(20);
  await page.goto("/garage");
  const vehicle = (await page.locator("a.vehicle-card").first().getAttribute("href"))!.match(/\d+/)![0];
  await page.goto(`/kits/new?vehicle=${vehicle}`);
  await page.getByLabel("Name", { exact: true }).fill("Notes kit");
  await page.locator("#notes").fill(long);
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page.locator(".flash-success")).toBeVisible();
  const kit = page.url(), size = page.viewportSize()!;
  await page.goto(kit); // without the message, still sliding in
  await expect(page.locator(".notes")).toHaveCount(1);
  for (const width of phone(testInfo) ? [size.width, 360] : [size.width, 1360, 1180, 1100, 820]) {
    await page.setViewportSize({ width, height: size.height });
    const got = await page.locator(".kit-hero").evaluate((hero) => {
      const box = (s: string) => hero.querySelector(s)!.getBoundingClientRect();
      const ring = box(".ring-lg"), text = box(".kit-hero-text"), notes = hero.querySelector(".kit-hero-notes")!, n = notes.getBoundingClientRect(), css = getComputedStyle(notes), h = hero.getBoundingClientRect();
      return {
        main: document.querySelector(".main")!.clientWidth, beside: n.left >= text.right, top: Math.round(ring.top - h.top), under: n.top >= Math.max(ring.bottom, text.bottom),
        line: n.width - parseFloat(css.paddingLeft), inside: n.right <= h.right && n.bottom <= h.bottom && notes.scrollWidth <= notes.clientWidth,
        text: text.width, over: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      };
    });
    expect(got.beside, `${width}px`).toBe(got.main >= 1100);
    expect(got.under, `${width}px`).toBe(got.main < 1100);
    if (got.beside) expect(got.line, `${width}px`).toBeLessThanOrEqual(720);
    expect(got.top, `${width}px: the circle at the top`).toBeLessThanOrEqual(24);
    expect([got.inside, got.over], `${width}px`).toEqual([true, 0]);
    expect(got.text, `${width}px`).toBeGreaterThan(200);
    expect([...(await offGrid(page)), ...(await misaligned(page))], `${width}px`).toEqual([]);
  }
  await page.setViewportSize(size);

  // What is overdue, missing or out of stock is one red, as an error is.
  const reds = await page.evaluate(() => {
    const colour = (html: string, css = "color") => {
      const box = document.createElement("div");
      box.innerHTML = html;
      document.querySelector("main")!.append(box);
      const c = getComputedStyle(box.querySelector("[data-red]")!).getPropertyValue(css);
      box.remove();
      return c;
    };
    return [
      colour('<p class="field-error" data-red>x</p>'), colour('<span class="badge badge-danger" data-red>x</span>'),
      colour('<p class="kit-next overdue" data-red>x</p>'), colour('<p class="kit-hero-next overdue" data-red>x</p>'),
      colour('<span class="kit-missing pressing" data-red>x</span>'), colour('<span class="kit-state missing" data-red>x</span>'),
      colour('<span class="ring overdue"><svg class="icon" data-red></svg></span>'), colour('<div class="kit-limit"><span class="overdue" data-red>x</span></div>'),
      colour('<svg class="graph-lines"><path class="overdue" data-red /></svg>', "stroke"),
      colour('<section class="vehicle-top"><span class="hero-state overdue" data-red>x</span></section>'), colour('<div class="dial"><b class="dial-used overdue" data-red>x</b></div>'),
    ];
  });
  expect(new Set(reds).size, reds.join(" ")).toBe(1);
  // In a list, a kit's line is amber once due soon; on track it is as quiet
  // as what it is missing, under a name in full.
  const [name, soon, amber, ...quiet] = await page.evaluate(() => {
    const row = document.createElement("div");
    row.className = "kit-row";
    row.innerHTML = '<span class="title">x</span><span class="kit-next soon">x</span><span class="badge badge-warn">x</span>' +
      '<span class="kit-next ok">x</span><span class="meta"><span class="kit-missing">x</span></span><span class="muted">x</span>';
    document.querySelector("main")!.append(row);
    const got = [...row.querySelectorAll("span:not(.meta)")].map((e) => getComputedStyle(e).color);
    row.remove();
    return [...got, getComputedStyle(document.body).color];
  });
  expect(soon).toBe(amber);
  expect(name).toBe(quiet.pop());
  expect(new Set(quiet).size, quiet.join(" ")).toBe(1);
  expect(quiet[0]).not.toBe(name);

  await page.goto(kit);
  await (await headAction(page, "button", "Delete")).click();
  await expect(page.locator(".flash-success")).toBeVisible();
});

test("Log service says which of the kit's archived parts it leaves out, for the schedule picked", async ({ page }) => {
  await page.goto("/garage");
  const vehicle = (await page.locator("a.vehicle-card").filter({ hasText: "KTM 1290" }).first().getAttribute("href"))!.match(/\d+/)![0];
  for (const name of ["Cable tie", "Hose clip"]) await addItem(page, { name, qty: "4", vehicles: ["KTM 1290"] });
  await page.goto(`/kits/new?vehicle=${vehicle}`);
  await page.getByLabel("Name", { exact: true }).fill("Hoses");
  await showBetween(page);
  await pickPart(page.locator('input[name="line_item_text"]').first(), "Cable tie");
  await page.locator('input[name="line_qty"]').first().fill("1");
  await pickPart(page.locator('input[name="halfway_line_item_text"]').first(), "Hose clip");
  await page.locator('input[name="halfway_line_qty"]').first().fill("1");
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page.locator(".flash-success")).toBeVisible();
  const kit = page.url();
  for (const name of ["Cable tie", "Hose clip"]) {
    await page.goto(kit);
    await page.locator(".kit-lines").getByRole("link", { name }).first().click();
    await (await headAction(page, "button", "Archive")).click();
    await expect(page.locator(".flash-success")).toContainText("Archived");
  }

  await page.goto(kit);
  await (await headAction(page, "link", "Log service")).click();
  const notes = page.locator(".flash").locator("visible=true");
  const pick = (tier: string) => page.locator("label").filter({ has: page.locator(`input[name="kit_tier"][value="${tier}"]`) }).click();
  await pick("full");
  await expect(notes).toHaveText(["Cable tie is archived, so it isn't filled in from the kit."]);
  await pick("halfway");
  await expect(notes).toHaveText(["Hose clip is archived, so it isn't filled in from the kit."]);
  // A previous owner's service takes nothing from the kit.
  const on = page.locator('input[name="performed_on"]'), today = await on.inputValue();
  await on.fill("2024-01-10");
  await expect(notes).toHaveCount(0);
  await on.fill(today);
  await expect(notes).toHaveText(["Hose clip is archived, so it isn't filled in from the kit."]);

  await page.goto(kit);
  await (await headAction(page, "button", "Delete")).click();
  await expect(page.locator(".flash-success")).toBeVisible();
});

// An item's Prices card (app.js layPrices, layShops), as wide as it can be
// and as narrow: no dot or price over another, the days and the prices in
// order, the scale and the newest purchase in view, and one price in one
// place in every shop's row.
test("an item's prices never touch, at any width", async ({ page }, testInfo) => {
  const url = await priced(page), size = page.viewportSize()!;
  await page.goto(url);
  const card = page.locator(".prices");
  const look = () => card.evaluate((card) => {
    const mid = (e: Element) => { const b = e.getBoundingClientRect(); return { x: b.x + b.width / 2, y: b.y + b.height / 2, r: b.width / 2 }; };
    const shown = (sel: string) => [...card.querySelectorAll<HTMLElement>(sel)].filter((e) => e.getClientRects().length);
    const dots = shown(".graph-plot .price-dot").map((e) => ({ ...mid(e), cents: +e.dataset.cents!, keep: e.classList.contains("keep"), named: shown(".graph-name").some((n) => e.contains(n)) }));
    const names = shown(".graph-name").map((e) => e.getBoundingClientRect());
    const rows = shown(".price-track").map((t) => [...t.querySelectorAll<HTMLElement>(".price-dot:not([hidden])")].map((e) => ({ ...mid(e), cents: +e.dataset.cents! })));
    const all = rows.flat(), bars = shown(".price-track > i").map((e) => e.getBoundingClientRect());
    const box = card.querySelector(".card")!.getBoundingClientRect(), axis = shown(".graph-axis")[0]?.getBoundingClientRect();
    const near = (l: { x: number; cents: number }[]) => l.slice(1).filter((d, i) => d.cents !== l[i].cents).map((d, i) => d.x - l[i].x);
    return {
      apart: dots.length ? Math.min(...dots.slice(1).map((d, i) => d.x - dots[i].x)) : 99,
      climbs: dots.every((a) => dots.every((b) => a.cents <= b.cents || a.y <= b.y)),
      kept: dots.every((d) => !d.keep || d.named),
      meet: names.filter((a, i) => names.some((b, j) => i < j && a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom)).length,
      axis: axis ? axis.left - box.left : 0,
      last: dots.length ? dots.at(-1)!.x < box.right && dots.at(-1)!.x > box.left + 66 : true,
      rows: Math.min(99, ...rows.flatMap(near)),
      ordered: all.every((a) => all.every((b) => a.cents < b.cents ? a.x <= b.x : a.cents > b.cents || Math.abs(a.x - b.x) < .1)),
      inside: rows.every((row, i) => row.every((d) => d.x - d.r >= shownTrack(i).left && d.x + d.r <= shownTrack(i).right)),
      bars: rows.every((row, i) => Math.abs(bars[i].left - row[0].x) < .6 && Math.abs(bars[i].right - row.at(-1)!.x) < .6),
      whole: [...dots, ...all].every((d) => Number.isInteger(+(d.x * 2).toFixed(2))),
      sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth,
    };
    function shownTrack(i: number) { return shown(".price-track")[i].getBoundingClientRect(); }
  });
  const good = { climbs: true, kept: true, meet: 0, axis: 0, last: true, ordered: true, inside: true, bars: true, whole: true, sideways: 0 };
  // On a phone only its own width: its emulation scales a wider window.
  for (const width of phone(testInfo) ? [size.width] : [size.width, 1100, 760, 380]) {
    await page.setViewportSize({ width, height: size.height });
    for (const view of ["Timeline", "Shops"]) {
      await card.getByRole("button", { name: view }).click();
      await expect(async () => {
        const { apart, rows, ...got } = await look();
        expect(got).toEqual(good);
        expect(apart).toBeGreaterThanOrEqual(36);
        expect(rows).toBeGreaterThanOrEqual(20);
      }, `${view} at ${width}px`).toPass({ timeout: 5_000 });
    }
  }
  await page.setViewportSize(size);

  // The choice is this device's: kept over a reload, and on a page Back
  // brings from before it was made.
  const choose = async (view: string) => {
    const saved = page.waitForResponse((r) => r.url().endsWith("/prices-view"));
    await card.getByRole("button", { name: view }).click();
    await saved;
  };
  await choose("Timeline");
  await page.goto("/stock");
  await page.goto(url);
  await expect(card).toHaveAttribute("data-view", "timeline");
  await choose("Shops");
  await page.reload();
  await expect(card).toHaveAttribute("data-view", "shops");
  await expect(card.locator(".graph")).toBeHidden();
  await expect(card.locator(".price-shop strong")).toHaveText(["FC-Moto", "Louis", "Moto24"]);
  await page.goBack();
  await page.goForward();
  await expect(card).toHaveAttribute("data-view", "shops");

  // A dot's card says the rest: with the pointer or a tap, and from the
  // keyboard, in both views.
  const says = async (dot: Locator) => {
    const id = await dot.getAttribute("popovertarget");
    return page.locator(`[id="${id}"]`);
  };
  for (const view of ["Shops", "Timeline"]) {
    if (view === "Timeline") await choose(view);
    const dot = card.locator(view === "Shops" ? ".price-track .price-dot:visible" : ".graph-plot .price-dot").last();
    const float = await says(dot);
    if (phone(testInfo)) await dot.tap(); else await dot.hover();
    await expect(float).toBeVisible();
    await expect(float).toHaveText(/3\.05 EUR \/ piece\s*17 Oct 2026\s*1 pcs from Moto24 for 3\.05 EUR/);
    await page.keyboard.press("Escape");
    await page.mouse.move(1, 1);
    await expect(float).toBeHidden();
    await card.getByRole("button", { name: "Shops" }).focus();
    await page.keyboard.press("Tab");
    await expect(card.locator(".price-dot:focus")).toHaveCount(1);
    await expect(await says(card.locator(".price-dot:focus"))).toBeVisible();
    await page.keyboard.press("Escape");
  }
});

// The awkward ones: a year whose first purchase is right after another
// year's, a price paid again at one shop, one shop with more than fit beside
// one with few, a long name, prices in the millions; and a tap on a dot
// another one's card covers.
test("an item's awkward prices keep to their place", async ({ page }, testInfo) => {
  const add = async (name: string, all: [string, string, string][]) => {
    await addItem(page, { name, qty: "0", vehicles: [] });
    await page.goto("/stock?q=" + encodeURIComponent(name));
    await row(page, name).getByRole("link").first().click();
    const form = page.locator("#panel-bought"), action = (await form.getAttribute("action"))!;
    for (const [occurred_on, total_price, supplier] of all) { // quicker than the page's form, of which others here are the test
      const form_key = await page.evaluate(() => [...crypto.getRandomValues(new Uint8Array(16))].map((b) => b.toString(16).padStart(2, "0")).join(""));
      const sent = await page.request.post(action, { form: { form_key, kind: "bought", amount: "1", occurred_on, total_price, supplier } });
      expect(sent.ok()).toBe(true);
    }
    await page.reload();
  };
  const card = page.locator(".prices"), view = (name: string) => card.getByRole("button", { name }).click();
  // Nothing of the figures over the next one, or off the card.
  const figures = () => card.evaluate((c) => {
    const text = [...c.querySelectorAll(".price-figures dd > *")].map((e) => { const r = document.createRange(); r.selectNodeContents(e); return r.getBoundingClientRect(); });
    const box = c.querySelector(".card")!.getBoundingClientRect();
    return text.filter((a, i) => a.right > box.right || text.some((b, j) => i < j && a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 3 && b.top < a.bottom - 3)).length;
  });

  await add("Shim", [["2020-01-10", "10", "Motorradersatzteile24.com"], ["2025-12-20", "11", "Louis"], ["2026-01-05", "11", "Louis"], ["2026-02-01", "12", "Moto24"], ["2026-03-01", "11", "Louis"]]);
  await view("Timeline");
  await expect(card.locator(".graph-date")).toHaveText(["2020", "2025", "2026"]);
  expect(await figures()).toBe(0);
  await view("Shops");
  const louis = card.locator(".price-shops > li").filter({ hasText: "Louis" });
  await expect(louis.locator(".price-shop span")).toHaveText("3 purchases");
  await expect(louis.locator(".price-dot")).toHaveCount(1);
  // Rows are nearer than a card is high: the dot under one is still reached.
  const covered = card.locator(".price-shops .price-dot").first();
  const open = (dot: Locator) => dot.getAttribute("popovertarget").then((id) => page.locator(`[id="${id}"]`));
  const to = async (dot: Locator) => { const b = (await dot.boundingBox())!, at = [b.x + b.width / 2, b.y + b.height / 2] as const; if (phone(testInfo)) await page.touchscreen.tap(...at); else await page.mouse.move(...at); };
  await card.locator(".price-shops").evaluate((l) => l.scrollIntoView({ block: "center" }));
  await to(louis.locator(".price-dot"));
  await expect(await open(louis.locator(".price-dot"))).toBeVisible();
  await expect(await open(louis.locator(".price-dot"))).toContainText(/1 Mar 2026\s*1 pcs from Louis for 11\.00 EUR\s*The same on 5 Jan 2026, and 1 time before/);
  await to(covered);
  await expect(await open(covered)).toBeVisible();
  await page.keyboard.press("Escape");

  // Thirty at one shop, five at another, which keeps them all.
  await add("Cotter Pin", [...Array(30).keys()].map((i): [string, string, string] => ["2024-02-01", String(10 + i), "Moto24"]).concat([1, 7, 13, 19, 25].map((i) => ["2024-03-01", String(10 + i), "Louis"])));
  await view("Shops");
  if (!phone(testInfo)) await page.setViewportSize({ width: 1360, height: 900 });
  await expect(card.locator(".price-shops > li").filter({ hasText: "Louis" }).locator(".price-dot:visible")).toHaveCount(5);
  await expect(card.locator(".price-shops > li").filter({ hasText: "Moto24" }).locator(".price-dot:visible")).toHaveCount(2); // the last is the highest
  // On the narrowest phone the row under them read "cheaperpricier".
  const size = page.viewportSize()!;
  await page.setViewportSize({ width: 320, height: 800 });
  await expect.poll(() => card.locator(".price-ends span").evaluateAll(([a, b]) => b.getBoundingClientRect().left - a.getBoundingClientRect().right)).toBeGreaterThanOrEqual(8);
  // Priced per 100, the figures still stand in one row there.
  await add("Cable Tie", [["2026-10-01", "0.07", "Moto24"], ["2026-10-20", "0.09", "Louis"]]);
  await expect(card.locator(".price-figures")).toContainText("9.00 EUR / 100 pcs");
  expect(new Set(await card.locator(".price-figures > div").evaluateAll((all) => all.map((d) => d.getBoundingClientRect().top))).size).toBe(1);
  // Nor does one run into the line after it, whether its unit is beside it or under it.
  const nearest = () => card.locator(".price-figures > div").evaluateAll((all) => Math.min(...all.flatMap((d) => [...d.querySelectorAll("dd > *")].map((e) => {
    const r = document.createRange(); r.selectNodeContents(e);
    return d.getBoundingClientRect().right - r.getBoundingClientRect().right;
  }))));
  for (let width = 320; width <= 440; width += 8) {
    await page.setViewportSize({ width, height: 800 });
    expect(await nearest(), `the room after a price at ${width}px`).toBeGreaterThanOrEqual(width < 348 ? 4 : 8);
  }
  await page.setViewportSize(size);

  await add("Crankcase", [["2018-01-10", "9900000", "A"], ["2026-10-20", "9000000", "A"], ["2026-10-25", "9900000", "B"], ["2026-11-01", "9000001", "B"]]);
  for (const width of phone(testInfo) ? [0] : [1360, 380]) {
    if (width) await page.setViewportSize({ width, height: 900 });
    await view("Timeline");
    await expect.poll(figures).toBe(0);
    expect(await card.evaluate((c) => {
      const names = [...c.querySelectorAll(".graph-name")].filter((e) => e.getClientRects().length).map((e) => e.getBoundingClientRect());
      const box = c.querySelector(".card")!.getBoundingClientRect();
      return {
        meet: names.filter((a, i) => names.some((b, j) => i < j && a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom)).length,
        cut: [...c.querySelectorAll(".graph-axis span")].filter((t) => t.getBoundingClientRect().left < box.left + 8).length,
      };
    })).toEqual({ meet: 0, cut: 0 });
  }
});

// A kit's History by distance has its Timeline's line: as thick, as pale.
// The Prices card's is as thick, in the accent.
test("every graph's line is 4px", async ({ page }) => {
  await page.goto("/services");
  const kit = (await page.locator("a.kit-row").filter({ hasText: "Graph kit" }).first().getAttribute("href"))!;
  const lines = () => page.locator(".graph-lines path:not(.grid)").evaluateAll((all) => [...new Set(all.map((p) => getComputedStyle(p).strokeWidth + ([...p.classList].length ? "" : " " + getComputedStyle(p).stroke)))].sort());
  const seen: string[][] = [];
  for (const view of ["Distance", "Timeline"]) {
    await page.goto(kit);
    const saved = page.waitForResponse((r) => r.url().endsWith("/history-view"));
    await page.locator(".history").getByRole("button", { name: view }).click();
    await saved;
    seen.push(await lines());
  }
  expect(seen[0]).toEqual(seen[1]);
  expect(seen[0].every((l) => l.startsWith("4px"))).toBe(true);
  await page.goto(await priced(page));
  expect((await lines()).map((l) => l.slice(0, 3))).toEqual(["4px"]);
});

// On paper: all of it, in the view it was in, without the switch.
test("an item's prices print whole, in the view they are in", async ({ page }) => {
  await page.goto(await priced(page));
  const size = page.viewportSize()!, card = page.locator(".prices");
  for (const view of ["Shops", "Timeline"]) {
    await card.getByRole("button", { name: view }).click();
    const place = () => card.evaluate((c) => [...c.querySelectorAll<HTMLElement>(".price-dot")].map((m) => m.style.left + " " + m.style.top).join() + c.querySelector(".graph-scroll")!.scrollLeft);
    const before = await place();
    await page.evaluate(() => dispatchEvent(new Event("beforeprint")));
    await page.emulateMedia({ media: "print" });
    await page.setViewportSize({ width: 718, height: 1047 });
    const got = await card.evaluate((c) => {
      const box = c.querySelector(".card")!.getBoundingClientRect(), shown = (sel: string) => [...c.querySelectorAll(sel)].filter((e) => e.getClientRects().length);
      const dots = shown(".price-dot .graph-dot");
      return {
        dots: dots.length, out: shown(".price-dot .graph-dot, .graph-name, .graph-axis span, .price-latest").filter((e) => { const b = e.getBoundingClientRect(); return b.left < box.left || b.right > box.right; }).length,
        grey: [...dots, ...shown(".price-track > i")].filter((e) => getComputedStyle(e).printColorAdjust !== "exact").length,
        apart: shown(".price-track").every((t) => { const xs = [...t.querySelectorAll(".graph-dot")].filter((e) => e.getClientRects().length).map((e) => e.getBoundingClientRect()); return xs.every((b, i) => !i || b.left >= xs[i - 1].right || b.left === xs[i - 1].left); }),
        controls: shown(".view-switch, .float").length,
      };
    });
    expect(got, view).toEqual({ dots: 10, out: 0, grey: 0, apart: true, controls: 0 });
    await page.emulateMedia({ media: "screen" });
    await page.setViewportSize(size);
    await page.evaluate(() => dispatchEvent(new Event("afterprint")));
    await expect.poll(place, { message: `${view} after printing` }).toBe(before);
  }
});

// Saving a stock change comes back to the item's page, so Back is a new copy
// of it, under a new form key: with the boxes filled in again, one more press
// would record the purchase twice.
test("Back after a purchase shows its boxes empty", async ({ page }, testInfo) => {
  await addItem(page, { name: `Back Test ${testInfo.project.name}`, qty: "1", vehicles: [] });
  const item = page.url(), amount = page.locator('#panel-bought input[name="amount"]');
  await buy(page, "2026-10-01", "3", "30", "Moto24");
  await page.goBack();
  await expect(page).toHaveURL(item);
  await expect(amount).toHaveValue("");
  await expect(page.locator('#panel-bought input[name="total_price"]')).toHaveValue("");
  // The shopping list's Add form too.
  await page.goto("/shopping");
  await page.locator("#item").fill(`Rags ${testInfo.project.name}`);
  await page.locator("#quantity").fill("7");
  await page.locator('form[action="/shopping"]').getByRole("button", { name: "Add", exact: true }).click();
  await expect(page.locator(".flash-success")).toBeVisible();
  await page.goBack();
  await expect(page.locator("#quantity")).toHaveValue("");
});

// A second filter picked while the first one's answer is on its way.
test("Stock's filters all count, however fast they are picked", async ({ page }) => {
  await page.goto("/stock");
  let held = 0;
  await page.route(/\/stock\?/, async (route) => {
    if (!held++) await new Promise((done) => setTimeout(done, 600));
    await route.continue().catch(() => {}); // replaced by the next one
  });
  await page.locator("#filters #q").fill("oil");
  await expect.poll(() => held).toBe(1);
  await page.locator("#filters #q").fill("oil filter");
  await expect(page).toHaveURL(/q=oil(\+|%20)filter/);
  await expect(page.locator("#filters #q")).toHaveValue("oil filter");
});

test("long names stay inside their cards and buttons", async ({ page }, testInfo) => {
  const long = `Before the long trip across the mountains and all the way back home again ${testInfo.project.name}`;
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 1290");
  await page.locator("#name").fill(long);
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page.locator("main h1")).toContainText("Before the long trip");
  await page.goto("/services/new");
  await pickVehicle(page, "KTM 1290");
  const start = page.locator("#kit-starts a", { hasText: "Before the long trip" });
  await expect(start).toBeVisible();
  const got = await start.evaluate((a) => {
    const name = document.createRange(), box = a.getBoundingClientRect();
    name.selectNode([...a.childNodes].find((n) => n.nodeType === Node.TEXT_NODE && n.textContent!.trim())!);
    const n = name.getBoundingClientRect();
    return { across: n.left >= box.left && n.right <= box.right, down: n.top >= box.top && n.bottom <= box.bottom, onScreen: box.right <= innerWidth };
  });
  expect(got).toEqual({ across: true, down: true, onScreen: true });
});

test("a date box keeps its ring on its calendar button", async ({ page }) => {
  await page.goto("/services/new");
  const date = page.locator("#performed_on");
  await date.focus();
  const ring = () => date.evaluate((d) => getComputedStyle(d).boxShadow);
  await expect.poll(ring).toMatch(/ 0px 0px 0px 4px$/); // faded in
  const want = await ring();
  for (let i = 0; i < 3; i++) await page.keyboard.press("Tab"); // day, month, year, then the calendar
  expect(await date.evaluate((d) => d.matches(":focus-within"))).toBe(true);
  await expect.poll(ring).toBe(want);
});

// Back to a page from before a save shows what was saved, whether Chrome
// kept the page (page cache) or its HTML (the HTTP cache).
test("Back shows what was saved since", async ({ page }, testInfo) => {
  const check = async (p: Page, kept: boolean) => {
    const name = `Tape ${testInfo.project.name}${kept ? " kept" : ""}`;
    await addItem(p, { name, qty: "9", vehicles: [] });
    const item = p.url();
    await p.goto("/stock?q=" + encodeURIComponent(name));
    const amount = row(p, name);
    await expect(amount).toContainText("9 pcs");
    await p.evaluate(() => ((window as unknown as { first: boolean }).first = true));
    const first = () => p.evaluate(() => "first" in window);

    // From inside the page: goBack loses its session as a kept page returns.
    const back = async (to: RegExp) => {
      await p.evaluate(() => void setTimeout(() => history.back()));
      await expect(p).toHaveURL(to);
      await expect(p.locator("main h1")).toBeVisible();
    };

    // Only looking keeps the page as it was.
    await p.goto(item);
    await back(/\/stock\?/);
    await expect(amount).toContainText("9 pcs");
    expect(await first()).toBe(kept);

    await p.goto(item);
    await p.getByRole("tab", { name: "Used" }).click();
    await p.locator('#panel-used input[name="amount"]').fill("1");
    await p.locator("#panel-used").getByRole("button", { name: "Take from stock" }).click();
    await expect(p.locator(".flash-success")).toContainText("Used");
    await back(/\/items\/\d+$/);
    await back(/\/stock\?/);
    await expect(amount).toContainText("8 pcs");
    if (!kept) return;

    // What is typed stays, though another form was sent or it was refused,
    // whatever is saved meanwhile.
    const elsewhere = async () => {
      await p.goto("/stock?q=" + encodeURIComponent(name));
      const plus = row(p, name).getByRole("button", { name: /^Add/ });
      const had = await amount.innerText();
      await plus.click();
      await expect(amount).not.toHaveText(had);
    };
    await p.goto("/items/new");
    await p.getByLabel("Name", { exact: true }).fill("Half typed");
    await (await sidebar(p)).locator(".work-on button").first().click();
    await expect(p.locator(".working-on")).toBeVisible();
    await elsewhere();
    await back(/\/items\/new\?/); // for the vehicle picked, empty
    await expect(p.getByLabel("Name", { exact: true })).toHaveValue("");
    await back(/\/items\/new$/);
    await expect(p.getByLabel("Name", { exact: true })).toHaveValue("Half typed");
    await p.context().clearCookies({ name: "working_on" });

    await p.goto(item);
    await p.getByRole("tab", { name: "Used" }).click();
    await p.locator('#panel-used input[name="amount"]').fill("999");
    await p.locator("#panel-used").getByRole("button", { name: "Take from stock" }).click();
    await expect(p.getByText(/Only .* in stock/).first()).toBeVisible();
    await back(new RegExp(new URL(item).pathname + "$"));
    await expect(p.locator('#panel-used input[name="amount"]')).toHaveValue("999");
    await elsewhere();
    await back(new RegExp(new URL(item).pathname + "$"));
    await expect(p.locator('#panel-used input[name="amount"]')).toHaveValue("999");
  };
  await check(page, false);
  const browser = await chromium.launch({ channel: "chromium", ignoreDefaultArgs: ["--disable-back-forward-cache"] });
  try {
    const context = await browser.newContext({ baseURL: testInfo.project.use.baseURL });
    await check(await context.newPage(), true);
  } finally {
    await browser.close();
  }
});

// app.js follows the vehicle picked: the copied numbers are in the unit of
// the kit's own one.
test("a kit copied for a vehicle in the other unit says to check its distances", async ({ page }, testInfo) => {
  const miles = `Miles ${testInfo.project.name}`;
  await page.goto("/garage/new");
  await field(page, "Name").fill(miles);
  await page.locator("label", { hasText: exact("mi") }).click();
  await page.getByRole("textbox", { name: "Odometer (mi)", exact: true }).fill("100");
  await field(page, "Purchased on").fill("2026-01-10");
  await page.locator("label", { hasText: exact("New") }).click();
  await page.getByRole("button", { name: "Save vehicle" }).click();
  await expect(page.getByRole("heading", { level: 1, name: miles })).toBeVisible();
  await page.goto("/kits/new");
  await pickVehicle(page, "KTM 390");
  await page.locator("#name").fill(`Chain ${testInfo.project.name}`);
  await page.locator("#interval_distance").fill("1000");
  await page.getByRole("button", { name: "Save kit" }).click();
  await expect(page.locator(".flash-success")).toBeVisible();
  await page.goto("/kits/new?from=" + new URL(page.url()).pathname.split("/").pop());
  const note = page.getByText("The distances were in km. Check them for this vehicle.");
  await expect(note).toBeHidden();
  await pickVehicle(page, miles);
  await expect(note).toBeVisible();
  await pickVehicle(page, "KTM 1290");
  await expect(note).toBeHidden();
});

// A vehicle as dark or as light as the page: what is drawn in its colour
// moves away from it, and other colours stay as picked.
test("a black or white vehicle can be seen in either theme", async ({ page }) => {
  for (const scheme of ["dark", "light"] as const) {
    await page.emulateMedia({ colorScheme: scheme });
    await page.goto("/garage");
    const seen = await page.locator("a.vehicle-card").first().evaluate((card: HTMLElement) => {
      const canvas = new OffscreenCanvas(1, 1).getContext("2d", { willReadFrequently: true })!;
      const rgb = (color: string) => {
        canvas.fillStyle = color;
        canvas.fillRect(0, 0, 1, 1);
        return [...canvas.getImageData(0, 0, 1, 1).data].slice(0, 3);
      };
      const lum = (c: number[]) => c.map((v) => v / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)).reduce((s, v, i) => s + v * [0.2126, 0.7152, 0.0722][i], 0);
      const probe = document.createElement("span");
      card.append(probe);
      const ink = (chip: string) => {
        card.style.setProperty("--chip", chip);
        probe.style.color = "var(--chip-ink)";
        return rgb(getComputedStyle(probe).color);
      };
      const page = lum(rgb(getComputedStyle(document.body).backgroundColor));
      const contrast = (c: number[]) => (Math.max(lum(c), page) + 0.05) / (Math.min(lum(c), page) + 0.05);
      return { black: contrast(ink("#000000")), white: contrast(ink("#ffffff")), orange: ink("#f97316"), lime: ink("#84cc16") };
    });
    expect(seen.black, `black in ${scheme}`).toBeGreaterThan(2);
    expect(seen.white, `white in ${scheme}`).toBeGreaterThan(2);
    [0xf9, 0x73, 0x16].forEach((v, i) => expect(Math.abs(seen.orange[i] - v), `orange in ${scheme}`).toBeLessThanOrEqual(1));
    [0x84, 0xcc, 0x16].forEach((v, i) => expect(Math.abs(seen.lime[i] - v), `lime in ${scheme}`).toBeLessThanOrEqual(1));
  }
});

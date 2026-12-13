// shot.mjs: a small screenshot or measurement of a page, for an agent (or
// anyone) checking UI work, so that nobody writes a throwaway Playwright
// script for it. An image costs an agent about 1–2.5k tokens for the rest
// of its session, so this takes as little as answers the question: the
// boxes as text (--measure), or crops of the elements asked for, at 1x,
// on one sheet no wider than --max pixels. Never a full page.
//
//   node e2e/shot.mjs <url> [options]
//     --sel <css>       crop to the first match (repeat for several; one sheet)
//     --measure <css>   print the matches' boxes and text metrics as JSON, no image
//     --laptop          1360×900 (the default), --desktop 2560×1440, --phone Pixel 9 Pro
//     --theme <t>       light (the default) or dark
//     --cookie n=v      set a cookie first (repeat), e.g. working_on=3
//     --out <file>      where the sheet goes (default: shot.png in the working directory)
//     --max <px>        the sheet's widest edge (default 1000)
//
// Without --sel or --measure it takes the viewport. It runs the Playwright
// that e2e/node_modules holds, against any server: `go run ./cmd/pitbox`
// on the dev schema, or a mockup served from the scratchpad.
import { createRequire } from "node:module";
import { writeFileSync } from "node:fs";
import { resolve } from "node:path";

const require = createRequire(import.meta.url);
const { chromium, devices } = require("playwright");

const args = process.argv.slice(2);
const opt = { sel: [], measure: [], cookie: [], theme: "light", out: "shot.png", max: 1000, size: "laptop" };
let url = "";
for (let i = 0; i < args.length; i++) {
  const a = args[i];
  const val = () => {
    if (i + 1 >= args.length) throw new Error(`${a} needs a value`);
    return args[++i];
  };
  if (a === "--sel") opt.sel.push(val());
  else if (a === "--measure") opt.measure.push(val());
  else if (a === "--cookie") opt.cookie.push(val());
  else if (a === "--theme") opt.theme = val();
  else if (a === "--out") opt.out = val();
  else if (a === "--max") opt.max = Number(val());
  else if (a === "--laptop" || a === "--desktop" || a === "--phone") opt.size = a.slice(2);
  else if (a.startsWith("--")) throw new Error(`unknown option ${a}`);
  else url = a;
}
if (!url) {
  console.error("usage: node e2e/shot.mjs <url> [--sel css]… [--measure css]… [--laptop|--desktop|--phone] [--theme light|dark] [--cookie n=v]… [--out file] [--max px]");
  process.exit(2);
}

// The e2e projects' sizes, always at 1x: a 2.6x phone shot costs 7 times
// the pixels and shows nothing more that a crop at 1x doesn't.
const contexts = {
  laptop: { viewport: { width: 1360, height: 900 } },
  desktop: { viewport: { width: 2560, height: 1440 } },
  phone: { ...devices["Pixel 9 Pro"], deviceScaleFactor: 1 },
};

const browser = await chromium.launch();
try {
  const context = await browser.newContext({ ...contexts[opt.size], colorScheme: opt.theme === "dark" ? "dark" : "light" });
  const origin = new URL(url).origin;
  const cookies = [{ name: "theme", value: opt.theme }, ...opt.cookie.map((c) => {
    const at = c.indexOf("=");
    return { name: c.slice(0, at), value: c.slice(at + 1) };
  })];
  await context.addCookies(cookies.map((c) => ({ ...c, url: origin })));
  const page = await context.newPage();
  await page.goto(url, { waitUntil: "networkidle" });

  if (opt.measure.length) {
    const out = {};
    for (const sel of opt.measure) {
      // The visible matches, one line each.
      const rows = await page.locator(sel).evaluateAll((els) => els.filter((el) => el.getClientRects().length).slice(0, 20).map((el) => {
        const r = el.getBoundingClientRect(), cs = getComputedStyle(el);
        const round = (n) => Math.round(n * 100) / 100;
        return {
          text: (el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 40),
          x: round(r.x), y: round(r.y), w: round(r.width), h: round(r.height),
          font: `${cs.fontSize}/${cs.lineHeight} ${cs.fontWeight}`,
          padding: cs.padding, margin: cs.margin,
        };
      }));
      console.log(`${sel}: ${rows.length ? "" : "no visible match"}`);
      for (const row of rows) console.log("  " + JSON.stringify(row));
    }
  }

  if (opt.sel.length || !opt.measure.length) {
    // Each crop as a PNG, then one sheet of them drawn in the same browser,
    // scaled to fit --max: one image to read, whatever was asked.
    const crops = [];
    if (opt.sel.length) {
      for (const sel of opt.sel) {
        const el = page.locator(sel).filter({ visible: true }).first();
        if (!(await el.count())) throw new Error(`no visible match for ${sel}`);
        const png = await el.screenshot({ animations: "disabled", timeout: 10_000 });
        crops.push({ label: sel, png, width: (await el.boundingBox()).width });
      }
    } else {
      crops.push({ label: url, png: await page.screenshot({ animations: "disabled" }), width: page.viewportSize().width });
    }
    // As wide as the widest crop needs, up to --max: no white margin to pay for.
    const width = Math.min(opt.max, Math.ceil(Math.max(...crops.map((c) => c.width))) + 16);
    const sheet = await context.newPage();
    await sheet.setViewportSize({ width, height: 100 });
    const items = crops.map((c) => `<figure><figcaption>${c.label.replace(/</g, "&lt;")}</figcaption><img src="data:image/png;base64,${c.png.toString("base64")}"></figure>`).join("");
    await sheet.setContent(`<style>body{margin:0;padding:8px;font:12px sans-serif;background:#fff}figure{margin:0 0 8px}figcaption{color:#666;margin-bottom:2px}img{display:block;max-width:100%;outline:1px dashed #ccc}</style>${items}`);
    await sheet.waitForFunction(() => [...document.images].every((i) => i.complete));
    const height = await sheet.evaluate(() => document.body.scrollHeight);
    await sheet.setViewportSize({ width, height: Math.min(height, opt.max) });
    const png = await sheet.screenshot();
    writeFileSync(opt.out, png);
    console.log(`${resolve(opt.out)}${height > opt.max ? ` (cut at ${opt.max}px of ${height}: crop more)` : ""}`);
  }
} catch (err) {
  console.error(`shot.mjs: ${String(err.message).split("\n")[0]}`);
  process.exitCode = 1;
} finally {
  await browser.close();
}

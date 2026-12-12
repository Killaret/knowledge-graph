// Compare the stock and candidate frontends against the same isolated test graph.
import { chromium } from "playwright";
import { resolve } from "node:path";

const [url, label] = process.argv.slice(2);
if (!["before", "after"].includes(label) || !/^http:\/\/127\.0\.0\.1:(3002|3012)$/.test(url)) {
  throw Error("Expected isolated frontend URL and before|after");
}
const output = resolve("../docs/agents/screenshots/graph-light-tail");
const browser = await chromium.launch();
try {
  const page = await browser.newPage({
    viewport: { width: 1440, height: 900 },
    reducedMotion: "reduce",
  });
  await page.addInitScript(() => {
    localStorage.setItem("__SKIP_AUTH__", "true");
    window.__SKIP_AUTH__ = true;
  });
  await page.goto(`${url}/?stableRender=true`, { waitUntil: "domcontentloaded" });
  const canvas = page.getByTestId("graph-canvas");
  await canvas.waitFor();
  await page.waitForFunction(() =>
    window.__graphCanvas?.getSimulationNodes().some((n) => n.x != null)
  );
  await page.locator(".splash-screen").waitFor({ state: "hidden" });
  await page.evaluate(() => window.__graphCanvas.stopSimulation());
  await canvas.screenshot({ path: resolve(output, `${label}-idle.png`) });
  const { note, zone } = await canvas.evaluate((el) => {
    const gc = window.__graphCanvas;
    const rect = el.getBoundingClientRect(),
      tr = gc.transform;
    const target = gc
      .getSimulationNodes()
      .filter((n) => n.type !== "technical")
      .map((n) => ({
        x: rect.left + n.x * tr.k + tr.x,
        y: rect.top + n.y * tr.k + tr.y,
      }))
      .find((p) => document.elementFromPoint(p.x, p.y) === el && p.y > rect.top + 100);
    const z = gc.getBlackHole();
    return { note: target, zone: { x: rect.left + z.x, y: rect.top + z.y } };
  });
  if (!note) throw Error("No visible draggable note on the isolated test graph");
  await page.mouse.move(note.x, note.y);
  await page.mouse.down();
  await page.mouse.move(zone.x, zone.y, { steps: 15 });
  if (label === "after")
    await page.waitForFunction(() => {
      const z = window.__graphCanvas.getBlackHole();
      return z.armed && z.hovered && z.visibility === 1;
    });
  await canvas.screenshot({ path: resolve(output, `${label}-drag.png`) });
  await page.mouse.up();
  await page.getByTestId("confirm-modal-confirm").waitFor({ timeout: 5000 });
  console.log(`${label}: idle and drop captured; confirmation opened, not accepted`);
} finally {
  await browser.close();
}

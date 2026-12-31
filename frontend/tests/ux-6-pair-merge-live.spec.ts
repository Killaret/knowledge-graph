import { test, expect, type APIRequestContext, type Page, type Locator } from "@playwright/test";
import { mkdirSync } from "node:fs";
import { openCockpitPanel } from "./helpers/testUtils";

const FRONTEND_URL = process.env.FRONTEND_URL || "http://127.0.0.1:3002";
const BACKEND_URL = process.env.BACKEND_URL || "http://127.0.0.1:18083";
const SCREENSHOT_DIR = "../docs/agents/screenshots/ux-6-pair-merge";

interface ApiUser {
  token: string;
  login: string;
}

interface ScreenPoint {
  x: number;
  y: number;
}

async function registerAndApiLogin(
  page: Page,
  request: APIRequestContext,
  prefix: string
): Promise<ApiUser> {
  const suffix = crypto.randomUUID().replace(/-/g, "").slice(0, 12);
  const login = `${prefix}_${suffix}`;
  const password = "TestPassword123!";
  const email = `${login}@test.example.com`;

  const registerResponse = await request.post(`${BACKEND_URL}/api/v1/auth/register`, {
    data: { login, email, password },
  });
  expect(registerResponse.ok(), await registerResponse.text()).toBeTruthy();

  const loginResponse = await request.post(`${BACKEND_URL}/api/v1/auth/login`, {
    data: { login, password },
  });
  expect(loginResponse.ok(), await loginResponse.text()).toBeTruthy();
  const tokens = await loginResponse.json();
  expect(tokens.access_token).toBeTruthy();

  await page.addInitScript((token: string) => {
    (window as any).__ACCESS_TOKEN__ = token;
  }, tokens.access_token);

  return { token: tokens.access_token, login };
}

function auth(token: string): Record<string, string> {
  return { Authorization: `Bearer ${token}` };
}

async function createNote(
  request: APIRequestContext,
  token: string,
  data: Record<string, unknown>
): Promise<string> {
  const response = await request.post(`${BACKEND_URL}/api/v1/notes`, {
    data,
    headers: auth(token),
  });
  expect(response.ok(), await response.text()).toBeTruthy();
  const body = await response.json();
  return body.data.id as string;
}

async function createLink(
  request: APIRequestContext,
  token: string,
  sourceId: string,
  targetId: string,
  linkType: string,
  weight: number
): Promise<string> {
  const response = await request.post(`${BACKEND_URL}/api/v1/links`, {
    data: { source_note_id: sourceId, target_note_id: targetId, link_type: linkType, weight },
    headers: auth(token),
  });
  expect(response.ok(), await response.text()).toBeTruthy();
  const body = await response.json();
  return body.data.id as string;
}

async function installPairMergeProbe(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const proto = CanvasRenderingContext2D.prototype;
    if ((proto as any).__pairMergeProbeInstalled) return;
    (proto as any).__pairMergeProbeInstalled = true;
    (window as any).__pairMergeProbe = { curves: {}, fillTexts: {} };

    const probe = () => (window as any).__pairMergeProbe;
    const numberKey = (value: unknown) =>
      typeof value === "number" ? value.toFixed(1) : String(value);

    const originalQuadratic = proto.quadraticCurveTo;
    proto.quadraticCurveTo = function (this: CanvasRenderingContext2D, ...args: number[]) {
      const key = args.map(numberKey).join("|");
      probe().curves[key] = (probe().curves[key] ?? 0) + 1;
      return (originalQuadratic as any).apply(this, args);
    } as typeof proto.quadraticCurveTo;

    const originalFillText = proto.fillText;
    proto.fillText = function (
      this: CanvasRenderingContext2D,
      text: string,
      ...args: Array<number | undefined>
    ) {
      const key = [text, ...args].map(numberKey).join("|");
      probe().fillTexts[key] = (probe().fillTexts[key] ?? 0) + 1;
      return (originalFillText as any).apply(this, [text, ...args]);
    } as typeof proto.fillText;
  });
}

async function resetPairMergeProbe(page: Page): Promise<void> {
  await page.evaluate(() => {
    const probe = (window as any).__pairMergeProbe;
    probe.curves = {};
    probe.fillTexts = {};
  });
}

async function readPairMergeProbe(page: Page): Promise<{
  curveCount: number;
  badge2Count: number;
  visibleLinkCount: number;
}> {
  const result = await page.evaluate(() => {
    const probe = (window as any).__pairMergeProbe;
    const api = (window as any).__graphCanvas;
    if (!probe) return null;
    return {
      curveCount: Object.keys(probe.curves).length,
      badge2Count: Object.keys(probe.fillTexts).filter((key) => key.startsWith("2|")).length,
      visibleLinkCount: api?.getSimulationLinks?.().length ?? -1,
    };
  });
  expect(result, "pair-merge canvas probe is not installed").not.toBeNull();
  return result!;
}

async function waitForGraphCanvas(page: Page): Promise<Locator> {
  const canvas = page.locator('[data-testid="graph-canvas"]');
  await expect(canvas).toBeVisible({ timeout: 20_000 });
  await page.waitForFunction(
    () => {
      const api = (window as any).__graphCanvas;
      if (!api) return false;
      const nodes = api.getSimulationNodes();
      return (
        nodes.length > 0 &&
        nodes.some((n: { x?: number; y?: number }) => n.x != null && n.y != null)
      );
    },
    undefined,
    { timeout: 20_000 }
  );
  await page.waitForFunction(
    () => {
      const api = (window as any).__graphCanvas;
      return api && (api.isStable?.() || !api.isSimulationRunning?.());
    },
    undefined,
    { timeout: 30_000 }
  );
  return canvas;
}

async function screenPointForNode(page: Page, nodeId: string): Promise<ScreenPoint> {
  return page.evaluate((id) => {
    const api = (window as any).__graphCanvas;
    const canvas = document.querySelector<HTMLCanvasElement>('[data-testid="graph-canvas"]');
    if (!api || !canvas) throw new Error("graph canvas debug API is not ready");
    const node = api.getSimulationNodes().find((n: { id: string }) => n.id === id);
    if (!node || node.x == null || node.y == null) {
      throw new Error(`node ${id} has no settled coordinates`);
    }
    const rect = canvas.getBoundingClientRect();
    const t = api.transform;
    return {
      x: rect.left + node.x * t.k + t.x,
      y: rect.top + node.y * t.k + t.y,
    };
  }, nodeId);
}

async function measureRenderedPair(page: Page, nodeId: string) {
  await resetPairMergeProbe(page);
  const point = await screenPointForNode(page, nodeId);
  await page.mouse.move(point.x, point.y);
  await page.waitForFunction(
    () => {
      const probe = (window as any).__pairMergeProbe;
      return probe && Object.keys(probe.curves).length > 0;
    },
    undefined,
    { timeout: 5_000 }
  );
  return readPairMergeProbe(page);
}

async function openNoteDetails(page: Page, title: string): Promise<void> {
  await openCockpitPanel(page, "left");
  const treeItem = page.getByTestId("cockpit-note-tree-item").filter({ hasText: title }).first();
  if (!(await treeItem.isVisible().catch(() => false))) {
    await page.locator("#note-list-heading").click();
  }
  await treeItem.click();
  await expect(page.getByTestId("cockpit-right-panel")).toBeVisible({ timeout: 10_000 });
}

test.describe("UX-6-PAIR-MERGE-1 live unordered parallel links @auth-real", () => {
  test.setTimeout(120_000);

  test("reverse-direction links render as one counted edge, explain directions, and stay editable", async ({
    page,
    request,
  }) => {
    mkdirSync(SCREENSHOT_DIR, { recursive: true });
    const user = await registerAndApiLogin(page, request, "ux6pairmerge");
    await installPairMergeProbe(page);
    const run = Date.now().toString(36);
    const alphaTitle = `PAIR Alpha ${run}`;
    const betaTitle = `PAIR Beta ${run}`;
    const alphaId = await createNote(request, user.token, {
      title: alphaTitle,
      content: "Alpha fixture",
      type: "planet",
    });
    const betaId = await createNote(request, user.token, {
      title: betaTitle,
      content: "Beta fixture",
      type: "moon",
    });
    const parentLinkId = await createLink(request, user.token, alphaId, betaId, "parent", 0.9);
    const relatedLinkId = await createLink(request, user.token, betaId, alphaId, "related", 0.6);

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1&stableRender=true`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await waitForGraphCanvas(page);
    await page.waitForFunction(
      () => (window as any).__graphCanvas?.getSimulationLinks?.().length === 2,
      undefined,
      { timeout: 10_000 }
    );

    const initial = await measureRenderedPair(page, alphaId);
    expect(initial.visibleLinkCount).toBe(2);
    expect(initial.curveCount).toBe(1);
    expect(initial.badge2Count).toBe(1);

    const alphaPoint = await screenPointForNode(page, alphaId);
    const betaPoint = await screenPointForNode(page, betaId);
    await page.mouse.move((alphaPoint.x + betaPoint.x) / 2, (alphaPoint.y + betaPoint.y) / 2);
    const tooltip = page.getByTestId("link-tooltip");
    await expect(tooltip).toBeVisible({ timeout: 5_000 });
    const directionRows = page.getByTestId("parallel-direction-row");
    await expect(directionRows).toHaveCount(2);
    const rowTexts = (await directionRows.allTextContents()).map((text) =>
      text.replace(/\s+/g, " ").trim()
    );
    const hasDirection = (source: string, target: string) =>
      rowTexts.some((text) => {
        const sourceIndex = text.indexOf(source);
        const targetIndex = text.indexOf(target);
        return sourceIndex >= 0 && targetIndex > sourceIndex && text.includes("→");
      });
    expect(hasDirection(alphaTitle, betaTitle)).toBe(true);
    expect(hasDirection(betaTitle, alphaTitle)).toBe(true);
    const joinedRows = rowTexts.join(" ");
    expect(joinedRows).toMatch(/Parent|Родительская/);
    expect(joinedRows).toMatch(/Related|Связано/);
    await page.screenshot({
      path: `${SCREENSHOT_DIR}/unordered-pair-edge-tooltip.png`,
      fullPage: false,
    });

    // Filter consistency: hiding the reverse `related` type leaves a lone
    // visible parent edge, so the merged counter must disappear with it.
    await page.mouse.move(40, 300);
    await expect(tooltip).toBeHidden({ timeout: 5_000 });
    const legend = page.locator(".link-type-legend");
    if ((await legend.locator(".legend-content").count()) === 0) {
      await legend.locator(".legend-header").click();
    }
    const relatedFilter = legend
      .locator(".legend-item")
      .filter({ hasText: /Related|Связано/ })
      .first();
    await relatedFilter.click();
    await page.waitForFunction(
      () => (window as any).__graphCanvas?.getSimulationLinks?.().length === 1,
      undefined,
      { timeout: 10_000 }
    );
    const filtered = await measureRenderedPair(page, alphaId);
    expect(filtered.visibleLinkCount).toBe(1);
    expect(filtered.curveCount).toBe(1);
    expect(filtered.badge2Count).toBe(0);

    await relatedFilter.click();
    await page.waitForFunction(
      () => (window as any).__graphCanvas?.getSimulationLinks?.().length === 2,
      undefined,
      { timeout: 10_000 }
    );
    await legend.locator(".legend-header").click();

    await openNoteDetails(page, alphaTitle);
    const rows = page.locator('[data-testid^="link-row-"]');
    await expect(rows).toHaveCount(2, { timeout: 15_000 });
    const directions = (await page.getByTestId("link-direction").allTextContents()).map((text) =>
      text.trim()
    );
    expect(directions).toHaveLength(2);
    expect(directions).toEqual(expect.arrayContaining(["→", "←"]));

    for (const linkId of [parentLinkId, relatedLinkId]) {
      const row = page.getByTestId(`link-row-${linkId}`);
      await expect(row).toBeVisible();
      await row.locator(".link-actions button").first().click();
      await expect(row.locator(".link-edit-form")).toBeVisible();
      await row.locator(".link-edit-cancel").click();
      await expect(row.locator(".link-edit-form")).toHaveCount(0);
    }

    await page
      .locator('[data-testid="cockpit-right-panel"]')
      .screenshot({ path: `${SCREENSHOT_DIR}/unordered-pair-panel.png` });
  });
});

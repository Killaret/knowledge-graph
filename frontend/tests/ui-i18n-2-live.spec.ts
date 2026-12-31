import { test, expect, type APIRequestContext, type Page, type Locator } from "@playwright/test";
import { mkdirSync } from "node:fs";
import { openCockpitPanel } from "./helpers/testUtils";

const FRONTEND_URL = process.env.FRONTEND_URL || "http://127.0.0.1:3002";
const BACKEND_URL = process.env.BACKEND_URL || "http://127.0.0.1:18083";
const SCREENSHOT_DIR = "../docs/agents/screenshots/ui-i18n-2";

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

async function waitForGraphCanvas(page: Page): Promise<Locator> {
  const canvas = page.locator('[data-testid="graph-canvas"]');
  await expect(canvas).toBeVisible({ timeout: 20_000 });
  await page.waitForFunction(
    () => {
      const api = (window as any).__graphCanvas as
        | {
            getSimulationNodes: () => Array<{ x?: number; y?: number }>;
          }
        | undefined;
      if (!api) return false;
      const nodes = api.getSimulationNodes();
      return nodes.length > 0 && nodes.some((n) => n.x != null && n.y != null);
    },
    { timeout: 20_000 }
  );
  await page.waitForFunction(
    () => {
      const api = (window as any).__graphCanvas;
      return api && (api.isStable() || !api.isSimulationRunning());
    },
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

async function findEmptyCanvasPoint(page: Page): Promise<ScreenPoint> {
  const point = await page.evaluate(() => {
    const api = (window as any).__graphCanvas;
    const canvas = document.querySelector<HTMLCanvasElement>('[data-testid="graph-canvas"]');
    if (!api || !canvas) return null;
    const rect = canvas.getBoundingClientRect();
    const t = api.transform;
    const nodes = api
      .getSimulationNodes()
      .filter((n: { x?: number; y?: number }) => n.x != null && n.y != null)
      .map((n: { x: number; y: number }) => ({
        x: rect.left + n.x * t.k + t.x,
        y: rect.top + n.y * t.k + t.y,
      }));
    const centerX = rect.left + rect.width / 2;
    const centerY = rect.top + rect.height / 2;
    const candidates: Array<{ x: number; y: number; score: number }> = [];

    for (let y = rect.top + 90; y < rect.bottom - 80; y += 40) {
      for (let x = rect.left + 80; x < rect.right - 80; x += 40) {
        const farFromNodes = nodes.every((n: ScreenPoint) => Math.hypot(n.x - x, n.y - y) > 90);
        if (!farFromNodes) continue;
        candidates.push({ x, y, score: Math.hypot(centerX - x, centerY - y) });
      }
    }
    candidates.sort((a, b) => a.score - b.score);
    return candidates[0] ? { x: candidates[0].x, y: candidates[0].y } : null;
  });
  expect(point, "no empty canvas point far enough from graph nodes").not.toBeNull();
  return point!;
}

async function expectRightPanelOpen(page: Page): Promise<void> {
  await expect(page.getByTestId("cockpit-handle-right")).toHaveCount(0);
  await page.waitForFunction(() => {
    const panel = document.querySelector<HTMLElement>('[data-testid="cockpit-panel-right"]');
    if (!panel) return false;
    const rect = panel.getBoundingClientRect();
    return rect.width > 100 && Math.abs(rect.right - window.innerWidth) < 2 && rect.left > 0;
  });
}

async function expectNoBellControlOverlap(page: Page, label: string): Promise<void> {
  const overlaps = await page.evaluate(() => {
    const bell = document.querySelector<HTMLElement>('[data-testid="notifications-bell"]');
    if (!bell) return ["notifications bell is absent"];
    const bellRect = bell.getBoundingClientRect();
    const selectors = [
      "graph-canvas",
      "auto-links-toggle",
      "create-note-button",
      "smart-create-button",
      "lang-switcher",
      "top-bar-search-input",
      "type-dropdown-toggle",
      "link-dropdown-toggle",
      "view-toggle-graph",
      "view-toggle-3d",
      "view-toggle-list",
      "graph-view-personal",
      "graph-view-community",
      "top-bar-reset",
      "top-bar-open-search",
      "top-bar-focus",
      "top-bar-fog",
      "cockpit-panel-pin-top",
      "cockpit-panel-close-top",
      "cockpit-panel-pin-right",
      "cockpit-panel-close-right",
    ];
    const intersects = (a: DOMRect, b: DOMRect) =>
      Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 &&
      Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1;

    return selectors.flatMap((testId) => {
      return [...document.querySelectorAll<HTMLElement>(`[data-testid="${testId}"]`)]
        .filter((element) => {
          const style = window.getComputedStyle(element);
          const rect = element.getBoundingClientRect();
          return (
            style.display !== "none" &&
            style.visibility !== "hidden" &&
            rect.width > 0 &&
            rect.height > 0
          );
        })
        .filter((element) => intersects(bellRect, element.getBoundingClientRect()))
        .map((element) => `${testId}: ${element.textContent?.trim() || element.ariaLabel}`);
    });
  });

  expect(overlaps, `${label}: notification bell overlaps controls`).toEqual([]);
}

test.describe("UI-I18N-2 live graph and auth regressions @auth-real", () => {
  test.setTimeout(120_000);

  test("notification bell keeps clear of graph controls on desktop and narrow viewports", async ({
    page,
    request,
  }) => {
    mkdirSync(SCREENSHOT_DIR, { recursive: true });
    const user = await registerAndApiLogin(page, request, "uii18nbell");
    await createNote(request, user.token, {
      title: `UI-I18N-2 layout ${Date.now().toString(36)}`,
      content: "Layout regression fixture",
      type: "star",
    });

    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1&stableRender=true`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await waitForGraphCanvas(page);
    await expect(page.getByTestId("notifications-bell")).toBeVisible();

    await expectNoBellControlOverlap(page, "desktop 1440x900");
    await page.screenshot({ path: `${SCREENSHOT_DIR}/bell-layout-desktop.png`, fullPage: false });

    await page.setViewportSize({ width: 390, height: 844 });
    await page.waitForTimeout(500);
    await expectNoBellControlOverlap(page, "narrow 390x844");

    const topPanelContent = page.locator('[data-testid="cockpit-panel-top"] .panel-content');
    await topPanelContent.evaluate((element) => {
      element.scrollTop = element.scrollHeight;
    });
    await page.waitForTimeout(150);
    await expectNoBellControlOverlap(page, "narrow 390x844 with scrolled top panel");
    await topPanelContent.evaluate((element) => {
      element.scrollTop = 0;
    });
    await page.waitForTimeout(150);
    await page.screenshot({ path: `${SCREENSHOT_DIR}/bell-layout-narrow.png`, fullPage: false });
  });

  test("canvas panning stays panning, selection does not open details, explicit tree selection does", async ({
    page,
    request,
  }) => {
    mkdirSync(SCREENSHOT_DIR, { recursive: true });
    const user = await registerAndApiLogin(page, request, "uii18ngest");
    const title = `UI-I18N-2 gesture note ${Date.now().toString(36)}`;
    const firstId = await createNote(request, user.token, {
      title,
      content: "Gesture regression fixture",
      type: "star",
    });
    await createNote(request, user.token, {
      title: `UI-I18N-2 gesture second ${Date.now().toString(36)}`,
      content: "Second fixture",
      type: "planet",
    });

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1&stableRender=true`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await waitForGraphCanvas(page);
    await expect(page.getByTestId("cockpit-handle-right")).toBeVisible();

    const before = await page.evaluate(() => {
      const t = (window as any).__graphCanvas.transform;
      return { x: t.x, y: t.y, k: t.k };
    });
    const empty = await findEmptyCanvasPoint(page);
    await page.mouse.move(empty.x, empty.y);
    await page.mouse.down();
    await page.mouse.move(empty.x + 90, empty.y + 45, { steps: 8 });
    await page.mouse.up();
    await page.waitForTimeout(250);

    const after = await page.evaluate(() => {
      const t = (window as any).__graphCanvas.transform;
      return { x: t.x, y: t.y, k: t.k };
    });
    expect(after.x).not.toBe(before.x);
    expect(after.y).not.toBe(before.y);
    await expect(page.getByTestId("link-form")).toHaveCount(0);
    await expect(page.getByTestId("cockpit-handle-right")).toBeVisible();

    await page.waitForTimeout(450);
    const nodePoint = await screenPointForNode(page, firstId);
    await page.mouse.click(nodePoint.x, nodePoint.y);
    await page.waitForTimeout(300);
    await expect(page.getByTestId("cockpit-handle-right")).toBeVisible();

    await page.mouse.click(nodePoint.x, nodePoint.y, { button: "right" });
    await expect(page.getByTestId("context-menu-view-details")).toBeVisible();
    await page.getByTestId("context-menu-view-details").click();
    await expectRightPanelOpen(page);
    await expect(page.getByTestId("cockpit-right-panel")).toContainText(title);
    await page.screenshot({
      path: `${SCREENSHOT_DIR}/context-menu-view-details.png`,
      fullPage: false,
    });
    await page.getByTestId("cockpit-panel-close-right").click();
    await expect(page.getByTestId("cockpit-handle-right")).toBeVisible();

    await openCockpitPanel(page, "left");
    const treeItem = page.getByTestId("cockpit-note-tree-item").filter({ hasText: title }).first();
    if (!(await treeItem.isVisible().catch(() => false))) {
      await page.locator("#note-list-heading").click();
    }
    await treeItem.click();
    await expectRightPanelOpen(page);
    await expectNoBellControlOverlap(page, "desktop with the right details panel open");
    await expect(page.getByTestId("cockpit-right-panel")).toContainText(title);
    await page.screenshot({
      path: `${SCREENSHOT_DIR}/gestures-explicit-details.png`,
      fullPage: false,
    });
  });

  test("explicit node-to-node drag opens the link form without opening the details panel", async ({
    page,
    request,
  }) => {
    const user = await registerAndApiLogin(page, request, "uii18nlink");
    const sourceId = await createNote(request, user.token, {
      title: `UI-I18N-2 link source ${Date.now().toString(36)}`,
      content: "Source fixture",
      type: "star",
    });
    const targetId = await createNote(request, user.token, {
      title: `UI-I18N-2 link target ${Date.now().toString(36)}`,
      content: "Target fixture",
      type: "planet",
    });

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1&stableRender=true`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await waitForGraphCanvas(page);
    await page.waitForFunction(
      ({ sourceId: a, targetId: b }) => {
        const api = (window as any).__graphCanvas;
        if (!api) return false;
        const nodes = api.getSimulationNodes();
        const source = nodes.find((n: { id: string }) => n.id === a);
        const target = nodes.find((n: { id: string }) => n.id === b);
        if (!source || !target || source.x == null || target.x == null) return false;
        return Math.hypot(source.x - target.x, source.y - target.y) * api.transform.k > 70;
      },
      { sourceId, targetId },
      { timeout: 20_000 }
    );

    const source = await screenPointForNode(page, sourceId);
    const target = await screenPointForNode(page, targetId);
    await page.mouse.move(source.x, source.y);
    await page.mouse.down();
    await page.mouse.move(target.x, target.y, { steps: 12 });
    await page.mouse.up();

    await expect(page.getByTestId("link-form")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("cockpit-handle-right")).toBeVisible();
    await page.getByTestId("link-form-cancel").click();
  });

  test("graph overlays exclude each other and typing in search does not fire app hotkeys", async ({
    page,
    request,
  }) => {
    mkdirSync(SCREENSHOT_DIR, { recursive: true });
    const user = await registerAndApiLogin(page, request, "uii18nkeys");
    const noteId = await createNote(request, user.token, {
      title: `UI-I18N-2 hotkey note ${Date.now().toString(36)}`,
      content: "Hotkey regression fixture",
      type: "star",
    });

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1&stableRender=true`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await waitForGraphCanvas(page);

    await page.keyboard.press("f");
    const graphSearch = page.getByTestId("search-box");
    await expect(graphSearch).toBeVisible();
    const searchInput = graphSearch.locator("input");
    await searchInput.click();
    await searchInput.pressSequentially("n", { delay: 30 });
    await expect(searchInput).toHaveValue("n");
    await expect(page.locator(".quick-capture-backdrop")).toHaveCount(0);
    await expect(page.getByTestId("ghost-note-form")).toHaveCount(0);
    await page.keyboard.press("Control+Shift+N");
    await expect(page.locator(".quick-capture-backdrop")).toHaveCount(0);

    const nodePoint = await screenPointForNode(page, noteId);
    await page.mouse.click(nodePoint.x, nodePoint.y, { button: "right" });
    await expect(page.locator(".graph-node-context-menu")).toBeVisible();
    await expect(graphSearch).toHaveCount(0);

    await page.keyboard.press("f");
    await expect(graphSearch).toBeVisible();
    await expect(page.locator(".graph-node-context-menu")).toHaveCount(0);

    await page.getByTestId("notifications-bell").click();
    await expect(page.getByTestId("notifications-panel")).toBeVisible();
    await expect(graphSearch).toHaveCount(0);

    const legendHeader = page.locator(".link-type-legend .legend-header");
    await expect(page.locator(".link-type-legend .legend-content")).toHaveCount(0);
    await legendHeader.click();
    await expect(page.locator(".link-type-legend .legend-content")).toBeVisible();
    await expect(page.getByTestId("notifications-panel")).toHaveCount(0);

    const autoToggle = page.getByTestId("auto-links-toggle");
    await autoToggle.click();
    await autoToggle.click();
    await expect(autoToggle).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator(".link-type-legend .legend-content")).toHaveCount(0);
    await page.screenshot({ path: `${SCREENSHOT_DIR}/exclusive-overlays.png`, fullPage: false });
  });

  test("wrong password shows a localized user error without the machine code as the headline", async ({
    page,
  }) => {
    await page.goto(`${FRONTEND_URL}/auth/login`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await page.locator("#login").fill(`missing_${Date.now().toString(36)}`);
    await page.locator("#password").fill("WrongPassword123!");
    await page.getByRole("button", { name: /^Sign in$/i }).click();

    const alert = page.getByRole("alert");
    await expect(alert).toBeVisible({ timeout: 15_000 });
    await expect(alert).toContainText(/invalid credentials/i);
    await expect(alert).not.toContainText("ERROR: AUTH_ERROR");
    await expect(alert.locator(".error-message")).not.toContainText("AUTH_ERROR");
    await expect(alert.locator("details.error-technical-details")).not.toHaveAttribute("open");
  });
});

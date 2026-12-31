import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
import { openCockpitPanel } from "./helpers/testUtils";

const FRONTEND_URL = process.env.FRONTEND_URL || "http://127.0.0.1:3002";
const BACKEND_URL = process.env.BACKEND_URL || "http://127.0.0.1:18083";
const SCREENSHOT_DIR = "../docs/agents/screenshots/ux-4";

interface ApiUser {
  token: string;
  login: string;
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
  targetId: string
): Promise<void> {
  const response = await request.post(`${BACKEND_URL}/api/v1/links`, {
    data: { source_note_id: sourceId, target_note_id: targetId, link_type: "related", weight: 0.8 },
    headers: auth(token),
  });
  expect(response.ok(), await response.text()).toBeTruthy();
}

async function statsNodeCount(page: Page): Promise<number> {
  const text = await page.getByTestId("graph-stats").locator("strong").first().textContent();
  return Number(text ?? "0");
}

test.describe("UX-4 graph live-use regressions @auth-real", () => {
  test.setTimeout(120_000);

  test("UX-4.1 search and type filter on /graph filter nodes live", async ({ page, request }) => {
    const user = await registerAndApiLogin(page, request, "ux4search");
    const run = Date.now().toString(36);
    const galaxyTitle = `UX4 galaxy ${run}`;
    const kitchenTitle = `UX4 kitchen ${run}`;
    const galaxyId = await createNote(request, user.token, {
      title: galaxyTitle,
      content: "Orbits and telescopes",
      type: "star",
    });
    const kitchenId = await createNote(request, user.token, {
      title: kitchenTitle,
      content: "Shopping and recipes",
      type: "planet",
    });
    await createLink(request, user.token, galaxyId, kitchenId);

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1&stableRender=true`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await openCockpitPanel(page, "top");

    await expect.poll(() => statsNodeCount(page), { timeout: 20_000 }).toBeGreaterThanOrEqual(2);
    const initialCount = await statsNodeCount(page);
    // A fresh account has no Knowledge Core node, so the graph holds exactly
    // the two created notes. Keep the assertion tolerant of seeded system
    // nodes but strict about the visible delta of filtering.
    await page.waitForTimeout(1_500);
    await page
      .locator('[data-testid="cockpit-frame"]')
      .screenshot({ path: `${SCREENSHOT_DIR}/graph-search-before.png` });

    const input = page.getByTestId("top-bar-search-input");
    await input.fill(`galaxy ${run}`);
    await expect.poll(() => statsNodeCount(page), { timeout: 10_000 }).toBe(1);
    await page.waitForTimeout(1_200);
    await page
      .locator('[data-testid="cockpit-frame"]')
      .screenshot({ path: `${SCREENSHOT_DIR}/graph-search-after.png` });

    // A query that matches nothing must visibly empty the canvas — feedback,
    // not a dead control.
    await input.fill(`zz-no-such-note-${run}`);
    await expect.poll(() => statsNodeCount(page), { timeout: 10_000 }).toBe(0);

    // The type filter is the same control family: it was wired to the same
    // noop before the fix (adversarial twin of UX-4.1).
    await input.fill("");
    await expect
      .poll(() => statsNodeCount(page), { timeout: 10_000 })
      .toBeGreaterThanOrEqual(initialCount >= 2 ? 2 : initialCount);
    await page.getByTestId("type-dropdown-toggle").click();
    await page.getByTestId("filter-chip-planet").click();
    await expect.poll(() => statsNodeCount(page), { timeout: 10_000 }).toBe(1);
    await page.waitForTimeout(1_200);
    await page
      .locator('[data-testid="cockpit-frame"]')
      .screenshot({ path: `${SCREENSHOT_DIR}/graph-type-filter-after.png` });
  });

  test("UX-4.2 clicking List on /graph lands on the home list view", async ({ page, request }) => {
    const user = await registerAndApiLogin(page, request, "ux4list");
    const run = Date.now().toString(36);
    const title = `UX4 list intent ${run}`;
    await createNote(request, user.token, {
      title,
      content: "The list intent must survive navigation",
      type: "star",
    });

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await openCockpitPanel(page, "top");

    await page.getByTestId("view-toggle-list").click();

    await expect(page).toHaveURL(new RegExp(`${FRONTEND_URL.replace(/\//g, "\\/")}\\/?$`), {
      timeout: 15_000,
    });
    await expect(page.locator(".splash-screen")).toBeHidden({ timeout: 30_000 });

    // The intent check: the home page must open in list mode, not reload into
    // the graph the user just left.
    const list = page.getByTestId("list-container");
    await expect(list).toBeVisible({ timeout: 20_000 });
    await expect(list).toContainText(title, { timeout: 20_000 });
    await page.waitForTimeout(800);
    await page.screenshot({ path: `${SCREENSHOT_DIR}/graph-list-intent.png`, fullPage: false });
  });

  test("UX-4.3 empty graph state offers a create-note CTA", async ({ page, request }) => {
    await registerAndApiLogin(page, request, "ux4empty");

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });

    const empty = page.getByTestId("graph-empty-state");
    await expect(empty).toBeVisible({ timeout: 20_000 });
    const cta = page.getByTestId("graph-empty-create");
    await expect(cta).toBeVisible();
    await page
      .locator('[data-testid="cockpit-frame"]')
      .screenshot({ path: `${SCREENSHOT_DIR}/graph-empty-cta.png` });

    await cta.click();
    await expect(page.getByRole("dialog")).toBeVisible({ timeout: 10_000 });
  });
});

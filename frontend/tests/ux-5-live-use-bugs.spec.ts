import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
import { openCockpitPanel } from "./helpers/testUtils";

const FRONTEND_URL = process.env.FRONTEND_URL || "http://127.0.0.1:3002";
const BACKEND_URL = process.env.BACKEND_URL || "http://127.0.0.1:18083";
const SCREENSHOT_DIR = "../docs/agents/screenshots/ux-5";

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

test.describe("UX-5 live-use regressions", { tag: ["@auth-real"] }, () => {
  test.setTimeout(120_000);

  test("UX-5.1 /notes shows user notes and opens note details", async ({ page, request }) => {
    const user = await registerAndApiLogin(page, request, "ux5list");
    const run = Date.now().toString(36);
    const starTitle = `UX5 list star ${run}`;
    const cometTitle = `UX5 list comet ${run}`;
    const starId = await createNote(request, user.token, {
      title: starTitle,
      content: "# Research\nA useful visible fragment",
      type: "star",
    });
    await createNote(request, user.token, {
      title: cometTitle,
      content: "Call about the appointment",
      type: "comet",
      due_at: new Date(Date.now() + 86_400_000).toISOString(),
    });

    await page.goto(`${FRONTEND_URL}/notes`, { waitUntil: "networkidle" });

    await expect(page.getByTestId("notes-list-page")).toBeVisible();
    const starRow = page.getByTestId(`notes-list-item-${starId}`);
    await expect(starRow).toContainText(starTitle);
    await expect(starRow).toContainText("Star");
    await expect(starRow).toContainText("A useful visible fragment");
    await expect(page.getByTestId("notes-list-page")).toContainText(cometTitle);
    await page.getByTestId("notes-list-page").screenshot({
      path: `${SCREENSHOT_DIR}/notes-list.png`,
    });

    await page.getByTestId(`notes-list-link-${starId}`).click();
    await expect(page).toHaveURL(new RegExp(`/notes/${starId}$`));
    await expect(page.getByTestId("note-detail-title")).toHaveText(starTitle);
  });

  test("UX-5.1 /notes empty state has a create-note CTA", async ({ page, request }) => {
    await registerAndApiLogin(page, request, "ux5empty");

    await page.goto(`${FRONTEND_URL}/notes`, { waitUntil: "networkidle" });

    await expect(page.getByTestId("notes-list-empty")).toBeVisible();
    const cta = page.getByTestId("notes-list-empty-create");
    await expect(cta).toBeVisible();
    await page.getByTestId("notes-list-empty").screenshot({
      path: `${SCREENSHOT_DIR}/notes-empty.png`,
    });
    await cta.click();
    await expect(page).toHaveURL(/\/notes\/new$/);
  });

  test("UX-5.2 comet panel refreshes after date edit and deletion", async ({ page, request }) => {
    const user = await registerAndApiLogin(page, request, "ux5comet");
    const run = Date.now().toString(36);
    const title = `UX5 live comet ${run}`;
    const cometId = await createNote(request, user.token, {
      title,
      content: "Live panel refresh regression",
      type: "comet",
      due_at: new Date(Date.now() + 2 * 86_400_000).toISOString(),
    });

    await page.goto(`${FRONTEND_URL}/?nocache=1`, { timeout: 60_000, waitUntil: "networkidle" });
    await expect(page.locator(".splash-screen")).toBeHidden({ timeout: 30_000 });
    await openCockpitPanel(page, "left");
    const cometItems = page.locator('[data-testid^="comet-item-"]').filter({ hasText: title });
    await expect(
      page.locator('[data-testid="comet-item-upcoming"]').filter({ hasText: title })
    ).toBeVisible({
      timeout: 20_000,
    });

    const overdueUpdate = await request.put(`${BACKEND_URL}/api/v1/notes/${cometId}`, {
      data: { due_at: new Date(Date.now() - 86_400_000).toISOString() },
      headers: auth(user.token),
    });
    expect(overdueUpdate.ok(), await overdueUpdate.text()).toBeTruthy();
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));

    await expect(
      page.locator('[data-testid="comet-item-overdue"]').filter({ hasText: title })
    ).toBeVisible({
      timeout: 20_000,
    });
    await page.locator('[data-testid="cockpit-left-panel"]').screenshot({
      path: `${SCREENSHOT_DIR}/comets-after-date-update.png`,
    });

    const deleteResponse = await request.delete(`${BACKEND_URL}/api/v1/notes/${cometId}`, {
      headers: auth(user.token),
    });
    expect(deleteResponse.ok(), await deleteResponse.text()).toBeTruthy();
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));

    await expect(cometItems).toHaveCount(0, { timeout: 20_000 });
    await page.locator('[data-testid="cockpit-left-panel"]').screenshot({
      path: `${SCREENSHOT_DIR}/comets-after-delete.png`,
    });
  });

  test("UX-5.4 Ctrl+F opens global search on graph and note pages", async ({ page, request }) => {
    const user = await registerAndApiLogin(page, request, "ux5search");

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    const graphTrigger = page.getByTestId("create-note-button").first();
    await expect(graphTrigger).toBeVisible({ timeout: 20_000 });
    await graphTrigger.focus();
    await page.keyboard.press("Control+F");

    const overlay = page.getByTestId("global-search-overlay");
    await expect(overlay).toBeVisible();
    const overlayInput = overlay.getByTestId("search-input");
    await expect(overlayInput).toBeFocused();
    await overlay.screenshot({ path: `${SCREENSHOT_DIR}/global-search-overlay.png` });

    await page.keyboard.press("Escape");
    await expect(overlay).toBeHidden();
    await expect(graphTrigger).toBeFocused();

    const noteTitle = `UX5 note search host ${Date.now().toString(36)}`;
    const noteId = await createNote(request, user.token, {
      title: noteTitle,
      content: "Host page for the global search shortcut",
      type: "star",
    });
    await page.goto(`${FRONTEND_URL}/notes/${noteId}`, { waitUntil: "networkidle" });
    await expect(page.getByTestId("note-detail-title")).toHaveText(noteTitle);
    await page.keyboard.press("Control+F");
    await expect(overlay).toBeVisible();
    await expect(overlay.getByTestId("search-input")).toBeFocused();

    await overlay.getByTestId("search-input").fill("needle");
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\/search\?q=needle/, { timeout: 15_000 });
    await expect(overlay).toHaveCount(0);

    const pageSearchInput = page.locator('[data-testid="search-input"]').first();
    await expect(pageSearchInput).toBeVisible({ timeout: 15_000 });
    await page.locator("h1").click();
    await page.keyboard.press("Control+F");
    await expect(pageSearchInput).toBeFocused();
    await expect(page.getByTestId("global-search-overlay")).toHaveCount(0);

    await page.goto(`${FRONTEND_URL}/notes/new`, { waitUntil: "networkidle" });
    const titleInput = page.locator('input[name="title"]').first();
    await expect(titleInput).toBeVisible();
    await titleInput.focus();
    await page.keyboard.press("Control+F");
    await expect(page.getByTestId("global-search-overlay")).toHaveCount(0);
  });
});

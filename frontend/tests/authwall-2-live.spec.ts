import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
import { mkdirSync } from "node:fs";

const FRONTEND_URL = process.env.FRONTEND_URL || "http://127.0.0.1:3002";
const BACKEND_URL = process.env.BACKEND_URL || "http://127.0.0.1:18083";
const IMPORT_FIXTURE_BASE = process.env.IMPORT_FIXTURE_BASE || "http://import-fixture";
const SCREENSHOT_DIR = "../docs/agents/screenshots/authwall-2";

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

async function getNoteById(request: APIRequestContext, token: string, id: string): Promise<any> {
  const response = await request.get(`${BACKEND_URL}/api/v1/notes/${id}`, {
    headers: auth(token),
  });
  expect(response.ok(), await response.text()).toBeTruthy();
  const payload = await response.json();
  return payload.data ?? payload;
}

async function listNotes(request: APIRequestContext, token: string): Promise<any[]> {
  const response = await request.get(`${BACKEND_URL}/api/v1/notes?limit=100`, {
    headers: auth(token),
  });
  expect(response.ok(), await response.text()).toBeTruthy();
  const payload = await response.json();
  const container = payload.data ?? payload;
  if (Array.isArray(container)) return container;
  return container.notes ?? [];
}

async function importBatchNote(
  request: APIRequestContext,
  token: string,
  item: Record<string, unknown>
): Promise<{ id: string; response: any }> {
  const response = await request.post(`${BACKEND_URL}/api/v1/import/batch`, {
    data: { notes: [item], links: [] },
    headers: auth(token),
  });
  expect(response.ok(), await response.text()).toBeTruthy();
  const payload = await response.json();
  const data = payload.data ?? payload;
  expect(data.created_notes).toHaveLength(1);
  return { id: data.created_notes[0].id, response: data };
}

test.describe("AUTHWALL-2 live import review @auth-real", () => {
  test.setTimeout(150_000);

  test("mass import reports thin captures, then verify and reject write the two explicit outcomes", async ({
    page,
    request,
  }) => {
    mkdirSync(SCREENSHOT_DIR, { recursive: true });
    const user = await registerAndApiLogin(page, request, "aw2mass");

    await page.goto(`${FRONTEND_URL}/import/bookmarks`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await page
      .locator("textarea#import-list")
      .fill(
        [
          `Thin alpha | ${IMPORT_FIXTURE_BASE}/thin-alpha.html`,
          `Thin beta | ${IMPORT_FIXTURE_BASE}/thin-beta.html`,
          `Substantial | ${IMPORT_FIXTURE_BASE}/substantial.html`,
        ].join("\n")
      );
    await page.getByTestId("preview-import").click();

    await expect(page.locator(".preview-table tbody tr")).toHaveCount(3, { timeout: 30_000 });
    await expect(page.locator(".preview-table tbody tr .badge.error")).toHaveCount(0);
    await page.getByTestId("start-import").click();

    await expect(page.getByTestId("mass-review-notice")).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId("mass-review-notice")).toContainText("2");
    await expect(page.getByTestId("mass-review-notice")).toContainText("automatic links");
    await page
      .getByTestId("mass-review-notice")
      .screenshot({ path: `${SCREENSHOT_DIR}/mass-review-notice.png` });

    await page.getByTestId("mass-review-now").click();
    const rows = page.locator('[data-testid^="import-review-item-"]');
    await expect(rows).toHaveCount(2);
    await expect(rows.filter({ hasText: "Thin Alpha Fixture" })).toHaveCount(1);
    await expect(rows.filter({ hasText: "Thin Beta Fixture" })).toHaveCount(1);
    await expect(page.locator('[data-testid^="import-review-open-"]')).toHaveCount(2);
    await expect(page.locator("text=short imported text")).toHaveCount(2);
    await page.screenshot({ path: `${SCREENSHOT_DIR}/mass-review-list.png`, fullPage: false });

    const alphaRow = rows.filter({ hasText: "Thin Alpha Fixture" });
    await alphaRow.locator('input[type="checkbox"]').check();
    await page.getByTestId("import-review-confirm").click();
    await expect(rows.filter({ hasText: "Thin Alpha Fixture" })).toHaveCount(0, {
      timeout: 15_000,
    });

    const betaRow = rows.filter({ hasText: "Thin Beta Fixture" });
    await betaRow.locator('input[type="checkbox"]').check();
    await page.getByTestId("import-review-reject").click();
    await expect(rows.filter({ hasText: "Thin Beta Fixture" })).toHaveCount(0, { timeout: 15_000 });
    await page.screenshot({ path: `${SCREENSHOT_DIR}/mass-review-complete.png`, fullPage: false });

    const notes = await listNotes(request, user.token);
    const alpha = notes.find((n) => n.title === "Thin Alpha Fixture");
    const beta = notes.find((n) => n.title === "Thin Beta Fixture");
    const substantial = notes.find((n) => n.title === "Substantial Fixture");
    expect(alpha, "alpha note missing from backend").toBeTruthy();
    expect(beta, "beta note missing from backend").toBeTruthy();
    expect(substantial, "substantial note missing from backend").toBeTruthy();
    expect(alpha.is_imported).toBe(true);
    expect(beta.is_imported).toBe(true);
    expect(substantial.is_imported).toBe(true);
    expect(alpha.content_status ?? null).toBeNull();
    expect(beta.content_status).toBe("unavailable");
    expect(substantial.content_status ?? null).toBeNull();
  });

  test("standalone edit preserves needs_review by default and clears it only after explicit verification", async ({
    page,
    request,
  }) => {
    mkdirSync(SCREENSHOT_DIR, { recursive: true });
    const user = await registerAndApiLogin(page, request, "aw2edit");
    const sourceUrl = "https://source.example/direct-thin";
    const imported = await importBatchNote(request, user.token, {
      title: "Direct thin import",
      content: `## [Direct thin import](${sourceUrl})\n\nshort useful capture`,
      type: "asteroid",
      source_url: sourceUrl,
    });
    expect(imported.response.needs_review).toBe(1);
    expect(imported.response.created_notes[0].content_status).toBe("needs_review");

    await page.goto(`${FRONTEND_URL}/notes/${imported.id}/edit`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await expect(page.getByTestId("page-review-fields")).toBeVisible();
    await expect(page.getByTestId("page-review-leave")).toBeChecked();
    await page
      .locator('textarea[name="content"]')
      .fill(
        `## [Direct thin import](${sourceUrl})\n\nshort useful capture\n\nformatting-only edit`
      );
    await page.screenshot({ path: `${SCREENSHOT_DIR}/edit-review-default.png`, fullPage: false });
    await page.locator('button[type="submit"]').click();
    await page.waitForURL(new RegExp(`/notes/${imported.id}$`), { timeout: 15_000 });

    let saved = await getNoteById(request, user.token, imported.id);
    expect(saved.content_status).toBe("needs_review");

    await page.goto(`${FRONTEND_URL}/notes/${imported.id}/edit`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await expect(page.getByTestId("page-review-fields")).toBeVisible();
    await page.getByTestId("page-review-verify").check();
    await page.screenshot({ path: `${SCREENSHOT_DIR}/edit-review-verify.png`, fullPage: false });
    await page.locator('button[type="submit"]').click();
    await page.waitForURL(new RegExp(`/notes/${imported.id}$`), { timeout: 15_000 });

    saved = await getNoteById(request, user.token, imported.id);
    expect(saved.content_status ?? null).toBeNull();
  });

  test("bookmarklet success surfaces the same explicit review list for a short capture", async ({
    page,
    request,
  }) => {
    mkdirSync(SCREENSHOT_DIR, { recursive: true });
    await registerAndApiLogin(page, request, "aw2bookmark");

    const title = `AUTHWALL bookmark ${Date.now().toString(36)}`;
    await page.goto(
      `${FRONTEND_URL}/import?title=${encodeURIComponent(title)}&url=${encodeURIComponent("https://example.com/short-capture")}&text=${encodeURIComponent("short capture")}`,
      { timeout: 60_000, waitUntil: "networkidle" }
    );

    await expect(page.getByTestId("bookmarklet-review-notice")).toBeVisible({ timeout: 20_000 });
    await page.getByTestId("bookmarklet-review-now").click();
    await expect(page.getByTestId("import-review-panel")).toBeVisible();
    await expect(page.locator('[data-testid^="import-review-item-"]')).toHaveCount(1);
    await expect(page.locator("text=reviewed")).toHaveCount(1);
    await expect(page.locator("text=short imported text")).toHaveCount(1);
    await expect(page.locator('[data-testid^="import-review-open-"]')).toHaveCount(1);
    await page.screenshot({ path: `${SCREENSHOT_DIR}/bookmarklet-review.png`, fullPage: false });
  });
});

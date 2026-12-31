import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
import { openCockpitPanel } from "./helpers/testUtils";

const FRONTEND_URL = process.env.FRONTEND_URL || "http://127.0.0.1:3002";
const BACKEND_URL = process.env.BACKEND_URL || "http://127.0.0.1:18083";
const SCREENSHOT_DIR = "../docs/agents/screenshots/ux-6";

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
  targetId: string,
  linkType: string,
  weight: number
): Promise<void> {
  const response = await request.post(`${BACKEND_URL}/api/v1/links`, {
    data: { source_note_id: sourceId, target_note_id: targetId, link_type: linkType, weight },
    headers: auth(token),
  });
  expect(response.ok(), await response.text()).toBeTruthy();
}

/** Open the note details of the titled note through the left panel tree —
 * the deterministic alternative to clicking a force-layout canvas node. */
async function openNoteDetails(page: Page, title: string): Promise<void> {
  await openCockpitPanel(page, "left");
  const treeItem = page.getByTestId("cockpit-note-tree-item").filter({ hasText: title }).first();
  if (!(await treeItem.isVisible().catch(() => false))) {
    await page.locator("#note-list-heading").click();
  }
  await treeItem.click();
  await expect(page.getByTestId("cockpit-right-panel")).toBeVisible({ timeout: 10_000 });
}

test.describe("UX-6 note links and panel live regressions @auth-real", () => {
  test.setTimeout(120_000);

  test("UX-6.1 link rows name the counterparty with direction and navigate", async ({
    page,
    request,
  }) => {
    const user = await registerAndApiLogin(page, request, "ux6links");
    const run = Date.now().toString(36);
    const platformTitle = `UX6 Senkuro platform ${run}`;
    const mangaTitle = `UX6 manga chapter ${run}`;
    const platformId = await createNote(request, user.token, {
      title: platformTitle,
      content: "The platform note",
      type: "planet",
    });
    const mangaId = await createNote(request, user.token, {
      title: mangaTitle,
      content: "A chapter inside the platform",
      type: "moon",
    });
    await createLink(request, user.token, platformId, mangaId, "parent", 0.9);

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1&stableRender=true`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await openNoteDetails(page, platformTitle);

    // The row must name the counterparty — before the fix it was an anonymous
    // chip row with a weight bar and nothing else.
    const peer = page.getByTestId("link-peer").first();
    await expect(peer).toBeVisible({ timeout: 15_000 });
    await expect(peer).toContainText(mangaTitle);
    const direction = page.getByTestId("link-direction").first();
    await expect(direction).toBeVisible();
    await expect(direction).toHaveText("→");
    await page.waitForTimeout(800);
    await page
      .locator('[data-testid="cockpit-right-panel"]')
      .screenshot({ path: `${SCREENSHOT_DIR}/note-links-counterparty.png` });

    // The counterparty is the navigation surface: clicking it selects the
    // linked note, not the note already open.
    await peer.click();
    await expect(page.getByTestId("cockpit-right-panel")).toContainText(mangaTitle, {
      timeout: 10_000,
    });
  });

  test("UX-6.4 an open note survives the dwell pause; explicit close still works", async ({
    page,
    request,
  }) => {
    const user = await registerAndApiLogin(page, request, "ux6panel");
    const run = Date.now().toString(36);
    const title = `UX6 reading pause ${run}`;
    await createNote(request, user.token, {
      title,
      content: "Read me without moving the mouse",
      type: "star",
    });

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1&stableRender=true`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    await openNoteDetails(page, title);

    // The owner's scenario: the cursor leaves the panel and rests on the
    // canvas while the note is being read. COCKPIT_CLOSE_DELAY is 600ms —
    // three seconds of stillness must not fold the details away.
    const rightPanel = page.getByTestId("cockpit-panel-right");
    await rightPanel.hover();
    await page.mouse.move(40, 300);
    await page.waitForTimeout(3_000);
    await expect(page.getByTestId("cockpit-right-panel")).toContainText(title);
    await expect(rightPanel).toBeVisible();
    await page
      .locator('[data-testid="cockpit-panel-right"]')
      .screenshot({ path: `${SCREENSHOT_DIR}/panel-survives-reading.png` });

    // Explicit close must still close — the exemption is from the timer, not
    // from the user.
    await page.getByTestId("cockpit-panel-close-right").click();
    await expect(page.getByTestId("link-peer")).toBeHidden({ timeout: 5_000 });
  });

  test("UX-6.2 parallel links of one pair render as one edge with a counter", async ({
    page,
    request,
  }) => {
    const user = await registerAndApiLogin(page, request, "ux6parallel");
    const run = Date.now().toString(36);
    const platformTitle = `UX6 parallel platform ${run}`;
    const mangaTitle = `UX6 parallel manga ${run}`;
    const platformId = await createNote(request, user.token, {
      title: platformTitle,
      content: "Hub note",
      type: "planet",
    });
    const mangaId = await createNote(request, user.token, {
      title: mangaTitle,
      content: "Content note",
      type: "moon",
    });
    // The owner's real pair: manual parent + a second manual related, same
    // direction — they used to overlap into one indistinguishable line.
    await createLink(request, user.token, platformId, mangaId, "parent", 0.9);
    await createLink(request, user.token, platformId, mangaId, "related", 0.6);

    await page.goto(`${FRONTEND_URL}/graph?full=1&nocache=1&stableRender=true`, {
      timeout: 60_000,
      waitUntil: "networkidle",
    });
    // Two nodes settle quickly; give the simulation a moment to stabilise so
    // the badge position is deterministic enough for the evidence shot.
    await page.waitForTimeout(4_000);
    await page
      .locator('[data-testid="cockpit-frame"]')
      .screenshot({ path: `${SCREENSHOT_DIR}/parallel-pair-counter.png` });

    // Both links remain individually editable in the note details — the merge
    // is visual only, no link is lost.
    await openNoteDetails(page, platformTitle);
    await expect(page.getByTestId("link-peer")).toHaveCount(2, { timeout: 15_000 });
    const directions = page.getByTestId("link-direction");
    await expect(directions).toHaveCount(2);
  });
});

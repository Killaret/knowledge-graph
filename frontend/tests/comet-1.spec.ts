import { test, expect, type APIRequestContext, type Locator, type Page } from "@playwright/test";

const FRONTEND_URL = process.env.FRONTEND_URL || "http://127.0.0.1:3002";
const BACKEND_URL = process.env.BACKEND_URL || "http://127.0.0.1:18083";

/**
 * COMET-1 stage F — live test-stack verification.
 * Self-seeding: creates its own comets through the API, then verifies
 * reminder delivery, .ics export, the upcoming list, archive suggestion
 * and captures graph screenshots for MANUAL_TEST_FEEDBACK.md.
 */

async function createComet(
  request: APIRequestContext,
  title: string,
  extra: Record<string, unknown> = {}
): Promise<string> {
  const res = await request.post(`${BACKEND_URL}/api/v1/notes`, {
    data: { title, type: "comet", ...extra },
  });
  expect(res.ok()).toBeTruthy();
  const body = await res.json();
  return body.data.id as string;
}

/**
 * Center one graph node at maximum useful zoom and capture it. The overview
 * frame proves the graph renders, but comet urgency is a glyph-level metaphor
 * and is illegible at the auto-fit scale.
 */
async function captureCometCloseup(
  page: Page,
  canvas: Locator,
  title: string,
  path: string
): Promise<void> {
  const box = await canvas.boundingBox();
  expect(box).toBeTruthy();

  const found = await page.evaluate(
    ({ title: wantedTitle, width, height }) => {
      const graph = (window as any).__graphCanvas;
      const node = graph
        .getSimulationNodes()
        .find((candidate: { title?: string }) => candidate.title === wantedTitle);
      if (!node) return false;

      // Keep the glyph in the left-center clear zone: the deletion black
      // hole grows with zoom and would cover a perfectly centered node.
      const k = 2.2;
      graph.transform.k = k;
      graph.transform.x = width * 0.35 - node.x * k;
      graph.transform.y = height * 0.45 - node.y * k;
      return true;
    },
    { title, width: box!.width, height: box!.height }
  );
  expect(found).toBeTruthy();

  await page.waitForTimeout(150); // one rendered frame after the camera move

  // Crop around the glyph. A full-canvas frame even at k=2.2 is too small to
  // prove the metaphor; the crop keeps the tail, head and title readable.
  const point = await page.evaluate((wantedTitle) => {
    const graph = (window as any).__graphCanvas;
    const node = graph
      .getSimulationNodes()
      .find((candidate: { title?: string }) => candidate.title === wantedTitle);
    if (!node) return null;
    return {
      x: node.x * graph.transform.k + graph.transform.x,
      y: node.y * graph.transform.k + graph.transform.y,
    };
  }, title);
  expect(point).toBeTruthy();
  await page.screenshot({
    path,
    clip: {
      x: Math.max(0, box!.x + point!.x - 300),
      y: Math.max(0, box!.y + point!.y - 150),
      width: 520,
      height: 300,
    },
  });
}

test.describe("COMET-1 stage F (live stack)", () => {
  test.setTimeout(180_000);

  test("reminder fires, .ics exports, archive suggestion converts to debris @live-stack", async ({
    page,
    request,
  }) => {
    const now = Date.now();
    const run = now.toString(36); // unique titles — repeat runs leave comets behind
    const iso = (offsetMs: number) => new Date(now + offsetMs).toISOString();

    // Reminder comet: remind_at ≈ now + 50s (due −120s + 70s remind_before).
    const remindId = await createComet(request, `COMET-F live reminder ${run}`, {
      due_at: iso(120_000),
      remind_before_seconds: 70,
    });
    const pastTitle = `COMET-F live past ${run}`;
    const pastId = await createComet(request, pastTitle, { due_at: iso(-86_400_000) });
    // One metaphor comet changes its due date in place. Same id means the
    // renderer's deterministic size variation is constant, so far/soon/past
    // screenshots compare the date-driven glyph rather than node-to-node noise.
    const metaphorTitle = `COMET-F live metaphor ${run}`;
    const metaphorId = await createComet(request, metaphorTitle, {
      due_at: iso(30 * 86_400_000),
    });
    await createComet(request, `COMET-F live undated ${run}`);

    // .ics export: VEVENT in UTC + VALARM.
    const ics = await request.get(`${BACKEND_URL}/api/v1/notes/${remindId}/calendar.ics`);
    expect(ics.ok()).toBeTruthy();
    expect(ics.headers()["content-type"]).toContain("text/calendar");
    const icsText = await ics.text();
    expect(icsText).toContain("BEGIN:VEVENT");
    expect(icsText).toContain("TRIGGER:-PT70S");

    // Open the application before remind_at passes. The first notifications
    // poll is the baseline; the reminder must arrive as a toast on a later poll.
    await page.goto(`${FRONTEND_URL}/`, { timeout: 60_000, waitUntil: "networkidle" });
    await expect(page.locator(".splash-screen")).toBeHidden({ timeout: 30_000 });

    const reminderToast = page.locator(".toast-notification", {
      hasText: `COMET-F live reminder ${run}`,
    });
    await expect(reminderToast).toBeVisible({ timeout: 110_000 });
    await reminderToast.screenshot({
      path: "../docs/agents/screenshots/comet-1/reminder-toast.png",
    });

    // The bell carries an unread count and opens the «Reminders» list.
    await expect(page.getByTestId("notifications-unread-count")).toBeVisible();
    await page.getByTestId("notifications-bell").click();
    const notificationsPanel = page.getByTestId("notifications-panel");
    await expect(notificationsPanel).toBeVisible();
    await expect(notificationsPanel).toContainText(`COMET-F live reminder ${run}`);
    await notificationsPanel.screenshot({
      path: "../docs/agents/screenshots/comet-1/notifications-list.png",
    });
    const reminderRow = notificationsPanel
      .getByTestId("notification-item")
      .filter({ hasText: `COMET-F live reminder ${run}` });
    await reminderRow.getByTestId("notification-mark-read").click();
    await expect(page.getByTestId("notifications-unread-count")).toBeHidden();
    await page.getByTestId("notifications-bell").click();

    // UI: upcoming list groups, .ics button, archive suggestion.
    const panel = page.locator('[data-testid="cockpit-left-panel"]');
    await expect(page.locator('[data-testid="comet-item-overdue"]').first()).toBeVisible({
      timeout: 30_000,
    });
    await expect(page.locator('[data-testid="comet-item-undated"]').first()).toBeVisible();
    await panel.screenshot({ path: "../docs/agents/screenshots/comet-1/upcoming-panel.png" });

    // Graph metaphor: canvas with urgent/far/past/undated comets.
    const canvas = page.locator('[data-testid="graph-canvas"]');
    await expect(canvas).toBeVisible({ timeout: 30_000 });
    await page.waitForTimeout(6_000); // let the force layout settle
    await canvas.screenshot({ path: "../docs/agents/screenshots/comet-1/graph-comets.png" });
    await captureCometCloseup(
      page,
      canvas,
      metaphorTitle,
      "../docs/agents/screenshots/comet-1/graph-comet-far.png"
    );

    const updateDue = async (dueAt: string) => {
      const updated = await request.put(`${BACKEND_URL}/api/v1/notes/${metaphorId}`, {
        data: { due_at: dueAt },
      });
      expect(updated.ok()).toBeTruthy();

      // Graph-service invalidation is asynchronous (transactional outbox →
      // worker → Redis subscriber). Reloading immediately can win the race and
      // reuse the pre-update cache, so wait until the service actually serves
      // the new date before opening the page again.
      await expect
        .poll(
          async () => {
            const graphResponse = await request.get(
              `${FRONTEND_URL}/graph-service/api/v1/graph/full`
            );
            if (!graphResponse.ok()) return null;
            const body = await graphResponse.json();
            const nodes = body.data?.nodes ?? body.nodes ?? [];
            return nodes.find((node: { id: string }) => node.id === metaphorId)?.due_at ?? null;
          },
          { timeout: 15_000, intervals: [500, 1_000] }
        )
        .toBe(dueAt);

      await page.reload({ timeout: 60_000, waitUntil: "networkidle" });
      await expect(page.locator(".splash-screen")).toBeHidden({ timeout: 30_000 });
      await expect(canvas).toBeVisible({ timeout: 30_000 });
      await page.waitForTimeout(4_000); // let the reloaded layout settle
    };

    await updateDue(iso(6 * 3600_000));
    await captureCometCloseup(
      page,
      canvas,
      metaphorTitle,
      "../docs/agents/screenshots/comet-1/graph-comet-soon.png"
    );
    await updateDue(iso(-86_400_000));
    await captureCometCloseup(
      page,
      canvas,
      metaphorTitle,
      "../docs/agents/screenshots/comet-1/graph-comet-past.png"
    );

    // Past-due comet offers archive; click converts to debris and closes the offer.
    // The overdue item may sit below the panel's internal scroll — dispatch the
    // click directly instead of relying on Playwright's viewport scroll.
    await page
      .locator('[data-testid="comet-item-overdue"]', { hasText: pastTitle })
      .first()
      .dispatchEvent("click");
    const details = page.locator('[data-testid="cockpit-note-details"]');
    const suggestion = page.locator('[data-testid="comet-archive-suggestion"]');
    await expect(suggestion).toBeVisible({ timeout: 15_000 });
    await details.screenshot({ path: "../docs/agents/screenshots/comet-1/archive-suggestion.png" });
    await page.locator('[data-testid="comet-archive-btn"]').click();
    await expect(suggestion).toBeHidden({ timeout: 15_000 });

    // The converted note left the comet groups.
    const comets = await request.get(`${BACKEND_URL}/api/v1/notes/comets`);
    const cometsBody = await comets.json();
    const groups = cometsBody.data ?? cometsBody;
    const allIds = [
      ...(groups.overdue ?? []),
      ...(groups.upcoming ?? []),
      ...(groups.undated ?? []),
    ].map((n: { id: string }) => n.id);
    expect(allIds).not.toContain(pastId);
  });
});

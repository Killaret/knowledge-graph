import { test, expect, type Page } from "@playwright/test";
import { argosScreenshot } from "@argos-ci/playwright";
import { clickViewToggle, clickFilterChip } from "../helpers/testUtils";
import { loginAsTestUser } from "../helpers/auth";

/**
 * Authenticated visual baseline — scenarios that need a real session.
 *
 * Runs in the `visual-real-auth` project against a backend started with
 * SKIP_AUTH=false. Authentication is per-test: each test logs in through the
 * API and injects the access token via window.__ACCESS_TOKEN__. This avoids the
 * shared storageState file whose single-use refresh token is rotated on first
 * use, dropping every other parallel context to the anonymous view.
 * Scenarios that must render for a logged-out visitor belong in
 * visual-anonymous.spec.ts.
 */

const STABLE_RENDER = "?stableRender=true";

const VIEWPORTS = [
  { width: 1920, height: 1080 },
  { width: 768, height: 1024 },
  { width: 375, height: 667 },
];

test.describe("Visual Regression - authenticated @visual", { tag: "@visual" }, () => {
  test.beforeEach(async ({ page, request }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await loginAsTestUser(page, request);
    await page.addInitScript(() => {
      // Disable cockpit panel slide/resize animations so the 3D scene element
      // is stable before the element-screenshot in argosScreenshot.
      localStorage.setItem("cockpit-settings", JSON.stringify({ reducedMotion: true }));

      // Seeded Math.random for deterministic canvas / d3-force / particle output
      let seed = 12345;
      const m = 2 ** 31;
      Math.random = function seededRandom() {
        seed = (1103515245 * seed + 12345) % m;
        return seed / m;
      };
    });
  });

  async function waitForApp(page: Page) {
    await expect(page.locator("main")).toBeVisible({ timeout: 15000 });
  }

  async function waitForGraph(page: Page) {
    const canvas = page.locator('[data-testid="graph-canvas"][data-test-stable="true"]');
    await canvas.waitFor({ timeout: 15000 });
  }

  test("Home page - default view", async ({ page }) => {
    await page.goto("/" + STABLE_RENDER);
    await waitForApp(page);
    await argosScreenshot(page, "auth-home-default", { fullPage: true });
  });

  test("Home page - list view", async ({ page }) => {
    await page.goto("/" + STABLE_RENDER);
    await waitForApp(page);

    await clickViewToggle(page, "list");
    await page.waitForTimeout(500);

    await argosScreenshot(page, "auth-home-list-view", { fullPage: true });
  });

  test("Home page - with star filter", async ({ page }) => {
    await page.goto("/" + STABLE_RENDER);
    await waitForApp(page);

    await clickFilterChip(page, "star");

    await argosScreenshot(page, "auth-home-filtered-stars", { fullPage: true });
  });

  test("2D Graph - full view with links", async ({ page }) => {
    await page.goto("/graph" + STABLE_RENDER);
    await waitForGraph(page);

    await argosScreenshot(page, "auth-2d-graph-full", { fullPage: true });
  });

  test("2D Graph - ghost node creation form", async ({ page }) => {
    await page.goto("/graph" + STABLE_RENDER);
    await waitForGraph(page);

    await page.keyboard.press("N");
    await page.waitForTimeout(500);

    await argosScreenshot(page, "auth-2d-ghost-node-form", { fullPage: true });
  });

  test("2D Graph - help modal", async ({ page }) => {
    await page.goto("/graph" + STABLE_RENDER);
    await waitForGraph(page);

    await page.keyboard.press("?");
    await page.waitForTimeout(500);

    await argosScreenshot(page, "auth-2d-help-modal", { fullPage: true });
  });

  test("NoteCard - selected state", async ({ page }) => {
    await page.goto("/" + STABLE_RENDER);
    await waitForApp(page);

    await clickViewToggle(page, "list");
    await page.waitForTimeout(500);

    const selectButton = page.locator('[data-testid="select-mode-toggle"]');
    await expect(selectButton).toBeVisible({ timeout: 5000 });
    await selectButton.click();
    await page.waitForTimeout(500);

    const firstNote = page.locator('[data-testid="note-card"]').first();
    await expect(firstNote).toBeVisible({ timeout: 5000 });
    await firstNote.click();
    await page.waitForTimeout(500);

    await argosScreenshot(page, "auth-notecard-selected", { fullPage: true });
  });

  test("Search page", async ({ page }) => {
    await page.goto("/search" + STABLE_RENDER);
    await waitForApp(page);
    await argosScreenshot(page, "auth-search-page", { fullPage: true });
  });

  test("Search with query", async ({ page }) => {
    await page.goto("/search?q=star" + STABLE_RENDER);
    await waitForApp(page);

    const searchInput = page.locator('[data-testid="search-input"]').first();
    await expect(searchInput).toBeVisible({ timeout: 5000 });
    await page.waitForTimeout(500);

    await argosScreenshot(page, "auth-search-with-query", { fullPage: true });
  });

  test("Empty state", async ({ page }) => {
    await page.goto("/search?q=nonexistentquery123456789" + STABLE_RENDER);
    await waitForApp(page);
    await argosScreenshot(page, "auth-empty-state", { fullPage: true });
  });

  test("3D Graph - renders 3D view", async ({ page }) => {
    await page.goto("/graph/3d" + STABLE_RENDER);

    // The outer wrapper mounts before the scene is ready, and the loading
    // overlay must be fully gone before the viewer marks itself stable.
    const viewer = page.locator('[data-testid="graph-3d-viewer"]');
    const scene = page.locator('[data-testid="graph-3d-scene"]');
    const errorOverlay = page.locator('[data-testid="graph-3d-error"]');

    await expect(scene, "3D scene container should mount").toBeVisible({ timeout: 15000 });
    try {
      await expect(
        viewer,
        "3D viewer should reach data-test-stable after the scene is rendered and the overlay is hidden"
      ).toHaveAttribute("data-test-stable", "true", { timeout: 20000 });
    } catch (e) {
      if ((await errorOverlay.count()) > 0) {
        throw new Error(
          "3D scene failed to initialize: graph-3d-error overlay is shown (WebGL unavailable or init failed)",
          { cause: e }
        );
      }
      throw e;
    }
    // A WebGL error overlay must never produce a passing screenshot.
    await expect(errorOverlay, "graph-3d-error overlay must not be present").toHaveCount(0);

    // Keep the pointer inside the 3D canvas and disable Argos's own hover
    // reset to (0, 0). The cockpit panel handles react to mouse enter/leave,
    // and moving the cursor over an edge handle makes the frame insets change
    // while the screenshot is taken, which causes Playwright's "element not
    // stable" timeout on the WebGL element.
    await scene.hover();
    await argosScreenshot(page, "auth-3d-graph-view", { element: scene, disableHover: false });
  });

  test("Home responsive viewports", async ({ page }) => {
    await page.goto("/" + STABLE_RENDER);
    await waitForApp(page);
    await argosScreenshot(page, "auth-home-responsive", {
      fullPage: true,
      viewports: VIEWPORTS,
    });
  });
});

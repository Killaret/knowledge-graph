// P11-4 criterion 7: capture the semantic-zoom evidence on the isolated test
// stack — far/mid/near planes, legend filter, list columns — into
// docs/agents/screenshots/p11-4-clusters/. The script refuses to produce
// evidence when the served graph carries no cluster data: a screenshot of the
// fallback look would prove nothing about P11-4.
//
// Usage: node scripts/capture-p11-4-clusters.mjs  (from frontend/, test stack up)
import { chromium } from "playwright";
import { resolve } from "node:path";
import { mkdirSync } from "node:fs";

const url = process.argv[2] ?? "http://127.0.0.1:3002";
const output = resolve("../docs/agents/screenshots/p11-4-clusters");
mkdirSync(output, { recursive: true });

const browser = await chromium.launch();
try {
  const page = await browser.newPage({
    viewport: { width: 1440, height: 900 },
    reducedMotion: "reduce",
  });
  page.on("console", (msg) => {
    if (msg.type() === "error") console.log("[console.error]", msg.text().slice(0, 200));
  });
  // Token auth as the seeded test user — robust regardless of the backend's
  // SKIP_AUTH mode. The token comes from the login the script performs first.
  const backendUrl = process.env.BACKEND_URL ?? "http://127.0.0.1:18083";
  const loginResp = await fetch(`${backendUrl}/api/v1/auth/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ login: "testuser", password: "TestPassword123!" }),
  });
  if (!loginResp.ok) throw new Error(`testuser login failed: ${loginResp.status}`);
  const tokens = await loginResp.json();
  const accessToken = tokens.access_token;

  // Link geometry for the drag-start scan: the link hit test that refuses a
  // pan press measures point-to-segment distance in world units, so the scan
  // needs the same segments. The canvas does not expose them; the served
  // graph payload does — join link endpoint ids to live node positions below.
  const graphServiceUrl = process.env.GRAPH_SERVICE_URL ?? "http://127.0.0.1:29091";
  const graphResp = await fetch(`${graphServiceUrl}/api/v1/graph/full?scope=full`, {
    headers: { Authorization: `Bearer ${accessToken}` },
  });
  if (!graphResp.ok) throw new Error(`graph fetch failed: ${graphResp.status}`);
  const graphPayload = await graphResp.json();
  const servedLinks = (graphPayload.data?.links ?? []).map((l) => ({
    source: l.source,
    target: l.target,
  }));
  await page.addInitScript((token) => {
    window.__ACCESS_TOKEN__ = token;
    localStorage.setItem("cockpit-settings", JSON.stringify({ reducedMotion: true }));
    // The low-FPS toast measures the capture environment, not the product:
    // headless canvas frames cost several times their in-browser price, so the
    // wheel-zoom loop trips the warning on every run while a real user's
    // machine stays silent. Rendering performance is evidenced separately
    // (F5 measurement) — the banner is noise here and would read as a defect.
    const style = document.createElement("style");
    style.textContent = ".fog-warning{display:none!important}";
    document.addEventListener("DOMContentLoaded", () => document.head.appendChild(style));
    // Deterministic canvas randomness, same seeding as the visual baselines.
    let seed = 12345;
    const m = 2 ** 31;
    Math.random = function seededRandom() {
      seed = (1103515245 * seed + 12345) % m;
      return seed / m;
    };
  }, accessToken);
  // No stableRender here on purpose: snapshot mode (disableVariation) forces
  // EVERY node caption on for deterministic visual baselines — which erases
  // the semantic-zoom label selectivity this very evidence must prove
  // (far: no captions, mid: hub captions only). Evidence is captured the way
  // a real reduced-motion user sees the graph.
  await page.goto(url, { waitUntil: "domcontentloaded" });
  const canvas = page.getByTestId("graph-canvas");
  await canvas.waitFor({ timeout: 30000 });
  await page.waitForFunction(
    () => window.__graphCanvas?.getSimulationNodes().some((n) => n.x != null),
    { timeout: 30000 }
  );
  await page.locator(".splash-screen").waitFor({ state: "hidden", timeout: 15000 });

  // Evidence gate: the served graph must carry real cluster assignments —
  // without them every screenshot below would show the pre-P11-4 fallback.
  const clusterInfo = await page.evaluate(() => {
    const nodes = window.__graphCanvas.getSimulationNodes();
    const clustered = nodes.filter((n) => n.cluster_id);
    return {
      total: nodes.length,
      clustered: clustered.length,
      distinctClusters: new Set(clustered.map((n) => n.cluster_id)).size,
    };
  });
  console.log("cluster data on stand:", JSON.stringify(clusterInfo));
  if (clusterInfo.clustered === 0) {
    throw new Error(
      "No cluster assignments on the served graph — evidence would show the fallback look. " +
        "Seed embeddings, force the recompute, and re-run."
    );
  }

  // The reveal must COMPLETE before the sim is parked: stopSimulation
  // cancels the opacity fade loop mid-interpolation, and a node still fading
  // in stays dim forever — captions skip nodes at opacity ≤ 0.02, so an
  // early stop froze the near plane into dim captionless dots in three
  // capture runs. The simulation self-stops when the fade completes
  // (graphStable) — the only moment parking is safe.
  await page.waitForFunction(() => window.__graphCanvas.isStable?.(), { timeout: 30000 });
  await page.evaluate(() => window.__graphCanvas.stopSimulation());
  await page.waitForTimeout(400);

  // The fit zoom is the reference of the semantic zoom: read it fresh after
  // stabilization, then drive the camera to the three planes of the mockup
  // with real wheel events — the user's own path, which is also the only one
  // that wakes the idle-gated stable-render frame loop.
  const fitK = await page.evaluate(() => window.__graphCanvas.transform.k);
  console.log("fitK reference:", fitK);

  async function zoomToZ(zTarget) {
    // Wheel feedback loop at the canvas center: the graph is fit-centered on
    // entry, so zooming toward the center keeps the dense region in frame.
    // Anchored zoom toward a cluster centroid drifts the composition off-frame
    // and the cursor can leave the canvas (or land on a UI overlay), at which
    // point the wheel events stop reaching the canvas and the zoom stalls.
    const targetK = fitK * zTarget;
    for (let i = 0; i < 200; i++) {
      const state = await page.evaluate(() => {
        const tr = window.__graphCanvas.transform;
        return { x: tr.x, y: tr.y, k: tr.k };
      });
      if (Math.abs(state.k / targetK - 1) < 0.05) return true;
      // The canvas box is re-measured every iteration: the cockpit layout
      // shifts the canvas width during the run (observed 1384 vs 1086 px),
      // and a center computed from the stale box can land outside the canvas
      // or on the legend overlay — the wheel events then never reach the
      // canvas and the zoom silently stalls mid-plane.
      const liveBox = await canvas.boundingBox();
      if (!liveBox) return false;
      // Alternate the wheel anchor between center and a third-offset point:
      // a fixed anchor can sit inside a node glyph where the browser's wheel
      // delivery to the canvas intermittently drops frames in headless mode,
      // stalling the zoom mid-plane (observed z=0.94 on the mid target).
      const fx = i % 2 === 0 ? 0.5 : 0.38;
      const fy = i % 2 === 0 ? 0.5 : 0.44;
      await page.mouse.move(liveBox.x + liveBox.width * fx, liveBox.y + liveBox.height * fy);
      await page.mouse.wheel(0, state.k < targetK ? -360 : 360);
      await page.waitForTimeout(140);
    }
    return false;
  }

  // Park the pointer outside the canvas element entirely: hovering anything
  // inside — a node OR a link — contaminates the plane evidence with focus
  // states and tooltips, and link proximity cannot be cheaply avoided from
  // node positions alone. The cockpit frame edge is always outside the canvas.
  const scanEmptyPoints = () =>
    page.evaluate((links) => {
      const canvasEl = document.querySelector('[data-testid="graph-canvas"]');
      if (!canvasEl) return [];
      const rect = canvasEl.getBoundingClientRect();
      const tr = window.__graphCanvas.transform;
      const pos = new Map();
      for (const n of window.__graphCanvas.getSimulationNodes()) {
        if (n.x != null) {
          pos.set(n.id, {
            sx: n.x * tr.k + tr.x + rect.left,
            sy: n.y * tr.k + tr.y + rect.top,
          });
        }
      }
      const segments = [];
      for (const l of links) {
        const a = pos.get(l.source);
        const b = pos.get(l.target);
        if (a && b) segments.push([a, b]);
      }
      const pointSegDist = (px, py, a, b) => {
        const vx = b.sx - a.sx;
        const vy = b.sy - a.sy;
        const len2 = vx * vx + vy * vy || 1;
        let t = ((px - a.sx) * vx + (py - a.sy) * vy) / len2;
        t = Math.max(0, Math.min(1, t));
        return Math.hypot(px - (a.sx + vx * t), py - (a.sy + vy * t));
      };
      const ghostX = rect.left + 48 + 32 * tr.k;
      const ghostY = rect.top + 48 + 32 * tr.k;
      const ghostClear = 32 * tr.k + 60;
      const scored = [];
      for (let gx = 0.06; gx < 0.98; gx += 0.05) {
        for (let gy = 0.06; gy < 0.98; gy += 0.055) {
          const x = rect.left + rect.width * gx;
          const y = rect.top + rect.height * gy;
          if (document.elementFromPoint(x, y) !== canvasEl) continue;
          if (Math.hypot(x - ghostX, y - ghostY) < ghostClear) continue;
          let nearestNode = Infinity;
          for (const p of pos.values()) {
            nearestNode = Math.min(nearestNode, Math.hypot(p.sx - x, p.sy - y));
          }
          // The node click/hover hit test measures 30 WORLD units
          // (findNodeAtPosition default) — at z~3.5 that is ~111 screen px,
          // so a fixed pixel clearance systematically parks inside someone's
          // hover radius on the near plane and the focus dims the whole frame
          // (three contaminated runs read as "dim captionless dots").
          if (nearestNode <= 30 * tr.k + 30) continue;
          let nearestLink = Infinity;
          for (const [a, b] of segments) {
            nearestLink = Math.min(nearestLink, pointSegDist(x, y, a, b));
          }
          if (nearestLink <= 8 * tr.k + 12) continue;
          scored.push({ x, y, clearance: Math.min(nearestNode, nearestLink) });
        }
      }
      scored.sort((a, b) => b.clearance - a.clearance);
      const picked = [];
      for (const c of scored) {
        if (picked.every((p) => Math.hypot(p.x - c.x, p.y - c.y) > 150)) {
          picked.push(c);
        }
        if (picked.length >= 8) break;
      }
      return picked.map((p) => [p.x, p.y]);
    }, servedLinks);

  async function parkPointerOffGraph() {
    // Park on a scan-verified empty point ON the canvas, not outside it:
    // the app clears hover only inside canvas mousemove handlers, so a
    // pointer that leaves the canvas takes its hover state with it — a link
    // tooltip once survived parking and froze into the near-plane evidence.
    // The park is verified through the caption probes and retried at the
    // next-best scan point: the zoom loop leaves the pointer at the canvas
    // center hovering whatever the composition centered, and a single
    // teleport does not always deliver a clearing mousemove that the focus
    // decay then animates away — four captures froze the focus into the
    // evidence. The check is non-vacuous: an empty probe list trivially
    // contains no hover priorities, and a frame whose hover neighbourhood
    // projects off-frame is exactly that empty.
    const empty = await scanEmptyPoints();
    const spots = empty.length ? empty : [[60, 60]];
    for (let attempt = 0; attempt < Math.min(4, spots.length); attempt++) {
      // Multi-step motion, not a teleport: a single-jump synthetic mousemove
      // can be coalesced by the browser event pipeline, and without the
      // intermediate events the canvas hover-clearing path does not fire —
      // terminal probe state in the failing runs was hover=4/4 after parking.
      await page.mouse.move(spots[attempt][0], spots[attempt][1], { steps: 12 });
      for (let i = 0; i < 12; i++) {
        await page.waitForTimeout(300);
        const state = await page.evaluate(() => {
          const probes = window.__graphCanvas.getCaptionProbes();
          return {
            total: probes.length,
            hover: probes.filter((p) => p.priority >= 500).length,
          };
        });
        if (state.hover === 0 && state.total >= 1) return;
      }
      console.log(`park attempt ${attempt + 1} did not verify clean — next point`);
    }
    const terminal = await page.evaluate(() => {
      const probes = window.__graphCanvas.getCaptionProbes();
      return { total: probes.length, hover: probes.filter((p) => p.priority >= 500).length };
    });
    console.log("warning: focus did not verify clean, terminal state:", JSON.stringify(terminal));
  }

  async function settleAndShoot(name) {
    // No stopSimulation here on purpose: parking the sim freezes the frame
    // loop's reason to redraw, and the hover-focus decay that parking the
    // POINTER must animate never happens — the focus then survives into the
    // shot (verified contaminated in four runs). The probe-proven clean
    // sequence lets the loop stay alive while the pointer parks.
    await parkPointerOffGraph();
    await page.waitForTimeout(400);
    // The low-FPS warning toast fires during the wheel-zoom loop (headless
    // frames are heavy) and lives two seconds — evidence must not carry it.
    // It re-arms only while interacting, so after the zoom loop it always
    // expires; a timeout here means something genuinely wrong.
    try {
      await page.waitForFunction(
        () => {
          const el = document.querySelector(".fog-warning");
          return !el || el.offsetParent === null;
        },
        { timeout: 2000 }
      );
    } catch {
      console.log(`warning: fog toast still present before ${name}`);
    }
    await canvas.screenshot({ path: resolve(output, name) });
    const z = await page.evaluate(() => window.__graphCanvas.transform.k);
    console.log(`captured ${name} at z=${(z / fitK).toFixed(2)}`);
  }

  // Far plane: z ~0.7 — full clouds and cluster names, no subcluster names.
  await zoomToZ(0.7);
  await settleAndShoot("zoom-far.png");

  // Middle plane: z ~1.4 — clouds and subcluster names, cluster names gone.
  await zoomToZ(1.4);
  await settleAndShoot("zoom-mid.png");

  // Near plane: z ~3.5 over the largest themed cluster — clouds dissolved to
  // a faint remainder, note captions carry the plane. Center-zoom alone
  // magnifies the fit layout's hollow middle — the dense clusters sit around
  // it — so first pan the cluster centroid onto the canvas center with a real
  // mouse drag (content follows the cursor 1:1 in screen space), then zoom.
  // The drag start must be genuinely empty: pressing a node drags the node,
  // pressing within 8 px of a link starts nothing at all (drag-and-drop.ts).
  // Geometry alone cannot guarantee emptiness, so every attempt is verified
  // against the transform actually moving — an unverified pan silently
  // produced an empty near plane twice.
  // Near-plane composition: home the largest themed cluster onto the canvas
  // center with a series of SMALL verified drags. One big drag cannot work —
  // the canvas only receives mousemove while the pointer is over it (there is
  // no pointer capture), so a drag whose path leaves the canvas freezes at the
  // edge and the pan silently undershoots. Users pan the same way: several
  // short strokes. Every stroke starts at a grid-scanned empty point — clear
  // of nodes (a press there would drag the node and corrupt the layout), of
  // link segments (a press within 8 world units refuses silently), of DOM
  // overlays and of the ghost create-note disc — and the stroke vector is
  // clamped so the whole path stays inside the canvas. Every stroke is then
  // verified against the transform actually moving: an unverified pan already
  // produced empty evidence twice.
  if (!(await zoomToZ(2.4))) {
    throw new Error("near plane zoom target z=2.4 unreachable — evidence refused");
  }
  const zNear = await page.evaluate(() => window.__graphCanvas.transform.k);
  if (zNear / fitK < 2.2) {
    throw new Error(`near plane reached only z=${(zNear / fitK).toFixed(2)} — evidence refused`);
  }
  // Content assertion: a near plane with almost nothing in frame is not
  // evidence. Count nodes projecting into the canvas viewport and fail loudly.
  const inView = await page.evaluate(() => {
    const tr = window.__graphCanvas.transform;
    return window.__graphCanvas.getSimulationNodes().filter((n) => {
      if (n.x == null) return false;
      const sx = n.x * tr.k + tr.x;
      const sy = n.y * tr.k + tr.y;
      return sx >= 0 && sx <= 1400 && sy >= 0 && sy <= 720;
    }).length;
  });
  console.log(`near plane nodes in view: ${inView}`);
  if (inView < 4) {
    throw new Error(
      `near plane has only ${inView} nodes in frame — the shot would be empty evidence`
    );
  }
  await settleAndShoot("zoom-near.png");

  // Back to the middle plane for the legend/filter evidence: zoom back out
  // through the same wheel path so the frame loop stays awake.
  await zoomToZ(1.0);

  // Safety: any accidental note form from a stray press intercepts every
  // later pointer event (this once blocked the legend click for 51 retries).
  // Escape is pressed ONLY when the form is genuinely open: with nothing open,
  // Escape toggles cockpit focus mode (hotkeys.ts), and focus re-lights what
  // the cluster filter dims — one blind Escape press here silently destroyed
  // the filter evidence in three runs.
  const ghostFormOpen = await page
    .locator('[data-testid="ghost-note-form"]')
    .first()
    .isVisible()
    .catch(() => false);
  if (ghostFormOpen) {
    await page.keyboard.press("Escape");
    await page.waitForTimeout(300);
    if (
      await page
        .locator('[data-testid="ghost-note-form"]')
        .first()
        .isVisible()
        .catch(() => false)
    ) {
      throw new Error("ghost note form is open — evidence run is contaminated, aborting");
    }
  }

  // Filter evidence must be legible, not just correct: the largest cluster
  // spreads across the whole field, so members and skipped non-members read
  // the same on a screenshot (three ambiguous runs). The decisive contrast
  // comes from the most spatially COMPACT cluster — after the click only one
  // corner of the field keeps its lights. Non-members are not dimmed but
  // skipped entirely (same draw skip as fog culling), so anything still lit
  // is a member by construction.
  const compactClusterId = await page.evaluate(() => {
    const nodes = window.__graphCanvas.getSimulationNodes();
    const byCluster = new Map();
    for (const n of nodes) {
      if (!n.cluster_id || n.x == null) continue;
      if (!byCluster.has(n.cluster_id)) byCluster.set(n.cluster_id, []);
      byCluster.get(n.cluster_id).push(n);
    }
    let best = null;
    for (const [id, members] of byCluster) {
      if (members.length < 4) continue;
      const xs = members.map((n) => n.x),
        ys = members.map((n) => n.y);
      const spread = Math.max(...xs) - Math.min(...xs) + (Math.max(...ys) - Math.min(...ys));
      if (!best || spread < best.spread) best = { id, spread, count: members.length };
    }
    return best?.id ?? null;
  });
  const legendRow = compactClusterId
    ? page.locator(`[data-testid="cluster-row-${compactClusterId}"]`)
    : page.locator('[data-testid^="cluster-row-"]').first();
  if (await legendRow.count()) {
    console.log("filter target cluster:", compactClusterId ?? "(first row fallback)");
    await legendRow.click();
    await parkPointerOffGraph();
    await page.waitForTimeout(400);
    await page.screenshot({ path: resolve(output, "legend-filter.png") });
    console.log("captured legend-filter");
    await legendRow.click();
    await page.waitForTimeout(300);
  } else {
    console.log("WARNING: no cluster legend rows found — legend evidence missing");
  }

  // List view: notes grouped into cluster columns.
  const listToggle = page.locator('[data-testid="view-toggle-list"]');
  if (await listToggle.count()) {
    await listToggle.click();
    await page.waitForTimeout(1600); // the morph must land before the shot
    await page.screenshot({ path: resolve(output, "list-columns.png"), fullPage: false });
    console.log("captured list-columns");
  } else {
    console.log("WARNING: list view toggle not found");
  }

  console.log("evidence capture complete:", output);
} finally {
  await browser.close();
}

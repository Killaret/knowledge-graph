/**
 * Регрессионные тесты компаратора a11y baseline VERIFY-FRONTEND-1.
 * Прогон: cd frontend && npx tsx --test tests/verify/a11y-compare.test.mjs
 */
import { test } from "node:test";
import assert from "node:assert/strict";
import { compareA11yBaseline } from "./a11y-compare.mjs";

function baselineFixture() {
  return {
    generated: "2026-12-28T11:09:02.275Z",
    axe: "4.14.1",
    pages: [
      {
        id: "home-graph",
        violations: [
          { id: "document-title", impact: "serious", firstTarget: "html" },
          { id: "region", impact: "moderate", firstTarget: ".skip-auth-badge" },
        ],
      },
      {
        id: "auth-login",
        violations: [{ id: "document-title", impact: "serious", firstTarget: "html" }],
      },
    ],
  };
}

function scanFixture() {
  return {
    axe: "4.14.1",
    pages: [
      {
        id: "home-graph",
        violations: [
          { id: "document-title", impact: "serious", targets: ["html"], firstTarget: "html" },
          {
            id: "region",
            impact: "moderate",
            targets: [".skip-auth-badge"],
            firstTarget: ".skip-auth-badge",
          },
        ],
      },
      {
        id: "auth-login",
        violations: [
          { id: "document-title", impact: "serious", targets: ["html"], firstTarget: "html" },
        ],
      },
    ],
  };
}

test("старые точные triples page+rule+target игнорируются, гейт зелёный", () => {
  const r = compareA11yBaseline(baselineFixture(), scanFixture());
  assert.equal(r.ok, true);
  assert.deepEqual(r.newViolations, []);
  assert.equal(r.counts.allowedBaseline, 2);
  assert.equal(r.gate.pages.join(","), "home-graph,auth-login");
  assert.deepEqual(r.gate.impacts, ["serious", "critical"]);
});

test("то же правило на другом target — новое нарушение, не старый baseline", () => {
  const scan = scanFixture();
  scan.pages[0].violations[0] = {
    id: "document-title",
    impact: "serious",
    targets: ["main"],
    firstTarget: "main",
  };
  const r = compareA11yBaseline(baselineFixture(), scan);
  assert.equal(r.ok, false);
  assert.equal(r.newViolations.length, 1);
  assert.equal(r.newViolations[0].target, "main");
});

test("тот же target с другим правилом — новое нарушение", () => {
  const scan = scanFixture();
  scan.pages[0].violations.push({
    id: "nested-interactive",
    impact: "serious",
    targets: ["html"],
    firstTarget: "html",
  });
  const r = compareA11yBaseline(baselineFixture(), scan);
  assert.equal(r.ok, false);
  assert.equal(r.newViolations[0].rule, "nested-interactive");
});

test("moderate вне порога не валит гейт, critical валит", () => {
  const scan = scanFixture();
  scan.pages[0].violations.push({
    id: "new-moderate",
    impact: "moderate",
    targets: [".x"],
    firstTarget: ".x",
  });
  assert.equal(compareA11yBaseline(baselineFixture(), scan).ok, true);
  scan.pages[0].violations.push({
    id: "new-critical",
    impact: "critical",
    targets: [".y"],
    firstTarget: ".y",
  });
  const r = compareA11yBaseline(baselineFixture(), scan);
  assert.equal(r.ok, false);
  assert.equal(r.newViolations[0].rule, "new-critical");
});

test("несколько targets раскрываются поэлементно: старый узел разрешён, добавочный красный", () => {
  const baseline = baselineFixture();
  baseline.pages[0].violations[0] = {
    id: "label",
    impact: "serious",
    targets: [".a", ".b"],
    firstTarget: ".a",
  } as any;
  const scan = scanFixture();
  scan.pages[0].violations[0] = {
    id: "label",
    impact: "serious",
    targets: [".b", ".c"],
    firstTarget: ".b",
  } as any;
  const r = compareA11yBaseline(baseline, scan);
  assert.equal(r.ok, false);
  assert.deepEqual(
    r.newViolations.map((v) => v.target),
    [".c"]
  );
});

test("отсутствующая согласованная страница — сломанное измерение, а не зелёный ноль", () => {
  const scan = scanFixture();
  scan.pages = scan.pages.filter((p) => p.id !== "auth-login");
  const r = compareA11yBaseline(baselineFixture(), scan);
  assert.equal(r.ok, false);
  assert.deepEqual(r.missingPages, ["auth-login"]);
});

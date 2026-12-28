/**
 * Компаратор a11y baseline VERIFY-FRONTEND-1.
 *
 * Гейт сравнивает точные triples (page, rule, target): старое нарушение разрешено
 * только на том же узле, на котором оно зафиксировано в baseline. Любой новый
 * target того же правила и любое новое правило внутри согласованного порога —
 * находка. Отсутствующая страница — сломанное измерение, не зелёный ноль.
 */

export const DEFAULT_GATE_IMPACTS = Object.freeze(["serious", "critical"]);

/**
 * @typedef {object} A11yViolation
 * @property {string} [id]
 * @property {string} [impact]
 * @property {string} [description]
 * @property {string} [firstTarget]
 * @property {string[]} [targets]
 * @property {number} [nodes]
 */

/**
 * @typedef {object} A11yPage
 * @property {string} [id]
 * @property {A11yViolation[]} [violations]
 */

/**
 * @typedef {object} A11yReport
 * @property {string} [generated]
 * @property {string} [axe]
 * @property {A11yPage[]} [pages]
 */

/** @param {A11yReport | undefined | null} report */
function pageIds(report) {
  return Array.isArray(report?.pages) ? report.pages.map((p) => String(p.id || "")) : [];
}

/** @param {A11yReport | undefined | null} report */
function pageMap(report) {
  const out = new Map();
  for (const p of report?.pages || []) out.set(String(p.id || ""), p);
  return out;
}

/** @param {A11yViolation | undefined | null} v */
function violationTargets(v) {
  const raw = Array.isArray(v?.targets) && v.targets.length ? v.targets : [v?.firstTarget || ""];
  return [...new Set(raw.map((t) => String(t || "")))];
}

/** @param {string} rule @param {string} target */
function key(rule, target) {
  return `${rule}\u0000${target}`;
}

/**
 * Сравнить baseline и текущий скан. Порог serious/critical и список страниц baseline —
 * согласованный гейт; options существует для регрессионных тестов границ.
 * @param {A11yReport} baseline
 * @param {A11yReport} current
 * @param {{impacts?: string[], pages?: string[]}} [options]
 */
export function compareA11yBaseline(baseline, current, options = {}) {
  const impacts = options.impacts || [...DEFAULT_GATE_IMPACTS];
  const pages = options.pages || pageIds(baseline);
  const impactSet = new Set(impacts);
  const baselinePages = pageMap(baseline);
  const currentPages = pageMap(current);

  const baselineKeys = new Map();
  for (const id of pages) {
    const keys = new Set();
    for (const v of baselinePages.get(id)?.violations || []) {
      for (const target of violationTargets(v)) keys.add(key(String(v.id || ""), target));
    }
    baselineKeys.set(id, keys);
  }

  const newViolations = [];
  const missingPages = [];
  let scannedViolations = 0;
  let ignoredByImpact = 0;
  let allowedBaseline = 0;

  for (const id of pages) {
    const page = currentPages.get(id);
    if (!page) {
      missingPages.push(id);
      continue;
    }
    for (const v of page.violations || []) {
      scannedViolations++;
      const rule = String(v.id || "");
      const impact = String(v.impact || "");
      if (!impactSet.has(impact)) {
        ignoredByImpact++;
        continue;
      }
      for (const target of violationTargets(v)) {
        if (baselineKeys.get(id)?.has(key(rule, target))) {
          allowedBaseline++;
        } else {
          newViolations.push({
            page: id,
            rule,
            target,
            impact,
            description: String(v.description || "").slice(0, 160),
          });
        }
      }
    }
  }

  return {
    ok: missingPages.length === 0 && newViolations.length === 0,
    gate: { pages, impacts },
    baseline: {
      generated: baseline?.generated || null,
      axe: baseline?.axe || null,
      pages: pageIds(baseline),
    },
    current: {
      axe: current?.axe || null,
      pages: pageIds(current),
    },
    counts: {
      scannedViolations,
      ignoredByImpact,
      allowedBaseline,
      newViolations: newViolations.length,
      missingPages: missingPages.length,
    },
    newViolations,
    missingPages,
  };
}

#!/usr/bin/env node
/**
 * SPEC-AUDIT-1 completeness guard.
 *
 * Every specification/working file in docs/tasks/ (except the generated
 * README.md index and the register itself) must appear in the first column of
 * a stage table inside docs/tasks/SPEC-AUDIT-1-register.md.
 *
 * Owner decision 143: `*-review-findings.md` files are review protocols, not
 * product/specification requirements. They may be listed in the register as
 * evidence, but newly appearing review files do not make the audit incomplete.
 * Otherwise a live branch makes acceptance impossible: every review of any
 * task creates another file and re-breaks the guard while the audit is in
 * review itself.
 *
 * Reviewer demand: the completeness claim must be repeatable, not a one-off
 * diff.
 *
 * Usage: node scripts/testing/check-spec-audit-1-register.mjs [repoRoot]
 */
import { readdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const root = resolve(process.argv[2] ?? ".");
const tasksDir = join(root, "docs", "tasks");
const registerPath = join(tasksDir, "SPEC-AUDIT-1-register.md");

const EXCLUDED = new Set(["README.md", "SPEC-AUDIT-1-register.md"]);

const allFiles = readdirSync(tasksDir)
  .filter((f) => f.endsWith(".md") && !EXCLUDED.has(f))
  .sort();
const isReviewFindings = (f) => f.endsWith("-review-findings.md");
const requiredFiles = allFiles.filter((f) => !isReviewFindings(f));
const optionalReviewFiles = allFiles.filter(isReviewFindings);

const register = readFileSync(registerPath, "utf8");

// First-column entries look like `| FILE.md | ...` inside stage tables.
const listed = new Set();
for (const line of register.split("\n")) {
  const m = line.match(/^\|\s*([A-Za-z0-9_.-]+\.md)\s*\|/);
  if (m) listed.add(m[1]);
}

const missing = requiredFiles.filter((f) => !listed.has(f));
// Review protocols are optional input to the audit, so a stale review row is
// not a completeness failure. For specifications/working files a phantom row
// still means the register claims a file that does not exist.
const phantom = [...listed].filter((f) => !allFiles.includes(f) && !isReviewFindings(f));

let failed = false;
if (missing.length) {
  failed = true;
  console.log(`SPEC-AUDIT-1 register: ${missing.length} file(s) in docs/tasks/ missing from the register:`);
  for (const f of missing) console.log(`  - ${f}`);
}
if (phantom.length) {
  failed = true;
  console.log(`SPEC-AUDIT-1 register: ${phantom.length} entr(ies) in the register do not exist in docs/tasks/:`);
  for (const f of phantom) console.log(`  - ${f}`);
}

if (failed) process.exit(1);
console.log(
  `SPEC-AUDIT-1 register completeness OK: ${requiredFiles.length} required task files listed; ` +
    `${optionalReviewFiles.length} review-findings file(s) optional by decision 143.`,
);

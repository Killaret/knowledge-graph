#!/usr/bin/env node
// Regression fixture for REVIEW-NUM-1: the guard must reject one review number
// shared by two task findings files and accept the same fixture without the duplicate.
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { spawnSync } from "node:child_process";

const guard = resolve("scripts/testing/check-review-numbers.mjs");
const root = mkdtempSync(join(tmpdir(), "review-number-guard-"));

function writeFixture({ duplicate }) {
  mkdirSync(join(root, "docs", "agents"), { recursive: true });
  mkdirSync(join(root, "docs", "tasks"), { recursive: true });
  mkdirSync(join(root, "scripts", "testing"), { recursive: true });
  writeFileSync(
    join(root, "docs", "agents", "REVIEW_INDEX.md"),
    `# Реестр\n\n| Номер | Задача | Дата | Автор ревью | Разбор |\n|---:|---|---|---|---|\n` +
      `| 1 | TASK-A | 2026-12-06 | DeepSeek | [\`../tasks/TASK-A-review-findings.md\`](../tasks/TASK-A-review-findings.md) |\n`,
  );
  writeFileSync(join(root, "scripts", "testing", "review-number-legacy-exceptions.txt"), "");
  writeFileSync(join(root, "docs", "tasks", "TASK-A-review-findings.md"), "# A\n\n## Ревью — DeepSeek (ревью №1)\n");
  if (duplicate) {
    writeFileSync(join(root, "docs", "tasks", "TASK-B-review-findings.md"), "# B\n\n## Ревью — DeepSeek (ревью №1)\n");
  }
}

function runGuard() {
  return spawnSync(process.execPath, [guard, root], { encoding: "utf8" });
}

try {
  writeFixture({ duplicate: true });
  const bad = runGuard();
  if (bad.status === 0) {
    console.error("duplicate fixture unexpectedly passed");
    process.exit(1);
  }
  if (!`${bad.stdout}${bad.stderr}`.includes("duplicate review №1")) {
    console.error("duplicate fixture failed, but not with the duplicate diagnostic:");
    console.error(`${bad.stdout}${bad.stderr}`);
    process.exit(1);
  }

  rmSync(join(root, "docs", "tasks", "TASK-B-review-findings.md"), { force: true });
  const good = runGuard();
  if (good.status !== 0) {
    console.error("positive fixture unexpectedly failed:");
    console.error(`${good.stdout}${good.stderr}`);
    process.exit(1);
  }
  console.log("check-review-numbers fixtures OK: duplicate rejected, positive fixture accepted");
} finally {
  rmSync(root, { recursive: true, force: true });
}

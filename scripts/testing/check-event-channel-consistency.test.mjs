#!/usr/bin/env node
// Mutation tests for check-event-channel-consistency.mjs (FB-34).
//
// The positive fixture mirrors the repaired personal stack: worker and
// graph-service resolve EVENT_CHANNEL to the same channel. The mutation
// fixture reproduces the original defect byte-for-byte in miniature —
// graph-service pinned to graph:events:personal, worker unset — and must be
// rejected naming both channels. The BOM fixture pins the trap that made the
// first version of this guard silently skip docker-compose.yml.

import { mkdtempSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { spawnSync } from "node:child_process";

const guard = resolve("scripts/testing/check-event-channel-consistency.mjs");
const root = mkdtempSync(join(tmpdir(), "event-channel-guard-"));

const workerService = (envLine) =>
  `  worker:\n    image: x\n    environment:\n${envLine}` +
  `      OTHER: y\n`;
const graphService = (envLine) =>
  `  graph-service:\n    image: x\n    environment:\n${envLine}` +
  `      OTHER: y\n`;

function writeCompose(name, body, bom = false) {
  writeFileSync(join(root, name), (bom ? "﻿" : "") + body);
}

function runGuard() {
  return spawnSync(process.execPath, [guard, root], { encoding: "utf8" });
}

function expectFail(result, label, needle) {
  const out = `${result.stdout}${result.stderr}`;
  if (result.status === 0) {
    console.error(`${label}: mutation unexpectedly passed`);
    process.exit(1);
  }
  if (needle && !out.includes(needle)) {
    console.error(`${label}: failed without expected diagnostic "${needle}":`);
    console.error(out);
    process.exit(1);
  }
}

function expectPass(result, label) {
  if (result.status !== 0) {
    console.error(`${label}: positive fixture unexpectedly failed:`);
    console.error(`${result.stdout}${result.stderr}`);
    process.exit(1);
  }
}

try {
  // 1. Positive: both sides pinned to the same expression.
  writeCompose(
    "docker-compose.personal.yml",
    "services:\n" +
      workerService('      EVENT_CHANNEL: ${PERSONAL_EVENT_CHANNEL:-graph:events:personal}\n') +
      graphService('      EVENT_CHANNEL: ${PERSONAL_EVENT_CHANNEL:-graph:events:personal}\n'),
  );
  // 2. Positive with BOM: worker unset, graph-service ${VAR:-graph:events} —
  //    both resolve to the application default. Mirrors dev compose.
  writeCompose(
    "docker-compose.yml",
    "services:\n" +
      workerService("") +
      graphService('      EVENT_CHANNEL: ${EVENT_CHANNEL:-graph:events}\n'),
    true,
  );
  writeCompose(
    "docker-compose.test.yml",
    "services:\n" + workerService("") + graphService("      EVENT_CHANNEL: graph:events\n"),
  );
  expectPass(runGuard(), "consistent trio");

  // 3. Mutation: the FB-34 defect — worker loses EVENT_CHANNEL while
  //    graph-service stays on :personal.
  writeCompose(
    "docker-compose.personal.yml",
    "services:\n" +
      workerService("") +
      graphService('      EVENT_CHANNEL: ${PERSONAL_EVENT_CHANNEL:-graph:events:personal}\n'),
  );
  expectFail(runGuard(), "FB-34 drift", 'worker publishes to "graph:events" but graph-service subscribes to "graph:events:personal"');

  // 4. Mutation: opposite direction — worker pinned, graph-service unset.
  writeCompose(
    "docker-compose.personal.yml",
    "services:\n" +
      workerService("      EVENT_CHANNEL: graph:events:personal\n") +
      graphService(""),
  );
  expectFail(runGuard(), "reverse drift", 'subscribes to "graph:events"');

  // 5. Positive: neither side sets the variable — both on the app default.
  writeCompose(
    "docker-compose.personal.yml",
    "services:\n" + workerService("") + graphService(""),
  );
  expectPass(runGuard(), "both unset");

  console.log("check-event-channel-consistency fixtures OK: drift rejected both ways, consistent wiring accepted");
} finally {
  rmSync(root, { recursive: true, force: true });
}

#!/usr/bin/env node
// Mutation fixtures for check-deploy-workflow-nlp-probe.mjs (SEC-ACCESS-1).

import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { spawnSync } from "node:child_process";

const guard = resolve("scripts/testing/check-deploy-workflow-nlp-probe.mjs");
const root = mkdtempSync(join(tmpdir(), "deploy-nlp-probe-guard-"));
const workflowPath = join(root, ".github/workflows/deploy.yml");

function writeWorkflow(text) {
  mkdirSync(join(root, ".github/workflows"), { recursive: true });
  writeFileSync(workflowPath, text);
}

function positiveWorkflow() {
  return `name: Production Deployment
jobs:
  build-and-verify:
    steps:
      - name: Wait for all services
        run: |
          echo "NLP_SERVICE_URL=http://nlp:5000" >> .env
          wait_container_healthy() {
            local name=$1
            if [ "$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{end}}' "$name" 2>/dev/null)" = "healthy" ]; then
              return 0
            fi
            return 1
          }
          wait_container_healthy kg-nlp 150
`;
}

function runGuard() {
  return spawnSync(process.execPath, [guard, root], { encoding: "utf8" });
}

function outputOf(result) {
  return `${result.stdout}${result.stderr}`;
}

function expectPass(label) {
  const result = runGuard();
  if (result.status !== 0) {
    console.error(`${label}: positive fixture unexpectedly failed:`);
    console.error(outputOf(result));
    process.exit(1);
  }
}

function expectFail(label, needle) {
  const result = runGuard();
  const out = outputOf(result);
  if (result.status === 0) {
    console.error(`${label}: mutation unexpectedly passed`);
    process.exit(1);
  }
  if (!out.includes(needle)) {
    console.error(`${label}: failed without expected diagnostic ${JSON.stringify(needle)}:`);
    console.error(out);
    process.exit(1);
  }
}

const healthyLine = "          wait_container_healthy kg-nlp 150";
function withHealthyProof(attackLine) {
  return `${healthyLine}\n${attackLine}`;
}

try {
  writeWorkflow(positiveWorkflow());
  expectPass("container health probe");

  writeWorkflow(positiveWorkflow().replace(
    healthyLine,
    "          docker exec kg-nlp curl -fsS http://localhost:5000/health",
  ));
  expectPass("explicit in-container localhost probe is not mistaken for a host probe");

  writeWorkflow(positiveWorkflow().replace(
    healthyLine,
    withHealthyProof("          wait_for \"http://127.0.0.1:5000/health\" nlp 150"),
  ));
  expectFail("old runner-host NLP health probe", "deploy NLP has no host port");

  writeWorkflow(positiveWorkflow().replace(
    healthyLine,
    withHealthyProof("          curl -fsS http://host.docker.internal:5000/health"),
  ));
  expectFail("non-loopback runner-host NLP probe", "deploy NLP has no host port");

  writeWorkflow(positiveWorkflow().replace(
    healthyLine,
    withHealthyProof("          curl -fsS http://127.0.0.1:5000/health && docker exec kg-nlp true"),
  ));
  expectFail("docker exec later in line does not launder a host probe", "deploy NLP has no host port");

  writeWorkflow(positiveWorkflow().replace(
    healthyLine,
    withHealthyProof("          docker exec kg-nlp true && curl -fsS http://127.0.0.1:5000/health"),
  ));
  expectFail("docker exec true before && does not launder a host probe", "deploy NLP has no host port");

  writeWorkflow(positiveWorkflow().replace(
    healthyLine,
    withHealthyProof("          echo \"docker exec kg-nlp curl -fsS http://localhost:5000/health\""),
  ));
  expectFail("quoted docker exec text is not an executed in-container probe", "deploy NLP has no host port");

  writeWorkflow(positiveWorkflow().replace(
    healthyLine,
    withHealthyProof("          curl -fsS localhost:5000/health"),
  ));
  expectFail("schemeless localhost host probe", "deploy NLP has no host port");

  writeWorkflow(positiveWorkflow().replace(
    healthyLine,
    withHealthyProof("          curl -fsS HTTP://127.0.0.1:5000/health"),
  ));
  expectFail("uppercase-scheme host probe", "deploy NLP has no host port");

  writeWorkflow(positiveWorkflow().replace(".State.Health.Status", ".State.Status"));
  expectFail("container health helper degraded to container state", "must verify kg-nlp container health");

  writeWorkflow(positiveWorkflow().replace("          wait_container_healthy kg-nlp 150\n", ""));
  expectFail("NLP verification silently removed", "must verify kg-nlp container health");

  console.log("check-deploy-workflow-nlp-probe fixtures OK: host probe forbidden, container proof required");
} finally {
  rmSync(root, { recursive: true, force: true });
}

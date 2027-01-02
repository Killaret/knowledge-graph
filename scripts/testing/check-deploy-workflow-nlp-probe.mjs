#!/usr/bin/env node
// SEC-ACCESS-1 deploy workflow guard.
//
// docker-compose.deploy.yml intentionally does not publish NLP on the host.
// The deploy smoke must therefore prove NLP through the container healthcheck
// (or an explicit in-container probe), never through localhost/127.0.0.1:5000
// on the runner. This regression exists because the host probe silently became
// impossible when the host publication was removed.
//
// Usage: node scripts/testing/check-deploy-workflow-nlp-probe.mjs [root]

import { existsSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const WORKFLOW = ".github/workflows/deploy.yml";
// `http://nlp:5000` is the legitimate compose-network address. Any other
// URL host for port 5000 in this workflow is a runner/host probe because the
// deploy compose file deliberately has no published NLP host port. The scheme
// is optional because curl accepts `localhost:5000/health` too.
const HOST_NLP_URL = /(?:https?:\/\/)?\b(?!nlp(?::5000)(?:[/?#\s"']|$))[^\s/"']+:5000(?:[/?#\s"']|$)/i;

export function isDirectInContainerNlpProbe(line) {
  // Only `docker exec [flags] kg-nlp curl|wget ...` proves an in-container
  // probe. Shell composition after a trivial exec (`docker exec kg-nlp true &&
  // curl ...`) is runner-side and must not launder a host probe.
  return /^\s*docker\s+exec(?:\s+-[A-Za-z]+)*\s+kg-nlp\s+(?:curl|wget)\b/.test(line);
}

export function checkDeployWorkflowText(text) {
  const problems = [];
  const lines = text.split(/\r?\n/);
  lines.forEach((line, index) => {
    if (line.trim().startsWith("#")) return;
    if (!HOST_NLP_URL.test(line)) return;
    if (isDirectInContainerNlpProbe(line)) return;
    problems.push(
      `${WORKFLOW}:${index + 1}: host NLP probe ${line.trim()} is impossible because deploy NLP has no host port`,
    );
  });
  const waitHelperCalled = /\bwait_container_healthy\s+kg-nlp\b/.test(text);
  const healthInspectImplemented =
    /\bdocker\s+inspect\b/.test(text) &&
    /\.State\.Health\.Status/.test(text) &&
    /\bhealthy\b/.test(text);
  const directContainerProof =
    /\bdocker\s+inspect\b[^\n]*\bkg-nlp\b[^\n]*Health/.test(text) ||
    lines.some((line) => (
      isDirectInContainerNlpProbe(line) && /(?:localhost|127\.0\.0\.1):5000\/health/.test(line)
    ));
  const containerProof = (waitHelperCalled && healthInspectImplemented) || directContainerProof;
  if (!containerProof) {
    problems.push(`${WORKFLOW}: deploy smoke must verify kg-nlp container health`);
  }
  return problems;
}

function main() {
  const root = resolve(process.argv[2] || ".");
  const path = join(root, WORKFLOW);
  if (!existsSync(path)) {
    console.error(`${WORKFLOW}: file is missing`);
    process.exit(1);
  }
  const problems = checkDeployWorkflowText(readFileSync(path, "utf8"));
  if (problems.length > 0) {
    for (const problem of problems) console.error(problem);
    console.error("Deploy workflow NLP probe check FAILED");
    process.exit(1);
  }
  console.log("Deploy workflow NLP probe OK");
}

if (process.argv[1] && process.argv[1].endsWith("check-deploy-workflow-nlp-probe.mjs")) {
  main();
}

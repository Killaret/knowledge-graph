#!/usr/bin/env node
// Mutation fixtures for check-compose-port-exposure.mjs (SEC-ACCESS-1).
// The positive fixture represents the required end state; every mutation is
// run through the real guard executable and must redden with a diagnostic
// naming the offending service.

import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { spawnSync } from "node:child_process";

const guard = resolve("scripts/testing/check-compose-port-exposure.mjs");
const root = mkdtempSync(join(tmpdir(), "compose-port-guard-"));

function service(name, portLine) {
  const ports = portLine === null ? "" : `    ports:\n      - "${portLine}"\n`;
  return `  ${name}:\n    image: probe\n${ports}`;
}

function serviceLong(name, target, published, hostIp = "127.0.0.1") {
  const hostLine = hostIp === null ? "" : `        host_ip: "${hostIp}"\n`;
  return `  ${name}:\n    image: probe\n    ports:\n      - target: ${target}\n        published: "${published}"\n${hostLine}`;
}

function writePositive() {
  writeFileSync(
    join(root, "docker-compose.yml"),
    "﻿services:\n" +
      service("postgres", "127.0.0.1:15432:5432") +
      serviceLong("mongo", 27017, 27017) +
      service("nlp", "127.0.0.1:5000:5000"),
  );
  writeFileSync(
    join(root, "docker-compose.personal.yml"),
    "services:\n" +
      service("postgres_personal", "127.0.0.1:5433:5432") +
      service("mongo_personal", "127.0.0.1:27018:27017") +
      service("nlp-personal", "127.0.0.1:5001:5000"),
  );
  writeFileSync(
    join(root, "docker-compose.deploy.yml"),
    "services:\n" +
      service("postgres", null) +
      service("mongo", null) +
      service("nlp", null),
  );
  writeFileSync(
    join(root, "docker-compose.test.yml"),
    "services:\n" +
      service("postgres-test", "127.0.0.1:15434:5432") +
      service("mongo-test", "127.0.0.1:27019:27017") +
      service("nlp-test", "127.0.0.1:15002:5000"),
  );
}

function mutate(file, search, replacement) {
  writePositive();
  const path = join(root, file);
  const text = readFileSync(path, "utf8");
  if (!text.includes(search)) {
    console.error(`fixture setup failed: ${search} not found in ${file}`);
    process.exit(1);
  }
  writeFileSync(path, text.replace(search, replacement));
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

try {
  writePositive();
  expectPass("loopback/dev+personal, internal deploy, loopback test");

  mutate("docker-compose.yml", "127.0.0.1:5000:5000", "5000:5000");
  expectFail("old dev NLP port", "docker-compose.yml:nlp");

  mutate("docker-compose.yml", "127.0.0.1:15432:5432", "15432:5432");
  expectFail("old dev postgres port", "all interfaces (0.0.0.0)");

  mutate(
    "docker-compose.deploy.yml",
    "  nlp:\n    image: probe\n",
    "  nlp:\n    image: probe\n    ports:\n      - \"5000:5000\"\n",
  );
  expectFail("deploy NLP host publication", "deploy service must not have a host ports block");

  mutate("docker-compose.test.yml", "127.0.0.1:15002:5000", "15002:5000");
  expectFail("test NLP lost loopback", "docker-compose.test.yml:nlp-test");

  mutate("docker-compose.test.yml", "127.0.0.1:15434:5432", "127.0.0.1:15435:5432");
  expectFail("test postgres host port drift", "does not match expected 15434");

  mutate("docker-compose.personal.yml", "127.0.0.1:5001:5000", "127.0.0.2:5001:5000");
  expectFail("non-canonical loopback", "expected 127.0.0.1");

  mutate("docker-compose.yml", "        host_ip: \"127.0.0.1\"", "        host_ip: \"0.0.0.0\"");
  expectFail("long syntax all-interface bind", "docker-compose.yml:mongo");

  writePositive();
  writeFileSync(
    join(root, "docker-compose.yml"),
    "services:\n  postgres:\n    image: probe\n    ports:\n      - what-is-this\n" +
      service("mongo", "127.0.0.1:27017:27017") +
      service("nlp", "127.0.0.1:5000:5000"),
  );
  expectFail("unparseable port entry fails closed", "unrecognized ports entry");

  mutate(
    "docker-compose.yml",
    "    ports:\n      - \"127.0.0.1:5000:5000\"",
    "    ports: [\"5000:5000\"]",
  );
  expectFail("flow-style ports fail closed instead of disappearing", "unrecognized ports entry");

  mutate(
    "docker-compose.yml",
    "  nlp:\n    image: probe\n",
    "  nlp:\n    image: probe\n    network_mode: host\n",
  );
  expectFail("host network mode bypasses the ports invariant", "network_mode");

  mutate(
    "docker-compose.yml",
    "  nlp:\n    image: probe\n",
    "  nlp:\n    image: probe\n    network_mode: host # local tools\n",
  );
  expectFail("host network mode with inline comment bypasses the ports invariant", "network_mode");

  writePositive();
  writeFileSync(
    join(root, "docker-compose.yml"),
    "x-host-net: &host_net\n  network_mode: host\n" +
      "services:\n" +
      service("postgres", "127.0.0.1:15432:5432") +
      service("mongo", "127.0.0.1:27017:27017") +
      "  nlp:\n    <<: *host_net\n    image: probe\n    ports:\n      - \"127.0.0.1:5000:5000\"\n",
  );
  expectFail("YAML merge key can hide host network mode", "merge key");

  writePositive();
  writeFileSync(
    join(root, "docker-compose.yml"),
    "services:\n" +
      "  nlp-base:\n    network_mode: host\n" +
      service("postgres", "127.0.0.1:15432:5432") +
      service("mongo", "127.0.0.1:27017:27017") +
      "  nlp:\n    extends:\n      service: nlp-base\n    image: probe\n    ports:\n      - \"127.0.0.1:5000:5000\"\n",
  );
  expectFail("Compose extends can hide host network mode", "extends");

  console.log("check-compose-port-exposure fixtures OK: loopback required, deploy publication forbidden, mutations redden");
} finally {
  rmSync(root, { recursive: true, force: true });
}

#!/usr/bin/env node
// SEC-ACCESS-1 compose port exposure guard.
//
// Docker's short port syntax "5000:5000" binds every host interface
// (0.0.0.0), not localhost. Storage and NLP must therefore either be absent
// from `ports` or be pinned explicitly to 127.0.0.1. The deploy compose file
// is stricter: postgres/mongo/nlp are internal-only and must have no host
// `ports` block at all.
//
// The parser is deliberately narrow and fail-closed. It understands the
// compose files' short list syntax and the long target/published/host_ip
// form; an unknown port entry is an error rather than a silent pass.
//
// Usage: node scripts/testing/check-compose-port-exposure.mjs [root]

import { existsSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const LOOPBACK = "127.0.0.1";

const EXPECTATIONS = [
  {
    file: "docker-compose.yml",
    services: {
      postgres: { mode: "loopback-or-unpublished", hostPort: "15432" },
      mongo: { mode: "loopback-or-unpublished", hostPort: "27017" },
      nlp: { mode: "loopback-or-unpublished", hostPort: "5000" },
    },
  },
  {
    file: "docker-compose.personal.yml",
    services: {
      postgres_personal: { mode: "loopback-or-unpublished", hostPort: "5433" },
      mongo_personal: { mode: "loopback-or-unpublished", hostPort: "27018" },
      "nlp-personal": { mode: "loopback-or-unpublished", hostPort: "5001" },
    },
  },
  {
    file: "docker-compose.deploy.yml",
    services: {
      postgres: { mode: "forbidden" },
      mongo: { mode: "forbidden" },
      nlp: { mode: "forbidden" },
    },
  },
  {
    file: "docker-compose.test.yml",
    services: {
      "postgres-test": { mode: "loopback-required", hostPort: "15434" },
      "mongo-test": { mode: "loopback-required", hostPort: "27019" },
      "nlp-test": { mode: "loopback-required", hostPort: "15002" },
    },
  },
];

function stripBom(text) {
  return text.charCodeAt(0) === 0xfeff ? text.slice(1) : text;
}

function unquote(value) {
  const trimmed = value.trim();
  if (
    (trimmed.startsWith('"') && trimmed.endsWith('"')) ||
    (trimmed.startsWith("'") && trimmed.endsWith("'"))
  ) {
    return trimmed.slice(1, -1);
  }
  return trimmed;
}

function stripInlineComment(value) {
  let quote = null;
  for (let i = 0; i < value.length; i++) {
    const ch = value[i];
    if ((ch === '"' || ch === "'") && value[i - 1] !== "\\") {
      quote = quote === ch ? null : quote || ch;
    }
    if (ch === "#" && quote === null && (i === 0 || /\s/.test(value[i - 1]))) {
      return value.slice(0, i).trimEnd();
    }
  }
  return value;
}

function parseShortPort(raw) {
  const cleaned = unquote(stripInlineComment(raw)).replace(/\/(tcp|udp)$/i, "");
  const parts = cleaned.split(":");
  if (parts.length === 2) {
    return { hostIp: null, hostPort: parts[0], raw: raw.trim() };
  }
  if (parts.length === 3) {
    return { hostIp: parts[0], hostPort: parts[1], raw: raw.trim() };
  }
  return null;
}

// parseComposePorts scans only the top-level services block. The parser is
// deliberately conservative for these security-critical services: valid but
// unsupported indirection (YAML merge keys and Compose extends) is a hard
// error, and an unknown port entry is an error rather than a silent pass.
export function parseComposePorts(text) {
  const services = new Map();
  let inServices = false;
  let currentName = null;
  let current = null;
  let inPorts = false;
  let longPort = null;

  function finishLongPort() {
    longPort = null;
  }

  for (const originalLine of stripBom(text).split(/\r?\n/)) {
    const line = originalLine.replace(/\s+$/, "");
    if (/^services:\s*$/.test(line)) {
      inServices = true;
      continue;
    }
    if (inServices && /^\S/.test(line) && !/^services:\s*$/.test(line)) {
      inServices = false;
    }
    if (!inServices) continue;

    const serviceMatch = line.match(/^  ([a-zA-Z0-9_-]+):\s*$/);
    if (serviceMatch) {
      currentName = serviceMatch[1];
      current = { portsKey: false, ports: [], unparsed: [], unsupported: [], networkMode: null };
      services.set(currentName, current);
      inPorts = false;
      finishLongPort();
      continue;
    }
    if (!current) continue;

    if (/^\s+<<\s*:/.test(line)) {
      current.unsupported.push(
        `YAML merge key ${JSON.stringify(line.trim())} is unsupported in storage/NLP services; expand the merged keys explicitly`,
      );
      continue;
    }

    if (/^\s+extends\s*:/.test(line)) {
      current.unsupported.push(
        `Compose extends ${JSON.stringify(line.trim())} is unsupported in storage/NLP services; expand the inherited keys explicitly`,
      );
      continue;
    }

    const networkMode = line.match(/^\s+network_mode\s*:\s*(.*?)\s*$/);
    if (networkMode) {
      current.networkMode = unquote(stripInlineComment(networkMode[1]));
      continue;
    }

    if (/^\s+ports\s*:\s*$/.test(line)) {
      current.portsKey = true;
      inPorts = true;
      finishLongPort();
      continue;
    }

    const inlinePorts = line.match(/^\s+ports\s*:\s*(\S.*)$/);
    if (inlinePorts) {
      current.portsKey = true;
      current.unparsed.push(`ports: ${inlinePorts[1]}`);
      inPorts = false;
      finishLongPort();
      continue;
    }

    if (inPorts) {
      const shortEntry = line.match(/^\s+-\s+(.+?)\s*$/);
      if (shortEntry) {
        const body = shortEntry[1];
        const longTarget = body.match(/^target:\s*(\S+)\s*$/);
        if (longTarget) {
          longPort = {
            hostIp: null,
            hostPort: null,
            target: unquote(longTarget[1]),
            raw: body,
            longSyntax: true,
          };
          current.ports.push(longPort);
        } else {
          finishLongPort();
          const parsed = parseShortPort(body);
          if (parsed) current.ports.push(parsed);
          else current.unparsed.push(body);
        }
        continue;
      }

      const longField = line.match(/^\s+(published|host_ip)\s*:\s*(\S+)\s*$/);
      if (longPort && longField) {
        const value = unquote(stripInlineComment(longField[2]));
        if (longField[1] === "published") longPort.hostPort = value;
        if (longField[1] === "host_ip") longPort.hostIp = value;
        continue;
      }

      if (/^\s*$/.test(line) || /^\s+#/.test(line)) continue;

      // Any four-space service key ends the ports list. The line itself does
      // not matter for this guard, so clearing the state is sufficient.
      if (/^\s+[^\s#-][^:]*:\s*/.test(line) || /^  \S/.test(line)) {
        inPorts = false;
        finishLongPort();
      } else if (/^      -\s*/.test(line)) {
        current.unparsed.push(line.trim());
      }
    }
  }

  return services;
}

function validateService(file, serviceName, spec, service) {
  const problems = [];
  const label = `${file}:${serviceName}`;
  if (!service) {
    return [`${label}: service is missing`];
  }
  if (service.networkMode !== null) {
    problems.push(
      `${label}: network_mode ${JSON.stringify(service.networkMode)} is forbidden for storage/NLP; use the compose network so host exposure stays governed by ports`,
    );
  }
  for (const raw of service.unsupported) {
    problems.push(`${label}: ${raw} — failing closed`);
  }
  for (const raw of service.unparsed) {
    problems.push(`${label}: unrecognized ports entry ${JSON.stringify(raw)} — failing closed`);
  }
  for (const port of service.ports) {
    if (port.longSyntax && !port.hostPort) {
      problems.push(`${label}: long ports entry has no published port — failing closed`);
    }
  }

  if (spec.mode === "forbidden") {
    if (service.portsKey) {
      problems.push(`${label}: deploy service must not have a host ports block`);
    }
    return problems;
  }

  const published = service.ports.filter((port) => port.hostPort);
  if (spec.mode === "loopback-required" && published.length === 0) {
    problems.push(`${label}: test service must publish ${spec.hostPort} on ${LOOPBACK}`);
  }

  for (const port of published) {
    if (port.hostPort !== spec.hostPort) {
      problems.push(
        `${label}: host port ${port.hostPort} does not match expected ${spec.hostPort} (${port.raw})`,
      );
    }
    if (port.hostIp !== LOOPBACK) {
      problems.push(
        `${label}: port ${port.raw} binds ${port.hostIp ?? "all interfaces (0.0.0.0)"}; expected ${LOOPBACK}`,
      );
    }
  }
  return problems;
}

export function checkComposeText(file, text, serviceSpecs) {
  const services = parseComposePorts(text);
  const problems = [];
  for (const [serviceName, spec] of Object.entries(serviceSpecs)) {
    problems.push(...validateService(file, serviceName, spec, services.get(serviceName)));
  }
  return problems;
}

export function checkFile(root, expectation) {
  const filePath = join(root, expectation.file);
  if (!existsSync(filePath)) {
    return [`${expectation.file}: file is missing`];
  }
  return checkComposeText(
    expectation.file,
    readFileSync(filePath, "utf8"),
    expectation.services,
  );
}

function main() {
  const root = resolve(process.argv[2] || ".");
  const problems = EXPECTATIONS.flatMap((expectation) => checkFile(root, expectation));
  if (problems.length > 0) {
    for (const problem of problems) console.error(problem);
    console.error("Compose port exposure check FAILED");
    process.exit(1);
  }
  console.log(`Compose port exposure OK (${EXPECTATIONS.length} compose files)`);
}

if (process.argv[1] && process.argv[1].endsWith("check-compose-port-exposure.mjs")) {
  main();
}

// Event channel consistency guard (FB-34).
//
// The worker's outbox relayer publishes note/link events to Redis channel
// EVENT_CHANNEL (backend default "graph:events"); graph-service pushes them to
// SSE clients only because it subscribes to the SAME channel (its own default
// is also "graph:events"). On 2026-12-20 the personal stack had them split —
// graph-service on graph:events:personal, worker unset — the fast path was dead
// and every create/delete lagged up to five minutes behind the fallback scanner.
// Dev and test were consistent, so tests stayed green: this drift is invisible
// to anything but static wiring comparison.
//
// The check is static-default comparison: within one compose file the worker
// service and the graph-service service must resolve EVENT_CHANNEL to the same
// value, where an unset variable means the application default "graph:events"
// and ${VAR:-fallback} resolves to the fallback. A runtime override of the
// variable itself is the operator's responsibility and out of scope here.
//
// Usage: node scripts/testing/check-event-channel-consistency.mjs [root]
// Exit 1 and name the services when any compose file wires them apart.

import { readFileSync, existsSync } from "node:fs";
import { resolve, join } from "node:path";

export const APP_DEFAULT_CHANNEL = "graph:events";
const COMPOSE_FILES = [
    "docker-compose.yml",
    "docker-compose.personal.yml",
    "docker-compose.test.yml",
];

// resolveChannelExpr maps the raw compose expression to the effective default.
export function resolveChannelExpr(raw) {
    if (raw === undefined || raw === null) return APP_DEFAULT_CHANNEL;
    let value = String(raw).trim().replace(/^["']|["']$/g, "");
    if (value === "") return APP_DEFAULT_CHANNEL;
    const withDefault = value.match(/^\$\{[A-Z0-9_]+:-([^}]+)\}$/);
    if (withDefault) return withDefault[1];
    return value;
}

// parseComposeEventChannels scans compose text (2-space service indent inside
// the top-level `services:` block) and returns { worker, graphService } raw
// expressions — undefined when the service or the variable is absent.
export function parseComposeEventChannels(text) {
    const result = { worker: undefined, graphService: undefined, workerPresent: false, graphPresent: false };
    let inServices = false;
    let currentService = null;
    for (const line of text.split(/\r?\n/)) {
        if (/^services:\s*$/.test(line)) { inServices = true; continue; }
        if (/^[a-zA-Z]/.test(line) && !/^services:\s*$/.test(line)) { inServices = false; }
        if (!inServices) continue;
        const svc = line.match(/^  ([a-zA-Z0-9_-]+):\s*$/);
        if (svc) { currentService = svc[1]; continue; }
        const envLine = line.match(/^\s+EVENT_CHANNEL:\s*(\S+)\s*$/);
        if (envLine && currentService) {
            if (currentService.startsWith("worker")) {
                result.worker = envLine[1];
                result.workerPresent = true;
            } else if (currentService.startsWith("graph-service")) {
                result.graphService = envLine[1];
                result.graphPresent = true;
            }
        }
    }
    return result;
}

export function checkFile(filePath) {
    const text = readFileSync(filePath, "utf8");
    const parsed = parseComposeEventChannels(text);
    const problems = [];
    if (!parsed.workerPresent && !parsed.graphPresent) {
        return { problems, skipped: "no worker/graph-service pair" };
    }
    const workerChannel = resolveChannelExpr(parsed.workerPresent ? parsed.worker : undefined);
    const graphChannel = resolveChannelExpr(parsed.graphPresent ? parsed.graphService : undefined);
    // A service missing the variable resolves to the app default only when the
    // variable is absent entirely; a present service without the variable is
    // the normal case (dev/test rely on it).
    const workerExpr = parsed.worker;
    const graphExpr = parsed.graphService;
    const w = parsed.workerPresent && workerExpr !== undefined ? resolveChannelExpr(workerExpr) : APP_DEFAULT_CHANNEL;
    const g = parsed.graphPresent && graphExpr !== undefined ? resolveChannelExpr(graphExpr) : APP_DEFAULT_CHANNEL;
    if (w !== g) {
        problems.push(
            `worker publishes to "${w}" but graph-service subscribes to "${g}" — events never arrive on the fast path`
        );
    }
    return { problems, skipped: null, workerChannel: w, graphChannel: g };
}

function main() {
    const root = resolve(process.argv[2] || ".");
    let failed = false;
    let checked = 0;
    for (const rel of COMPOSE_FILES) {
        const filePath = join(root, rel);
        if (!existsSync(filePath)) continue;
        const { problems, skipped } = checkFile(filePath);
        if (skipped) continue;
        checked++;
        for (const p of problems) {
            console.error(`${rel}: ${p}`);
            failed = true;
        }
    }
    if (failed) {
        console.error("Event channel consistency FAILED");
        process.exit(1);
    }
    console.log(`Event channel consistency OK (${checked} compose files)`);
}

if (process.argv[1] && process.argv[1].endsWith("check-event-channel-consistency.mjs")) {
    main();
}

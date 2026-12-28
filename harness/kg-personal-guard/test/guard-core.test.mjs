import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync, utimesSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";
import {
    evaluateExecution,
    normalizeConfig,
    parseGuardOutput,
    resolveRepoRoot,
    shellCommandOf,
} from "../guard-core.js";

const repoRoot = path.resolve(
    fileURLToPath(new URL("../../../", import.meta.url)),
);
const destructive = "docker volume prune -f";
const execOf = (command, workdir = repoRoot, name = "bash") => ({
    name,
    arguments: { command, workdir },
});

function backupDir() {
    return mkdtempSync(path.join(tmpdir(), "kg-personal-guard-"));
}
function writeGoodBackups(dir, stale = false) {
    const sql = path.join(dir, "backup-personal-test.sql.gz");
    const mongo = path.join(dir, "backup-personal-test.mongo.gz");
    writeFileSync(sql, gzipSync("COPY public.notes (id) FROM stdin;\n"));
    // Python-сторож ищет BSON-кодированный namespace mongodump: тип 0x02, поле «db»,
    // длина 19 (18 + NUL), «knowledge_personal» + NUL — plain-текст недостаточен,
    // что и сломало эту фикстуру молча (ревью №85, Б2).
    const bsonNs = Buffer.concat([
        Buffer.from([0x02, 0x64, 0x62, 0x00, 0x13, 0x00, 0x00, 0x00]),
        Buffer.from("knowledge_personal\0", "latin1"),
    ]);
    writeFileSync(
        mongo,
        gzipSync(Buffer.concat([bsonNs, Buffer.from("payload")])),
    );
    if (stale) {
        const old = new Date(Date.now() - 72 * 3600 * 1000);
        utimesSync(sql, old, old);
        utimesSync(mongo, old, old);
    }
}

test("shellCommandOf intercepts bash/pwsh commands and terminal_send text", () => {
    assert.equal(shellCommandOf(execOf("echo ok")), "echo ok");
    assert.equal(
        shellCommandOf(execOf("echo ok", repoRoot, "pwsh")),
        "echo ok",
    );
    assert.equal(
        shellCommandOf(execOf("echo ok", repoRoot, "read")),
        undefined,
    );
    assert.equal(shellCommandOf({ name: "bash", arguments: {} }), undefined);
    // terminal_send carries the input in `text`, not `command` (review Б1).
    assert.equal(
        shellCommandOf({
            name: "terminal_send",
            arguments: { sessionId: "t1", text: "echo ok" },
        }),
        "echo ok",
    );
    assert.equal(
        shellCommandOf({
            name: "terminal_send",
            arguments: { sessionId: "t1" },
        }),
        undefined,
    );
    assert.equal(
        shellCommandOf({ name: "terminal_open", arguments: {} }),
        undefined,
    );
});

test("parseGuardOutput maps Python deny and appends kg-backup hint", () => {
    const stdout = JSON.stringify({
        hookSpecificOutput: {
            hookEventName: "PreToolUse",
            permissionDecision: "deny",
            permissionDecisionReason: "нет пригодного бэкапа",
        },
    });
    const decision = parseGuardOutput({ stdout });
    assert.equal(decision.kind, "deny");
    assert.match(decision.reason, /нет пригодного бэкапа/);
    assert.match(decision.reason, /kg-backup/);
});

test("parseGuardOutput fails closed on malformed or failed guard output", () => {
    assert.equal(parseGuardOutput({ stdout: "not json" }).kind, "deny");
    assert.equal(
        parseGuardOutput({ stdout: "{}", code: 1, stderr: "boom" }).kind,
        "deny",
    );
    assert.equal(parseGuardOutput({ timedOut: true }).kind, "deny");
    assert.deepEqual(parseGuardOutput({ stdout: "" }), { kind: "allow" });
});

test("config validation and repo-root resolution are explicit", () => {
    assert.throws(() => normalizeConfig({ timeoutMs: 10 }), /timeoutMs/);
    assert.equal(resolveRepoRoot({}, repoRoot, {}), repoRoot);
    assert.throws(
        () => resolveRepoRoot({ repoRoot: backupDir() }, backupDir(), {}),
        /configured repo root has no/,
    );
});

test("destructive command without usable backups is denied by the real Python guard", async () => {
    const dir = backupDir();
    const decision = await evaluateExecution(
        execOf(destructive),
        { backupDir: dir },
        {},
    );
    assert.equal(decision.kind, "deny");
    assert.match(decision.reason, /Postgres|MongoDB/);
    assert.match(decision.reason, /kg-backup/);
});

test("the same destructive command is allowed with fresh pg and mongo backups", async () => {
    const dir = backupDir();
    writeGoodBackups(dir);
    const decision = await evaluateExecution(
        execOf(destructive),
        { backupDir: dir },
        {},
    );
    assert.deepEqual(decision, { kind: "allow" });
});

test("test-stack down -v and ordinary commands pass without backup gating", async () => {
    const dir = backupDir();
    for (const command of [
        "docker compose -f docker-compose.test.yml down -v",
        "npm run test:unit",
    ]) {
        const decision = await evaluateExecution(
            execOf(command),
            { backupDir: dir },
            {},
        );
        assert.deepEqual(decision, { kind: "allow" }, command);
    }
});

test("backupMaxAgeHours config reaches the Python guard", async () => {
    const dir = backupDir();
    writeGoodBackups(dir, true);
    const denied = await evaluateExecution(
        execOf(destructive),
        { backupDir: dir },
        {},
    );
    assert.equal(denied.kind, "deny");
    const allowed = await evaluateExecution(
        execOf(destructive),
        { backupDir: dir, backupMaxAgeHours: 999 },
        {},
    );
    assert.deepEqual(allowed, { kind: "allow" });
});

test("a missing guard installation fails closed with a teaching reason", async () => {
    const empty = backupDir();
    const decision = await evaluateExecution(
        execOf(destructive, empty),
        { repoRoot: empty },
        {},
    );
    assert.equal(decision.kind, "deny");
    assert.match(
        decision.reason,
        /configured repo root has no scripts\/devops\/guard-personal-data\.py/,
    );
    assert.match(decision.reason, /kg-backup/);
});

test("index apply registers a prepended tools/pre-execute listener and records diagnostics", async () => {
    const index = await import("../index.js");
    const before = index.runtimeState.applyCount;
    const registrations = [];
    const ctx = {
        on(name, listener, options) {
            registrations.push({ name, listener, options });
            return () => {};
        },
    };
    index.apply(ctx, { timeoutMs: 15000 });
    assert.equal(index.runtimeState.applyCount, before + 1);
    assert.equal(registrations.length, 1);
    assert.equal(registrations[0].name, "tools/pre-execute");
    assert.deepEqual(registrations[0].options, { prepend: true });
    assert.equal(
        index.runtimeState.registeredListener,
        registrations[0].listener,
    );
    let delegated = false;
    const decision = await registrations[0].listener(
        { name: "read", arguments: {} },
        async () => {
            delegated = true;
            return { kind: "allow" };
        },
    );
    assert.equal(delegated, true);
    assert.deepEqual(decision, { kind: "allow" });
});

test("apply listener denies a destructive pwsh command without calling next", async () => {
    // Mutation guard for review В1: removing `if (ours.kind === 'deny') return ours`
    // from index.js must turn this test red — the fall-through would call next()
    // and the destructive command would execute.
    const index = await import("../index.js");
    const registrations = [];
    const ctx = {
        on(name, listener, options) {
            registrations.push({ name, listener, options });
            return () => {};
        },
    };
    const empty = backupDir();
    index.apply(ctx, { backupDir: empty });
    let nextCalled = false;
    const decision = await registrations[0].listener(
        {
            name: "pwsh",
            arguments: {
                command: "docker volume rm pgdata_personal",
                workdir: repoRoot,
            },
        },
        async () => {
            nextCalled = true;
            return { kind: "allow" };
        },
    );
    assert.equal(decision.kind, "deny");
    assert.equal(nextCalled, false);
    assert.match(decision.reason, /kg-backup/);
});

test("GUARD-POLICY-1 bypass commands are denied through the real Python guard", async () => {
    const empty = backupDir();
    for (const command of [
        "find backups -type f -delete",
        "find backups -type f -exec rm {} \\;",
        "mv backups /tmp/backups-old",
        "Move-Item backups D:/tmp/backups-old",
        "git clean -xfd",
        "git clean -xfd backups",
    ]) {
        const decision = await evaluateExecution(
            execOf(command),
            { backupDir: empty },
            {},
        );
        assert.equal(decision.kind, "deny", command);
        assert.match(decision.reason, /kg-backup/);
    }
    for (const command of [
        "find backups -type f -print",
        "mv frontend/node_modules /tmp/node_modules",
        "git clean -n",
    ]) {
        const decision = await evaluateExecution(
            execOf(command),
            { backupDir: empty },
            {},
        );
        assert.deepEqual(decision, { kind: "allow" }, command);
    }
    const terminalDecision = await evaluateExecution(
        {
            name: "terminal_send",
            arguments: {
                sessionId: "t1",
                text: "find backups -type f -delete",
            },
        },
        { backupDir: empty },
        {},
    );
    assert.equal(terminalDecision.kind, "deny");
});

test("terminal_send destructive text is denied, harmless text passes", async () => {
    const empty = backupDir();
    const denied = await evaluateExecution(
        {
            name: "terminal_send",
            arguments: {
                sessionId: "t1",
                text: "docker volume rm pgdata_personal",
            },
        },
        { backupDir: empty },
        {},
    );
    assert.equal(denied.kind, "deny");
    assert.match(denied.reason, /kg-backup/);
    const allowed = await evaluateExecution(
        {
            name: "terminal_send",
            arguments: { sessionId: "t1", text: "echo ok" },
        },
        { backupDir: empty },
        {},
    );
    assert.deepEqual(allowed, { kind: "allow" });
    const backupsDeletion = await evaluateExecution(
        {
            name: "terminal_send",
            arguments: { sessionId: "t1", text: "rm -rf backups" },
        },
        { backupDir: empty },
        {},
    );
    assert.equal(backupsDeletion.kind, "deny");
});

test("listener appends one jsonl entry per pre-execute call", async () => {
    const index = await import("../index.js");
    const registrations = [];
    const ctx = {
        on(name, listener, options) {
            registrations.push({ name, listener, options });
            return () => {};
        },
    };
    const empty = backupDir();
    const logFile = path.join(empty, "log", "guard-log.jsonl");
    index.apply(ctx, { backupDir: empty, logFile });
    const listener = registrations[0].listener;
    await listener(
        { name: "bash", arguments: { command: "echo ok", workdir: repoRoot } },
        async () => ({ kind: "allow" }),
    );
    await listener({ name: "read", arguments: {} }, async () => ({
        kind: "allow",
    }));
    const { readFileSync } = await import("node:fs");
    const lines = readFileSync(logFile, "utf8")
        .trim()
        .split("\n")
        .map(JSON.parse);
    assert.equal(lines.length, 2);
    assert.equal(lines[0].tool, "bash");
    assert.equal(lines[0].intercepted, true);
    assert.equal(lines[0].decision, "allow");
    assert.equal(lines[1].tool, "read");
    assert.equal(lines[1].intercepted, false);
    assert.ok(lines[0].ts);
});

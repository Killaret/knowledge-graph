// Tests for check-decision-inventory.mjs (VERIFY-INVENTORY-1).
// Fixture mutations prove the guard is not merely validating that a markdown file exists.

import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = join(here, "..", "..");
const guard = join(here, "check-decision-inventory.mjs");
const fixtureRoot = join(here, "fixtures", "decision-inventory");
const validInventory = join(fixtureRoot, "inventory-valid.md");
const duplicateInventory = join(fixtureRoot, "inventory-duplicate.md");
const registeredScan = join(fixtureRoot, "scan-registered");
const externalScan = join(fixtureRoot, "scan-external");

const cases = [
    {
        name: "real inventory and production tree stay green in migration mode",
        args: [repoRoot],
        expectExit: 0,
        outputIncludes: ["Decision inventory guard OK", "rows"],
    },
    {
        name: "registered fixture event is green",
        args: [repoRoot, `--inventory=${validInventory}`, `--scan-root=${registeredScan}`],
        expectExit: 0,
        outputIncludes: ["Decision inventory guard OK", "1 distinct emitted events"],
    },
    {
        name: "event outside inventory is red",
        args: [repoRoot, `--inventory=${validInventory}`, `--scan-root=${externalScan}`],
        expectExit: 1,
        outputIncludes: ["event outside inventory", "worker.task.unknown"],
    },
    {
        name: "duplicate event in inventory is red",
        args: [repoRoot, `--inventory=${duplicateInventory}`, `--scan-root=${registeredScan}`],
        expectExit: 1,
        outputIncludes: ["duplicate event auth.login.succeeded"],
    },
    {
        name: "strict-unused turns missing emitter red",
        args: [repoRoot, `--inventory=${validInventory}`, `--scan-root=${registeredScan}`, "--strict-unused"],
        expectExit: 1,
        outputIncludes: ["inventory event has no production emitter yet", "worker.task.failed"],
    },
    {
        name: "markdown example is not scanned as production code",
        args: [repoRoot, `--inventory=${validInventory}`, `--scan-root=${registeredScan}`],
        expectExit: 0,
        outputIncludes: ["Decision inventory guard OK"],
        outputExcludes: ["worker.task.unknown"],
    },
];

let failed = false;
for (const testCase of cases) {
    const res = spawnSync("node", [guard, ...testCase.args], { encoding: "utf8" });
    const code = res.status ?? 1;
    const output = `${res.stdout ?? ""}${res.stderr ?? ""}`;
    const problems = [];
    if (code !== testCase.expectExit) {
        problems.push(`exit ${code}, expected ${testCase.expectExit}`);
    }
    for (const needle of testCase.outputIncludes ?? []) {
        if (!output.includes(needle)) problems.push(`output missing "${needle}"`);
    }
    for (const needle of testCase.outputExcludes ?? []) {
        if (output.includes(needle)) problems.push(`output unexpectedly contains "${needle}"`);
    }

    if (problems.length) {
        failed = true;
        console.error(`FAIL ${testCase.name}: ${problems.join("; ")}`);
        console.error(`  output: ${output.trim().slice(0, 700)}`);
    } else {
        console.log(`PASS ${testCase.name}`);
    }
}

process.exit(failed ? 1 : 0);

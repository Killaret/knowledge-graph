// Tests for check-spec-audit-1-register.mjs (owner decision 143).
// Fixture mutations prove the guard still requires specifications while
// review protocols no longer create a live-branch acceptance race.

import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = join(here, "..", "..");
const guard = join(here, "check-spec-audit-1-register.mjs");

function makeRepo(files, registerRows) {
    const root = mkdtempSync(join(tmpdir(), "spec-audit-register-"));
    const tasks = join(root, "docs", "tasks");
    mkdirSync(tasks, { recursive: true });
    for (const file of files) writeFileSync(join(tasks, file), `# ${file}\n`, "utf8");
    writeFileSync(
        join(tasks, "SPEC-AUDIT-1-register.md"),
        registerRows.map((file) => `| ${file} | fixture row |`).join("\n") + "\n",
        "utf8",
    );
    return root;
}

function run(root) {
    const res = spawnSync("node", [guard, root], { encoding: "utf8" });
    return {
        code: res.status ?? 1,
        output: `${res.stdout ?? ""}${res.stderr ?? ""}`,
    };
}

const cases = [];
function fixtureCase(name, files, rows, expectExit, includes) {
    cases.push({ name, files, rows, expectExit, includes });
}

fixtureCase(
    "missing specification is red",
    ["A-1-spec.md"],
    [],
    1,
    ["missing from the register", "A-1-spec.md"],
);
fixtureCase(
    "review-findings file is optional",
    ["A-1-spec.md", "A-1-review-findings.md"],
    ["A-1-spec.md"],
    0,
    ["1 required task files listed", "1 review-findings file(s) optional"],
);
fixtureCase(
    "phantom specification row is red",
    ["A-1-spec.md"],
    ["A-1-spec.md", "GHOST-1-spec.md"],
    1,
    ["do not exist", "GHOST-1-spec.md"],
);
fixtureCase(
    "stale optional review row is not a completeness failure",
    ["A-1-spec.md"],
    ["A-1-spec.md", "OLD-1-review-findings.md"],
    0,
    ["completeness OK"],
);

let failed = false;
for (const testCase of cases) {
    const root = makeRepo(testCase.files, testCase.rows);
    try {
        const { code, output } = run(root);
        const problems = [];
        if (code !== testCase.expectExit) problems.push(`exit ${code}, expected ${testCase.expectExit}`);
        for (const needle of testCase.includes) {
            if (!output.includes(needle)) problems.push(`output missing "${needle}"`);
        }
        if (problems.length) {
            failed = true;
            console.error(`FAIL ${testCase.name}: ${problems.join("; ")}`);
            console.error(`  output: ${output.trim().slice(0, 700)}`);
        } else {
            console.log(`PASS ${testCase.name}`);
        }
    } finally {
        rmSync(root, { recursive: true, force: true });
    }
}

const real = run(repoRoot);
if (real.code === 0 && real.output.includes("required task files listed")) {
    console.log("PASS real repository register is green");
} else {
    failed = true;
    console.error(`FAIL real repository register: exit ${real.code}; ${real.output.trim().slice(0, 700)}`);
}

process.exit(failed ? 1 : 0);

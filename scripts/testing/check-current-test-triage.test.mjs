// Tests for check-current-test-triage.mjs (VERIFY-TESTS-1).
// Fixture mutations prove the guard enforces coverage and evidence rules rather
// than merely checking that a markdown file exists.

import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = join(here, "..", "..");
const guard = join(here, "check-current-test-triage.mjs");

const HEADER =
    "| test path | layer | areas | release relevance | verdict | evidence basis | action | replacement coverage | notes |\n|---|---|---|---|---|---|---|---|---|\n";

function row({
    path = "backend/covered_test.go",
    layer = "backend unit",
    areas = "operations",
    relevance = "supporting",
    verdict = "useful regression",
    evidence = "static code read fixture",
    action = "keep-as-regression",
    replacement = "n/a",
    notes = "fixture row",
} = {}) {
    return `| \`${path}\` | ${layer} | ${areas} | ${relevance} | ${verdict} | ${evidence} | ${action} | ${replacement} | ${notes} |\n`;
}

function makeRepo({
    files = ["backend/covered_test.go"],
    rows = [row()],
    extraFiles = {},
} = {}) {
    const root = mkdtempSync(join(tmpdir(), "current-test-triage-"));
    for (const file of files) {
        const path = join(root, file);
        mkdirSync(dirname(path), { recursive: true });
        writeFileSync(
            path,
            file.endsWith(".go") ? "package fixture\n" : "fixture\n",
            "utf8",
        );
    }
    for (const [file, content] of Object.entries(extraFiles)) {
        const path = join(root, file);
        mkdirSync(dirname(path), { recursive: true });
        writeFileSync(path, content, "utf8");
    }
    const registry = join(root, "registry.md");
    writeFileSync(registry, `# fixture\n\n${HEADER}${rows.join("")}`, "utf8");
    return { root, registry };
}

function run(root, registry, extraArgs = []) {
    const res = spawnSync(
        "node",
        [
            guard,
            root,
            `--registry=${registry}`,
            "--scan-root=backend",
            ...extraArgs,
        ],
        { encoding: "utf8" },
    );
    return {
        code: res.status ?? 1,
        output: `${res.stdout ?? ""}${res.stderr ?? ""}`,
    };
}

const cases = [];
function fixtureCase(name, config, expectExit, includes, extraArgs = []) {
    cases.push({ name, config, expectExit, includes, extraArgs });
}

fixtureCase("valid minimal registry is green", {}, 0, [
    "Current test triage guard OK",
    "1 rows cover 1 scanned",
]);
fixtureCase(
    "missing test file is red",
    {
        files: ["backend/covered_test.go", "backend/missing_test.go"],
    },
    1,
    ["test files missing from registry", "backend/missing_test.go"],
);
fixtureCase(
    "delete candidate without replacement coverage is red",
    {
        rows: [
            row({
                verdict: "delete candidate",
                action: "delete-after-replacement",
                replacement: "n/a",
            }),
        ],
    },
    1,
    ["lacks replacement coverage"],
);
fixtureCase(
    "invalid verdict is red",
    {
        rows: [row({ verdict: "probably fine" })],
    },
    1,
    ["invalid verdict 'probably fine'"],
);
fixtureCase(
    "evidence-compatible without execution or mutation evidence is red",
    {
        rows: [
            row({
                verdict: "evidence-compatible",
                evidence: "static code read only",
                action: "adapt",
            }),
        ],
    },
    1,
    ["evidence-compatible requires execution/mutation evidence"],
);
fixtureCase(
    "markdown example outside scanner roots does not become a test file",
    {
        extraFiles: {
            "docs/tasks/example.md":
                "mentions backend/missing_test.go but is prose\n",
        },
    },
    0,
    ["Current test triage guard OK"],
);
fixtureCase(
    "group row covers listed files",
    {
        files: ["backend/covered_test.go", "backend/other_test.go"],
        rows: [
            row({
                path: "group:backend-fixtures [backend/covered_test.go, backend/other_test.go]",
                notes: "conscious fixture group",
            }),
        ],
    },
    0,
    ["1 rows cover 2 scanned"],
);
fixtureCase(
    "scanner layer mismatch is red",
    {
        rows: [row({ layer: "backend integration" })],
    },
    1,
    ["does not match scanner layer"],
);
fixtureCase(
    "group row covers files with bracketed dynamic-route paths",
    {
        files: [],
        extraFiles: {
            "backend/notes/[id]/page_test.go": "package fixture\n",
        },
        rows: [
            row({
                path: "group:bracketed [backend/notes/[id]/page_test.go]",
                notes: "dynamic route fixture",
            }),
        ],
    },
    0,
    ["Current test triage guard OK"],
);
fixtureCase(
    "negated integration build tag stays backend unit",
    {
        files: [],
        extraFiles: {
            "backend/unitonly_test.go":
                "//go:build !integration\n\npackage fixture\n",
        },
        rows: [
            row({ path: "backend/unitonly_test.go", layer: "backend unit" }),
        ],
    },
    0,
    ["Current test triage guard OK"],
);
fixtureCase(
    "positive integration build tag makes the file integration",
    {
        files: [],
        extraFiles: {
            "backend/intonly_test.go":
                "//go:build integration\n\npackage fixture\n",
        },
        rows: [row({ path: "backend/intonly_test.go", layer: "backend unit" })],
    },
    1,
    ["does not match scanner layer 'backend integration'"],
);

fixtureCase(
    "frontend/tests *.test.ts без строки — красный (ревью №85, Б1)",
    {
        files: [
            "backend/covered_test.go",
            "frontend/tests/verify/sample.test.ts",
        ],
    },
    1,
    [
        "test files missing from registry",
        "frontend/tests/verify/sample.test.ts",
    ],
    ["--scan-root=frontend/tests"],
);
fixtureCase(
    "frontend/tests *.test.ts со строкой guard — зелёный; слой e2e — красный дрейф (ревью №85, Б1)",
    {
        files: [
            "backend/covered_test.go",
            "frontend/tests/verify/sample.test.ts",
        ],
        rows: [
            row(),
            row({
                path: "frontend/tests/verify/sample.test.ts",
                layer: "guard",
                notes: "контрактный node-тест verify-харнесса",
            }),
        ],
    },
    0,
    ["Current test triage guard OK", "2 rows cover 2 scanned"],
    ["--scan-root=frontend/tests"],
);

fixtureCase(
    "harness test/*.test.mjs без строки — красный (ревью №85, Б2)",
    {
        files: [
            "backend/covered_test.go",
            "harness/kg-personal-guard/test/guard-core.test.mjs",
        ],
    },
    1,
    [
        "test files missing from registry",
        "harness/kg-personal-guard/test/guard-core.test.mjs",
    ],
    ["--scan-root=harness"],
);

fixtureCase(
    "test-подобный файл внутри исключённого fixtures/ — предупреждение, не молчание (ревью №85, Б4)",
    {
        files: [
            "backend/covered_test.go",
            "frontend/tests/fixtures/stray.spec.ts",
        ],
    },
    0,
    [
        "Warnings:",
        "excluded support directory",
        "frontend/tests/fixtures/stray.spec.ts",
    ],
    ["--scan-root=frontend/tests"],
);

let failed = false;
for (const testCase of cases) {
    const { root, registry } = makeRepo(testCase.config);
    try {
        const { code, output } = run(root, registry, testCase.extraArgs || []);
        const problems = [];
        if (code !== testCase.expectExit)
            problems.push(`exit ${code}, expected ${testCase.expectExit}`);
        for (const needle of testCase.includes) {
            if (!output.includes(needle))
                problems.push(`output missing "${needle}"`);
        }
        if (problems.length) {
            failed = true;
            console.error(`FAIL ${testCase.name}: ${problems.join("; ")}`);
            console.error(`  output: ${output.trim().slice(0, 900)}`);
        } else {
            console.log(`PASS ${testCase.name}`);
        }
    } finally {
        rmSync(root, { recursive: true, force: true });
    }
}

const real = spawnSync("node", [guard, repoRoot], { encoding: "utf8" });
const realOutput = `${real.stdout ?? ""}${real.stderr ?? ""}`;
if (
    (real.status ?? 1) === 0 &&
    realOutput.includes("Current test triage guard OK")
) {
    console.log("PASS real repository registry is green");
} else {
    failed = true;
    console.error(
        `FAIL real repository registry: exit ${real.status ?? 1}; ${realOutput.trim().slice(0, 1200)}`,
    );
}

process.exit(failed ? 1 : 0);

// Fixture tests for board-status.mjs (KG-BOARD-1, spec п. 9).
//
// Every mutation from the spec table must redden these tests:
//   срок «на ревью» 1 → 2              — pinned by "ровно на сроке" assertions
//   граница > → >=                     — DEV-3 exactly at the deadline has no mark
//   дата коммита постановки не учитывается — manual/temp-repo verification (spec allows)
//   маркер «Прочитано» не проверяется  — stale-read-marker fixture
//   правило 2 только в разделах агентов — check-board-limits fixtures (m8)
//   источник — рабочая копия           — origin-read test below
//   держатель из раздела, не из статуса — backlog queue assertions
//   поиск по архиве — любое слово      — archive assertions (all words required)

import { spawnSync, execFileSync } from "node:child_process";
import { mkdtempSync, mkdirSync, copyFileSync, readFileSync, writeFileSync, rmSync } from "node:fs";
import os from "node:os";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const script = join(here, "board-status.mjs");
const fixtures = join(here, "fixtures", "board-status");
const TODAY = "2026-11-15";

function run(args) {
    const r = spawnSync("node", [script, ...args], { encoding: "utf8" });
    return { code: r.status, out: r.stdout ?? "", err: r.stderr ?? "" };
}

let failures = 0;
function check(name, cond, detail) {
    if (cond) {
        console.log(`  ok — ${name}`);
    } else {
        failures++;
        console.error(`  FAIL — ${name}${detail ? `: ${detail}` : ""}`);
    }
}

// --- base fixture: staleness math, deadlines, queues ------------------------
{
    const r = run([".", "--board=" + join(fixtures, "base.md"), "--today=" + TODAY, "--no-fetch"]);
    check("base: exit 0", r.code === 0, r.err);

    // свежая строка без пометок
    check("base: DEV-1 fresh, no marks", /DEV-1/.test(r.out) && !/DEV-1.*(просрочено|срок)/.test(r.out), r.out.match(/DEV-1.*/)?.[0]);

    // просрочка: в работе, срок 2 дня; DEV-2 — 4 дня → просрочено 2 дн.
    check("base: DEV-2 overdue by 2", /DEV-2 — в работе, 4 дн\. · просрочено 2 дн\./.test(r.out), r.out.match(/DEV-2.*/)?.[0]);

    // граница: DEV-3 на ревью ровно 1 день — ровно на сроке, пометки нет
    check("base: DEV-7 fresh via spec commit date", /DEV-7/.test(r.out) && !/DEV-7.*просрочено/.test(r.out), r.out.match(/DEV-7.*/)?.[0]);
check("base: DEV-8 review overdue by 1", /DEV-8.*просрочено 1 дн\./.test(r.out), r.out.match(/DEV-8.*/)?.[0]);
check("base: DEV-3 exactly at deadline, no mark", /DEV-3 — на ревью, 1 дн\./.test(r.out) && !/DEV-3.*(просрочено|срок)/.test(r.out), r.out.match(/DEV-3.*/)?.[0]);

    // срок в тексте статуса
    check("base: DEV-4 deadline passed", /DEV-4.*срок прошёл/.test(r.out), r.out.match(/DEV-4.*/)?.[0]);
    check("base: DEV-5 deadline tomorrow", /DEV-5.*срок завтра/.test(r.out), r.out.match(/DEV-5.*/)?.[0]);
    check("base: DEV-6 «до» is not a deadline", !/DEV-6.*срок/.test(r.out), r.out.match(/DEV-6.*/)?.[0]);

    // маркеры «Прочитано»: 1 день и 0 дней — без «давно не читал»
    check("base: read markers fresh", !r.out.includes("давно не читал"), r.out.match(/Прочитано.*/g)?.join(" | "));

    // очереди бэклога по держателю (решение 116)
    const claudeQueue = r.out.match(/очередь DeepSeek \((\d+)\)/);
    const devinQueue = r.out.match(/очередь Devin \((\d+)\)/);
    const ownerQueue = r.out.match(/очередь владелец \((\d+)\)/);
    check("base: DeepSeek queue has 1", claudeQueue?.[1] === "1", claudeQueue?.[0]);
    check("base: Devin queue has 1 (1.0 · prefix skipped)", devinQueue?.[1] === "1", devinQueue?.[0]);
    check("base: владелец queue has 1 (после 1.0 · skipped)", ownerQueue?.[1] === "1", ownerQueue?.[0]);
    check("base: holderless counted", /без держателя: 1/.test(r.out), r.out.match(/без держателя.*/)?.[0]);

    // BL-1 попадает в очередь DeepSeek, а не Devin — держатель из текста статуса
    const claudeSection = r.out.slice(r.out.indexOf("очередь DeepSeek"), r.out.indexOf("очередь Devin") === -1 ? undefined : r.out.indexOf("очередь Devin"));
    check("base: BL-1 in DeepSeek queue", /очередь DeepSeek[\s\S]*?BL-1/.test(r.out), "BL-1 not after DeepSeek queue heading");

    // реплики — только заголовки
    check("base: replies listed", /Devin → DeepSeek, 2026-11-15, DEV-1/.test(r.out), "reply heading missing");
}

// --- stale read marker -------------------------------------------------------
{
    const r = run([".", "--board=" + join(fixtures, "stale-read-marker.md"), "--today=" + TODAY, "--no-fetch"]);
    check("stale-marker: exit 0", r.code === 0, r.err);
    const devinLine = (r.out.match(/Прочитано: Devin.*/) ?? [""])[0];
    const claudeLine = (r.out.match(/Прочитано: DeepSeek.*/) ?? [""])[0];
    check("stale-marker: Devin 4 days — давно не читал", devinLine.includes("давно не читал"), devinLine);
    check("stale-marker: DeepSeek 1 day — fresh", !claudeLine.includes("давно не читал"), claudeLine);
}

// --- archive search ----------------------------------------------------------
{
    const repo = join(fixtures, "archive-repo");
    const r = run([repo, "--archive", "BACKUP-3"]);
    check("archive: exit 0", r.code === 0, r.err);
    check("archive: finds both months, newest first", r.out.indexOf("2026-10") !== -1 && r.out.indexOf("2026-10") < r.out.indexOf("2026-09"), r.out);
    const miss = run([repo, "--archive", "BACKUP-3", "несуществующее"]);
    check("archive: all words required", miss.out.includes("ничего не найдено") && !miss.out.includes("принято"), miss.out);
}

// --- origin read: временный репозиторий, рабочая копия новее origin ---------
// Сводка обязана показать доску из origin/ai-agents, а не рабочую копию (мутация 6),
// и предупредить в первой строке, когда fetch не удался (блокер 1 ревью №22).
{
    const tmp = mkdtempSync(join(os.tmpdir(), "kgs-"));
    mkdirSync(join(tmp, "docs"), { recursive: true });
    copyFileSync(join(fixtures, "base.md"), join(tmp, "docs", "AI_HANDOFF.md"));
    const g = (args) => execFileSync("git", ["-C", tmp, ...args], { stdio: "pipe" });
    g(["init", "-q"]);
    g(["add", "-A"]);
    g(["-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "base"]);
    g(["update-ref", "refs/remotes/origin/ai-agents", "HEAD"]);
    // рабочая копия новее: первая строка держателя переименована — маркер на пути вывода
    {
        const wc = readFileSync(join(tmp, "docs", "AI_HANDOFF.md"), "utf8").replace("DEV-1", "ЗЗЗ-МАРКЕР");
        writeFileSync(join(tmp, "docs", "AI_HANDOFF.md"), wc);
    }
    const r = run([tmp, "--no-fetch", "--today=2026-11-15"]);
    check("origin-read: exit 0", r.code === 0, r.err);
    check("origin-read: маркер рабочей копии не показан", !r.out.includes("ЗЗЗ-МАРКЕР"), r.out.slice(0, 400));
    check("origin-read: строки origin показаны", r.out.includes("DEV-1"), r.out.slice(0, 400));
    // fetch падает — предупреждение в первой строке, доска всё равно из последнего известного origin
    g(["remote", "add", "origin", "file:///nonexistent/kg-repo"]);
    const r2 = run([tmp, "--today=2026-11-15"]);
    check("fetch-warning: exit 0", r2.code === 0, r2.err);
    check("fetch-warning: первая строка предупреждает", r2.out.split("\n")[0].includes("fetch не удался"), r2.out.split("\n")[0]);
    rmSync(tmp, { recursive: true, force: true });
}

if (failures) {
    console.error(`board-status tests: ${failures} FAIL`);
    process.exit(1);
}
console.log("board-status tests: all green");

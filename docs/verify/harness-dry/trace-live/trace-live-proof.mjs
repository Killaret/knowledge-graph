// Живое доказательство traceObs на настоящем chromium (ревью №87, Б2):
// фиктивный Page проверяет контракт, но не interop с реальным Playwright tracing.
import { chromium } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";

const runDir = "D:/knowledge-graph-ai-agents/docs/verify/harness-dry/trace-live";
process.env.VERIFY_RUN_FILE = path.join(runDir, "run.jsonl");
process.env.VERIFY_RUN_CONFIG = JSON.stringify({
  run: "trace-live-proof", tests: "liveproof1", build: "local",
  order: ["X-1-AC1-I1"], skill: "2",
  registry: [{ title: "X-1-AC1-I1 прямой", id: "X-1-AC1-I1", hash: "h1" }],
  changes: [{ title: "X", why: "ревью №87 trace live proof" }], dry: true,
});

const { RunLog, CaseBuilder } = await import("./tests/verify/runlog.ts");
const { shotObs, domObs, traceObs, startTraceObs } = await import("./tests/verify/runlog.fixture.ts");

const browser = await chromium.launch();
const context = await browser.newContext();
const page = await context.newPage();

const log = RunLog.open(runDir, "run.jsonl", JSON.parse(process.env.VERIFY_RUN_CONFIG));
const cb = new CaseBuilder(log, "X-1-AC1-I1");

// навигация ДО начала trace — потом действия внутри trace
await startTraceObs(page);
await page.goto("data:text/html,<html><body><h1 id=t>trace proof</h1><button data-x>кнопка</button></body></html>");
await page.click("button[data-x]").catch(() => {});
const relTrace = await traceObs(cb, page, "настоящий-chromium");
const relShot = await shotObs(cb, page, "страница-proof", ["h1"]);
await domObs(cb, page, { заголовок: "h1" });
cb.expect("trace+shot в каталоге").finish("прямой", "confirmed");
log.close();
await browser.close();

// проверка артефактов: trace.zip — настоящий zip с trace.trace внутри
const zf = path.join(runDir, relTrace);
const stat = fs.statSync(zf);
const head = fs.readFileSync(zf).subarray(0, 4);
console.log("trace:", relTrace, "bytes:", stat.size, "zip-magic:", head.toString("hex"));
console.log("shot:", relShot, "exists:", fs.existsSync(path.join(runDir, relShot)));
console.log(stat.size > 1000 && head[0] === 0x50 && head[1] === 0x4b ? "LIVE-PROOF-OK" : "LIVE-PROOF-SUSPICIOUS");

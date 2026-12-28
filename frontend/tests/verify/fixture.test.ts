/**
 * Тесты помощников runlog.fixture — shotObs/domObs/traceObs на фиктивном Page
 * (ревью №87, Б2: помощники обязаны исполняться, а не только определяться).
 * Проверяется контракт: файлы скриншотов/traces попадают в каталог прогона,
 * журнал связывает их воспроизводимыми относительными путями в obs/ref.
 * Прогон: cd frontend && npm run test:harness
 */
import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { RunLog, CaseBuilder } from "./runlog";
import { shotObs, domObs, traceObs, startTraceObs } from "./runlog.fixture";

function tmpdir(): string {
  return fs.mkdtempSync(path.join(os.tmpdir(), "fixture-test-"));
}

function cfg() {
  return {
    run: "fixture-test",
    tests: "abc1234",
    build: "test-build",
    order: ["X-1-AC1-I1"],
    skill: "2",
    registry: [{ title: "X-1-AC1-I1 прямой", id: "X-1-AC1-I1", hash: "h1" }],
    changes: [{ title: "X-1-AC1-I1 прямой", why: "ревью №87" }],
    dry: true,
  };
}

interface FakeTracing {
  started: boolean;
  chunks: string[];
  start(opts?: unknown): Promise<void>;
  startChunk(): Promise<void>;
  stopChunk(opts: { path: string }): Promise<void>;
}

function fakePage(): {
  page: never;
  tracing: FakeTracing;
} {
  const written: string[] = [];
  const tracing: FakeTracing = {
    started: false,
    chunks: [],
    async start() {
      if (this.started) throw new Error("tracing already started");
      this.started = true;
    },
    async startChunk() {
      this.chunks.push("start");
    },
    async stopChunk(opts: { path: string }) {
      fs.writeFileSync(opts.path, "ZIP-TRACE-DATA");
      this.chunks.push(`stop:${path.basename(opts.path)}`);
    },
  };
  const locator = {
    first() {
      return {
        async isVisible() {
          return true;
        },
        async boundingBox() {
          return { width: 120, height: 24, x: 5, y: 7 };
        },
        async evaluate(fn: (el: { textContent: string }) => unknown) {
          return fn({ textContent: "  текст кнопки  " });
        },
      };
    },
  };
  const page = {
    url: () => "http://127.0.0.1:3002/graph",
    async screenshot(opts: { path: string }) {
      fs.writeFileSync(opts.path, "PNG-DATA");
      written.push(opts.path);
    },
    locator: () => locator,
    context: () => ({ tracing }),
  };
  return { page: page as never, tracing };
}

function journalLines(file: string): Record<string, unknown>[] {
  return fs
    .readFileSync(file, "utf8")
    .split("\n")
    .filter((l) => l.trim())
    .map((l) => JSON.parse(l));
}

test("shotObs пишет скриншот в каталог прогона и связывает ref относительным путём", async () => {
  const dir = tmpdir();
  process.env.VERIFY_RUN_FILE = path.join(dir, "run.jsonl");
  delete process.env.VERIFY_RUN_DIR;
  const log = RunLog.open(dir, "run.jsonl", cfg());
  const cb = new CaseBuilder(log, "X-1-AC1-I1");
  const { page } = fakePage();

  const rel = await shotObs(cb, page, "главная-граф", ['[data-testid="x"]']);
  cb.expect("visible").finish("прямой", "confirmed");
  log.close();

  assert.equal(rel.startsWith("shots/"), true, rel);
  assert.ok(fs.existsSync(path.join(dir, rel)), `файл ${rel} обязан лежать в каталоге прогона`);
  const recs = journalLines(path.join(dir, "run.jsonl"));
  const caseRec = recs.find((r) => r.type === "case") as {
    obs: string[];
    ref: { value: string }[];
  };
  assert.ok(
    caseRec.obs.some((o) => o.includes("shots/")),
    "obs ссылается на снимок"
  );
  assert.ok(
    caseRec.ref.some((r) => r.value === rel),
    `ref содержит воспроизводимый путь ${rel}`
  );
  // измерения — часть наблюдения, не «вижу страницу»
  assert.ok(
    caseRec.obs.some((o) => /url=\/graph/.test(o)),
    "url в измерениях"
  );
  assert.ok(
    caseRec.obs.some((o) => /visible 120x24/.test(o)),
    "геометрия в измерениях"
  );
});

test("domObs пишет технические измерения DOM без скриншота", async () => {
  const dir = tmpdir();
  process.env.VERIFY_RUN_FILE = path.join(dir, "run.jsonl");
  const log = RunLog.open(dir, "run.jsonl", cfg());
  const cb = new CaseBuilder(log, "X-1-AC1-I1");
  const { page } = fakePage();

  await domObs(cb, page, { кнопка: '[data-testid="save"]' });
  cb.expect("text_len>0").finish("прямой", "confirmed");
  log.close();

  const recs = journalLines(path.join(dir, "run.jsonl"));
  const caseRec = recs.find((r) => r.type === "case") as { obs: string[] };
  assert.ok(
    caseRec.obs.some((o) => /кнопка=visible 120x24 text_len=12/.test(o)),
    caseRec.obs.join(" | ")
  );
});

test("traceObs пишет trace.zip в каталог прогона и связывает ref; повторный вызов работает", async () => {
  const dir = tmpdir();
  process.env.VERIFY_RUN_FILE = path.join(dir, "run.jsonl");
  const log = RunLog.open(dir, "run.jsonl", cfg());
  const cb = new CaseBuilder(log, "X-1-AC1-I1");
  const { page, tracing } = fakePage();

  await startTraceObs(page);
  const rel1 = await traceObs(cb, page, "захват-узла");
  const rel2 = await traceObs(cb, page, "захват-узла");
  cb.expect("trace exists").finish("прямой", "confirmed");
  log.close();

  assert.notEqual(rel1, rel2, "нумерация различает захваты");
  assert.ok(fs.existsSync(path.join(dir, rel1)), rel1);
  assert.ok(fs.existsSync(path.join(dir, rel2)), rel2);
  const recs = journalLines(path.join(dir, "run.jsonl"));
  const caseRec = recs.find((r) => r.type === "case") as {
    obs: string[];
    ref: { value: string }[];
  };
  assert.deepEqual(
    caseRec.ref.map((r) => r.value),
    [rel1, rel2],
    "оба trace связаны воспроизводимыми путями"
  );
  assert.equal(tracing.started, true, "сессия открыта самой фикстурой");
});

test("traceObs на внешней сессии не падает — работает чанками", async () => {
  const dir = tmpdir();
  process.env.VERIFY_RUN_FILE = path.join(dir, "run.jsonl");
  const log = RunLog.open(dir, "run.jsonl", cfg());
  const cb = new CaseBuilder(log, "X-1-AC1-I1");
  const { page, tracing } = fakePage();
  tracing.started = true; // внешняя сессия, как от раннера с trace-конфигом

  const rel = await traceObs(cb, page, "внешний");
  cb.expect("ok").finish("прямой", "confirmed");
  log.close();

  assert.ok(fs.existsSync(path.join(dir, rel)), rel);
});

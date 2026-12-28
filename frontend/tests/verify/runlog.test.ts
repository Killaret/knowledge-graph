/**
 * Тесты писателя журнала прогона TS — зеркало verifyrun_test.go.
 * Прогон: cd frontend && npx tsx --test tests/verify/runlog.test.ts tests/verify/poll.test.ts
 */
import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { RunLog, RunLogError, testsCommitFromGit } from "./runlog";
import { pollUntil, pollTrue } from "./poll";

function tmpdir(): string {
  return fs.mkdtempSync(path.join(os.tmpdir(), "runlog-test-"));
}

function cfg() {
  return {
    run: "test-run-1",
    tests: "abc1234",
    build: "test-build",
    order: ["X-1-AC1-I1"],
    skill: "2",
    registry: [{ title: "X-1-AC1-I1 прямой", id: "X-1-AC1-I1", hash: "h1" }],
    changes: [{ title: "X-1-AC1-I1 прямой", why: "постановка VERIFY-HARNESS-1" }],
    dry: true,
  };
}

function readRecords(file: string): Record<string, unknown>[] {
  return fs
    .readFileSync(file, "utf8")
    .split("\n")
    .filter((l) => l.trim())
    .map((l) => JSON.parse(l));
}

test("запись start по контракту", () => {
  const dir = tmpdir();
  const log = RunLog.open(dir, "run.jsonl", cfg());
  log.close();
  const recs = readRecords(path.join(dir, "run.jsonl"));
  assert.equal(recs.length, 1);
  const s = recs[0];
  for (const k of [
    "type",
    "run",
    "tests",
    "build",
    "order",
    "registry",
    "changes",
    "ts",
    "skill",
    "dry",
  ]) {
    assert.ok(k in s, `в start нет поля ${k}`);
  }
  assert.equal(s.type, "start");
  assert.equal(s.dry, true);
  assert.match(s.ts as string, /T.+Z$/);
});

test("запись случая по контракту и actual выводится из obs", () => {
  const dir = tmpdir();
  const log = RunLog.open(dir, "run.jsonl", cfg());
  log
    .startCase("X-1-AC1-I1")
    .obs("ВХОД", "deny")
    .obs("ЖУРНАЛ", "chain=1")
    .obs("API", "p1")
    .ref("ЖУРНАЛ", "docker logs kg-test-backend --since X", "event=note.create.ok")
    .expect("отказ")
    .canary("метка после 2 попыток")
    .attempts(2)
    .finish("прямой", "confirmed");
  log.close();
  const c = readRecords(path.join(dir, "run.jsonl"))[1];
  for (const k of [
    "type",
    "run",
    "tests",
    "id",
    "case",
    "expected",
    "actual",
    "obs",
    "ref",
    "verdict",
    "ts",
    "n",
    "canary",
    "attempts",
  ]) {
    assert.ok(k in c, `в случае нет поля ${k}`);
  }
  assert.equal(c.actual, "deny; chain=1; p1");
  assert.deepEqual(c.obs, ["ВХОД: deny", "ЖУРНАЛ: chain=1", "API: p1"]);
  assert.equal(c.n, 1);
  assert.equal(c.case, "прямой");
});

test("записи вне каталога результата отклоняются", () => {
  const dir = tmpdir();
  for (const bad of ["../evil.jsonl", "a/b.jsonl", "", ".."]) {
    assert.throws(() => RunLog.open(dir, bad, cfg()), RunLogError, `имя ${bad} принято`);
  }
  assert.throws(() => RunLog.open("", "run.jsonl", cfg()), RunLogError);
});

test("+wt отклоняется без dry, принимается с dry", () => {
  const dir = tmpdir();
  assert.throws(
    () => RunLog.open(dir, "run.jsonl", { ...cfg(), dry: false, tests: "abc1234+wt" }),
    /\+wt/
  );
  const log = RunLog.open(dir, "run2.jsonl", { ...cfg(), tests: "abc1234+wt" });
  log.close();
});

test("валидация finish: expected, obs, сбой, причина, один finish", () => {
  const dir = tmpdir();
  const log = RunLog.open(dir, "run.jsonl", cfg());
  assert.throws(
    () => log.startCase("X-1-AC1-I1").obs("ВХОД", "x").finish("прямой", "confirmed"),
    /expected/
  );
  assert.throws(
    () => log.startCase("X-1-AC1-I1").expect("e").finish("прямой", "confirmed"),
    /наблюдений/
  );
  assert.throws(
    () => log.startCase("X-1-AC1-I1").expect("e").obs("ВХОД", "x").finish("сбой", "confirmed"),
    /сбой/
  );
  assert.throws(
    () => log.startCase("X-1-AC1-I1").expect("e").obs("ВХОД", "x").finish("прямой", "not-checked"),
    /причины|reason/
  );
  const cb = log.startCase("X-1-AC1-I1").expect("e").obs("ВХОД", "x");
  cb.finish("прямой", "confirmed");
  assert.throws(() => cb.finish("прямой", "confirmed"), /одна/);
  log.close();
});

test("сбой пишется без obs — это не наблюдение", () => {
  const dir = tmpdir();
  const log = RunLog.open(dir, "run.jsonl", cfg());
  log.startCase("X-1-AC1-I1").finish("сбой", "not-checked", "обвязка упала до наблюдений");
  log.close();
  const c = readRecords(path.join(dir, "run.jsonl"))[1];
  assert.equal(c.case, "сбой");
  assert.equal(c.verdict, "not-checked");
});

test("журнал дополняется, не перезаписывается", () => {
  const dir = tmpdir();
  const a = RunLog.open(dir, "run.jsonl", cfg());
  a.startCase("X-1-AC1-I1").expect("e").obs("ВХОД", "x").finish("прямой", "confirmed");
  a.close();
  const b = RunLog.open(dir, "run.jsonl", cfg());
  b.close();
  assert.equal(readRecords(path.join(dir, "run.jsonl")).length, 3);
});

test("openFromEnv требует VERIFY_RUN_FILE", () => {
  delete process.env.VERIFY_RUN_FILE;
  assert.throws(() => RunLog.openFromEnv(cfg()), /VERIFY_RUN_FILE/);
  const dir = tmpdir();
  process.env.VERIFY_RUN_FILE = path.join(dir, "env-run.jsonl");
  const log = RunLog.openFromEnv(cfg());
  log.close();
  assert.equal(readRecords(process.env.VERIFY_RUN_FILE).length, 1);
  delete process.env.VERIFY_RUN_FILE;
});

test("pollUntil считает попытки и возвращает значение", async () => {
  let calls = 0;
  const r = await pollUntil(() => {
    calls += 1;
    return calls >= 3 ? "done" : null;
  });
  assert.equal(r.ok, true);
  assert.equal(r.attempts, 3);
  assert.equal(r.value, "done");
});

test("pollUntil таймаут — не ошибка, попытки видны", async () => {
  const r = await pollTrue(() => false, { intervalMs: 20, timeoutMs: 100 });
  assert.equal(r.ok, false);
  assert.ok(r.attempts >= 2, `attempts=${r.attempts}`);
});

test("pollUntil ошибка условия прерывает ожидание", async () => {
  let calls = 0;
  await assert.rejects(
    pollUntil(() => {
      calls += 1;
      if (calls === 2) throw new Error("стенд отказал");
      return null;
    }),
    /стенд отказал/
  );
  assert.equal(calls, 2);
});
test("refHook обогащает ссылки — точка расширения контракт-валидации", () => {
  const dir = tmpdir();
  const log = RunLog.open(dir, "run.jsonl", cfg());
  log.setRefHook((src) => (src === "API" ? { contract: "ok" } : null));
  log
    .startCase("X-1-AC1-I1")
    .expect("e")
    .obs("ВХОД", "x")
    .ref("API", "GET /notes/1", "title=T")
    .ref("ЛОГ", "docker logs …", "event=x")
    .finish("прямой", "confirmed");
  log.close();
  const refs = readRecords(path.join(dir, "run.jsonl"))[1].ref as Record<string, unknown>[];
  assert.equal(refs[0].contract, "ok");
  assert.equal(refs[1].contract, undefined);
});

test("testsCommitFromGit: чистое дерево — хеш коммита, грязное — суффикс +wt", () => {
  const dir = tmpdir();
  const git = (args: string[]) => execFileSync("git", args, { cwd: dir, stdio: "ignore" });
  git(["init"]);
  fs.writeFileSync(path.join(dir, "spec.ts"), "test('x', () => {})\n");
  git(["add", "spec.ts"]);
  git([
    "-c",
    "user.name=Verify Test",
    "-c",
    "user.email=verify@example.test",
    "commit",
    "-m",
    "initial tests",
  ]);
  const clean = testsCommitFromGit(dir);
  assert.match(clean, /^[0-9a-f]{40}$/);
  fs.appendFileSync(path.join(dir, "spec.ts"), "// working-tree change\n");
  assert.equal(testsCommitFromGit(dir), `${clean}+wt`);
});

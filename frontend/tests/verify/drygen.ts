/**
 * Генератор случаев сухой пары обвязки (VERIFY-HARNESS-1) — пишет вымышленные случаи
 * инварианта DRY-1-AC2-I1 (состояние) в журнал сухого прогона через настоящий TS-писатель.
 * Не тест продукта: стенд вымышленный. Драйвер — scripts/verify/dry-pair.py:
 *
 *   VERIFY_DRY_DIR=<каталог> VERIFY_DRY_RUN=dry-a|dry-b VERIFY_DRY_ORDER=<json> \
 *     npx tsx tests/verify/drygen.ts
 */
import { RunLog } from "./runlog";

const dir = process.env.VERIFY_DRY_DIR;
const run = process.env.VERIFY_DRY_RUN;
const testsCommit = process.env.VERIFY_DRY_TESTS;
if (!dir || !run) {
  console.error("drygen: VERIFY_DRY_DIR/VERIFY_DRY_RUN не заданы");
  process.exit(2);
}
if (!testsCommit) {
  console.error("drygen: VERIFY_DRY_TESTS не задан — коммит тестов вычисляет драйвер по git HEAD");
  process.exit(2);
}

const log = RunLog.open(dir, `${run}.jsonl`, {
  run,
  tests: `${testsCommit}+wt`,
  build: "dry-fixture",
  order: process.env.VERIFY_DRY_ORDER ? JSON.parse(process.env.VERIFY_DRY_ORDER) : [],
  skill: "2",
  registry: [
    { title: "DRY-1-AC2-I1 чтение созданной заметки (ts)", id: "DRY-1-AC2-I1", hash: "dryh2" },
  ],
  changes: [
    {
      title: "DRY-1-AC2-I1 чтение созданной заметки (ts)",
      why: "сухая пара обвязки VERIFY-HARNESS-1, случаи ts-писателя",
    },
  ],
  dry: true,
});

// Прямой: созданная через HTTP заметка читается через API с тем же заголовком — не тем окном, которым создана.
log
  .startCase("DRY-1-AC2-I1")
  .obs("HTTP", "POST /notes 201 id=dry-note-1")
  .obs("API", "GET /notes/dry-note-1 title='Сухая заметка'")
  .obs("UI", "note-list-item visible 320x48 text_len=12")
  .ref("API", "GET /api/notes/dry-note-1", "title=Сухая заметка", true)
  .expect("заголовок читается через API")
  .attempts(2)
  .finish("прямой", "confirmed");

// Обратный: несуществующая заметка не читается — состояние проверено в обе стороны.
log
  .startCase("DRY-1-AC2-I1")
  .obs("API", "GET /notes/dry-absent 404")
  .obs("UI", "note-list-item hidden")
  .ref("API", "GET /api/notes/dry-absent", "404", false)
  .expect("несуществующая заметка не читается")
  .attempts(1)
  .finish("обратный", "confirmed");

log.close();
console.log(`drygen(ts): случаи DRY-1-AC2-I1 записаны в ${run}.jsonl`);

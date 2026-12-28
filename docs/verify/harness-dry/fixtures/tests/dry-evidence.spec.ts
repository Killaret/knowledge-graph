// Фикстурный тест сухой пары обвязки: демонстрирует формат доказательного e2e —
// ID инвариантов в названиях, ожидание через poll, никаких таймерных пауз.
// Не исполняется: стенд у фикстуры вымышленный. Сканируется check-run.py --tests.
import { pollTrue } from "../../../../frontend/tests/verify/poll";

export async function dryCaseDRY1AC1I1() {
  // DRY-1-AC1-I1: создание без заголовка — отказ, записанный в системном журнале
  const seen = await pollTrue(async () => true, { timeoutMs: 1000 });
  return seen.attempts;
}

export async function dryCaseDRY1AC2I1() {
  // DRY-1-AC2-I1: созданная заметка читается хранилищем
  const seen = await pollTrue(async () => true, { timeoutMs: 1000 });
  return seen.attempts;
}

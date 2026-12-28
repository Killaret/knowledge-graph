/**
 * Помощник опроса для доказательных e2e — единственное место, где допустима пауза
 * между попытками. Фиксированные паузы (waitForTimeout/setTimeout/sleep) в тестах —
 * нарушение verify-by-spec на обоих уровнях; scan_tests check-run.py освобождает
 * poll-файлы от проверки пауз, потому что пауза здесь — работа самого помощника.
 *
 * Число попыток уходит в `attempts` записи случая: ожидание видно в журнале.
 * Ошибка условия прерывает ожидание — она часть наблюдения, а не повод ждать дальше.
 */

export interface PollResult<T> {
  attempts: number;
  ok: boolean;
  value: T | null;
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** Опрос cond до truthy-результата или таймаута. Возвращает попытки и последнее значение. */
export async function pollUntil<T>(
  cond: () => Promise<T | null | false> | T | null | false,
  opts: { intervalMs?: number; timeoutMs?: number } = {}
): Promise<PollResult<T>> {
  const interval = opts.intervalMs ?? 200;
  const timeout = opts.timeoutMs ?? 10_000;
  const deadline = Date.now() + timeout;
  let attempts = 0;
  for (;;) {
    attempts += 1;
    const value = await cond();
    if (value) return { attempts, ok: true, value };
    if (Date.now() + interval > deadline) return { attempts, ok: false, value: null };
    await sleep(interval);
  }
}

/** Опрос по предикату: true — условие достигнуто. */
export async function pollTrue(
  pred: () => Promise<boolean> | boolean,
  opts: { intervalMs?: number; timeoutMs?: number } = {}
): Promise<PollResult<true>> {
  return pollUntil(async () => ((await pred()) ? true : null), opts);
}

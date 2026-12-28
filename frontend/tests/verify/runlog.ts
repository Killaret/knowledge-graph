/**
 * Писатель журнала прогона доказательного тестирования для Playwright/TS —
 * зеркало Go-писателя backend/internal/testutil/verifyrun по контракту
 * scripts/verify/run-schema.json. Те же защиты от неправильного использования:
 *
 *   - actual не принимается извне — выводится из наблюдений, параметра в API нет;
 *   - путь — только пара «каталог результата + голое имя файла» или VERIFY_RUN_FILE;
 *   - ошибка записи — липкая: бросается при каждом следующем finish/close,
 *     молчаливая потеря доказательства исключена;
 *   - «сбой» — только verdict not-checked; not-checked требует причину;
 *   - не-dry прогон с tests на «+wt» отклоняется при открытии.
 *
 * Записи дополняются одним synchronous append на строку: в одном процессе гонок нет,
 * раздельный запуск Go- и TS-писателей в один файл — последовательно, не одновременно
 * (пара прогонов собирается драйвером dry-пары и командами прогона, не параллельными писателями).
 */
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

export type CaseKind = "прямой" | "обратный" | "контроль" | "статика" | "сбой";
export type Verdict = "confirmed" | "refuted" | "not-checked" | "question";

export interface RegistryEntry {
  title: string;
  id: string;
  hash: string;
}

export interface ChangeEntry {
  title: string;
  why: string;
}

export interface RunConfig {
  run: string;
  tests: string;
  build: string;
  order: unknown;
  skill?: string;
  registry: RegistryEntry[];
  changes: ChangeEntry[];
  dry?: boolean;
  /**
   * Дополнительные поля записи start сверх контракта run-schema.json: схема допускает
   * поля сверх обязательных, а режим стенда обязан читаться из start без доступа к машине
   * (VERIFY-ENV-1 §4): contour, compose-стек, контейнеры, SKIP_AUTH, версии seed/тестов.
   * Ключи контрактных полей игнорируются — они задаются только типизированными полями.
   */
  extra?: Record<string, unknown>;
}

/**
 * Хеш коммита тестов до прогона. Чистое рабочее дерево — полный SHA HEAD;
 * любая незакоммиченная правка — суффикс «+wt», который не-dry writer отклонит.
 * Ошибка git наружу: прогон без проверяемой идентичности тестов не начинается.
 */
export function testsCommitFromGit(repoRoot: string): string {
  const git = (args: string[]) => execFileSync("git", args, { cwd: repoRoot, encoding: "utf8" });
  const sha = git(["rev-parse", "HEAD"]).trim();
  const dirty = git(["status", "--porcelain"]).trim().length > 0;
  return dirty ? `${sha}+wt` : sha;
}

function nowISO(): string {
  return new Date().toISOString();
}

export class RunLogError extends Error {}

export class RunLog {
  private fd: number;
  private n = 0;
  private stickyError: Error | null = null;
  private closed = false;
  private refHook:
    ((src: string, req: string, value: string) => Record<string, unknown> | null) | null = null;

  private constructor(
    private readonly filePath: string,
    private readonly cfg: RunConfig
  ) {
    this.fd = fs.openSync(filePath, "a");
    try {
      const start: Record<string, unknown> = {
        type: "start",
        run: cfg.run,
        tests: cfg.tests,
        build: cfg.build,
        order: cfg.order,
        registry: cfg.registry,
        changes: cfg.changes,
        ts: nowISO(),
      };
      if (cfg.skill) start.skill = cfg.skill;
      if (cfg.dry) start.dry = true;
      for (const [k, v] of Object.entries(cfg.extra ?? {})) {
        if (!(k in start)) start[k] = v;
      }
      this.writeRecord(start);
    } catch (e) {
      fs.closeSync(this.fd);
      throw e;
    }
  }

  /** Открыть журнал dir/file. file — голое имя: записи вне каталога результата запрещены. */
  static open(dir: string, file: string, cfg: RunConfig): RunLog {
    if (!dir)
      throw new RunLogError("каталог результата не задан — путь только из env/config прогона");
    if (!file || file !== path.basename(file) || file.includes("..")) {
      throw new RunLogError(
        `имя файла журнала ${JSON.stringify(file)} — не голое имя, записи вне каталога результата запрещены`
      );
    }
    if (!cfg.run) throw new RunLogError("пустой идентификатор прогона run");
    if (!cfg.tests) throw new RunLogError("пустой tests — нужен хеш коммита тестов");
    if (!cfg.dry && cfg.tests.endsWith("+wt")) {
      throw new RunLogError(
        `tests=${cfg.tests} — не-dry прогон с незакоммиченными тестами (+wt) запрещён; сухой прогон — с dry: true`
      );
    }
    fs.mkdirSync(dir, { recursive: true });
    return new RunLog(path.join(dir, file), cfg);
  }

  /** Журнал по VERIFY_RUN_FILE — полный путь из env прогона, не из кода. */
  static openFromEnv(cfg: RunConfig): RunLog {
    const p = process.env.VERIFY_RUN_FILE;
    if (!p)
      throw new RunLogError(
        "VERIFY_RUN_FILE не задан — путь к журналу приходит только из env/config прогона"
      );
    return RunLog.open(path.dirname(p), path.basename(p), cfg);
  }

  private writeRecord(rec: Record<string, unknown>): void {
    if (this.stickyError) throw this.stickyError;
    try {
      fs.writeSync(this.fd, JSON.stringify(rec) + "\n");
    } catch (e) {
      this.stickyError = new RunLogError(
        `запись журнала — ошибка прогона, доказательство потеряно: ${(e as Error).message}`
      );
      throw this.stickyError;
    }
  }

  /**
   * Точка расширения контракт-валидации (постановка §6): после актуализации OpenAPI сюда
   * подключается проверка ответов — она обогащает каждую ссылку ref полями результата
   * (например, contract: "ok" / "violation: …"). Обязательная проверка каждого ответа
   * в эту реализацию не входит и включается отдельно.
   */
  setRefHook(
    hook: (src: string, req: string, value: string) => Record<string, unknown> | null
  ): void {
    this.refHook = hook;
  }

  /** @internal — вызывается CaseBuilder.finish для обогащения ссылок. */
  applyRefHook(refs: Record<string, unknown>[]): void {
    if (!this.refHook) return;
    for (const r of refs) {
      const extra = this.refHook(String(r.src ?? ""), String(r.req ?? ""), String(r.value ?? ""));
      if (extra) Object.assign(r, extra);
    }
  }

  startCase(id: string): CaseBuilder {
    return new CaseBuilder(this, id);
  }

  /** @internal — вызывается только CaseBuilder.finish. */
  writeCase(rec: Record<string, unknown>): void {
    this.n += 1;
    rec.n = this.n;
    rec.run = this.cfg.run;
    rec.tests = this.cfg.tests;
    this.writeRecord(rec);
  }

  close(): void {
    if (this.closed) {
      if (this.stickyError) throw this.stickyError;
      return;
    }
    this.closed = true;
    try {
      fs.fsyncSync(this.fd);
    } catch (e) {
      this.stickyError ??= new RunLogError(`сброс журнала на диск: ${(e as Error).message}`);
    }
    try {
      fs.closeSync(this.fd);
    } catch (e) {
      this.stickyError ??= new RunLogError(`закрытие журнала: ${(e as Error).message}`);
    }
    if (this.stickyError) throw this.stickyError;
  }
}

export class CaseBuilder {
  private readonly obsList: string[] = [];
  private readonly values: string[] = [];
  private readonly refs: Record<string, unknown>[] = [];
  private expected: unknown;
  private hasExpected = false;
  private canaryValue: unknown;
  private attemptsValue: number | null = null;
  private done = false;

  constructor(
    private readonly log: RunLog,
    private readonly id: string
  ) {}

  /** Сырое наблюдение окна: в журнал уходит «ОКНО: текст»; значение участвует в выводе actual. */
  obs(window: string, text: string): this {
    const flat = text.split(/\s+/).filter(Boolean).join(" ");
    this.obsList.push(`${window}: ${flat}`);
    this.values.push(flat);
    return this;
  }

  /** Воспроизводимая ссылка на первичные данные; temp — объект удаляется после прогона (M4). */
  ref(src: string, req: string, value: string, temp = false): this {
    const r: Record<string, unknown> = { src };
    if (req) r.req = req;
    if (value) r.value = value;
    if (temp) r.temp = true;
    this.refs.push(r);
    return this;
  }

  /** Ожидаемый исход по инварианту — задаёт спецификация, не наблюдения. */
  expect(expected: unknown): this {
    this.expected = expected;
    this.hasExpected = true;
    return this;
  }

  /** Чем подтверждено, что изменение вступило в силу. */
  canary(note: string): this {
    this.canaryValue = note;
    return this;
  }

  /** Число попыток ожидания через poll. */
  attempts(n: number): this {
    this.attemptsValue = n;
    return this;
  }

  /**
   * Завершить случай и записать в журнал — до assert теста. actual вычисляется
   * из наблюдений: компактное значение исхода без меток окон, подмена невозможна.
   */
  finish(kind: CaseKind, verdict: Verdict, reason = ""): void {
    if (this.done) throw new RunLogError("finish случая уже вызван — запись случая одна");
    this.done = true;
    if (!this.id) throw new RunLogError("пустой id инварианта");
    if (!this.hasExpected && kind !== "сбой") {
      throw new RunLogError(`${this.id}: не задан expected — ожидание из спецификации обязательно`);
    }
    if (this.obsList.length === 0 && kind !== "сбой") {
      throw new RunLogError(`${this.id}: нет наблюдений — случай без obs не доказательство`);
    }
    if (kind === "сбой" && verdict !== "not-checked") {
      throw new RunLogError(
        `${this.id}: случай «сбой» — только verdict not-checked, получено ${verdict}`
      );
    }
    if (verdict === "not-checked" && !reason.trim()) {
      throw new RunLogError(`${this.id}: «не проверено» без причины — reason обязателен`);
    }
    const rec: Record<string, unknown> = {
      type: "case",
      id: this.id,
      case: kind,
      expected: this.expected,
      actual: this.values.join("; "),
      obs: this.obsList,
      ref: this.refs,
      verdict,
      ts: nowISO(),
    };
    this.log.applyRefHook(this.refs);
    if (this.canaryValue != null) rec.canary = this.canaryValue;
    if (this.attemptsValue != null) rec.attempts = this.attemptsValue;
    if (reason) rec.reason = reason;
    this.log.writeCase(rec);
  }
}

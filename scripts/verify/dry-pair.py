#!/usr/bin/env python3
"""Драйвер сухой пары обвязки VERIFY-HARNESS-1.

Собирает доказательство, что обвязка сама проверена, до первого настоящего прогона:

1. писатели журнала (Go verifyrun через TestDryGen, TS runlog через drygen.ts) пишут
   два журнала с `"dry": true` в разных порядках случаев — оба писателя в каждом файле;
2. harvest читает фикстурные docker-логи и формирует первичные данные;
3. журналы проходят валидацию согласованности actual↔obs (писатель выводит actual из
   наблюдений — несогласованность значит ручную подмену в файле);
4. check-run.py проверяет пару как полноценные прогоны полного уровня; вывод сохраняется
   в docs/verify/harness-dry/check-output.md;
5. пять контрольных мутаций журнала показывают, что обвязка и проверяющий не слепые:
   битая JSONL-строка, отсутствующий ref, +wt в tests без dry, подмена actual,
   пропущенное обязательное окно — каждая красная или «нарушение порядка».

    python dry-pair.py [--mutations-only] [--keep-scratch]

Только стандартная библиотека Python 3.
"""
import json, os, re, shutil, subprocess, sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, '..', '..'))
DRY = os.path.join(ROOT, 'docs', 'verify', 'harness-dry')
FIXTURES = os.path.join(DRY, 'fixtures')
SCRATCH = os.path.join(DRY, 'scratch')
CHECK_RUN = os.path.join(HERE, 'check-run.py')
INVARIANTS = os.path.join(FIXTURES, 'invariants.md')
ORDER_A = ["DRY-1-AC1-I1", "DRY-1-AC2-I1"]
ORDER_B = ["DRY-1-AC2-I1", "DRY-1-AC1-I1"]


def utf8_stdio():
    for s in (sys.stdout, sys.stderr):
        enc = (getattr(s, 'encoding', '') or '').lower().replace('-', '')
        if enc != 'utf8' and hasattr(s, 'reconfigure'):
            try:
                s.reconfigure(encoding='utf-8')
            except (ValueError, OSError):
                pass


def run(cmd, cwd, env_extra=None, label=''):
    """Команда звена обвязки: сбой любого звена — сбой сухой пары."""
    env = dict(os.environ)
    env.update(env_extra or {})
    env['PYTHONIOENCODING'] = 'utf-8'
    p = subprocess.run(cmd, cwd=cwd, env=env, capture_output=True, text=True, encoding='utf-8', errors='replace')
    if p.returncode != 0:
        raise RuntimeError(f"{label or cmd[0]} rc={p.returncode}:\n{p.stdout[-1500:]}\n{p.stderr[-1500:]}")
    return p


def tests_commit():
    p = subprocess.run(['git', 'rev-parse', '--short=12', 'HEAD'], cwd=ROOT,
                       capture_output=True, text=True)
    if p.returncode != 0 or not p.stdout.strip():
        raise RuntimeError('git HEAD недоступен — коммит тестов для dry вычислить нельзя')
    return p.stdout.strip()


def dry_env(run_id, order):
    return {'VERIFY_DRY_DIR': DRY, 'VERIFY_DRY_RUN': run_id,
            'VERIFY_DRY_ORDER': json.dumps(order, ensure_ascii=False),
            'VERIFY_DRY_TESTS': tests_commit()}


def go_drygen(run_id, order):
    run(['go', 'test', './internal/testutil/verifyrun/', '-run', 'TestDryGen', '-count=1'],
        os.path.join(ROOT, 'backend'), dry_env(run_id, order), 'go drygen')


def ts_drygen(run_id, order):
    npx = 'npx.cmd' if os.name == 'nt' else 'npx'
    run([npx, 'tsx', 'tests/verify/drygen.ts'], os.path.join(ROOT, 'frontend'), dry_env(run_id, order), 'ts drygen')


def read_journal(path):
    rows = []
    with open(path, encoding='utf-8') as f:
        for line in f:
            if line.strip():
                rows.append(json.loads(line))
    return rows


def write_journal(path, rows):
    with open(path, 'w', encoding='utf-8') as f:
        for r in rows:
            f.write(json.dumps(r, ensure_ascii=False) + '\n')


def derive_actual(obs):
    """Вывод actual из наблюдений — ровно тот, что делают писатели: значения без меток окон
    через '; '. Несовпадение в готовом журнале — признак ручной подмены."""
    values = []
    for o in obs:
        values.append(re.sub(r'\s+', ' ', str(o).split(': ', 1)[-1]).strip())
    return '; '.join(values)


def validate_actual_consistency(paths):
    """Харнес-валидация: actual каждого случая выводим из obs. Писатели не умеют иначе,
    поэтому расхождение возможно только после ручной правки файла."""
    bad = []
    for p in paths:
        for i, r in enumerate(read_journal(p)):
            if r.get('type') != 'case':
                continue
            if r.get('actual') != derive_actual(r.get('obs', [])):
                bad.append(f"{os.path.basename(p)}#{i} {r.get('id')}: actual не выводится из obs")
    return bad


def harvest_fixtures():
    out = os.path.join(DRY, 'primary')
    if os.path.isdir(out):
        shutil.rmtree(out)
    p = subprocess.run([sys.executable, os.path.join(HERE, 'harvest.py'),
                        '--case', 'DRY-1-AC1-I1/1', '--since', '2026-12-28T10:00:00Z',
                        '--until', '2026-12-28T10:05:00Z', '--out', out,
                        '--fixture-logs', os.path.join(FIXTURES, 'logs'),
                        '--containers', 'kg-test-backend,kg-test-nlp'],
                       capture_output=True, text=True, encoding='utf-8', errors='replace')
    # harvest в фикстуре честно находит unparsed-хвосты; находок «уровня отказа» быть не должно
    if p.returncode not in (0, 1):
        raise RuntimeError(f"harvest rc={p.returncode}: {p.stdout}\n{p.stderr}")
    return out


def violations_clean(out):
    """Раздел «Нарушения порядка» пуст («Нет.») — единственный честный критерий зелёной пары."""
    m = re.search('## Нарушения порядка\\s*\\n+(.+?)\\s*$', out.replace('\r', ''), re.S)
    if not m:
        return False
    return m.group(1).strip() == 'Нет.'


BAD_OUTCOMES = ('не доказано', 'не проверено', 'нестабильно', 'вопрос к спецификации',
                'доказано: опровергнуто')


def outcomes_section(out):
    """Секция «## Итог» вывода check-run: строки вида | итог | число |."""
    m = re.search('## Итог\\s*\\n(.*?)(?:\\n## |\\Z)', out.replace('\\r', ''), re.S)
    return m.group(1) if m else ''


def pair_green(out):
    """Пара зелёная, только когда нет нарушений порядка и все итоги инвариантов —
    «доказано: подтверждено». Наличие строки в любом месте вывода не критерий:
    в таблице итогов может быть один доказанный инвариант рядом с недоказанным."""
    if not violations_clean(out):
        return False
    rows = re.findall(r'^\|\s*(.+?)\s*\|\s*(\d+)\s*\|', outcomes_section(out), re.M)
    if not rows:
        return False
    total_bad = sum(int(n) for name, n in rows if any(b in name for b in BAD_OUTCOMES))
    total_good = sum(int(n) for name, n in rows if name.strip() == 'доказано: подтверждено')
    return total_bad == 0 and total_good > 0


def check_pair(journal_a, journal_b, out_file=None, extra=()):
    """check-run.py по паре журналов. → (rc, вывод)."""
    cmd = [sys.executable, CHECK_RUN, INVARIANTS, journal_a, journal_b,
           '--tests', os.path.join(FIXTURES, 'tests'), *extra]
    p = subprocess.run(cmd, capture_output=True, text=True, encoding='utf-8', errors='replace')
    out = (p.stdout or '') + (p.stderr or '')
    if out_file:
        with open(out_file, 'w', encoding='utf-8') as f:
            f.write(out)
    return p.returncode, out


def generate():
    """Полная генерация сухой пары: журналы писателей + harvest + проверка."""
    for f in ('dry-a.jsonl', 'dry-b.jsonl'):
        fp = os.path.join(DRY, f)
        if os.path.exists(fp):
            os.remove(fp)
    # Порядок A: сначала go (поведение), потом ts (состояние). Порядок B — наоборот:
    # и в файле, и физически — драйвер запускает генераторы в обратной последовательности.
    go_drygen('dry-a', ORDER_A)
    ts_drygen('dry-a', ORDER_A)
    ts_drygen('dry-b', ORDER_B)
    go_drygen('dry-b', ORDER_B)
    harvest_fixtures()
    ja, jb = os.path.join(DRY, 'dry-a.jsonl'), os.path.join(DRY, 'dry-b.jsonl')
    bad = validate_actual_consistency([ja, jb])
    if bad:
        raise RuntimeError('писатели записали actual не из obs — дефект обвязки:\n' + '\n'.join(bad))
    rc, out = check_pair(ja, jb, os.path.join(DRY, 'check-output.md'))
    return rc, out


def mutations():
    """Пять контрольных мутаций: каждая — красный или нарушение порядка, не зелёный итог."""
    os.makedirs(SCRATCH, exist_ok=True)
    ja, jb = os.path.join(DRY, 'dry-a.jsonl'), os.path.join(DRY, 'dry-b.jsonl')
    results = []

    def copy_pair(tag):
        a2, b2 = os.path.join(SCRATCH, f'{tag}-a.jsonl'), os.path.join(SCRATCH, f'{tag}-b.jsonl')
        shutil.copy(ja, a2)
        shutil.copy(jb, b2)
        return a2, b2

    def verdict_of(out):
        if pair_green(out):
            return 'ЗЕЛЁНЫЙ — ОБВЯЗКА СЛЕПАЯ'
        if re.search(r'Traceback|json\.decoder|JSONDecodeError', out):
            return 'красный: проверяющий падает на битых данных'
        if not violations_clean(out):
            return 'нарушение порядка'
        if 'не доказано' in out:
            return 'не доказано — итог не зелёный'
        return 'не зелёный: ' + out.strip().splitlines()[-1][:120] if out.strip() else 'пустой вывод'

    # 1. Битая JSONL-строка
    a2, b2 = copy_pair('m1')
    with open(b2, 'a', encoding='utf-8') as f:
        f.write('{"type":"case","run":"dry-b", битая строка\n')
    rc, out = check_pair(a2, b2)
    results.append(('битая JSONL-строка', verdict_of(out), rc, out))

    # 2. Отсутствующий ref (поле обязательно по схеме)
    a2, b2 = copy_pair('m2')
    rows = read_journal(a2)
    for r in rows:
        if r.get('type') == 'case':
            r.pop('ref', None)
            break
    write_journal(a2, rows)
    rc, out = check_pair(a2, b2)
    results.append(('отсутствующий ref', verdict_of(out), rc, out))

    # 3. +wt в tests без dry: тесты не закоммичены до прогона
    a2, b2 = copy_pair('m3')
    rows = read_journal(a2)
    for r in rows:
        if r.get('type') == 'start':
            r.pop('dry', None)
            r['tests'] = 'abc1234+wt'
    write_journal(a2, rows)
    rc, out = check_pair(a2, b2)
    results.append(('+wt в tests без dry', verdict_of(out), rc, out))

    # 4. Подмена actual: значение, не выводимое из obs. Проверяющий читает журнал как есть;
    # подмену ловит харнес-валидация согласованности (писатель так записать не умеет).
    a2, b2 = copy_pair('m4')
    rows = read_journal(a2)
    for r in rows:
        if r.get('type') == 'case' and r.get('case') == 'прямой':
            r['actual'] = 'подменённое значение, которого нет в наблюдениях'
    write_journal(a2, rows)
    bad = validate_actual_consistency([a2])
    outcome = 'нарушение порядка: ' + bad[0] if bad else 'ЗЕЛЁНЫЙ — ОБВЯЗКА СЛЕПАЯ'
    results.append(('подмена actual', outcome, 1 if bad else 0, '\n'.join(bad)))

    # 5. Пропущенное обязательное окно: у случаев поведения исчезли наблюдения БД
    a2, b2 = copy_pair('m5')
    rows = read_journal(a2)
    rows_b = read_journal(b2)
    for rr in (rows, rows_b):
        for r in rr:
            if r.get('type') == 'case' and r.get('id') == 'DRY-1-AC1-I1':
                r['obs'] = [o for o in r.get('obs', []) if not o.startswith('БД')]
                r['actual'] = derive_actual(r['obs'])
    write_journal(a2, rows)
    write_journal(b2, rows_b)
    rc, out = check_pair(a2, b2)
    results.append(('пропущенное обязательное окно', verdict_of(out), rc, out))

    return results


def main(argv=None):
    utf8_stdio()
    argv = argv or sys.argv[1:]
    if '--mutations-only' not in argv:
        print('== генерация сухой пары: писатели go/ts, harvest, проверка ==')
        rc, out = generate()
        line = 'зелёная' if pair_green(out) else 'НЕ ЗЕЛЁНАЯ — см. check-output.md'
        print(f'сухая пара: {line} (rc={rc}); вывод — docs/verify/harness-dry/check-output.md')
        if not pair_green(out):
            print('пара не прошла ворота — мутации не запускаются до исправления', file=sys.stderr)
            return 1
    print('== контрольные мутации ==')
    lines = ['# Контрольные мутации сухой пары VERIFY-HARNESS-1', '',
             'Каждая мутация обязана давать красный или «нарушение порядка», а не зелёный итог', '',
             '| Мутация | Исход |', '|---|---|']
    blind = []
    results = mutations()
    for name, verdict, rc, out in results:
        blind.append('СЛЕПАЯ' in verdict)
        lines.append(f'| {name} | {verdict} |')
        print(f'  {name}: {verdict}')
    if not os.environ.get('VERIFY_DRY_NO_SCRATCH_CLEAN'):
        pass  # scratch остаётся для разбора; не коммитится (.gitignore)
    with open(os.path.join(DRY, 'mutations-output.md'), 'w', encoding='utf-8') as f:
        f.write('\n'.join(lines) + '\n')
    if any(blind):
        print('ОБВЯЗКА СЛЕПАЯ: хотя бы одна мутация дала зелёный итог', file=sys.stderr)
        return 1
    print('все мутации красные — обвязка не слепая')
    return 0


if __name__ == '__main__':
    sys.exit(main())

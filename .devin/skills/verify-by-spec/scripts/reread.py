#!/usr/bin/env python3
"""Перечитывание первичных данных по ссылкам журнала (скилл verify-by-spec, аудит).

Берёт выборку записей журнала с полем `ref`, заново делает каждый GET-запрос к системе и
проверяет, что значение из журнала есть в ответе. Только чтение: другие методы не выполняются.
Запускает аудитор — не исполнитель прогона.

    python reread.py <run.jsonl> --base <URL системы> [--invariants <инварианты.md>]
        [--share 0.1] [--min 10] [--src ЖУРНАЛ]... [--seed <число>] [--header "Имя: значение"]...
        [--grep <значение>]... [--sample N] [--max-pages 500] [--ts-window 10] [--no-ts]

Выборка по формуле (B1): все контроли, все опровержения, все нестабильные случаи (тот же
инвариант и случай дают в разных прогонах разный итог) — целиком; к ним случайные записи
поведения и взаимодействия — доля `--share` от всех таких записей; всего не меньше `--min`.
`--sample N` — прежняя фиксированная случайная выборка из N записей (половина — поведение).
Не перечитываются (M4): ссылки с `"temp": true` — объект удалён после прогона — и окна вне
`--src` (для alpha — только журнал безопасности: `--src ЖУРНАЛ`).

`ref` — `[{"src": "ЖУРНАЛ", "req": "GET /api/…", "headers": {…}, "value": "chain=…, USRACS ok"}]`;
`value` — части через «, », каждая должна встретиться в ответе (пробелы не учитываются). Заголовки авторизации — из
`--header` или переменной окружения VERIFY_HEADERS («Имя: значение» через «;»); в вывод не
попадают. Итог — строкой «Итог аудита» и кодом возврата: 0 — перечитаны и совпали все ссылки выборки;
1 — есть несовпадения; 2 — ни одна ссылка не перечитана; 3 — частично: часть ссылок не проверить
(ошибка запроса, предел страниц) — аудит выборки не завершён.

Постраничный запрос (заголовок с JSON, где есть `page_index`, — так устроен журнал безопасности alpha) листается
со страницы 1 до находки значения или последней страницы: журнал растёт, и «страница 1» прогона через день уже
другая. `--grep` — взять записи, у которых в `ref` есть это значение (например, цепочку), вместо случайной выборки.

Поле `ts` записи (M2): постраничный журнал, где новые события первыми, а у строк есть время ISO-8601, не листается
подряд — скрипт прыгает к странице со временем записи (удвоением, затем делением пополам) и ищет в окне
`ts ± --ts-window` минут. Нет значения в окне: если у времени журнала и у `ts` есть часовой пояс — «не совпало»;
если пояса нет — время двусмысленно, и поиск продолжается обычным листанием со страницы 1. `--no-ts` — не
использовать `ts`.
"""
import argparse, collections, datetime, hashlib, json, math, os, random, re, subprocess, sys, urllib.error, urllib.request

ISO_RE = re.compile(r'\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?')


def load(path):
    with open(path, encoding='utf-8') as f:
        return [json.loads(l) for l in f if l.strip()]


def kinds(path):
    if not path:
        return {}
    with open(path, encoding='utf-8') as f:
        text = f.read()
    res = {}
    for m in re.finditer(r'- \*\*([A-Z][A-Z0-9]*-(?:\d+|[A-Z]+)(?:-AC\d+)?-I\d+)\.?\*\*(.*?)(?=\n- \*\*|\n## |\Z)', text, re.S):
        k = re.search(r'Вид:\s*(\S+)', m.group(2))
        res[m.group(1)] = k.group(1) if k else '—'
    return res


def headers_from(args):
    h = {}
    for item in (args.header or []) + [x for x in os.environ.get('VERIFY_HEADERS', '').split(';') if x.strip()]:
        if ':' in item:
            k, v = item.split(':', 1)
            v = v.strip().strip('"\'')
            if k.strip().lower() == 'authorization':
                v = re.sub(r'<\s*([^<>]*?)\s*>', r'\1', v)  # скобки из шаблона «<…>» — не часть токена
                bad = sorted({ch for ch in v if ord(ch) > 126})
                if bad:
                    sys.exit('В значении Authorization есть не латинские символы (' + ''.join(bad) +
                             ') — токен испорчен при копировании; скопируйте заново, лучше через Get-Clipboard.')
                if not re.fullmatch(r'(?:Bearer\s+)?[A-Za-z0-9\-_.=+/]+', v):
                    sys.exit('В Authorization не токен (пробелы, переводы строк или другой текст) — скорее всего, в '
                             'буфере обмена был не токен. Скопируйте значение Authorization в DevTools и сразу '
                             'выполните $t = (Get-Clipboard).Trim(); проверка — $t.Substring(0,7) даёт «Bearer ».')
                # из DevTools значение копируют целиком — с «Bearer»; второй «Bearer» из шаблона убираем
                v = re.sub(r'^(?:Bearer\s+)+', 'Bearer ', v, flags=re.I) if re.match(r'(?i)bearer\s', v) else v
            h[k.strip()] = v
    return h


def fetch(base, req, headers, timeout):
    m = re.match(r'\s*(\w+)\s+(\S+)', req or '')
    if not m:
        return None, 'не разобран запрос'
    if m.group(1).upper() != 'GET':
        return None, f'{m.group(1)} не выполняется — только GET'
    r = urllib.request.Request(base.rstrip('/') + m.group(2), headers=headers, method='GET')
    try:
        with urllib.request.urlopen(r, timeout=timeout) as resp:
            return resp.read().decode('utf-8', 'replace'), None
    except urllib.error.HTTPError as e:
        return None, f'HTTP {e.code}'
    except Exception as e:  # сеть, таймаут
        return None, type(e).__name__


def tool_freshness(path):
    """Самопроверка версии (infra-24, 27.10): инструмент сравнивает себя с origin/main своей
    папки. → None — актуален или проверить нечем (нет git, нет origin/main); строка — новее в origin/main.
    Устарел, если в origin/main после общей точки с HEAD файл менялся и его содержимое иное."""
    d = os.path.dirname(os.path.abspath(path))

    def g(*a, cwd=None):
        return subprocess.run(['git', '-C', cwd or d, *a], capture_output=True, check=True).stdout.decode(
            'utf-8', 'replace').strip()
    try:
        top = g('rev-parse', '--show-toplevel')
        d = top  # пути ниже — от корня репозитория, а не от папки скрипта
        rel = os.path.relpath(os.path.abspath(path), top).replace(os.sep, '/')
        base = g('merge-base', 'HEAD', 'refs/remotes/origin/main')
        if not g('diff', '--name-only', base, 'refs/remotes/origin/main', '--', rel):
            return None
        theirs = g('rev-parse', 'refs/remotes/origin/main:' + rel)
        with open(path, 'rb') as f:
            data = f.read().replace(b'\r\n', b'\n')
        mine = hashlib.sha1(b'blob %d\0' % len(data) + data).hexdigest()
        if mine == theirs:
            return None
        when = g('log', '-1', '--format=%h от %ad', '--date=format:%d.%m %H:%M', 'refs/remotes/origin/main', '--', rel)
        return f'в origin/main новее ({when}) — обнови папку до origin/main и повтори'
    except (OSError, subprocess.CalledProcessError, ValueError):
        return None


_PAGES = {}  # загруженные страницы постраничного запроса — общие для всех ссылок прогона
FETCHED = collections.Counter()  # сколько страниц запрошено у системы — для вывода


def parse_dt(s):
    """→ (datetime, есть ли пояс) или (None, False)."""
    if not s:
        return None, False
    m = ISO_RE.search(str(s))
    if not m:
        return None, False
    t = m.group(0).replace(' ', 'T').replace('Z', '+00:00')
    t = re.sub(r'([+-]\d{2})(\d{2})$', r'\1:\2', t)
    t = re.sub(r'(\.\d{6})\d+', r'\1', t)
    try:
        d = datetime.datetime.fromisoformat(t)
    except ValueError:
        return None, False
    aware = d.tzinfo is not None
    return (d if aware else d.replace(tzinfo=datetime.timezone.utc)), aware


def page_rows(body):
    try:
        j = json.loads(body)
        return next((v for v in j.values() if isinstance(v, list)), []) if isinstance(j, dict) else j
    except ValueError:
        return []


def page_span(rows):
    """→ (новейшее, старейшее, все ли со временем пояса) по строкам страницы; (None, None, False) — времени нет."""
    times, aware = [], True
    for r in rows:
        d, a = parse_dt(json.dumps(r, ensure_ascii=False))
        if d:
            times.append(d)
            aware = aware and a
    return (max(times), min(times), aware) if times else (None, None, False)


def paged(base, req, headers, timeout, value, max_pages, ts=None, window_min=10):
    """Найти значение в постраничном запросе. → (тело с находкой или последняя просмотренная страница, ошибка,
    страница, как искали). С `ts` — прыжок к странице со временем записи и поиск в окне (M2)."""
    key = next((k for k, v in headers.items() if isinstance(v, str) and '"page_index"' in v), None)
    if not key:
        body, err = fetch(base, req, headers, timeout)
        FETCHED[req] += 1
        return body, err, 1, ''
    q = json.loads(headers[key])
    size = int(q.get('page_size') or 100)
    parts = [re.sub(r'\s+', '', p) for p in str(value).split(', ') if p]
    store = _PAGES.setdefault((base, req, key, json.dumps({k: v for k, v in q.items() if k != 'page_index'},
                                                           sort_keys=True)), {})

    def get(n):
        if n not in store:
            q['page_index'] = n
            body, err = fetch(base, req, {**headers, key: json.dumps(q, ensure_ascii=False)}, timeout)
            FETCHED[req] += 1
            if err:
                return None, err
            store[n] = body
        return store[n], None

    def found(body):
        flat = re.sub(r'\s+', '', body)
        return bool(parts) and all(p in flat for p in parts)

    t0, t_aware = parse_dt(ts)
    note = 'ts не разобран — листание подряд' if ts and not t0 else ''
    if t0:
        lo_t, hi_t = t0 - datetime.timedelta(minutes=window_min), t0 + datetime.timedelta(minutes=window_min)
        body, err = get(1)
        if err:
            return None, err, 1, ''
        new1, old1, aware1 = page_span(page_rows(body))
        if new1 and found(body):
            return body, None, 1, ''
        if new1:
            # новые первыми: ищем первую страницу, где старейшее событие не новее конца окна
            def older_than_window_end(n):
                b, e = get(n)
                if e:
                    raise IOError(e)
                rows = page_rows(b)
                _, old, _ = page_span(rows)
                return old is None or old <= hi_t or len(rows) < size
            try:
                n = 1
                while not older_than_window_end(n) and n < max_pages:
                    n = min(n * 2, max_pages)
                lo, hi = max(1, n // 2), n
                while lo < hi:
                    mid = (lo + hi) // 2
                    if older_than_window_end(mid):
                        hi = mid
                    else:
                        lo = mid + 1
                first = hi
                for m in range(first, max_pages + 1):
                    b, e = get(m)
                    if e:
                        return None, e, m, ''
                    if found(b):
                        return b, None, m, f'по ts: страница {m}'
                    rows = page_rows(b)
                    newest, _, _ = page_span(rows)
                    if (newest is not None and newest < lo_t) or len(rows) < size:
                        if t_aware and aware1:
                            return b, None, m, (f'по ts: нет в окне ±{window_min} мин '
                                                f'(страницы {first}–{m})')
                        break  # время без пояса — окно двусмысленно, листаем подряд
            except IOError as e:
                return None, str(e), 0, ''
    for n in range(1, max_pages + 1):
        body, err = get(n)
        if err:
            return None, err, n, note
        if found(body):
            return body, None, n, note
        if len(page_rows(body)) < size:
            return body, None, n, note
    return None, 'LIMIT', max_pages, note


def unstable_keys(rows):
    """(инвариант, случай), у которых прогоны противоречат друг другу — как в check-run.py: итоги одного
    прогона не вложены в итоги другого. В одном прогоне случаев «обратный» бывает несколько с разными
    условиями — их разный итог нестабильностью не считается."""
    per = collections.defaultdict(lambda: collections.defaultdict(collections.Counter))
    for r in rows:
        if r.get('verdict') not in (None, 'not-checked'):
            per[(r.get('id'), r.get('case'))][r.get('run')][r['verdict']] += 1

    def sub(a, b):
        return all(b[k] >= n for k, n in a.items())
    return {k for k, runs in per.items()
            if any(not (sub(a, b) or sub(b, a)) for a in runs.values() for b in runs.values())}


def select(rows, kind, a, rnd):
    """→ (выборка, строка состава). Формула B1; ссылки temp и окна вне --src не берутся (M4)."""
    def readable(ref):
        return not ref.get('temp') and (not a.src or ref.get('src') in a.src)
    temp = sum(1 for r in rows for ref in r['ref'] if ref.get('temp'))
    other = sum(1 for r in rows for ref in r['ref'] if not ref.get('temp') and a.src and ref.get('src') not in a.src)
    rows = [r for r in rows if any(readable(ref) for ref in r['ref'])]
    skip = (f' Не перечитываются: ссылок на удалённые объекты (`temp`) — {temp}, окон вне --src — {other}.'
            if temp or other else '')
    beh_all = [r for r in rows if kind.get(r['id']) in ('поведение', 'взаимодействие')] if kind else list(rows)
    if a.sample is not None:
        beh, rest = beh_all if kind else [], [r for r in rows if r not in beh_all] if kind else rows
        half = min(len(beh), a.sample // 2)
        pick = rnd.sample(beh, half) + rnd.sample(rest, min(len(rest), a.sample - half))
        return pick, f'Выборка: случайная, {len(pick)} (--sample).' + skip
    uns = unstable_keys(rows)
    ctrl = [r for r in rows if r.get('case') == 'контроль']
    refd = [r for r in rows if r.get('verdict') == 'refuted' and r not in ctrl]
    unst = [r for r in rows if (r.get('id'), r.get('case')) in uns and r not in ctrl and r not in refd]
    target = ctrl + refd + unst
    pool = [r for r in beh_all if r not in target]
    n_rand = min(len(pool), math.ceil(a.share * len(beh_all)))
    pick = target + rnd.sample(pool, n_rand)
    extra_pool = [r for r in rows if r not in pick]
    add = min(len(extra_pool), max(0, a.min - len(pick)))
    pick += rnd.sample(extra_pool, add)
    what = 'поведения и взаимодействия' if kind else 'всех записей (вид неизвестен — нет --invariants)'
    return pick, (f'Выборка по формуле: контроли {len(ctrl)}, опровержения {len(refd)}, нестабильные {len(unst)}, '
                  f'случайные {what} {n_rand} из {len(beh_all)} ({a.share:.0%}), добор до {a.min} — {add}.' + skip)


def main(argv=None):
    ap = argparse.ArgumentParser()
    ap.add_argument('journal')
    ap.add_argument('--base', required=True)
    ap.add_argument('--invariants')
    ap.add_argument('--sample', type=int, help='прежняя фиксированная случайная выборка вместо формулы')
    ap.add_argument('--share', type=float, default=0.1, help='доля случайных записей поведения и взаимодействия')
    ap.add_argument('--min', type=int, default=10, help='всего записей в выборке не меньше')
    ap.add_argument('--src', action='append', help='перечитывать только эти окна (для alpha — ЖУРНАЛ)')
    ap.add_argument('--ts-window', type=float, default=10, help='окно поиска по ts, минут в каждую сторону')
    ap.add_argument('--no-ts', action='store_true', help='не использовать ts записи')
    ap.add_argument('--seed', type=int)
    ap.add_argument('--header', action='append')
    ap.add_argument('--timeout', type=float, default=20)
    ap.add_argument('--grep', action='append', help='взять записи, у которых в ref есть это значение')
    ap.add_argument('--max-pages', type=int, default=500)
    a = ap.parse_args(argv)
    rows = [r for r in load(a.journal) if r.get('type') != 'start' and r.get('ref')]
    kind = kinds(a.invariants)
    rnd = random.Random(a.seed)
    pick, how = select(rows, kind, a, rnd)
    if a.grep:
        pick = [r for r in rows if any(g in json.dumps(r.get('ref'), ensure_ascii=False) for g in a.grep)]
        how = f'Выборка: по --grep, {len(pick)}.'
    hdr = headers_from(a)
    print(f'# Перечитывание: {os.path.basename(a.journal)}\n')
    stale = tool_freshness(__file__)
    if stale:
        print(f'**reread.py устарел: {stale}.** Итог аудита ниже посчитан не актуальной версией.\n')
    print(f'Записей со ссылками: {len(rows)}; выборка: {len(pick)}; seed: {a.seed}.\n')
    print(how + '\n')
    print('| Инвариант | Случай | Окно | Запрос | Итог |')
    print('|---|---|---|---|---|')
    bad = done = 0
    errs = []
    for r in pick:
        for ref in r['ref']:
            if a.grep and not any(g in json.dumps(ref, ensure_ascii=False) for g in a.grep):
                continue
            if ref.get('temp') or (a.src and ref.get('src') not in a.src):
                continue
            body, err, pages, via = paged(a.base, ref.get('req'), {**hdr, **ref.get('headers', {})}, a.timeout,
                                          ref.get('value', ''), a.max_pages,
                                          None if a.no_ts else r.get('ts'), a.ts_window)
            if err == 'LIMIT':
                errs.append(err)
                res = f'не проверить — не найдено на первых {pages} страницах, журнал длиннее: увеличить --max-pages'
            elif err:
                errs.append(err)
                res = f'не проверить — {err}' + (' (объект удалён после прогона)' if err == 'HTTP 404' else '')
            else:
                flat = re.sub(r'\s+', '', body)
                lost = [p for p in str(ref.get('value', '')).split(', ') if p and re.sub(r'\s+', '', p) not in flat]
                res = ('совпало' if not lost else 'не совпало — нет: ' + '; '.join(lost)) + \
                      (f' ({via})' if via else f' (страниц: {pages})' if pages > 1 else '')
                bad += bool(lost)
                done += 1
            print(f"| {r['id']} | {r.get('case', '—')} | {ref.get('src', '—')} | {ref.get('req', '—')} | {res} |")
    print(f'\nПеречитано ссылок: {done}; не совпало: {bad}; не проверить: {len(errs)}; '
          f'запрошено страниц у системы: {sum(FETCHED.values())}.')
    if bad:
        print(f'\n**Итог аудита: не совпало — {bad} ссылок.** Прогон под подозрением: разобрать записи выше.')
        return 1
    if done and errs:
        print(f'\n**Итог аудита: частично** — не проверить {len(errs)} из {done + len(errs)} ссылок выборки; '
              'аудит выборки не завершён, «подтверждено» не выставляется.')
        return 3
    if done:
        print(f'\n**Итог аудита: подтверждено полностью** — перечитаны и совпали все {done} ссылок выборки.')
        return 0
    if not done:
        print('\n**Итога нет: ни одна ссылка не перечитана** — аудит не состоялся.')
        if errs and all(e in ('HTTP 401', 'HTTP 403') for e in errs):
            print('Стенд не принял авторизацию. Значение заголовка `Authorization` из DevTools вставляется целиком — '
                  'оно уже начинается с `Bearer`. Токен консоли живёт недолго: запускать сразу после копирования и '
                  'не выходить из консоли, пока скрипт не закончит.')
        return 2
    return 1 if bad else 0


def utf8_stdio():
    """Вывод — всегда UTF-8. На Windows вывод в канал идёт в кодировке локали (cp1251), а в
    отчётах «→», «≥», «⚠» — print падал с UnicodeEncodeError (ревью Agent B, infra-25, 27.10)."""
    for s in (sys.stdout, sys.stderr):
        enc = (getattr(s, 'encoding', '') or '').lower().replace('-', '')
        if enc != 'utf8' and hasattr(s, 'reconfigure'):
            try:
                s.reconfigure(encoding='utf-8')
            except (ValueError, OSError):
                pass


if __name__ == '__main__':
    utf8_stdio()
    sys.exit(main())

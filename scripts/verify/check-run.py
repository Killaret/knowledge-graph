#!/usr/bin/env python3
"""Проверка журнала доказательного тестирования (скилл verify-by-spec).

Сверяет то, что объявлено ДО прогона (спецификация, файл инвариантов, реестр тестов), с тем,
что тест записал в журнал, и выставляет итог по каждому инварианту. Ревью идёт по выводу этого
скрипта и журналу, а не по коду тестов. Правила общие для любой системы; окна и их писатели —
строка «Писатели:» в шапке файла инвариантов (профиль системы).

    python check-run.py <инварианты.md> <run.jsonl> [<run2.jsonl> …] [--spec <спецификация.md>]
        [--tests <каталог тестов>] [--baseline <прошлый run.jsonl>] [--out <файл.md>]

Итоги: доказано: подтверждено / доказано: опровергнуто / нестабильно / не доказано /
не проверено / вопрос к спецификации. Только стандартная библиотека Python 3.
Тесты скрипта — test_check_run.py рядом.

Вывод начинается с версии проверяющего: хеш этого файла (как git-объект) и версия скилла
(B2). Журнал сверяется со схемой run-schema.json рядом (B5). Тесты (`--tests`) читаются из
коммита `tests` записи start, если он есть в git, — запускался именно этот код (M3).
"""
import argparse, collections, datetime, hashlib, json, os, re, subprocess, sys

HERE = os.path.dirname(os.path.abspath(__file__))
SCHEMA_FILE = os.path.join(HERE, 'run-schema.json')
# knowledge-graph layout: scripts live in scripts/verify/, the skill in .devin/skills/.
# The export layout (scripts inside the skill) is kept as a fallback so the file stays portable.
_candidates = [
    os.path.join(HERE, '..', '..', '.devin', 'skills', 'verify-by-spec', 'SKILL.md'),
    os.path.join(HERE, '..', 'SKILL.md'),
]
SKILL_FILE = next((c for c in _candidates if os.path.isfile(os.path.abspath(c))), _candidates[-1])
CODE_EXT = ('.js', '.ts', '.py', '.mjs')

ID_RE = r'[A-Z][A-Z0-9]*-(?:\d+|[A-Z]+)(?:-AC\d+)?-I\d+'
# Профиль alpha — если в файле инвариантов нет строки «Писатели:» (журналы до черновика 4).
DEFAULT_WRITERS = {'ВХОД': 'исход', 'ЖУРНАЛ': 'журнал', 'API': 'хранилище', 'БД': 'хранилище', 'UI': 'хранилище'}
FORMAT_FIELDS = ['run', 'tests', 'case', 'expected', 'actual', 'attempts', 'ts']
KINDS = ('статика', 'состояние', 'поведение', 'взаимодействие')
WRITER_KINDS = ('исход', 'журнал', 'хранилище')
# Строка шапки — и жирным: «**Писатели:** …» (track-b, 24.10)
def HEAD_LINE(name):
    return re.compile(r'(?m)^\s*(?:\*\*)?' + name + r':(?:\*\*)?\s*(.+)$')
# Похоже на номер инварианта (кончается на -I<k>), но может быть не по формату: LIC-05-AC1/2-I1
CAND_ID = re.compile(r'(?m)^- \*\*([A-Z][A-Z0-9]*-[^*\s]*?-I\d+)\.?\*\*')
ID_FORMAT = '`<история>-AC<n>-I<k>`'
MANUAL_RE = re.compile(r'подтвержд\w*\s+вручную|вручную\s+подтвержд', re.I)
WAIVED_RE = re.compile(r'опущ|не провод|без ревью', re.I)
OUT_MARK = re.compile(r'вне MVP|вне рамок|вне проверки|не проверяется|расширенный режим', re.I)
REF_MARK = re.compile(r'покрыва\w+|проверяется|\bсм\.', re.I)
# Шапка истории: «## POL-18. …» (track-a) и «## US-LIC-01. …» / «## US-LIC-01 — …» (track-b):
# префикс US- отбрасывается — номера инвариантов пишутся без него (LIC-01-AC4-I1).
STORY_RE = re.compile(r'## (?:US-)?([A-Z][A-Z0-9]*-\d+)(?=[.\s/—-]|$)')
# «**AC4** покрывается LIC-16-AC3-I1» — и отдельным абзацем, и строкой внутри пункта инварианта
REF_LINE = re.compile(r'(?m)^\s*\*\*(AC\d+)\*\*\s*[—-]?\s*(покрывается|проверяется|см\.)(.*)$')
BARE_AC = re.compile(r'(?<![-\w])AC(\d+)(?:\s*[–-]\s*AC(\d+))?')
FORBIDDEN = [
    (re.compile(r'\b\w*(?:Until|Retry)\s*\('), 'повтор до результата'),
    # без «(»: ловит и ссылку на функцию — `const w = page.waitForTimeout` (B10, сигналка, не гарантия)
    (re.compile(r'\bwaitForTimeout\b'), 'фиксированная пауза'),
    (re.compile(r'\b(?:time\.)?sleep\s*\('), 'фиксированная пауза'),
    (re.compile(r'setTimeout\s*\(\s*\w+\s*,\s*\d'), 'пауза по таймеру — опрос только через помощник poll.*'),
    (re.compile(r'\.only\s*\('), '.only'),
    (re.compile(r'expect\(\s*true\s*\)'), 'expect(true)'),
]


def _read(path):
    with open(path, encoding='utf-8', errors='replace') as f:
        return f.read()


def blob_hash(data):
    """Хеш содержимого как git-объекта. Переводы строк — к LF, как файл хранится в git
    (.gitattributes): на Windows-копии с CRLF иначе выходит хеш, которого в истории нет
    (track-a-13, 27.10: 9fd7e918d578 вместо 3ed0560a553c)."""
    data = data.replace(b'\r\n', b'\n')
    return hashlib.sha1(b'blob %d\0' % len(data) + data).hexdigest()[:12]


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


def verifier_version():
    """→ (хеш check-run.py как git-объекта, версия скилла из SKILL.md). Хеш ищется в истории:
    git log --all --find-object=<хеш>."""
    try:
        with open(os.path.abspath(__file__), 'rb') as f:
            h = blob_hash(f.read())
    except OSError:
        h = '—'
    m = re.search(r'Версия\s+(\d+)', _read(SKILL_FILE)) if os.path.isfile(SKILL_FILE) else None
    return h, (m.group(1) if m else '—')


_DT = re.compile(r'^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:?\d{2})$')


def valid_dt(v):
    """Время ISO-8601 с поясом и настоящей датой: 2026-99-99T99:99:99Z и время без пояса — не время
    (ревью Agent B 26.10: такое `ts` проходило схему, а reread.py молча листал подряд)."""
    if not isinstance(v, str) or not _DT.match(v):
        return False
    t = v.replace('Z', '+00:00')
    t = re.sub(r'([+-]\d{2})(\d{2})$', r'\1:\2', t)
    t = re.sub(r'\.(\d+)', lambda m: '.' + (m.group(1) + '000000')[:6], t)
    try:
        return datetime.datetime.fromisoformat(t).tzinfo is not None
    except ValueError:
        return False
_PYTYPE = {'string': str, 'integer': int, 'number': (int, float), 'boolean': bool,
           'array': list, 'object': dict, 'null': type(None)}


def _schema_errors(v, sch, path, out):
    """Подмножество JSON Schema: type, const, enum, required, properties, items, format date-time."""
    t = sch.get('type')
    if t:
        ts_ = t if isinstance(t, list) else [t]
        ok = any(isinstance(v, _PYTYPE[x]) and not (x in ('integer', 'number') and isinstance(v, bool))
                 for x in ts_)
        if not ok:
            out.append((path, 'тип не ' + '/'.join(ts_)))
            return
    if 'const' in sch and v != sch['const']:
        out.append((path, f'не «{sch["const"]}»'))
    if 'enum' in sch and v not in sch['enum']:
        out.append((path, 'вне списка: ' + str(v)[:30]))
    if sch.get('format') == 'date-time' and isinstance(v, str) and not valid_dt(v):
        out.append((path, 'не время ISO-8601 с поясом'))
    if isinstance(v, dict):
        for k in sch.get('required', []):
            if k not in v:
                out.append((f'{path}.{k}' if path else k, 'нет поля'))
        for k, sub in sch.get('properties', {}).items():
            if k in v:
                _schema_errors(v[k], sub, f'{path}.{k}' if path else k, out)
    if isinstance(v, list) and 'items' in sch:
        for x in v:
            _schema_errors(x, sch['items'], path + '[]', out)


def check_schema(rows, starts):
    """→ (версия схемы, записей не по схеме, Counter((поле, нарушение)))."""
    try:
        with open(SCHEMA_FILE, encoding='utf-8') as f:
            schema = json.load(f)
    except (OSError, ValueError):
        return None, 0, collections.Counter()
    bad, errs = 0, collections.Counter()
    for r in starts + rows:
        sch = schema['$defs']['start' if r.get('type') == 'start' else 'case']
        e = []
        _schema_errors({k: v for k, v in r.items() if not k.startswith('_')}, sch, '', e)
        bad += bool(e)
        errs.update(set(e))
    return schema.get('version', '—'), bad, errs


def _git(args, cwd, data=None):
    return subprocess.run(['git', '-C', cwd] + args, input=data, capture_output=True, check=True).stdout


def test_sources(path, starts):
    """→ ([(относительный путь, текст, коммит или «рабочая копия»)], откуда). Код тестов — из коммитов
    `tests` записей start (запускался он), иначе — рабочая копия с причиной (M3)."""
    commits = []
    for s in starts:
        tv = str(s.get('tests', ''))
        if re.fullmatch(r'[0-9a-f]{7,40}', tv) and tv not in commits:
            commits.append(tv)
    why = 'в start нет закоммиченного `tests`'
    if commits:
        try:
            top = _git(['rev-parse', '--show-toplevel'], path).decode('utf-8').strip()
            rel = os.path.relpath(os.path.abspath(path), top).replace(os.sep, '/')
            out = []
            for c in commits:
                names = [n for n in _git(['ls-tree', '-r', '-z', '--name-only', c, '--', rel], top)
                         .decode('utf-8').split('\0') if n.endswith(CODE_EXT)]
                blob = _git(['cat-file', '--batch'], top, ''.join(f'{c}:{n}\n' for n in names).encode('utf-8'))
                pos = 0
                for n in names:
                    nl = blob.index(b'\n', pos)
                    head = blob[pos:nl].split()
                    size = int(head[2]) if len(head) == 3 else 0
                    text = blob[nl + 1:nl + 1 + size].decode('utf-8', 'replace')
                    pos = nl + 1 + size + 1
                    out.append((n[len(rel) + 1:] if rel not in ('', '.') else n, text, c))
            if out:
                return out, 'код коммита `tests` из start: ' + ', '.join(commits)
            why = 'в коммите ' + ', '.join(commits) + ' нет файлов тестов в каталоге'
        except (OSError, subprocess.CalledProcessError, ValueError, IndexError):
            why = 'коммит ' + ', '.join(commits) + ' недоступен в git'
    out = []
    for root, _, files in os.walk(path):
        for f in files:
            if f.endswith(CODE_EXT):
                fp = os.path.join(root, f)
                out.append((os.path.relpath(fp, path).replace(os.sep, '/'), _read(fp), 'рабочая копия'))
    return out, 'рабочая копия — ' + why


def split_id(iid):
    m = re.match(r'(.+?)-(AC\d+)-I\d+$', iid)
    return (m.group(1), m.group(2)) if m else (None, None)


def parse_invariants(path):
    """→ (инварианты, шапка). Инвариант: kind, kind_src, declared, input, n, factors, question,
    posthoc. Шапка: writers, writers_src, review, out (AC вне проверки) и замечания к формату файла —
    issues (нарушения порядка), review_waived (ревью опущено по решению аналитика)."""
    text = _read(path)
    head = {'writers': dict(DEFAULT_WRITERS), 'writers_src': 'по умолчанию (alpha)', 'review': None, 'out': {},
            'issues': [], 'review_waived': None}
    w = HEAD_LINE('Писатели').search(text)
    parsed = {k.strip(): v.strip().rstrip('.') for k, v in
              (p.split('=', 1) for p in w.group(1).split(',') if '=' in p) if k.strip()} if w else {}
    if parsed:
        head['writers'], head['writers_src'] = parsed, 'из шапки'
        bad_w = sorted({f'{k}={v}' for k, v in parsed.items() if v not in WRITER_KINDS})
        if bad_w:
            head['issues'].append('писатель вне «исход / журнал / хранилище»: ' + ', '.join(bad_w))
    elif w:
        head['writers_src'] = 'по умолчанию (alpha) — строка «Писатели:» не разобрана'
        head['issues'].append('строка «Писатели:» не разобрана — нужен формат `КОД=писатель, …` из профиля '
                              'системы; подставлены окна alpha, метки окон в `obs` могут не совпасть')
    else:
        head['writers_src'] = 'по умолчанию (alpha) — строки «Писатели:» нет'
        head['issues'].append('нет строки «Писатели:» — окна системы не объявлены; подставлены окна alpha из профиля')
    r = HEAD_LINE('Ревью инвариантов').search(text)
    head['review'] = r.group(1).strip() if r else None
    # «Agent B — ожидает»: ревью назначено, но не проведено — то же, что строки нет (track-b-01, 27.10)
    if head['review'] and re.search(r'ожида|не проведен|не проводил', head['review'], re.I) \
            and not WAIVED_RE.search(head['review']):
        head['review'] = None
    if head['review'] and WAIVED_RE.search(head['review']):
        if re.search(r'аналитик', head['review'], re.I):
            head['review_waived'] = head['review']
        else:
            head['issues'].append('ревью инвариантов «опущено» без решения аналитика: «' + head['review'][:80] + '»')
    bad_ids = sorted({c for c in CAND_ID.findall(text) if not re.fullmatch(ID_RE, c)})
    if bad_ids:
        head['issues'].append(f'ID не по формату {ID_FORMAT}: ' + ', '.join(bad_ids) +
                              ' — инвариант на несколько AC: ID по первому AC, у остальных «**ACn** покрывается <ID>»')
    if MANUAL_RE.search(text):
        head['issues'].append('в файле инвариантов итог «подтверждён вручную» — итог меняется только новым '
                              'прогоном и считается скриптом по журналу')
    codes = list(head['writers'])

    def codes_in(s):
        return {c for c in codes if re.search(rf'(?<![А-Яа-яA-Za-z]){re.escape(c)}(?![А-Яа-яA-Za-z])', s)}

    def mark_out(block, story):
        """Абзацы «**ACn** …» и абзацы истории с диапазоном «AC1–AC3»: вне проверки или
        покрыт другим инвариантом (по ссылке)."""
        if not story:
            return
        for para in re.split(r'\n\s*\n', block):
            p = para.strip()
            if not p or p.startswith('- **') or p.startswith('## '):
                continue
            # Абзац из нескольких утверждений «**AC1** покрывается …; AC8 — вне проверки» — каждое
            # отдельно (track-b-01, 27.10): иначе ссылки считались «вне проверки», а утверждения
            # после первого «**ACn**» терялись. «**ACn** покрывается» — ссылка; без «**» — только с
            # номером инварианта: «цепочкой AC2/AC3» не ссылка.
            for clause in re.split(r'(?<=[.;])\s+(?=(?:\*\*)?AC\d)', p):
                one = re.match(r'\*\*(AC\d+)\*\*', clause)
                if one:
                    acs = {one.group(1)}
                else:
                    acs = set()
                    for m in BARE_AC.finditer(clause):
                        a, b = int(m.group(1)), int(m.group(2) or m.group(1))
                        acs |= {f'AC{x}' for x in range(a, b + 1)}
                flat = ' '.join(clause.split())
                if OUT_MARK.search(flat):
                    for ac in acs:
                        head['out'].setdefault((story, ac), 'вне проверки: ' + flat[:100])
                elif REF_MARK.search(flat) and (one or re.search(ID_RE, flat)):
                    for ac in acs:
                        head['out'].setdefault((story, ac), 'по ссылке: ' + flat[:100])

    inv, posthoc, story = {}, False, None
    for b in re.split(r'(?m)^(?=## |- \*\*' + ID_RE + r')', text):
        if b.startswith('## '):
            first = b.splitlines()[0]
            posthoc = posthoc or bool(re.search(r'после прогона', first, re.I))
            sm = STORY_RE.match(first)
            story = sm.group(1) if sm else story
            mark_out('\n'.join(b.splitlines()[1:]), story)
            continue
        m = re.match(r'- \*\*(' + ID_RE + r')\.?\*\*', b)
        if not m:
            continue
        mark_out(b, story)
        if story:
            for rm in REF_LINE.finditer(b):
                head['out'].setdefault((story, rm.group(1)), 'по ссылке: ' + ' '.join(rm.group(0).split())[:100])
        body = re.split(r'(?m)^\*\*AC|^## ', b)[0]

        def g(name):
            return re.search(rf'{name}:\s*([^\n]+)', body)
        kind, src, inp, cond, fac, q = g('Вид'), g('Источники'), g('Ввод'), g('Условий'), g('Факторы'), g('Вопрос')
        lvl = g('Уровень')
        obs = re.search(r'Наблюдение:\s*(.*?)(?:Опровергает|$)', body, re.S)
        declared = codes_in(src.group(1)) if src else (codes_in(obs.group(1)) if obs else set())
        k = kind.group(1).strip().split()[0] if kind else None
        if k in KINDS:
            ks = 'объявлен'
        else:
            k = 'поведение' if any(head['writers'].get(c) == 'исход' for c in declared) else 'статика'
            ks = 'выведен из источников'
        factors = [int(x) for x in re.findall(r'=\s*(\d+)', fac.group(1))] if fac else []
        inv[m.group(1)] = {'kind': k, 'kind_src': ks, 'declared': declared,
                           'input': codes_in(inp.group(1)) if inp else set(),
                           'n': int(re.match(r'\s*(\d+)', cond.group(1)).group(1))
                           if cond and re.match(r'\s*(\d+)', cond.group(1)) else 1, 'factors': factors,
                           'question': q.group(1).strip() if q else None, 'posthoc': posthoc,
                           'base': bool(lvl and re.match(r'\s*базов', lvl.group(1), re.I))}
    return inv, head


def parse_spec(path):
    """→ {(история, ACn): активен?}. AC — нумерованный список после «Acceptance Criteria» /
    «Критерии приёмки»; AC, зачёркнутый целиком, — не активен."""
    text = _read(path)
    res = {}
    for sec in re.split(r'(?m)^(?=## )', text):
        sm = STORY_RE.match(sec)
        if not sm:
            continue
        am = re.search(r'(?im)^.*(acceptance criteria|критерии приёмки).*$', sec)
        if not am:
            continue
        block = re.split(r'(?m)^\*\*|^## ', sec[am.end():])[0]
        for im in re.finditer(r'(?m)^\s{0,3}(\d+)\.\s+(.*)$', block):
            rest = re.sub(r'~~.*?~~|`[^`]*`', '', im.group(2))
            res[(sm.group(1), 'AC' + im.group(1))] = bool(re.search(r'[A-Za-zА-Яа-яЁё]{3,}', rest))
    return res


def parse_journal(path):
    """→ (записи случаев, записи start)."""
    allrows = [json.loads(l) for l in _read(path).splitlines() if l.strip()]
    starts = [r for r in allrows if r.get('type') == 'start']
    rows = [r for r in allrows if r.get('type') != 'start']
    run, prev = 0, 0
    for r in rows:  # до черновика 3: поля run нет — прогон по сбросу счётчика n
        if 'run' not in r:
            if r.get('n', 0) <= prev:
                run += 1
            prev = r.get('n', 0)
            r['_run'] = f'#{run + 1}'
        else:
            r['_run'] = str(r['run'])
    return rows, starts


def used_codes(records, codes):
    s, unlabeled = set(), 0
    lab = re.compile(r'^\s*(' + '|'.join(map(re.escape, codes)) + r')\b')
    for r in records:
        for o in r.get('obs', []):
            m = lab.match(str(o))
            if m:
                s.add(m.group(1))
            else:
                unlabeled += 1
    return s, unlabeled


EMPTY_VALUES = {'', 'пусто', 'нет', '0', '—', '-', 'none', 'null', 'false', '[]', '{}', '""'}


def filled_codes(records, codes):
    """Окна с непустым значением. Метка окна с пустым значением — окно прочитано пустым: для
    подтверждения поведения это не запись системы о решении (track-b-01, 28.10: «ЛОГ: пусто»
    сделало пять отказов «доказанными»). Значение — из `ref.value` окна, иначе из текста `obs`."""
    lab = re.compile(r'^\s*(' + '|'.join(map(re.escape, codes)) + r')\b\s*:?\s*(.*)$', re.S)
    s = set()
    for r in records:
        refs = {}
        for x in r.get('ref') or []:
            if isinstance(x, dict) and x.get('src') in codes:
                refs.setdefault(x['src'], []).append(str(x.get('value', '')).strip().lower())
        s |= {c for c, vals in refs.items() if any(v not in EMPTY_VALUES for v in vals)}
        for o in r.get('obs', []):
            m = lab.match(str(o))
            if m and m.group(1) not in refs and m.group(2).strip().lower() not in EMPTY_VALUES:
                s.add(m.group(1))
    return s


def has_control_word(records):
    return any(re.search(r'\bконтроль\b', str(o), re.I) for r in records for o in r.get('obs', []))


def judge(iid, meta, records, head, orders, level='full'):
    """→ (итог, [причины], [заметки])"""
    notes, W = [], head['writers']
    if not records:
        return 'не проверено', ['нет записей в журнале'], notes
    groups = collections.OrderedDict()
    for r in records:
        groups.setdefault(r.get('tests'), []).append(r)
    latest = list(groups.values())[-1]
    if len(groups) > 1:
        notes.append(f'тест менялся: {len(groups)} версии, итог — по последней')
    ctrl = [r for r in latest if r.get('case') == 'контроль']
    main_ = [r for r in latest if r.get('case') != 'контроль'] or latest
    verdicts = [r['verdict'] for r in main_]
    if 'question' in verdicts:
        q = next(r for r in main_ if r['verdict'] == 'question')
        return 'вопрос к спецификации', [str(q.get('reason') or 'вопрос не записан')[:200]], notes
    if any(r.get('case') for r in main_):
        # Случаи размечены. Итог — по решённым случаям каждого прогона:
        # нестабильно — решённые случаи двух прогонов противоречат друг другу (ни один набор не вложен
        # в другой); опровергнутый случай во всех прогонах — опровержение; опровергнуто не во всех
        # прогонах или часть случаев не выполнена — не доказано: подтверждения без всех случаев нет.
        per_run = collections.OrderedDict()
        for r in main_:
            per_run.setdefault(r['_run'], []).append((r.get('case'), r['verdict']))
        # Прогон, в котором не измерено ничего (обвязка упала), не учитывается, если есть прогоны с итогом:
        # он ничего не подтверждает и не опровергает. Два полных прогона в разных порядках — по-прежнему нужны.
        dead = [k for k, v in per_run.items() if all(vv == 'not-checked' for _, vv in v)]
        if dead and len(dead) < len(per_run):
            notes.append('прогон без итога не учтён: ' + ', '.join(dead))
            main_ = [r for r in main_ if r['_run'] not in dead]
            latest = [r for r in latest if r['_run'] not in dead]
            ctrl = [r for r in ctrl if r['_run'] not in dead]
            verdicts = [r['verdict'] for r in main_]
            for k in dead:
                per_run.pop(k)
        dec = {k: collections.Counter(x for x in v if x[1] != 'not-checked') for k, v in per_run.items()}
        runs_ = list(dec.values())

        def sub(a, b):
            return all(b[k] >= n for k, n in a.items())
        if any(not (sub(a, b) or sub(b, a)) for a in runs_ for b in runs_):
            seq = ' / '.join(f"{k}: " + ', '.join(f'{c} {vv}' for c, vv in sorted(x)) for k, x in per_run.items())
            return 'нестабильно', [f'те же случаи в разных прогонах дают разный итог ({seq})'[:300]], notes
        nc = sorted({f'{k}: {c}' for k, v in per_run.items() for c, vv in v if vv == 'not-checked'})
        refuted_in = [any(vv == 'refuted' for (_, vv) in d) for d in runs_]
        if not any(runs_):
            verdicts = ['not-checked']
        elif all(refuted_in):
            verdicts = ['refuted']
        elif any(refuted_in):
            return 'не доказано', ['опровергнуто не во всех прогонах — в остальных случай не выполнен (' +
                                   ', '.join(nc) + ')'], notes
        elif nc:
            why = next((r.get('reason') or '; '.join(map(str, r.get('obs', [])))
                        for r in main_ if r['verdict'] == 'not-checked'), '')
            why = ' '.join(str(why).split())
            return 'не доказано', [f'часть случаев не проверена ({", ".join(nc)}): {why}'[:300]], notes
        else:
            verdicts = ['confirmed']
    elif len(set(verdicts)) > 1:
        seq = ' → '.join(f"{r['_run']}:{r['verdict']}" for r in main_)
        why = 'итоги расходятся при той же версии теста' if latest[0].get('tests') else \
              'итоги расходятся, версия теста не записана — перезапуск без причины'
        return 'нестабильно', [f'{why} ({seq})'], notes
    v = verdicts[-1]
    if v == 'not-checked':
        why = latest[-1].get('reason') or '; '.join(map(str, latest[-1].get('obs', []))) or 'причина не записана'
        return 'не проверено', [str(why)[:200]], notes
    used, unlabeled = used_codes(latest, list(W))
    if unlabeled:
        notes.append(f'наблюдений без метки окна: {unlabeled}')
    if meta is None:
        if not re.fullmatch(ID_RE, iid):
            return 'не доказано', [f'ID не по формату {ID_FORMAT} — инвариант не опознан'], notes
        return 'не доказано', ['инварианта нет в файле — объявлен не до прогона'], notes
    if meta['question']:
        if v != 'refuted':
            return 'вопрос к спецификации', [meta['question'][:200]], notes
        notes.append('есть вопрос, но данные опровергают — вопрос не отменяет опровержения')
    if meta['kind_src'] != 'объявлен':
        notes.append(f"вид «{meta['kind']}» {meta['kind_src']}")
    k, reasons = meta['kind'], []
    # «Уровень: базовый — <причина>» у инварианта: решение аналитика, когда контроль поломкой
    # невозможен (track-b-01, 27.10). У поведения тогда обязателен встречный случай «обратный»:
    # он показывает, что отказ — от проверки, а не от сломанного стенда.
    full = level != 'base' and not meta.get('base')
    if meta.get('base') and level != 'base':
        notes.append('уровень инварианта — базовый (решение аналитика)')
        if k in ('поведение', 'взаимодействие') and v == 'confirmed' \
                and 'обратный' not in {r.get('case') for r in latest}:
            reasons.append('базовый уровень без встречного случая «обратный» — отказ мог быть от сломанного стенда')
    # контроль не выполнен (not-checked: поломку не сделали) ≠ не сработал (track-b-01, 27.10)
    undone = [r for r in ctrl if r.get('verdict') == 'not-checked']
    if any(r['verdict'] not in ('confirmed', 'not-checked') for r in ctrl):
        reasons.append('контроль не сработал — поломка стенда не обнаружена, тест не умеет падать')
    if undone:
        why = str(undone[0].get('reason') or undone[0].get('actual') or '')[:120]
        reasons.append('контроль не выполнен' + (f': {why}' if why else ''))
    if meta['posthoc']:
        reasons.append('дописан после прогона — нужен новый прогон')
    need = max({'статика': 1, 'состояние': 2, 'поведение': 2, 'взаимодействие': 2}[k], len(meta['declared']))
    missing = meta['declared'] - used
    if missing:
        reasons.append('не собраны объявленные источники: ' + ', '.join(sorted(missing)))
    elif len(used) < need:
        reasons.append(f'окон {len(used)}, нужно {need}')
    writers = {W.get(c) for c in used}
    if k in ('поведение', 'взаимодействие') and not {'исход', 'журнал'} <= writers:
        reasons.append('поведение без пары писателей «исход + журнал»')
    elif k in ('поведение', 'взаимодействие') and v == 'confirmed':
        # подтверждение — по записи системы: каждый решающий случай с непустым окном журнала
        # (infra-30). Опровержение по отсутствию в журнале не трогаем — пустое окно и есть наблюдение.
        jw = {c for c in W if W.get(c) == 'журнал'}
        decisive = [r for r in latest if r.get('case') in (None, '', 'прямой')] or latest
        empty = [r for r in decisive if not (filled_codes([r], list(W)) & jw)]
        if empty:
            reasons.append(f'окно журнала прочитано пустым в {len(empty)} из {len(decisive)} случаев «прямой» — '
                           'подтверждению поведения нужна запись системы о решении')
    if k == 'состояние' and meta['input'] and not (used - meta['input']):
        reasons.append('состояние прочитано тем же окном, которым сделан ввод')
    cases = {r.get('case') for r in latest if r.get('case')}
    plain = sum(1 for r in latest if r.get('case') in ('прямой', 'обратный'))
    if v == 'confirmed' and k in ('поведение', 'взаимодействие', 'состояние'):
        if cases:
            if k == 'состояние' and not {'прямой', 'обратный'} <= cases:
                reasons.append('для состояния нужны случаи «прямой» и «обратный»')
            if k in ('поведение', 'взаимодействие') and full:
                f = sorted(meta['factors'], reverse=True)
                if k == 'поведение':
                    want, rule = meta['n'] + 1, 'n + 1'
                else:
                    want, rule = (f[0] * f[1] if len(f) > 1 else (f[0] if f else 2)), 'попарно'
                if plain < want:
                    reasons.append(f'случаев прямой/обратный {plain}, по формуле ({rule}) {want}')
                if 'контроль' not in cases:
                    reasons.append('нет случая «контроль»')
        elif k != 'состояние' and full and not has_control_word(latest):
            reasons.append('нет отрицательного контроля поломкой стенда')
        if k in ('поведение', 'взаимодействие') and full and any('run' in r for r in latest):
            runs = {r['_run'] for r in latest}
            if len(runs) < 2:
                reasons.append('один прогон — нужен второй в другом порядке')
            elif orders and len({orders.get(x) for x in runs}) < 2:
                reasons.append('прогоны в одном порядке — нужен другой порядок')
    if k in ('поведение', 'взаимодействие') and cases and full:
        nocan = [r for r in latest if r.get('case') in ('прямой', 'обратный')
                 and not r.get('canary') and 'канар' not in json.dumps(r, ensure_ascii=False).lower()]
        if nocan:
            reasons.append(f'нет канарейки после изменения: {len(nocan)} случаев — исход мог быть задержкой системы')
    if v == 'refuted' and used == {'UI'}:
        reasons.append('опровержение по отсутствию в UI без второго окна')
    if reasons:
        return 'не доказано', reasons, notes
    return ('доказано: подтверждено' if v == 'confirmed' else 'доказано: опровергнуто'), [], notes


def scan_tests(sources):
    refs, hits = set(), collections.Counter()
    for rel, text, src in sources:
        poll = os.path.basename(rel).lower().startswith('poll')
        for line in text.splitlines():
            refs |= set(re.findall(ID_RE, line))
            for rx, what in FORBIDDEN:
                # пауза между попытками — работа самого помощника опроса (infra-30)
                if poll and (what.startswith('пауза по таймеру') or what == 'фиксированная пауза'):
                    continue
                if rx.search(line):
                    hits[(rel, what, src)] += 1
    return refs, hits


def test_ids_by_title(sources):
    """Название теста → все ID инвариантов, которые он пишет: по исходникам, от `title` до следующего."""
    out = {}
    for _, text, _ in sources or []:
        marks = [(m.start(), m.group(2)) for m in re.finditer(r"""title\s*:\s*(['"`])(.+?)\1""", text)]
        for i, (pos, title) in enumerate(marks):
            end = marks[i + 1][0] if i + 1 < len(marks) else len(text)
            out.setdefault(title, set()).update(re.findall(ID_RE, text[pos:end]))
    return out


def compare_baseline(a, rows, starts, inv, L, viol):
    brows, bstarts = parse_journal(a.baseline)
    L += ['', f'## Сравнение с прошлым прогоном: {os.path.basename(a.baseline)}', '']
    changed_ids, same_ids = set(), set()
    byt = test_ids_by_title(getattr(a, '_sources', None))
    if starts and bstarts:
        b = {t['title']: t for t in bstarts[-1].get('registry', [])}
        c = {t['title']: t for t in starts[-1].get('registry', [])}
        why = {x.get('title'): x.get('why') for x in starts[-1].get('changes', [])}
        L += [f'Тестов: было {len(b)}, стало {len(c)}.', '', '| Тест | Что | Почему |', '|---|---|---|']
        for title in sorted(set(b) | set(c)):
            if title in c and title not in b:
                what = 'добавлен' + ('' if c[title].get('id') in inv else ' — нет инварианта')
            elif title in b and title not in c:
                what = 'удалён'
            elif b[title].get('hash') != c[title].get('hash'):
                what = 'изменён — прочитать тест'
            else:
                same_ids.add(c[title].get('id'))
                same_ids.update(byt.get(title, ()))
                continue
            for x in (b.get(title), c.get(title)):
                if x:
                    changed_ids.add(x.get('id'))
            changed_ids.update(byt.get(title, ()))
            if not why.get(title):
                viol.append(f'«{title}»: {what.split(" —")[0]} без why')
            L.append(f"| {title} | {what} | {why.get(title) or '**нет why — нарушение**'} |")
    else:
        L.append('Сравнить состав тестов нельзя: в одном из прогонов нет записи `start`.')

    runs = {str(s.get('run')) for s in starts + bstarts} | {r['_run'] for r in rows + brows}

    def norm(x):
        x = re.sub(r'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}', '<id>', str(x))
        for rid in runs:
            if rid and len(rid) >= 3:
                x = x.replace(rid, '<прогон>')
        # обвязка может сама маскировать метку прогона — одно значение, разные маски не «находка»
        x = x.replace('<run>', '<прогон>')
        return x

    def final(rs):
        return {r['id']: (r.get('verdict'), norm(r.get('actual'))) for r in rs if r.get('case') != 'контроль'}
    fb, fc = final(brows), final(rows)
    diff = [(i, fb[i], fc[i]) for i in fc if i in fb and fb[i] != fc[i]]
    L += ['', f'Инвариантов с другим итогом или `actual`: {len(diff)}.']
    if diff:
        L += ['', '| Инвариант | Было | Стало | Что делать |', '|---|---|---|---|']
        for i, o, n in diff:
            todo = 'тест менялся — прочитать тест, выяснить почему' if i in changed_ids else \
                   'тест тот же — изменилась система: находка' if i in same_ids else \
                   'тест по реестру не определён — прочитать тест'
            L.append(f'| {i} | {o[0]} {o[1] or ""} | {n[0]} {n[1] or ""} | {todo} |')


def main(argv=None):
    ap = argparse.ArgumentParser()
    ap.add_argument('invariants')
    ap.add_argument('journal', nargs='+', help='журнал прогона; пара прогонов в разном порядке — оба файла '
                    'одной командой: приёмка требует обоих (шаг 6)')
    ap.add_argument('--spec')
    ap.add_argument('--tests')
    ap.add_argument('--baseline')
    ap.add_argument('--out')
    ap.add_argument('--level', choices=('full', 'base'), default='full',
                    help='уровень проверки из постановки: full — полный, base — базовый (без формулы, канарейки, '
                         'контроля, второго прогона и ревью инвариантов)')
    ap.add_argument('--forbid', help='чужие объекты стенда через запятую (из профиля системы, не от исполнителя)')
    a = ap.parse_args(argv)
    inv, head = parse_invariants(a.invariants)
    rows, starts = [], []
    for jp in a.journal:  # пара прогонов — одним вызовом: judge видит оба прогона (track-a-13, 26.10)
        r_, s_ = parse_journal(jp)
        rows += r_
        starts += s_
    a.journal = ' + '.join(os.path.basename(x) for x in a.journal)
    a._sources, src_from = test_sources(a.tests, starts) if a.tests else (None, None)
    vh, vs = verifier_version()
    stale = tool_freshness(__file__)
    used_skill = sorted({str(s['skill']) for s in starts if s.get('skill')})
    orders = {str(s.get('run')): json.dumps(s.get('order'), ensure_ascii=False)
              for s in starts if s.get('order') is not None}
    by = collections.OrderedDict()
    for r in rows:
        by.setdefault(r['id'], []).append(r)
    ids = list(inv) + [i for i in by if i not in inv]
    res = {i: judge(i, inv.get(i), by.get(i, []), head, orders, a.level) for i in ids}
    last = {i: by[i][-1]['verdict'] for i in by}
    viol = list(head['issues'])
    if stale:
        viol.append('проверяющий устарел: ' + stale + ' — итог посчитан не актуальной версией')
    if not head['review'] and a.level != 'base':
        viol.append('нет строки «Ревью инвариантов:» — инварианты не забрал второй')
    L = [f'# Проверка журнала: {os.path.basename(a.journal)}', '',
         f'Уровень проверки: {"базовый" if a.level == "base" else "полный"}.', '',
         f'Проверяющий: check-run.py {vh}, скилл v{vs}' +
         (f'; тесты писались по скиллу v{", v".join(used_skill)}' if used_skill else '') + '.' +
         (' Версия скилла сменилась после прогона — правила проверки могли измениться.'
          if used_skill and used_skill != [vs] else '') +
         (f' **Проверяющий устарел: {stale}.**' if stale else ''), '',
         f'Инвариантов в файле: {len(inv)}; в журнале: {len(by)}; записей: {len(rows)}; '
         f'прогонов: {len({r["_run"] for r in rows})}. Писатели — {head["writers_src"]}.']
    if any(s_.get('dry') for s_ in starts):
        L += ['', '**Сухой прогон — итог не о системе.** Проверяются схема журнала, порядок и состав случаев: '
                  'ворота до ревью (шаг 7).']
    elif len({r['_run'] for r in rows}) == 1 and a.level != 'base':
        L += ['', '**Один прогон — итог предварительный.** Приёмка — пара прогонов в разном порядке одним '
                  'вызовом (шаг 6); в статус и отчёт — итог по паре.']
    if head['review_waived']:
        L += ['', f'Ревью инвариантов опущено по решению аналитика: «{head["review_waived"][:160]}». '
                  'Отступление от полного уровня — не нарушение, но видно в итоге.']
    L += ['', '## Итог', '', '| Итог | Число |', '|---|---|']
    for k, c in collections.Counter(s for s, _, _ in res.values()).most_common():
        L.append(f'| {k} | {c} |')
    old = collections.Counter(last.values())
    L += ['', f"По последней записи журнала (как считала сводка теста): подтверждено {old.get('confirmed', 0)}, "
              f"опровергнуто {old.get('refuted', 0)}, не проверено {old.get('not-checked', 0)}.", '',
          '## Переход: последняя запись → итог проверки', '', '| Было | Стало | Число |', '|---|---|---|']
    for (o, n), c in collections.Counter((last.get(i, '—'), res[i][0]) for i in ids).most_common():
        L.append(f'| {o} | {n} | {c} |')
    L += ['', '## Причины «не доказано»', '', '| Причина | Число |', '|---|---|']
    for k, c in collections.Counter(re.sub(r':.*|\s*\(.*', '', x) for s, rs, _ in res.values()
                                    if s == 'не доказано' for x in rs).most_common():
        L.append(f'| {k} | {c} |')
    L += ['', '## По инвариантам (кроме «доказано»)', '',
          '| Инвариант | Вид | Последняя запись | Итог | Причины | Заметки |', '|---|---|---|---|---|---|']
    for i in ids:
        s, rs, ns = res[i]
        if not s.startswith('доказано'):
            k = inv[i]['kind'] if i in inv else '—'
            L.append(f"| {i} | {k} | {last.get(i, '—')} | {s} | {'; '.join(rs)} | {'; '.join(ns)} |")
    for title, want in (('Доказано: опровергнуто', 'доказано: опровергнуто'),
                        ('Доказано: подтверждено', 'доказано: подтверждено')):
        got = [i for i in ids if res[i][0] == want]
        L += ['', f'## {title} — {len(got)}', '', ', '.join(got) or '—']
    if a.spec:
        spec = parse_spec(a.spec)
        if not spec:
            viol.append(f'спецификация не разобрана: 0 AC в {os.path.basename(a.spec)} — проверить --spec')
        covered = {split_id(i) for i in inv} | set(head['out'])
        miss = sorted(k for k, act in spec.items() if act and k not in covered)
        struck = sorted({split_id(i) for i in inv} & {k for k, act in spec.items() if not act})
        stories = {s for s, _ in spec}
        n_out = sum(1 for v in head['out'].values() if v.startswith('вне'))
        byref = sorted(k for k, v in head['out'].items() if v.startswith('по ссылке') and k not in {split_id(i) for i in inv})
        L += ['', '## Спецификация → инварианты', '',
              f'AC в спецификации: {len(spec)} в {len(stories)} историях, активных — {sum(spec.values())}; '
              f'вне проверки по файлу инвариантов — {n_out}.',
              f'Покрыты ссылкой на другой инвариант — ревьюер проверяет ссылку: {len(byref)}' +
              (' — ' + ', '.join(f'{s} {x}' for s, x in byref) if byref else '') + '.',
              f'AC без инварианта: {len(miss)}' + (' — ' + ', '.join(f'{s} {x}' for s, x in miss) if miss else '') + '.',
              f'Инварианты к зачёркнутым AC: {len(struck)}' +
              (' — ' + ', '.join(f'{s} {x}' for s, x in struck) if struck else '') + '.']
        if miss:
            viol.append(f'AC без инварианта: {len(miss)}')
    L += ['', '## Реестр тестов', '']
    if not starts:
        L.append('Нет записи `start`: число и состав тестов при старте не зафиксированы.')
    else:
        reg = starts[-1].get('registry', [])
        L.append(f'Тестов при старте: {len(reg)}; коммит тестов: {starts[-1].get("tests", "—")}; '
                 f'сборка: {starts[-1].get("build", "—")}; прогонов с записью start: {len(starts)}.')
        whys = collections.Counter(x.get('why') for x in starts[-1].get('changes', []) if x.get('why'))
        for w, c in whys.items():
            if c >= 3:
                viol.append(f'шаблонное why «{w}» — {c} раз: причина изменения пишется по каждому тесту')
        for s in starts:
            tv = str(s.get('tests', ''))
            if s.get('dry'):  # сухой прогон до коммита — не нарушение (infra-30)
                tv = re.sub(r'\+wt$', '', tv)
            if not re.fullmatch(r'[0-9a-f]{7,40}', tv):
                viol.append(f'прогон {s.get("run")}: тесты не закоммичены до прогона (`tests` = {tv})')
        bad = [t['title'] for t in reg if t.get('id') not in inv]
        if bad:
            L.append(f'Тесты без объявленного инварианта: {len(bad)} — ' + '; '.join(bad))
            viol.append(f'тесты без инварианта: {len(bad)}')
    if a.tests and a.forbid:
        names = [x.strip() for x in a.forbid.split(',') if x.strip()]
        found = collections.Counter()
        for rel, text, _ in a._sources:
            for line in text.splitlines():
                for nm in names:
                    if re.search(r'[\'"`]' + re.escape(nm) + r'[\'"`]', line):
                        found[(os.path.basename(rel), nm)] += 1
        L += ['', '## Чужие объекты стенда в тестах', '']
        if found:
            L += ['| Файл | Объект | Строк |', '|---|---|---|'] + [f'| {f} | {nm} | {c} |' for (f, nm), c in sorted(found.items())]
            viol.append(f'тесты обращаются к чужим объектам стенда: {", ".join(sorted({nm for _, nm in found}))}')
        else:
            L.append('Не найдено.')
    if a.tests:
        refs, hits = scan_tests(a._sources)
        stale, uncovered = sorted(refs - set(inv)), sorted(set(inv) - refs)
        L += ['', '## Тесты: ID и запрещённые приёмы', '',
              f'Код тестов: {src_from}. Проверка приёмов — сигналка по шаблонам, а не гарантия: '
              'обходы ловит аудит (известные — в профиле системы).', '',
              f'ID в тестах, которых нет в файле инвариантов: {len(stale)}' +
              (' — ' + ', '.join(stale) if stale else '') + '.',
              f'Инварианты без теста: {len(uncovered)}' + (' — ' + ', '.join(uncovered) if uncovered else '') + '.']
        if hits:
            multi = len({x for _, _, x in hits}) > 1 or any(x != 'рабочая копия' for _, _, x in hits)
            L += ['', '| Файл | Приём | Строк |' + (' Код |' if multi else ''), '|---|---|---|' + ('---|' if multi else '')]
            L += [f'| {f} | {w} | {c} |' + (f' {x} |' if multi else '') for (f, w, x), c in sorted(hits.items())]
            viol.append(f'запрещённые приёмы в тестах: {sum(hits.values())} строк')
        else:
            L.append('Запрещённых приёмов не найдено.')
    if a.baseline:
        compare_baseline(a, rows, starts, inv, L, viol)
    gaps = collections.Counter(f for r in rows for f in FORMAT_FIELDS if f not in r)
    if gaps:
        L += ['', '## Формат журнала', '', 'Нет полей (записей без поля): ' +
              ', '.join(f'`{f}` — {c}' for f, c in gaps.items()) + '.']
    sv, sbad, serrs = check_schema(rows, starts)
    L += ['', '## Схема журнала', '']
    if sv is None:
        L.append('Схема `run-schema.json` недоступна или повреждена — журнал со схемой не сверен.')
        viol.append('схема `run-schema.json` недоступна или повреждена — журнал не сверен с контрактом (B5)')
    else:
        L.append(f'Схема `run-schema.json` v{sv}. Записей не по схеме: {sbad} из {len(rows) + len(starts)}.')
        if serrs:
            L += ['', '| Поле | Нарушение | Записей |', '|---|---|---|']
            L += [f'| `{p}` | {w} | {c} |' for (p, w), c in sorted(serrs.items(), key=lambda x: (-x[1], x[0]))]
            viol.append(f'журнал не по схеме `run-schema.json`: {sbad} записей — раздел «Схема журнала»')
    L += ['', '## Нарушения порядка', '']
    L += [f'- {x}' for x in viol] or ['Нет.']
    out = '\n'.join(L).rstrip('\n')
    if a.out:
        with open(a.out, 'w', encoding='utf-8') as f:
            f.write(out + '\n')
    print(out)
    return 0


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

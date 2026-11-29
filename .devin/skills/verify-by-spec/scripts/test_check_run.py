#!/usr/bin/env python3
"""Тесты check-run.py: каждое правило скилла verify-by-spec — отдельный случай.

    python test_check_run.py

Правила скрипта меняет не тот, чей прогон он оценивает; правка правила — вместе с тестом здесь.
"""
import contextlib, importlib.util, io, json, os, subprocess, sys, tempfile, unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
_spec = importlib.util.spec_from_file_location('check_run', os.path.join(HERE, 'check-run.py'))
cr = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(cr)

INV = """# Инварианты
Писатели: ВХОД=исход, ЖУРНАЛ=журнал, API=хранилище, UI=хранилище
Ревью инвариантов: Agent B, 2026-10-20

## X-1. Пример

**AC1** «Член группы вне сети получает отказ».

- **X-1-AC1-I1.** Член группы вне сети получает отказ.
  Вид: поведение
  Условий: 2
  Источники: ВХОД, ЖУРНАЛ, API
  Опровергает: член группы вне сети прошёл.

**AC2** «Занятый приоритет не сохраняется».

- **X-1-AC2-I1.** Занятый приоритет не сохраняется.
  Вид: состояние
  Ввод: API
  Источники: API, UI
  Опровергает: сохранилась вторая.

**AC3** «В каталоге есть фактор ip».

- **X-1-AC3-I1.** В каталоге есть фактор ip.
  Вид: статика
  Источники: API
  Опровергает: нет.

**AC4** — `Расширенный режим`: вне MVP.

**AC5** «Порядок уровней».

- **X-1-AC5-I1.** Порядок уровней и приоритетов.
  Вид: взаимодействие
  Факторы: уровень=3, приоритет=2, вход=2
  Источники: ВХОД, ЖУРНАЛ
  Опровергает: применилась не та.

**AC6** «Подпись есть».

- **X-1-AC6-I1.** Подпись видна.
  Вид: статика
  Источники: UI
  Опровергает: нет подписи.
- **X-1-AC6-I2.** Неясно, что значит «подпись».
  Вид: статика
  Источники: UI
  Вопрос: какая подпись — у таблицы или у строки?
  Опровергает: —
"""

SPEC = """# Спецификация

## X-1. Пример

**Acceptance Criteria**

1.  Член группы вне сети получает отказ.
2.  Занятый приоритет не сохраняется.
3.  В каталоге есть фактор ip.
4.  Расширенный режим.
5.  Порядок уровней.
6.  Подпись есть.
7.  Новый критерий без инварианта.
8.  ~~Зачёркнутый критерий целиком~~

**Сценарии**
"""


def rec(id_, case, verdict, obs, run='r1', tests='t1', actual='a', **kw):
    d = {'run': run, 'tests': tests, 'id': id_, 'case': case, 'expected': 'e', 'actual': actual,
         'obs': obs, 'verdict': verdict, 'attempts': 1}
    d.update(kw)
    return d


BEH_OK = ['ВХОД: deny', 'ЖУРНАЛ: chain=1', 'API: p1']


def start(run, order, registry, changes=()):
    return {'type': 'start', 'run': run, 'tests': 't1', 'build': 'b', 'order': order,
            'registry': registry, 'changes': list(changes)}


class CheckRunTest(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp()
        self.inv = self.w('inv.md', INV)
        self.spec = self.w('spec.md', SPEC)

    def w(self, name, text):
        p = os.path.join(self.d, name)
        with open(p, 'w', encoding='utf-8') as f:
            f.write(text)
        return p

    def journal(self, name, rows):
        return self.w(name, '\n'.join(json.dumps(r, ensure_ascii=False) for r in rows) + '\n')

    def run_cr(self, journal, *extra):
        buf = io.StringIO()
        with contextlib.redirect_stdout(buf):
            cr.main([self.inv, journal, *extra])
        return buf.getvalue()

    def judge(self, iid, rows, orders=None):
        inv, head = cr.parse_invariants(self.inv)
        for r in rows:
            r['_run'] = str(r['run'])
        return cr.judge(iid, inv.get(iid), rows, head, orders or {})

    def behaviour(self, runs=('r1', 'r2')):
        rows = []
        for r in runs:
            rows += [rec('X-1-AC1-I1', 'прямой', 'confirmed', BEH_OK, run=r, canary='ok'),
                     rec('X-1-AC1-I1', 'обратный', 'confirmed', BEH_OK, run=r, canary='ok'),
                     rec('X-1-AC1-I1', 'обратный', 'confirmed', BEH_OK, run=r, canary='ok'),
                     rec('X-1-AC1-I1', 'контроль', 'confirmed', BEH_OK, run=r)]
        return rows

    # --- поведение
    def test_behaviour_proven(self):
        s, rs, _ = self.judge('X-1-AC1-I1', self.behaviour(), {'r1': '[1]', 'r2': '[2]'})
        self.assertEqual(s, 'доказано: подтверждено', rs)

    def test_control_not_done_is_not_failed(self):
        """Контроль not-checked (поломку не сделали) — «не выполнен», а не «не сработал» (track-b-01)."""
        rows = self.behaviour()
        for r in rows:
            if r['case'] == 'контроль':
                r['verdict'], r['reason'] = 'not-checked', 'нужна пересборка образа'
        s, rs, _ = self.judge('X-1-AC1-I1', rows, {'r1': '[1]', 'r2': '[2]'})
        self.assertEqual(s, 'не доказано')
        self.assertTrue(any(r.startswith('контроль не выполнен: нужна пересборка') for r in rs), rs)
        self.assertFalse(any('не сработал' in r for r in rs), rs)

    def test_behaviour_one_run(self):
        s, rs, _ = self.judge('X-1-AC1-I1', self.behaviour(('r1',)))
        self.assertEqual(s, 'не доказано')
        self.assertTrue(any('один прогон' in x for x in rs))

    def test_behaviour_same_order(self):
        s, rs, _ = self.judge('X-1-AC1-I1', self.behaviour(), {'r1': '[1]', 'r2': '[1]'})
        self.assertTrue(any('одном порядке' in x for x in rs))

    def test_behaviour_formula(self):
        rows = [rec('X-1-AC1-I1', 'прямой', 'confirmed', BEH_OK, run=r) for r in ('r1', 'r2')]
        rows += [rec('X-1-AC1-I1', 'контроль', 'confirmed', BEH_OK, run=r) for r in ('r1', 'r2')]
        s, rs, _ = self.judge('X-1-AC1-I1', rows, {'r1': '[1]', 'r2': '[2]'})
        self.assertTrue(any('по формуле (n + 1) 3' in x for x in rs), rs)

    def test_behaviour_without_journal_writer(self):
        rows = self.behaviour()
        for r in rows:
            r['obs'] = ['ВХОД: deny', 'API: p1']
        s, rs, _ = self.judge('X-1-AC1-I1', rows, {'r1': '[1]', 'r2': '[2]'})
        self.assertTrue(any('исход + журнал' in x for x in rs))

    def test_control_failed(self):
        rows = self.behaviour()
        rows[3]['verdict'] = 'refuted'
        s, rs, _ = self.judge('X-1-AC1-I1', rows, {'r1': '[1]', 'r2': '[2]'})
        self.assertEqual(s, 'не доказано')
        self.assertTrue(any('контроль не сработал' in x for x in rs))

    def test_unstable(self):
        rows = [rec('X-1-AC1-I1', 'прямой', 'confirmed', BEH_OK, run='r1'),
                rec('X-1-AC1-I1', 'прямой', 'refuted', BEH_OK, run='r2')]
        s, _, _ = self.judge('X-1-AC1-I1', rows)
        self.assertEqual(s, 'нестабильно')

    def test_refuted_behaviour_needs_no_formula(self):
        rows = [rec('X-1-AC1-I1', 'прямой', 'refuted', BEH_OK, canary='ok')]
        s, rs, _ = self.judge('X-1-AC1-I1', rows)
        self.assertEqual(s, 'доказано: опровергнуто', rs)

    def test_refuted_case_is_refutation_not_unstable(self):
        rows = [rec('X-1-AC2-I1', 'прямой', 'confirmed', ['API: 201', 'UI: ok'], run=r) for r in ('r1', 'r2')]
        rows += [rec('X-1-AC2-I1', 'обратный', 'refuted', ['API: 201', 'UI: ok'], run=r) for r in ('r1', 'r2')]
        s, _, _ = self.judge('X-1-AC2-I1', rows)
        self.assertEqual(s, 'доказано: опровергнуто')

    def test_unstable_by_case_across_runs(self):
        rows = [rec('X-1-AC2-I1', 'прямой', 'confirmed', ['API: 201', 'UI: ok'], run=r) for r in ('r1', 'r2')]
        rows += [rec('X-1-AC2-I1', 'обратный', 'confirmed', ['API: 409', 'UI: ok'], run='r1'),
                 rec('X-1-AC2-I1', 'обратный', 'refuted', ['API: 201', 'UI: ok'], run='r2')]
        s, _, _ = self.judge('X-1-AC2-I1', rows)
        self.assertEqual(s, 'нестабильно')

    def test_behaviour_without_canary(self):
        rows = self.behaviour()
        for r in rows:
            r.pop('canary', None)
        s, rs, _ = self.judge('X-1-AC1-I1', rows, {'r1': '[1]', 'r2': '[2]'})
        self.assertTrue(any('канарейки' in x for x in rs), rs)

    def test_template_why(self):
        reg = [{'title': f'X-1-AC3-I1 t{i}', 'id': 'X-1-AC3-I1', 'hash': f'h{i}'} for i in range(3)]
        j = self.journal('j.jsonl', [start('r1', [1], reg, [{'title': x['title'], 'why': 'правка'} for x in reg]),
                                     rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'], run='r1')])
        self.assertIn('шаблонное why «правка» — 3 раз', self.run_cr(j))

    def test_baseline_masks_run_ids(self):
        b = self.journal('b.jsonl', [start('rA1', [1], []), rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'],
                                     run='rA1', actual='name=e2e-rA1-x id=e4f07477-15be-46c8-bf07-6179e9454828')])
        c = self.journal('c.jsonl', [start('rB2', [2], []), rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'],
                                     run='rB2', actual='name=e2e-rB2-x id=c8bb44d9-bccf-456e-9c6c-a2465f5a3865')])
        self.assertIn('Инвариантов с другим итогом или `actual`: 0.', self.run_cr(c, '--baseline', b))

    def test_forbidden_objects_and_uncommitted_tests(self):
        tdir = os.path.join(self.d, 'tests2'); os.makedirs(tdir)
        self.w('tests2/c.js', "const a = await findUserId(api, 'admin');\nconst lk = apps.find(x => x.name === 'lk-client');\n"
                              "const e = 'e2e-admin';\n")
        j = self.journal('j.jsonl', [dict(start('r1', [1], []), tests='abc1234+wt'),
                                     rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'], run='r1')])
        out = self.run_cr(j, '--tests', tdir, '--forbid', 'admin,lk-client')
        self.assertIn('| c.js | admin | 1 |', out)
        self.assertIn('| c.js | lk-client | 1 |', out)
        self.assertIn('тесты не закоммичены до прогона', out)

    # --- взаимодействие
    def test_interaction_pairwise(self):
        rows = [rec('X-1-AC5-I1', 'прямой', 'confirmed', ['ВХОД: p', 'ЖУРНАЛ: c'], run=r) for r in ('r1', 'r2')]
        rows += [rec('X-1-AC5-I1', 'контроль', 'confirmed', ['ВХОД: p', 'ЖУРНАЛ: c'], run=r) for r in ('r1', 'r2')]
        s, rs, _ = self.judge('X-1-AC5-I1', rows, {'r1': '[1]', 'r2': '[2]'})
        self.assertTrue(any('(попарно) 6' in x for x in rs), rs)

    # --- состояние
    def test_state_read_by_input_window(self):
        rows = [rec('X-1-AC2-I1', 'прямой', 'confirmed', ['API: 201']),
                rec('X-1-AC2-I1', 'обратный', 'confirmed', ['API: 409'])]
        s, rs, _ = self.judge('X-1-AC2-I1', rows)
        self.assertEqual(s, 'не доказано')
        self.assertTrue(any('UI' in x for x in rs))

    def test_state_proven(self):
        rows = [rec('X-1-AC2-I1', 'прямой', 'confirmed', ['API: 201', 'UI: строка']),
                rec('X-1-AC2-I1', 'обратный', 'confirmed', ['API: 409', 'UI: ошибка'])]
        s, rs, _ = self.judge('X-1-AC2-I1', rows)
        self.assertEqual(s, 'доказано: подтверждено', rs)

    # --- статика и вопрос
    def test_static_proven(self):
        s, rs, _ = self.judge('X-1-AC3-I1', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: [ip]'])])
        self.assertEqual(s, 'доказано: подтверждено', rs)

    def test_refutation_by_ui_absence(self):
        s, rs, _ = self.judge('X-1-AC6-I1', [rec('X-1-AC6-I1', 'статика', 'refuted', ['UI: подписи нет'])])
        self.assertEqual(s, 'не доказано')
        self.assertTrue(any('отсутствию в UI' in x for x in rs))

    def test_question_in_invariant(self):
        s, _, _ = self.judge('X-1-AC6-I2', [rec('X-1-AC6-I2', 'статика', 'confirmed', ['UI: x'])])
        self.assertEqual(s, 'вопрос к спецификации')

    def test_question_does_not_hide_refutation(self):
        s, _, ns = self.judge('X-1-AC6-I2', [rec('X-1-AC6-I2', 'статика', 'refuted', ['UI: x', 'API: нет'])])
        self.assertEqual(s, 'доказано: опровергнуто')
        self.assertTrue(any('не отменяет' in x for x in ns))

    def test_question_in_journal(self):
        s, _, _ = self.judge('X-1-AC3-I1', [rec('X-1-AC3-I1', 'статика', 'question', ['API: ?'], reason='AC неясен')])
        self.assertEqual(s, 'вопрос к спецификации')

    def test_undeclared_invariant(self):
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC9-I1', 'статика', 'confirmed', ['API: x'])]))
        self.assertIn('объявлен не до прогона', out)

    # --- спецификация, реестр, тесты, прошлый прогон
    def test_spec_coverage(self):
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])]),
                          '--spec', self.spec)
        self.assertIn('AC без инварианта: 1 — X-1 AC7', out)
        self.assertIn('Инварианты к зачёркнутым AC: 0', out)

    def test_story_level_out_and_by_ref(self):
        self.w('inv.md', INV + '\n## X-2. Расширенное\n\nВся история — `Расширенный режим`: AC1–AC2\nвне MVP.\n'
                                '\n## X-1. Ещё\n\n**AC7** «Новый критерий» —\nпокрывается X-1-AC3-I1.\n')
        self.w('spec.md', SPEC + '\n## X-2. Расширенное\n\n**Acceptance Criteria**\n\n1.  Первый.\n2.  Второй.\n')
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])]),
                          '--spec', self.spec)
        self.assertIn('AC без инварианта: 0.', out)
        self.assertIn('Покрыты ссылкой на другой инвариант — ревьюер проверяет ссылку: 1 — X-1 AC7', out)

    def test_missing_review_header(self):
        self.w('inv.md', INV.replace('Ревью инвариантов: Agent B, 2026-10-20\n', ''))
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])]))
        self.assertIn('нет строки «Ревью инвариантов:»', out)

    def test_forbidden_patterns(self):
        tdir = os.path.join(self.d, 'tests')
        os.makedirs(tdir)
        self.w('tests/a.spec.js', "await page.goto(u, { waitUntil: 'load' });\n"
                                  "await page.waitForTimeout(1500);\nawait loginUntil(x);\n"
                                  "test('X-1-AC3-I1 каталог', ...);\n")
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])]),
                          '--tests', tdir)
        self.assertIn('| a.spec.js | фиксированная пауза | 1 |', out)
        self.assertIn('| a.spec.js | повтор до результата | 1 |', out)

    def test_registry_and_baseline(self):
        reg1 = [{'title': 'X-1-AC1-I1 отказ', 'id': 'X-1-AC1-I1', 'hash': 'h1'},
                {'title': 'X-1-AC3-I1 каталог', 'id': 'X-1-AC3-I1', 'hash': 'h3'}]
        reg2 = [{'title': 'X-1-AC1-I1 отказ', 'id': 'X-1-AC1-I1', 'hash': 'h1'},
                {'title': 'X-1-AC3-I1 каталог', 'id': 'X-1-AC3-I1', 'hash': 'h3b'},
                {'title': 'X-9-AC1-I1 новый', 'id': 'X-9-AC1-I1', 'hash': 'h9'}]
        base = self.journal('b.jsonl', [start('r1', [1], reg1),
                                         rec('X-1-AC1-I1', 'прямой', 'confirmed', BEH_OK, run='r1', actual='deny')])
        cur = self.journal('c.jsonl', [start('r2', [2], reg2, [{'title': 'X-1-AC3-I1 каталог', 'why': 'селектор'}]),
                                       rec('X-1-AC1-I1', 'прямой', 'refuted', BEH_OK, run='r2', actual='pass')])
        out = self.run_cr(cur, '--baseline', base)
        self.assertIn('| X-1-AC3-I1 каталог | изменён — прочитать тест | селектор |', out)
        self.assertIn('| X-9-AC1-I1 новый | добавлен — нет инварианта | **нет why — нарушение** |', out)
        self.assertIn('тест тот же — изменилась система: находка', out)
        self.assertIn('Тесты без объявленного инварианта: 1', out)

    def test_posthoc(self):
        self.w('inv.md', INV + '\n## Дополнение после прогона\n\n- **X-1-AC3-I2** (к AC3): ещё.\n'
                                '  Вид: статика\n  Источники: API\n')
        s, rs, _ = self.judge('X-1-AC3-I2', [rec('X-1-AC3-I2', 'статика', 'confirmed', ['API: x'])])
        self.assertEqual(s, 'не доказано')
        self.assertTrue(any('после прогона' in x for x in rs))

    def test_not_checked_case_is_not_proven(self):
        rows = [rec('X-1-AC2-I1', 'прямой', 'confirmed', ['API: 201', 'UI: ok'], run=r) for r in ('r1', 'r2')]
        rows += [rec('X-1-AC2-I1', 'обратный', 'confirmed', ['API: 409', 'UI: ok'], run='r1'),
                 rec('X-1-AC2-I1', 'обратный', 'not-checked', ['API: лицензия'], run='r2')]
        s, rs, _ = self.judge('X-1-AC2-I1', rows)
        self.assertEqual(s, 'не доказано')
        self.assertTrue(any('часть случаев не проверена' in x for x in rs), rs)

    def test_run_without_result_is_dropped(self):
        rows = [rec('X-1-AC2-I1', c, 'confirmed', ['API: 409', 'UI: ok'], run='r1') for c in ('прямой', 'обратный')]
        rows += [rec('X-1-AC2-I1', 'прогон', 'not-checked', ['API: 401'], run='r2')]
        s, rs, ns = self.judge('X-1-AC2-I1', rows)
        self.assertEqual(s, 'доказано: подтверждено', rs)
        self.assertTrue(any('прогон без итога не учтён: r2' in x for x in ns), ns)

    def test_dropped_run_does_not_replace_second_order(self):
        rows = [r for r in self.behaviour(('r1',))]
        rows += [rec('X-1-AC1-I1', 'прогон', 'not-checked', ['ВХОД: 401'], run='r2')]
        s, rs, _ = self.judge('X-1-AC1-I1', rows, {'r1': '[1]', 'r2': '[2]'})
        self.assertEqual(s, 'не доказано')
        self.assertTrue(any('один прогон' in x for x in rs), rs)

    def test_conditions_with_comment(self):
        self.w('inv.md', INV.replace('  Условий: 2\n', '  Условий: 2 — член группы, вне сети\n'))
        inv, _ = cr.parse_invariants(self.inv)
        self.assertEqual(inv['X-1-AC1-I1']['n'], 2)

    def test_refuted_in_one_run_only(self):
        rows = [rec('X-1-AC2-I1', 'прямой', 'confirmed', ['API: 201', 'UI: ok'], run=r) for r in ('r1', 'r2')]
        rows += [rec('X-1-AC2-I1', 'обратный', 'refuted', ['API: 201', 'UI: ok'], run='r1'),
                 rec('X-1-AC2-I1', 'обратный', 'not-checked', ['API: 401'], run='r2')]
        s, rs, _ = self.judge('X-1-AC2-I1', rows)
        self.assertEqual(s, 'не доказано')
        self.assertTrue(any('не во всех прогонах' in x for x in rs), rs)

    def test_baseline_test_writing_several_ids(self):
        tdir = os.path.join(self.d, 'tests')
        os.makedirs(tdir)
        self.w('tests/a.js', "{ title: 'X-1-AC3-I1 каталог', run: async () => { chk('X-1-AC3-I1'); chk('X-1-AC2-I1'); } },\n"
                             "{ title: 'X-1-AC6-I1 подпись', run: async () => { chk('X-1-AC6-I1'); } },\n")
        reg1 = [{'title': 'X-1-AC3-I1 каталог', 'id': 'X-1-AC3-I1', 'hash': 'h3'},
                {'title': 'X-1-AC6-I1 подпись', 'id': 'X-1-AC6-I1', 'hash': 'h6'}]
        reg2 = [{'title': 'X-1-AC3-I1 каталог', 'id': 'X-1-AC3-I1', 'hash': 'h3b'},
                {'title': 'X-1-AC6-I1 подпись', 'id': 'X-1-AC6-I1', 'hash': 'h6'}]
        base = self.journal('b.jsonl', [start('r1', [1], reg1),
                                         rec('X-1-AC2-I1', 'прямой', 'refuted', ['API: x'], run='r1', actual='old'),
                                         rec('X-1-AC1-I1', 'прямой', 'refuted', BEH_OK, run='r1', actual='old')])
        cur = self.journal('c.jsonl', [start('r2', [2], reg2, [{'title': 'X-1-AC3-I1 каталог', 'why': 'опрос'}]),
                                       rec('X-1-AC2-I1', 'прямой', 'confirmed', ['API: x'], run='r2', actual='new'),
                                       rec('X-1-AC1-I1', 'прямой', 'confirmed', BEH_OK, run='r2', actual='new')])
        out = self.run_cr(cur, '--baseline', base, '--tests', tdir)
        self.assertIn('| X-1-AC2-I1 | refuted old | confirmed new | тест менялся — прочитать тест, выяснить почему |', out)
        self.assertIn('| X-1-AC1-I1 | refuted old | confirmed new | тест по реестру не определён — прочитать тест |', out)

    def test_base_level_needs_no_canary_formula_or_second_run(self):
        rows = [rec('X-1-AC1-I1', 'прямой', 'confirmed', BEH_OK, run='r1'),
                rec('X-1-AC1-I1', 'обратный', 'confirmed', BEH_OK, run='r1')]
        inv, head = cr.parse_invariants(self.inv)
        for r in rows:
            r['_run'] = r['run']
        s, rs, _ = cr.judge('X-1-AC1-I1', inv['X-1-AC1-I1'], rows, head, {}, 'base')
        self.assertEqual(s, 'доказано: подтверждено', rs)
        s, rs, _ = cr.judge('X-1-AC1-I1', inv['X-1-AC1-I1'], rows, head, {})
        self.assertEqual(s, 'не доказано')

    def test_base_level_keeps_sources(self):
        rows = [rec('X-1-AC1-I1', 'прямой', 'confirmed', ['ВХОД: deny', 'API: p1'], run='r1')]
        inv, head = cr.parse_invariants(self.inv)
        rows[0]['_run'] = 'r1'
        s, rs, _ = cr.judge('X-1-AC1-I1', inv['X-1-AC1-I1'], rows, head, {}, 'base')
        self.assertEqual(s, 'не доказано')

    def test_base_level_in_output(self):
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])]),
                          '--level', 'base')
        self.assertIn('Уровень проверки: базовый.', out)
        self.assertNotIn('нет строки «Ревью инвариантов:»', out)

    def test_empty_spec_is_violation(self):
        empty = self.w('empty.md', '# Не спецификация\n\nТекст без историй.\n')
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])]),
                          '--spec', empty)
        self.assertIn('спецификация не разобрана: 0 AC', out)

    def test_timer_pause_only_in_poll_helper(self):
        tdir = os.path.join(self.d, 'tests')
        os.makedirs(tdir)
        self.w('tests/cases.js', "await new Promise(r => setTimeout(r, 2000));\n")
        self.w('tests/poll.js', "await new Promise(r => setTimeout(r, 500)); attempts++;\n")
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])]),
                          '--tests', tdir)
        self.assertIn('| cases.js | пауза по таймеру — опрос только через помощник poll.* | 1 |', out)
        self.assertNotIn('| poll.js |', out)

    # --- итерация 1 (infra-22)
    def test_verifier_version_in_output(self):
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])]))
        self.assertRegex(out, r'Проверяющий: check-run\.py [0-9a-f]{12}, скилл v\d+')

    def test_stale_verifier_says_so(self):
        """Самопроверка (infra-24): копия check-run.py на старом коммите видит, что в origin/main новее."""
        env = {k: v for k, v in os.environ.items() if not k.startswith('GIT_')}
        repo = os.path.join(self.d, 'r')
        os.makedirs(os.path.join(repo, 'scripts'))
        git = lambda *a: subprocess.run(['git', '-C', repo, *a], env=env, check=True,
                                        capture_output=True).stdout.decode().strip()
        src = open(os.path.join(HERE, 'check-run.py'), encoding='utf-8').read()
        tool = os.path.join(repo, 'scripts', 'check-run.py')
        with open(tool, 'w', encoding='utf-8') as f:
            f.write(src)
        git('init', '-q')
        git('add', '-A')
        git('-c', 'user.name=t', '-c', 'user.email=t@t', 'commit', '-qm', 'v1')
        v1 = git('rev-parse', 'HEAD')
        with open(tool, 'a', encoding='utf-8') as f:
            f.write('\n# v2\n')
        git('-c', 'user.name=t', '-c', 'user.email=t@t', 'commit', '-qam', 'v2')
        git('update-ref', 'refs/remotes/origin/main', 'HEAD')
        j = self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])])
        def run():
            r = subprocess.run([sys.executable, tool, self.inv, j], env=env, capture_output=True)
            out = r.stdout.decode('utf-8', 'replace')
            self.assertEqual(r.returncode, 0, r.stderr.decode('utf-8', 'replace')[-500:])
            self.assertIn('# Проверка журнала', out)   # пустой вывод — падение, не «не устарел»
            return out
        self.assertNotIn('устарел', run())
        git('checkout', '-q', '--detach', v1)
        out = run()
        self.assertIn('**Проверяющий устарел: в origin/main новее', out)
        self.assertIn('- проверяющий устарел: в origin/main новее', out)

    def test_windows_pipe_cp1251(self):
        """Вывод в канал с кодировкой cp1251 (Windows) — не падает, отчёт в UTF-8 (ревью Agent B, 27.10)."""
        env = dict(os.environ, PYTHONIOENCODING='cp1251')
        j = self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])])
        r = subprocess.run([sys.executable, os.path.join(HERE, 'check-run.py'), self.inv, j], env=env,
                           capture_output=True)
        self.assertEqual(r.returncode, 0, r.stderr.decode('utf-8', 'replace')[-500:])
        out = r.stdout.decode('utf-8')
        self.assertIn('→', out)

    def test_track_b_style_spec_and_inline_ref(self):
        """Спецификация «## US-LIC-01. …» и ссылка «**AC2** покрывается …» внутри пункта (track-b-01, 27.10)."""
        self.w('inv.md', "# Инв\nПисатели: CLI=исход, ЛОГ=журнал, БД=хранилище\nРевью инвариантов: Agent B, 27.10\n\n"
               "## US-LIC-05 / US-LIC-09 — аудит\n\n- **LIC-05-AC1-I1.** События в журнале.\n"
               "  **AC2** покрывается LIC-05-AC1-I1.\n  Вид: статика\n  Источники: ЛОГ\n  Опровергает: нет.\n")
        self.w('spec.md', "# Реестр\n\n## US-LIC-05. Журнал\n\n**Acceptance Criteria**\n1. События пишутся.\n"
               "2. События сохраняются.\n3. Новый критерий.\n\n**Сценарии**\n")
        out = self.run_cr(self.journal('j.jsonl', [rec('LIC-05-AC1-I1', 'статика', 'confirmed', ['ЛОГ: x'])]),
                          '--spec', self.spec)
        self.assertIn('AC в спецификации: 3 в 1 историях', out)
        self.assertIn('Покрыты ссылкой на другой инвариант — ревьюер проверяет ссылку: 1 — LIC-05 AC2', out)
        self.assertIn('AC без инварианта: 1 — LIC-05 AC3', out)

    def test_out_of_scope_paragraph(self):
        """«AC1–AC3 — вне проверки: …» под историей — AC выведены из прогона (track-b-01, решение 27.10)."""
        self.w('inv.md', "# Инв\nПисатели: CLI=исход, ЛОГ=журнал, БД=хранилище\nРевью инвариантов: Agent B, 27.10\n\n"
               "## US-LIC-05. Журнал\n\n- **LIC-05-AC1-I1.** События в журнале.\n  Вид: статика\n  Источники: ЛОГ\n"
               "  Опровергает: нет.\n\n## US-LIC-16. ovp\n\nAC1–AC3 — вне проверки на этой сборке: `ovp` не реализован.\n")
        self.w('spec.md', "# Реестр\n\n## US-LIC-05. Журнал\n\n**Acceptance Criteria**\n1. События пишутся.\n\n"
               "## US-LIC-16. ovp\n\n**Acceptance Criteria**\n1. Первый.\n2. Второй.\n3. Третий.\n")
        out = self.run_cr(self.journal('j.jsonl', [rec('LIC-05-AC1-I1', 'статика', 'confirmed', ['ЛОГ: x'])]),
                          '--spec', self.spec)
        self.assertIn('вне проверки по файлу инвариантов — 3.', out)
        self.assertIn('AC без инварианта: 0.', out)

    def test_mixed_paragraph_refs_and_out(self):
        """«AC1 покрывается цепочкой …; AC6, AC7 покрываются <номер>; AC8 — вне проверки» — каждое
        утверждение отдельно: ссылка — по ссылке, без номера — не покрыто (track-b-01, 27.10)."""
        self.w('inv.md', "# Инв\nПисатели: CLI=исход, ЛОГ=журнал, БД=хранилище\nРевью инвариантов: Agent B, 27.10\n\n"
               "## US-LIC-03. Лимиты\n\nAC1 покрывается цепочкой LIC-03-AC2/AC3 (пороги); AC6, AC7 покрываются\n"
               "LIC-03-AC5-I1 (тот же факт); AC8 — вне проверки (сессии PROJ).\n\n"
               "- **LIC-03-AC5-I1.** Выключен.\n  Вид: статика\n  Источники: ЛОГ\n  Опровергает: нет.\n")
        self.w('spec.md', "# Реестр\n\n## US-LIC-03. Лимиты\n\n**Acceptance Criteria**\n" +
               "".join(f"{i}. Критерий {i}.\n" for i in (1, 5, 6, 7, 8)))
        out = self.run_cr(self.journal('j.jsonl', [rec('LIC-03-AC5-I1', 'статика', 'confirmed', ['ЛОГ: x'])]),
                          '--spec', self.spec)
        self.assertIn('вне проверки по файлу инвариантов — 1.', out)
        self.assertIn('Покрыты ссылкой на другой инвариант — ревьюер проверяет ссылку: 2 — LIC-03 AC6, LIC-03 AC7', out)
        self.assertIn('AC без инварианта: 1 — LIC-03 AC1.', out)

    def test_bold_first_mixed_paragraph(self):
        """«**AC1** покрывается …; **AC7** покрывается …; AC8 — вне проверки» — утверждения после
        первого «**ACn**» не теряются, ссылка не становится «вне проверки» (track-b-01, круг 3)."""
        self.w('inv.md', "# Инв\nПисатели: CLI=исход, ЛОГ=журнал, БД=хранилище\nРевью инвариантов: Agent B, 27.10\n\n"
               "## US-LIC-03. Лимиты\n\n**AC1** покрывается LIC-03-AC5-I1 (x); AC6 — свой ниже; **AC7** покрывается\n"
               "LIC-03-AC5-I1 (y);\nAC8 — вне проверки: сессии PROJ.\n\n"
               "- **LIC-03-AC5-I1.** Выключен.\n  Вид: статика\n  Источники: ЛОГ\n  Опровергает: нет.\n"
               "- **LIC-03-AC6-I1.** Причина.\n  Вид: статика\n  Источники: ЛОГ\n  Опровергает: нет.\n")
        self.w('spec.md', "# Реестр\n\n## US-LIC-03. Лимиты\n\n**Acceptance Criteria**\n" +
               "".join(f"{i}. Критерий {i}.\n" for i in (1, 5, 6, 7, 8)))
        out = self.run_cr(self.journal('j.jsonl', [rec('LIC-03-AC5-I1', 'статика', 'confirmed', ['ЛОГ: x'])]),
                          '--spec', self.spec)
        self.assertIn('вне проверки по файлу инвариантов — 1.', out)
        self.assertIn('ревьюер проверяет ссылку: 2 — LIC-03 AC1, LIC-03 AC7', out)
        self.assertIn('AC без инварианта: 0.', out)

    def test_invariant_base_level_needs_reverse_case(self):
        """«Уровень: базовый» у инварианта: без контроля и второго прогона, но со встречным случаем
        (решение аналитика, track-b-01, 27.10)."""
        self.inv = self.w('inv.md', "# Инв\nПисатели: CLI=исход, ЛОГ=журнал\nРевью инвариантов: Agent B, 27.10\n\n"
                          "## US-LIC-10. Claims\n\n- **LIC-10-AC1-I1.** Неизвестный cty отклоняется.\n"
                          "  Вид: поведение\n  Ввод: CLI\n  Источники: CLI, ЛОГ\n"
                          "  Контроль: невозможен — список зашит в бинарь.\n"
                          "  Уровень: базовый — решение аналитика 27.10\n  Опровергает: принят.\n")
        ok = ['CLI: exit 1', 'ЛОГ: invalid cty']
        s, rs, notes = self.judge('LIC-10-AC1-I1', [rec('LIC-10-AC1-I1', 'прямой', 'confirmed', ok)])
        self.assertEqual(s, 'не доказано')
        self.assertTrue(any('встречного случая' in r for r in rs), rs)
        s, rs, notes = self.judge('LIC-10-AC1-I1', [rec('LIC-10-AC1-I1', 'прямой', 'confirmed', ok),
                                                    rec('LIC-10-AC1-I1', 'обратный', 'confirmed', ok)])
        self.assertEqual(s, 'доказано: подтверждено', rs)
        self.assertIn('уровень инварианта — базовый (решение аналитика)', notes)

    def test_verifier_hash_ignores_crlf(self):
        """Хеш проверяющего одинаков на LF- и CRLF-копии — ищется в истории git (track-a-13, 27.10)."""
        lf = b'line1\nline2\n'
        self.assertEqual(cr.blob_hash(lf), cr.blob_hash(lf.replace(b'\n', b'\r\n')))
        self.assertEqual(cr.blob_hash(b'x\n'), '587be6b4c3f9')   # git hash-object для «x\n»

    def test_skill_version_changed_after_run(self):
        st = start('r1', 'fwd', [])
        st['skill'] = '0'
        out = self.run_cr(self.journal('j.jsonl', [st, rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])]))
        self.assertIn('тесты писались по скиллу v0', out)
        self.assertIn('Версия скилла сменилась после прогона', out)

    def test_schema_ok(self):
        r = rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'], ref=[{'src': 'API'}], ts='2026-10-26T10:00:00Z')
        out = self.run_cr(self.journal('j.jsonl', [start('r1', 'fwd', [], [{'title': 't', 'why': 'w'}]), r]))
        self.assertIn('Записей не по схеме: 0 из 2', out)
        self.assertNotIn('журнал не по схеме', out)

    def test_schema_violations(self):
        r = rec('X-1-AC3-I1', 'статика', 'yes', [1], ts='вчера')
        del r['tests']
        out = self.run_cr(self.journal('j.jsonl', [r]))
        self.assertIn('| `tests` | нет поля | 1 |', out)
        self.assertIn('| `ref` | нет поля | 1 |', out)
        self.assertIn('| `verdict` | вне списка: yes | 1 |', out)
        self.assertIn('| `obs[]` | тип не string | 1 |', out)
        self.assertIn('| `ts` | не время ISO-8601 с поясом | 1 |', out)
        self.assertIn('журнал не по схеме `run-schema.json`: 1 записей', out)

    def test_ts_impossible_or_without_zone(self):
        """Ревью Agent B 26.10: невозможная дата и время без пояса проходили схему."""
        for bad in ('2026-99-99T99:99:99Z', '2026-10-26T10:00:00', '2026-02-30T10:00:00+03:00'):
            self.assertFalse(cr.valid_dt(bad), bad)
        for good in ('2026-10-21T13:15:28.618Z', '2026-10-26T10:00:00+03:00', '2026-10-26T10:00:00.1234567+0300'):
            self.assertTrue(cr.valid_dt(good), good)
        r = rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'], ref=[{'src': 'API'}], ts='2026-99-99T99:99:99Z')
        out = self.run_cr(self.journal('j.jsonl', [r]))
        self.assertIn('| `ts` | не время ISO-8601 с поясом | 1 |', out)

    def test_schema_missing_or_broken_is_violation(self):
        """Ревью Agent B 26.10: без схемы сверка B5 молча не делалась."""
        j = self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])])
        broken = self.w('broken.json', '{не json')
        for path in (os.path.join(self.d, 'нет.json'), broken):
            with mock.patch.object(cr, 'SCHEMA_FILE', path):
                out = self.run_cr(j)
            self.assertIn('- схема `run-schema.json` недоступна или повреждена', out)

    def test_crash_case_is_schema_valid_and_not_proven(self):
        """Случай упал исключением обвязки — `case: сбой`: по схеме, итог — не доказано (track-a-13, 26.10)."""
        rows = self.behaviour(runs=('r1', 'r2'))
        rows.append(rec('X-1-AC1-I1', 'сбой', 'not-checked', [], run='r2', reason='исключение', ref=[]))
        for r in rows:
            r.setdefault('ref', [])
        out = self.run_cr(self.journal('j.jsonl', rows))
        self.assertNotIn('вне списка: сбой', out)
        self.assertRegex(out, r'\| X-1-AC1-I1 \| поведение \| not-checked \| не доказано \| часть случаев не проверена')

    def test_pair_of_journals_in_one_call(self):
        """Пара прогонов передаётся двумя файлами — итог как по склеенному журналу (track-a-13, 26.10:
        журналы проверили по одному — 20 «не доказано: нужен второй прогон»)."""
        rows = self.behaviour(runs=('r1', 'r2'))
        r1 = [start('r1', 'fwd', [])] + [r for r in rows if r['run'] == 'r1']
        r2 = [start('r2', 'rev', [])] + [r for r in rows if r['run'] == 'r2']
        out_one = self.run_cr(self.journal('a.jsonl', r1))
        self.assertIn('один прогон — нужен второй', out_one)
        out_pair = self.run_cr(self.journal('a.jsonl', r1), self.journal('b.jsonl', r2))
        self.assertIn('# Проверка журнала: a.jsonl + b.jsonl', out_pair)
        self.assertIn('| доказано: подтверждено |', out_pair)
        self.assertNotIn('один прогон — нужен второй', out_pair)

    def test_forbidden_alias_is_caught(self):
        tdir = os.path.join(self.d, 'tests')
        os.makedirs(tdir)
        self.w('tests/a.spec.js', "const wait = page.waitForTimeout;\nawait wait(1500);\n")
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])]),
                          '--tests', tdir)
        self.assertIn('| a.spec.js | фиксированная пауза | 1 |', out)
        self.assertIn('сигналка по шаблонам, а не гарантия', out)

    def test_forbidden_scanned_in_run_commit_not_working_copy(self):
        """M3: запускался код коммита `tests`; правка рабочей копии после прогона проверку не обходит."""
        env = {k: v for k, v in os.environ.items() if not k.startswith('GIT_')}
        repo = os.path.join(self.d, 'repo')
        tdir = os.path.join(repo, 'e2e')
        os.makedirs(tdir)
        git = lambda *a: subprocess.run(['git', '-C', repo, *a], env=env, check=True,
                                        capture_output=True).stdout.decode().strip()
        git('init', '-q')
        with open(os.path.join(tdir, 'cases.js'), 'w', encoding='utf-8') as f:
            f.write("await loginUntil(x);\n")
        git('add', '-A')
        git('-c', 'user.name=t', '-c', 'user.email=t@t', 'commit', '-q', '-m', 'run')
        sha = git('rev-parse', '--short=8', 'HEAD')
        with open(os.path.join(tdir, 'cases.js'), 'w', encoding='utf-8') as f:
            f.write("await settle(x);\n")  # «переименовано после прогона»
        st = start('r1', 'fwd', [])
        st['tests'] = sha
        j = self.journal('j.jsonl', [st, rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'], tests=sha)])
        with mock.patch.dict(os.environ, env, clear=True):
            out = self.run_cr(j, '--tests', tdir)
        self.assertIn(f'код коммита `tests` из start: {sha}', out)
        self.assertIn(f'| cases.js | повтор до результата | 1 | {sha} |', out)
        # коммита нет в git — проверяется рабочая копия, с причиной
        st['tests'] = 'deadbeef'
        j = self.journal('j2.jsonl', [st, rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'], tests='deadbeef')])
        with mock.patch.dict(os.environ, env, clear=True):
            out = self.run_cr(j, '--tests', tdir)
        self.assertIn('рабочая копия — коммит deadbeef недоступен в git', out)

    # --- итерация 2 (infra-23): формат файла инвариантов
    def _one(self):
        return self.journal('j.jsonl', [rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])])

    def test_writers_bold_header_is_parsed(self):
        self.w('inv.md', INV.replace('Писатели: ВХОД', '**Писатели:** ВХОД'))
        out = self.run_cr(self._one())
        self.assertIn('Писатели — из шапки', out)
        self.assertNotIn('«Писатели:»', out)

    def test_writers_missing_is_violation(self):
        self.w('inv.md', INV.replace('Писатели: ВХОД=исход, ЖУРНАЛ=журнал, API=хранилище, UI=хранилище\n', ''))
        out = self.run_cr(self._one())
        self.assertIn('- нет строки «Писатели:» — окна системы не объявлены', out)
        self.assertIn('Писатели — по умолчанию (alpha) — строки «Писатели:» нет', out)

    def test_writers_prose_not_parsed_is_violation(self):
        self.w('inv.md', INV.replace('Писатели: ВХОД=исход, ЖУРНАЛ=журнал, API=хранилище, UI=хранилище',
                                     '**Писатели:** исход — вывод CLI; журнал — securitylog'))
        out = self.run_cr(self._one())
        self.assertIn('- строка «Писатели:» не разобрана', out)

    def test_unknown_writer_kind_is_violation(self):
        self.w('inv.md', INV.replace('UI=хранилище', 'UI=хранилище, CLI=вывод'))
        out = self.run_cr(self._one())
        self.assertIn('писатель вне «исход / журнал / хранилище»: CLI=вывод', out)

    def test_bad_id_in_file_and_journal(self):
        self.w('inv.md', INV + '\n- **X-1-AC1/2-I1.** На два AC.\n  Вид: статика\n  Источники: API\n')
        out = self.run_cr(self.journal('j.jsonl', [rec('X-1-AC1/2-I1', 'статика', 'confirmed', ['API: x'])]))
        self.assertIn('- ID не по формату `<история>-AC<n>-I<k>`: X-1-AC1/2-I1', out)
        self.assertIn('| X-1-AC1/2-I1 | — | confirmed | не доказано | ID не по формату', out)
        self.assertNotIn('X-1-AC1/2-I1 | — | confirmed | не доказано | инварианта нет в файле', out)

    def test_review_waived_by_analyst_is_visible_not_violation(self):
        self.w('inv.md', INV.replace('Ревью инвариантов: Agent B, 2026-10-20',
                                     '**Ревью инвариантов:** опущено — решение аналитика 23.10'))
        out = self.run_cr(self._one())
        self.assertIn('Ревью инвариантов опущено по решению аналитика: «опущено — решение аналитика 23.10»', out)
        self.assertNotIn('нет строки «Ревью инвариантов:»', out)
        self.assertNotIn('без решения аналитика', out)

    def test_review_pending_is_not_review(self):
        self.w('inv.md', INV.replace('Ревью инвариантов: Agent B, 2026-10-20', 'Ревью инвариантов: Agent B — ожидает'))
        out = self.run_cr(self._one())
        self.assertIn('нет строки «Ревью инвариантов:»', out)

    def test_review_waived_without_analyst_is_violation(self):
        self.w('inv.md', INV.replace('Ревью инвариантов: Agent B, 2026-10-20', 'Ревью инвариантов: опущено'))
        out = self.run_cr(self._one())
        self.assertIn('- ревью инвариантов «опущено» без решения аналитика', out)

    def test_manual_verdict_is_violation(self):
        self.w('inv.md', INV + '\n## Итог прогона\n\nX-1-AC3-I1 подтверждён вручную.\n')
        out = self.run_cr(self._one())
        self.assertIn('итог «подтверждён вручную»', out)


    # --- infra-30: уроки track-b-01
    LIC_INV = ("# Инв\nПисатели: CLI=исход, ЛОГ=журнал\nРевью инвариантов: Agent B, 28.10\n\n"
               "## US-LIC-10. Claims\n\n- **LIC-10-AC1-I1.** Неизвестный cty отклоняется.\n"
               "  Вид: поведение\n  Ввод: CLI\n  Источники: CLI, ЛОГ\n"
               "  Контроль: невозможен — список зашит в бинарь.\n"
               "  Уровень: базовый — решение аналитика 27.10\n  Опровергает: принят.\n")

    def test_empty_journal_window_does_not_confirm_behaviour(self):
        """«ЛОГ: пусто» — окно прочитано, но записи системы нет: подтверждением не считается
        (track-b-01, 28.10: так пять отказов стали «доказанными»)."""
        self.inv = self.w('inv.md', self.LIC_INV)
        rev = rec('LIC-10-AC1-I1', 'обратный', 'confirmed', ['CLI: added', 'ЛОГ: license loaded'])
        for direct in (rec('LIC-10-AC1-I1', 'прямой', 'confirmed', ['CLI: exit 1', 'ЛОГ: пусто']),
                       rec('LIC-10-AC1-I1', 'прямой', 'confirmed', ['CLI: exit 1', 'ЛОГ: новых строк=0'],
                           ref=[{'src': 'ЛОГ', 'req': 'docker logs', 'value': 'пусто'}])):
            s, rs, _ = self.judge('LIC-10-AC1-I1', [direct, dict(rev)])
            self.assertEqual(s, 'не доказано', rs)
            self.assertTrue(any('прочитано пустым' in r for r in rs), rs)
        ok = rec('LIC-10-AC1-I1', 'прямой', 'confirmed', ['CLI: exit 1', 'ЛОГ: invalid cty'])
        s, rs, _ = self.judge('LIC-10-AC1-I1', [ok, dict(rev)])
        self.assertEqual(s, 'доказано: подтверждено', rs)

    def test_refuted_by_empty_journal_stays_refuted(self):
        """Опровержение «причины в логе нет» — пустое окно и есть наблюдение: правило не мешает ему."""
        self.inv = self.w('inv.md', self.LIC_INV)
        rows = [rec('LIC-10-AC1-I1', 'прямой', 'refuted', ['CLI: exit 1', 'ЛОГ: пусто'], reason='нет причины'),
                rec('LIC-10-AC1-I1', 'обратный', 'confirmed', ['CLI: added', 'ЛОГ: license loaded'])]
        s, rs, _ = self.judge('LIC-10-AC1-I1', rows)
        self.assertEqual(s, 'доказано: опровергнуто', rs)

    def test_poll_helper_sleep_is_not_forbidden(self):
        """Пауза между попытками внутри poll.* — работа помощника; в остальном коде — нарушение."""
        _, hits = cr.scan_tests([('tests/poll.py', 'time.sleep(INTERVAL)\n', 'wt'),
                                 ('tests/run.py', 'time.sleep(5)\n', 'wt')])
        self.assertEqual({(f, w) for f, w, _ in hits}, {('tests/run.py', 'фиксированная пауза')})

    def test_single_run_output_is_preliminary(self):
        one = self.journal('a.jsonl', [start('r1', [1], []), rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'])])
        self.assertIn('Один прогон — итог предварительный', self.run_cr(one))
        two = self.journal('b.jsonl', [start('r2', [2], []),
                                       rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'], run='r2')])
        buf = io.StringIO()
        with contextlib.redirect_stdout(buf):
            cr.main([self.inv, one, two])
        self.assertNotIn('итог предварительный', buf.getvalue())

    def test_dry_run_wt_is_not_violation(self):
        """Сухой прогон (ворота до ревью) идёт до коммита: «+wt» — не нарушение, вывод помечен."""
        st = dict(start('r1', [1], []), tests='abc1234+wt', dry=True)
        out = self.run_cr(self.journal('d.jsonl', [st, rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'],
                                                           tests='abc1234+wt')]))
        self.assertIn('Сухой прогон — итог не о системе', out)
        self.assertNotIn('не закоммичены до прогона', out)
        st = dict(start('r1', [1], []), tests='abc1234+wt')
        out = self.run_cr(self.journal('w.jsonl', [st, rec('X-1-AC3-I1', 'статика', 'confirmed', ['API: x'],
                                                           tests='abc1234+wt')]))
        self.assertIn('не закоммичены до прогона', out)


if __name__ == '__main__':
    unittest.main(verbosity=1)

#!/usr/bin/env python3
"""Тесты harvest.py: read-only валидация хранилищ, разбор окон логов, индекс и находки.

    python test_harvest.py

Каждая мутация доступа — случай: mutating-запрос отклоняется до обращения к стенду.
"""
import datetime, importlib.util, json, os, sys, tempfile, unittest

HERE = os.path.dirname(os.path.abspath(__file__))
_spec = importlib.util.spec_from_file_location('harvest', os.path.join(HERE, 'harvest.py'))
hv = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(hv)

TZ = datetime.timezone.utc


def ev(ts, event='note.create.ok', service='backend', level='info', **kw):
    d = {'ts': ts, 'level': level, 'service': service, 'event': event, 'layer': 'interfaces',
         'request_id': 'r1', 'msg': 'x', 'data': {}}
    d.update(kw)
    return json.dumps(d, ensure_ascii=False)


class ValidationTest(unittest.TestCase):
    """Read-only — механическая граница: mutating не уходит на стенд ни при какой хитрости."""

    def test_pg_select_accepted(self):
        for q in ("SELECT id FROM notes WHERE event = 'x'",
                  "select count(*) from notes",
                  "WITH t AS (SELECT 1) SELECT * FROM t",
                  "EXPLAIN SELECT 1", "SHOW max_connections"):
            self.assertIsNone(hv.validate_pg_query(q), q)

    def test_pg_mutations_rejected(self):
        for q in ("INSERT INTO notes VALUES (1)",
                  "UPDATE notes SET title = 'x'",
                  "DELETE FROM notes",
                  "WITH x AS (DELETE FROM notes RETURNING *) SELECT * FROM x",
                  "DROP TABLE notes",
                  "SELECT 1; DROP TABLE notes",
                  "SELECT pg_sleep(1); SELECT 2",
                  "TRUNCATE notes", "ALTER TABLE notes ADD COLUMN x int",
                  "CREATE TABLE x (id int)", "GRANT SELECT ON notes TO u",
                  "SET statement_timeout = 1", "COPY notes FROM stdin",
                  "VACUUM notes", "LISTEN chan", "NOTIFY chan", "DO $$ BEGIN END $$"):
            self.assertIsNotNone(hv.validate_pg_query(q), q)

    def test_pg_select_into_rejected(self):
        """Ревью №87: SELECT INTO создаёт таблицу — mutating даже под головой SELECT/WITH."""
        for q in ("SELECT * INTO tmp_copy FROM notes",
                  "WITH x AS (SELECT 1) SELECT * INTO tmp_copy FROM x",
                  "select id into t2 from notes"):
            self.assertIsNotNone(hv.validate_pg_query(q), q)

    def test_pg_mutating_functions_rejected(self):
        """Ревью №87: мутирующие функции — статический первый слой с читаемой причиной
        отказа; серверный enforcement ловит их тоже (доказано живьём на kg-test-postgres),
        но список — защита в глубину на случай ослабления исполнительного слоя."""
        for q in ("SELECT setval('s', 1)",
                  "SELECT nextval('s')",
                  "SELECT pg_terminate_backend(pid) FROM pg_stat_activity",
                  "SELECT pg_cancel_backend(123)",
                  "SELECT set_config('x', 'y', false)"):
            self.assertIsNotNone(hv.validate_pg_query(q), q)

    def test_pg_join_into_not_false_positive(self):
        """JOIN/IN-подзапросы не должны краснеть по слову INTO — граница слова."""
        for q in ("SELECT * FROM a JOIN b ON a.id = b.id",
                  "SELECT * FROM notes WHERE id IN (SELECT note_id FROM links)"):
            self.assertIsNone(hv.validate_pg_query(q), q)

    def test_pg_exec_enforces_read_only_session(self):
        """Гарантия второго слоя: psql исполняется с PGOPTIONS default_transaction_read_only=on —
        даже пропущенный валидатором запрос упадёт на сервере (ревью №87, Б1)."""
        captured = []
        def fake_docker(args, timeout=60):
            captured.append(args)
            return 0, '1' + chr(10), ''
        orig = hv.docker_text
        hv.docker_text = fake_docker
        try:
            findings = []
            hv.run_store_query('БД', {'engine': 'pg', 'query': 'SELECT 1'},
                               {'pg': 'kg-test-postgres'}, None, findings)
        finally:
            hv.docker_text = orig
        self.assertTrue(captured, 'docker не вызывался')
        joined = ' '.join(captured[0])
        self.assertIn('default_transaction_read_only=on', joined, joined)
        self.assertIn('PGOPTIONS', joined, joined)

    def test_pg_literals_not_false_positive(self):
        """'note.deleted' в строковом литерале WHERE — не мутация (урок ложных срабатываний)."""
        q = "SELECT id FROM notes WHERE type = 'deleted' AND title = 'drop table'"
        self.assertIsNone(hv.validate_pg_query(q), q)

    def test_pg_comment_not_hiding(self):
        self.assertIsNotNone(hv.validate_pg_query("SELECT 1 -- безопасно\n; DROP TABLE x"))

    def test_mongo_ops(self):
        self.assertIsNone(hv.validate_mongo_op({'op': 'find', 'filter': {}}))
        self.assertIsNone(hv.validate_mongo_op({'op': 'countDocuments', 'filter': {}}))
        self.assertIsNone(hv.validate_mongo_op({'op': 'aggregate', 'pipeline': [{'$match': {}}]}))
        self.assertIsNotNone(hv.validate_mongo_op({'op': 'insertOne'}))
        self.assertIsNotNone(hv.validate_mongo_op({'op': 'updateMany'}))
        self.assertIsNotNone(hv.validate_mongo_op({'op': 'deleteOne'}))
        self.assertIsNotNone(hv.validate_mongo_op({'op': 'aggregate', 'pipeline': [{'$out': 'x'}]}))
        self.assertIsNotNone(hv.validate_mongo_op({'op': 'aggregate', 'pipeline': [{'$merge': 'x'}]}))

    def test_redis_commands(self):
        self.assertIsNone(hv.validate_redis_cmd(['GET', 'k']))
        self.assertIsNone(hv.validate_redis_cmd(['HGETALL', 'h']))
        self.assertIsNone(hv.validate_redis_cmd(['LRANGE', 'l', '0', '-1']))
        self.assertIsNotNone(hv.validate_redis_cmd(['SET', 'k', 'v']))
        self.assertIsNotNone(hv.validate_redis_cmd(['DEL', 'k']))
        self.assertIsNotNone(hv.validate_redis_cmd(['FLUSHALL']))
        self.assertIsNotNone(hv.validate_redis_cmd(['EVAL', 'return 1', '0']))
        self.assertIsNotNone(hv.validate_redis_cmd([]))


class ShapeTest(unittest.TestCase):
    def test_event_shape(self):
        good = json.loads(ev('2026-12-28T10:00:00Z'))
        self.assertTrue(hv.event_shape_ok(good))
        for kill in hv.EVENT_REQUIRED:
            bad = dict(good)
            del bad[kill]
            self.assertFalse(hv.event_shape_ok(bad), f'без {kill} — не событие')
        bad = dict(good, level='notice')
        self.assertFalse(hv.event_shape_ok(bad))
        bad = dict(good, event='NOTANEVENT')
        self.assertFalse(hv.event_shape_ok(bad))
        bad = dict(good, data='x')
        self.assertFalse(hv.event_shape_ok(bad))

    def test_window(self):
        since = datetime.datetime(2026, 12, 28, 10, 0, tzinfo=TZ)
        until = datetime.datetime(2026, 12, 28, 10, 5, tzinfo=TZ)
        self.assertTrue(hv.in_window('2026-12-28T10:02:00Z', since, until))
        self.assertFalse(hv.in_window('2026-12-28T09:59:00Z', since, until))
        self.assertFalse(hv.in_window('2026-12-28T10:06:00Z', since, until))
        self.assertIsNone(hv.in_window('не время', since, until))
        self.assertIsNone(hv.in_window('', since, until))


class SplitTest(unittest.TestCase):
    def test_split_kinds(self):
        since = datetime.datetime(2026, 12, 28, 10, 0, tzinfo=TZ)
        until = datetime.datetime(2026, 12, 28, 10, 5, tzinfo=TZ)
        lines = [
            ev('2026-12-28T10:01:00Z'),                    # событие в окне
            ev('2026-12-28T10:06:00Z'),                    # вне окна — отфильтровано
            'стартовый шум контейнера',                    # unparsed
            '{"битый json',                                # broken — находка
            '{"ts":"x","level":"info"}',                   # не конверт — broken
            '   ',                                         # пустая — пропуск
        ]
        events, unparsed, broken, excluded = hv.split_log_lines(lines, since, until, True)
        self.assertEqual(len(events), 1)
        self.assertEqual(excluded, 1)
        self.assertEqual(len(unparsed), 1)
        self.assertEqual(len(broken), 2)

    def test_event_without_readable_ts_is_unparsed(self):
        obj = json.loads(ev('2026-12-28T10:01:00Z'))
        obj['ts'] = 'garbage'
        events, unparsed, broken, _ = hv.split_log_lines([json.dumps(obj)], None, None, True)
        self.assertEqual(len(events), 0)
        self.assertEqual(len(unparsed), 1)
        self.assertEqual(len(broken), 0)


FIXTURE_LOG = '\n'.join([
    ev('2026-12-28T10:01:00Z', 'note.create.ok'),
    ev('2026-12-28T10:01:30Z', 'note.create.ok'),
    ev('2026-12-28T10:02:00Z', 'link.auto.created', service='backend'),
    'startup noise line',
]) + '\n'


class MainFixtureTest(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp()
        self.logs = os.path.join(self.d, 'flogs')
        self.stores = os.path.join(self.d, 'fstores')
        self.out = os.path.join(self.d, 'primary')
        os.makedirs(self.logs)
        os.makedirs(self.stores)
        with open(os.path.join(self.logs, 'kg-test-backend.log'), 'w', encoding='utf-8') as f:
            f.write(FIXTURE_LOG)
        with open(os.path.join(self.logs, 'kg-test-nlp.log'), 'w', encoding='utf-8') as f:
            f.write('')  # пустое окно — находка
        with open(os.path.join(self.stores, 'БД.json'), 'w', encoding='utf-8') as f:
            json.dump([{'id': 'n1'}, {'id': 'n2'}], f)

    def run_harvest(self, *extra):
        return hv.main(['--case', 'X-1-AC1-I1/1', '--since', '2026-12-28T10:00:00Z',
                        '--until', '2026-12-28T10:05:00Z', '--out', self.out,
                        '--fixture-logs', self.logs, '--containers', 'kg-test-backend,kg-test-nlp',
                        *extra])

    def test_fixture_run_writes_index(self):
        rc = self.run_harvest()
        self.assertEqual(rc, 1)  # пустое окно nlp — находка
        idx = json.load(open(os.path.join(self.out, 'X-1-AC1-I1_1', 'index.json'), encoding='utf-8'))
        self.assertEqual(idx['windows']['kg-test-backend']['events'], 3)
        self.assertEqual(idx['windows']['kg-test-backend']['unparsed'], 1)
        self.assertEqual(idx['windows']['kg-test-backend']['event_counts'],
                         {'note.create.ok': 2, 'link.auto.created': 1})
        self.assertEqual(idx['windows']['kg-test-nlp']['events'], 0)
        types = {f['type'] for f in idx['findings']}
        self.assertIn('empty-window', types)
        self.assertEqual(idx['images']['kg-test-backend'], 'fixture')
        self.assertIn('collected_at', idx)
        ev_lines = open(os.path.join(self.out, 'X-1-AC1-I1_1', 'logs', 'kg-test-backend.events.jsonl'),
                        encoding='utf-8').read().strip().splitlines()
        self.assertEqual(len(ev_lines), 3)
        unp = open(os.path.join(self.out, 'X-1-AC1-I1_1', 'logs', 'kg-test-backend.unparsed.log'),
                   encoding='utf-8').read()
        self.assertIn('startup noise', unp)

    def test_store_fixture(self):
        rc = self.run_harvest('--fixture-stores', self.stores, '--store', 'БД=pg:SELECT id FROM notes')
        idx = json.load(open(os.path.join(self.out, 'X-1-AC1-I1_1', 'index.json'), encoding='utf-8'))
        self.assertEqual(idx['stores']['БД']['rows'], 2)
        data = json.load(open(os.path.join(self.out, 'X-1-AC1-I1_1', 'stores', 'БД.json'), encoding='utf-8'))
        self.assertEqual(len(data), 2)

    def test_mutation_rejected_before_stand(self):
        """Mutating-запрос — отказ до обращения к стенду, код 2: никаких mutating-операций."""
        rc = self.run_harvest('--store', 'БД=pg:DELETE FROM notes')
        self.assertEqual(rc, 2)
        rc = self.run_harvest('--store', 'RD=redis:FLUSHALL')
        self.assertEqual(rc, 2)
        rc = self.run_harvest('--store', 'MG=mongo:{"collection":"c","op":"deleteOne"}')
        self.assertEqual(rc, 2)

    def test_missing_fixture_log_is_access_denied(self):
        rc = hv.main(['--case', 'X-1-AC1-I1/1', '--out', self.out,
                      '--fixture-logs', self.logs, '--containers', 'kg-test-backend,kg-test-graph-service'])
        self.assertEqual(rc, 1)
        idx = json.load(open(os.path.join(self.out, 'X-1-AC1-I1_1', 'index.json'), encoding='utf-8'))
        types = {(f['type'], f['window']) for f in idx['findings']}
        self.assertIn(('access-denied', 'kg-test-graph-service'), types)

    def test_broken_json_finding(self):
        with open(os.path.join(self.logs, 'kg-test-backend.log'), 'a', encoding='utf-8') as f:
            f.write('{"ts":"2026-12-28T10:03:00Z", broken\n')
        rc = self.run_harvest()
        self.assertEqual(rc, 1)
        idx = json.load(open(os.path.join(self.out, 'X-1-AC1-I1_1', 'index.json'), encoding='utf-8'))
        types = {f['type'] for f in idx['findings']}
        self.assertIn('broken-json', types)

    def test_usage_errors(self):
        self.assertEqual(hv.main(['--case', 'c', '--out', self.out, '--since', 'не время',
                                  '--fixture-logs', self.logs, '--containers', 'kg-test-backend']), 2)
        self.assertEqual(hv.main(['--case', 'c', '--out', self.out,
                                  '--since', '2026-12-28T10:05:00Z', '--until', '2026-12-28T10:00:00Z',
                                  '--fixture-logs', self.logs, '--containers', 'kg-test-backend']), 2)
        # ни контейнеров, ни окон хранилищ (docker-режим без авто-дiscovery фикстур) — собирать нечего
        self.assertEqual(hv.main(['--case', 'c', '--out', self.out]), 2)


if __name__ == '__main__':
    unittest.main()

#!/usr/bin/env python3
"""Тесты reread.py: выборка аудита по формуле (B1, M4) и поиск по `ts` в постраничном журнале (M2).

    python test_reread.py

Стенд не нужен: локальный HTTP-сервер отдаёт журнал безопасности в духе alpha — `X-Query` с
`page_index`/`page_size`, новые события первыми.
"""
import contextlib, datetime, http.server, importlib.util, io, json, os, tempfile, threading, unittest

HERE = os.path.dirname(os.path.abspath(__file__))
_spec = importlib.util.spec_from_file_location('reread', os.path.join(HERE, 'reread.py'))
rr = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(rr)

T0 = datetime.datetime(2026, 10, 21, 12, 0, tzinfo=datetime.timezone.utc)
N_EVENTS, PAGE = 2000, 10          # 200 страниц


def event_time(i):                 # i = 0 — самое новое событие
    return T0 - datetime.timedelta(seconds=30 * i)


class Log(http.server.BaseHTTPRequestHandler):
    naive = False

    def do_GET(self):
        if '/missing' in self.path:
            self.send_response(404)
            self.end_headers()
            return
        q = json.loads(self.headers.get('X-Query') or '{}')
        n, size = int(q.get('page_index', 1)), int(q.get('page_size', PAGE))
        rows = []
        for i in range((n - 1) * size, min(n * size, N_EVENTS)):
            t = event_time(i)
            ts = t.strftime('%Y-%m-%dT%H:%M:%S') + ('' if Log.naive else 'Z')
            rows.append({'created_at': ts, 'data': {'chain': f'c-{i}'}, 'code': 'USRACS'})
        body = json.dumps({'items': rows}).encode()
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        pass


def jrn_ref(i):
    return {'src': 'ЖУРНАЛ', 'req': 'GET /api/v1/logs/securitylog',
            'headers': {'X-Query': json.dumps({'page_index': 1, 'page_size': PAGE, 'search': ''})},
            'value': f'"chain":"c-{i}"'}


INV = """# Инварианты
- **X-1-AC1-I1.** Поведение.
  Вид: поведение
- **X-1-AC2-I1.** Состояние.
  Вид: состояние
"""


class RereadTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.srv = http.server.HTTPServer(('127.0.0.1', 0), Log)
        threading.Thread(target=cls.srv.serve_forever, daemon=True).start()
        cls.base = f'http://127.0.0.1:{cls.srv.server_address[1]}'

    @classmethod
    def tearDownClass(cls):
        cls.srv.shutdown()

    def setUp(self):
        rr._PAGES.clear()
        rr.FETCHED.clear()
        Log.naive = False
        self.d = tempfile.mkdtemp()

    def journal(self, rows):
        p = os.path.join(self.d, 'run.jsonl')
        with open(p, 'w', encoding='utf-8') as f:
            f.write('\n'.join(json.dumps(r, ensure_ascii=False) for r in rows) + '\n')
        inv = os.path.join(self.d, 'inv.md')
        with open(inv, 'w', encoding='utf-8') as f:
            f.write(INV)
        return p, inv

    def run_rr(self, *args):
        buf = io.StringIO()
        with contextlib.redirect_stdout(buf):
            code = rr.main(list(args))
        return code, buf.getvalue()

    def case(self, i, ts=True, **kw):
        r = {'run': 'r1', 'tests': 't', 'id': 'X-1-AC1-I1', 'case': 'прямой', 'verdict': 'confirmed',
             'ref': [jrn_ref(i)]}
        if ts:
            r['ts'] = (event_time(i) + datetime.timedelta(seconds=5)).isoformat().replace('+00:00', 'Z')
        r.update(kw)
        return r

    # --- M2: поиск по ts
    def test_ts_jumps_instead_of_linear(self):
        j, _ = self.journal([self.case(1500)])
        code, out = self.run_rr(j, '--base', self.base, '--sample', '1', '--seed', '1')
        self.assertEqual(code, 0, out)
        self.assertIn('совпало (по ts: страница 151)', out)
        self.assertLess(rr.FETCHED['GET /api/v1/logs/securitylog'], 25)

    def test_without_ts_linear(self):
        j, _ = self.journal([self.case(1500, ts=False)])
        code, out = self.run_rr(j, '--base', self.base, '--sample', '1')
        self.assertEqual(code, 0, out)
        self.assertIn('совпало (страниц: 151)', out)
        self.assertEqual(rr.FETCHED['GET /api/v1/logs/securitylog'], 151)

    def test_absent_in_window_is_mismatch(self):
        r = self.case(1500)
        r['ref'][0]['value'] = '"chain":"нет-такой"'
        j, _ = self.journal([r])
        code, out = self.run_rr(j, '--base', self.base, '--sample', '1')
        self.assertEqual(code, 1, out)
        self.assertIn('не совпало', out)
        self.assertIn('нет в окне ±10', out)
        self.assertLess(rr.FETCHED['GET /api/v1/logs/securitylog'], 40)

    def test_naive_log_time_falls_back_to_linear(self):
        """Время журнала без пояса: окно двусмысленно — отсутствие в окне не отклоняет, листаем подряд."""
        Log.naive = True
        r = self.case(1500)
        r['ts'] = (event_time(1500) + datetime.timedelta(hours=3)).isoformat()   # «местное» время, без пояса
        j, _ = self.journal([r])
        code, out = self.run_rr(j, '--base', self.base, '--sample', '1')
        self.assertEqual(code, 0, out)
        self.assertIn('| совпало (страниц: 151) |', out)
        self.assertIn('не совпало: 0', out)

    def test_no_ts_flag(self):
        j, _ = self.journal([self.case(30)])
        code, out = self.run_rr(j, '--base', self.base, '--sample', '1', '--no-ts')
        self.assertEqual(code, 0, out)
        self.assertIn('совпало (страниц: 4)', out)

    # --- итог аудита (ревью Agent B 26.10: частичный аудит давал exit 0)
    def test_partial_audit_is_not_success(self):
        r_ok = self.case(5)
        r_404 = self.case(6)
        r_404['ref'] = [{'src': 'API', 'req': 'GET /api/v1/missing/e2e-x', 'value': 'x'}]
        j, _ = self.journal([r_ok, r_404])
        code, out = self.run_rr(j, '--base', self.base, '--sample', '2', '--seed', '1')
        self.assertEqual(code, 3, out)
        self.assertIn('Итог аудита: частично', out)
        self.assertIn('не проверить 1 из 2', out)

    def test_full_audit_verdict(self):
        j, _ = self.journal([self.case(5), self.case(7)])
        code, out = self.run_rr(j, '--base', self.base, '--sample', '2')
        self.assertEqual(code, 0, out)
        self.assertIn('Итог аудита: подтверждено полностью', out)

    def test_unparsed_ts_is_reported(self):
        r = self.case(30)
        r['ts'] = '2026-99-99T99:99:99Z'
        j, _ = self.journal([r])
        code, out = self.run_rr(j, '--base', self.base, '--sample', '1')
        self.assertEqual(code, 0, out)
        self.assertIn('ts не разобран — листание подряд', out)

    # --- B1 + M4: выборка
    def test_formula_takes_all_targeted_and_share(self):
        rows = []
        for i in range(100):                                     # 100 записей поведения
            rows.append(self.case(i))
        rows.append(self.case(200, case='контроль'))             # контроль
        rows.append(self.case(201, verdict='refuted'))           # опровержение
        rows.append(self.case(202, id='X-1-AC2-I1', case='обратный', run='r1'))      # нестабильный: r1 confirmed,
        rows.append(self.case(203, id='X-1-AC2-I1', case='обратный', run='r2', verdict='refuted'))  # r2 refuted
        j, inv = self.journal(rows)
        code, out = self.run_rr(j, '--base', self.base, '--invariants', inv, '--seed', '3')
        self.assertIn('контроли 1, опровержения 2, нестабильные 1', out)
        self.assertIn('случайные поведения и взаимодействия 11 из 102 (10%)', out)
        self.assertIn('выборка: 15', out)

    def test_same_run_different_conditions_not_unstable(self):
        rows = [self.case(1, case='обратный'), self.case(2, case='обратный', verdict='refuted')]   # один прогон
        self.assertEqual(rr.unstable_keys(rows), set())
        rows.append(self.case(3, case='обратный', run='r2', verdict='refuted'))
        rows.append(self.case(4, case='обратный', run='r2', verdict='refuted'))                     # r2 ⊄ r1, r1 ⊄ r2
        self.assertEqual(rr.unstable_keys(rows), {('X-1-AC1-I1', 'обратный')})

    def test_formula_minimum(self):
        j, inv = self.journal([self.case(i) for i in range(20)])
        code, out = self.run_rr(j, '--base', self.base, '--invariants', inv, '--seed', '3')
        self.assertIn('случайные поведения и взаимодействия 2 из 20', out)
        self.assertIn('добор до 10 — 8', out)
        self.assertIn('выборка: 10', out)

    def test_temp_and_src_not_reread(self):
        r1 = self.case(1)
        r1['ref'].append({'src': 'API', 'req': 'GET /api/v1/auth-policies/e2e-x', 'value': 'x', 'temp': True})
        r2 = self.case(2)
        r2['ref'] = [{'src': 'API', 'req': 'GET /api/v1/users/e2e-y', 'value': 'y'}]
        j, inv = self.journal([r1, r2])
        code, out = self.run_rr(j, '--base', self.base, '--invariants', inv, '--src', 'ЖУРНАЛ')
        self.assertIn('ссылок на удалённые объекты (`temp`) — 1, окон вне --src — 1', out)
        self.assertNotIn('auth-policies', out)
        self.assertNotIn('/users/', out)
        self.assertIn('Перечитано ссылок: 1; не совпало: 0', out)


if __name__ == '__main__':
    unittest.main(verbosity=1)

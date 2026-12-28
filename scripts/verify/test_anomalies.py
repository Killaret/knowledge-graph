#!/usr/bin/env python3
"""test_anomalies.py — тесты сканера фоновых аномалий VERIFY-PROFILE-1.

Фикстуры постановки §5: panic вне случая — аномалия; ожидаемая контрольная поломка — не
ошибка стенда, но строка видна; событие вне инвентаря — находка; мутация окна очереди —
заявленное доказательство не собирается, и проверка не может быть «подтверждено».
Каждая фикстура строится программно: журнал + окна harvest + мини-инвентарь.
"""

import json
import os
import shutil
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import anomalies  # noqa: E402

INVENTORY = """# инвентарь-фикстура

| ID | service | layer | file/function/route | entry condition | outcomes | event | level | durable | areas | data policy |
|---|---|---|---|---|---|---|---|---|---|---|
| DP-010 | backend | interfaces | x | x | x | `note.create.accepted` | info | yes | O2 | x |
| DP-011 | backend | interfaces | x | x | x | `note.create.rejected` | warn | no | O2 | x |
| DP-022 | worker | worker | x | x | x | `worker.task.started` | info | no | O10 | x |
| DP-023 | worker | worker | x | x | x | `worker.task.completed` | info | no | O10 | x |
| DP-024 | worker | worker | x | x | x | `worker.task.failed` | error | yes | O10 | x |
"""


def ev(ts, level, service, event, msg="msg"):
    return {"ts": ts, "level": level, "service": service, "event": event,
            "layer": "x", "request_id": "r", "msg": msg, "data": {}}


def write_jsonl(path, rows):
    with open(path, "w", encoding="utf-8") as f:
        for r in rows:
            f.write(json.dumps(r, ensure_ascii=False) + "\n")


def journal(start_ts, cases):
    """cases: (id, kind, ts, obs-windows) — минимальный журнал по схеме."""
    lines = [json.dumps({"type": "start", "run": "test-run", "ts": start_ts,
                         "tests": "abc", "build": "b", "order": [c[0] for c in cases],
                         "registry": [], "changes": []}, ensure_ascii=False)]
    for cid, kind, ts, windows in cases:
        lines.append(json.dumps({
            "type": "case", "run": "test-run", "n": 1, "id": cid, "case": kind,
            "ts": ts, "tests": "abc",
            "obs": [w + ": наблюдение" for w in windows],
            "expected": "x", "actual": "x", "verdict": "confirmed",
            "ref": [], "attempts": 1,
        }, ensure_ascii=False))
    return "\n".join(lines) + "\n"


class Fixture:
    """Каталог фикстуры: inventory + журнал + окна harvest заданными строками."""

    def __init__(self, root):
        self.root = root
        self.inv = os.path.join(root, "inventory.md")
        with open(self.inv, "w", encoding="utf-8") as f:
            f.write(INVENTORY)
        self.harvest = os.path.join(root, "harvest")
        os.makedirs(self.harvest)
        self.journal_path = os.path.join(root, "run.jsonl")

    def write_journal(self, text):
        with open(self.journal_path, "w", encoding="utf-8") as f:
            f.write(text)

    def write_events(self, service_file, rows):
        write_jsonl(os.path.join(self.harvest, service_file + ".events.jsonl"), rows)

    def write_unparsed(self, service_file, lines):
        with open(os.path.join(self.harvest, service_file + ".unparsed.log"), "w", encoding="utf-8") as f:
            f.write("\n".join(lines) + "\n")

    def scan(self):
        return anomalies.scan(self.harvest, self.inv, self.journal_path)


class TestAnomaliesFixtures(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="anomalies-test-")

    def tearDown(self):
        shutil.rmtree(self.tmp, ignore_errors=True)

    def test_clean_run_no_anomalies(self):
        """Позитивный контроль: зарегистрированные info-события в границах случаев,
        журнальные окна подтверждены — список пуст, неожиданных нет."""
        fx = Fixture(self.tmp)
        fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP", "ОЧЕРЕДЬ"]),
        ]))
        fx.write_events("kg-test-worker", [
            ev("2026-12-28T10:00:10Z", "info", "worker", "worker.task.started"),
            ev("2026-12-28T10:00:20Z", "info", "worker", "worker.task.completed"),
        ])
        doc = fx.scan()
        self.assertEqual(doc["unexpected"], 0, f"ложные аномалии: {doc['anomalies']}")
        self.assertEqual(doc["anomalies"], [])

    def test_panic_outside_case_is_anomaly(self):
        """Фикстура §5: внедрённый panic вне случая — сканер красный, аномалия есть."""
        fx = Fixture(self.tmp)
        fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ]))
        fx.write_events("kg-test-backend", [
            ev("2026-12-28T10:05:00Z", "fatal", "backend", "note.create.accepted",
               "panic: runtime error: index out of range"),
        ])
        doc = fx.scan()
        panics = [a for a in doc["anomalies"] if a["type"] == "panic" and not a["expected"]]
        self.assertTrue(panics, "panic вне случая обязан быть аномалией")
        self.assertGreater(doc["unexpected"], 0)
        self.assertIn("file", panics[0]["ref"])
        self.assertGreater(panics[0]["ref"]["line"], 0)

    def test_panic_in_direct_case_still_anomaly(self):
        """Panic внутри ПРЯМОГО случая — не бизнес-исход, а падение системы: аномалия."""
        fx = Fixture(self.tmp)
        fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ]))
        fx.write_events("kg-test-backend", [
            ev("2026-12-28T10:00:30Z", "fatal", "backend", "note.create.accepted", "panic: nil map"),
        ])
        doc = fx.scan()
        panics = [a for a in doc["anomalies"] if a["type"] == "panic" and not a["expected"]]
        self.assertTrue(panics, "panic внутри прямого случая — тоже аномалия, не контроль")

    def test_control_failure_expected_but_visible(self):
        """Фикстура §5: ожидаемая контрольная поломка — не ошибка стенда (expected),
        но контрольная строка видна в списке, а не проглочена молча."""
        fx = Fixture(self.tmp)
        fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "контроль", "2026-12-28T10:01:00Z", ["HTTP"]),
        ]))
        fx.write_events("kg-test-worker", [
            ev("2026-12-28T10:00:30Z", "error", "worker", "worker.task.failed", "queue unavailable"),
        ])
        doc = fx.scan()
        self.assertEqual(doc["unexpected"], 0, f"контроль не должен краснеть: {doc['anomalies']}")
        noises = [a for a in doc["anomalies"] if a["expected"]]
        self.assertTrue(noises, "ожидаемая строка контроля обязана быть видна в списке")

    def test_unregistered_event_is_finding(self):
        """Фикстура §5: событие вне инвентаря — находка независимо от уровня."""
        fx = Fixture(self.tmp)
        fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ]))
        fx.write_events("kg-test-backend", [
            ev("2026-12-28T10:00:30Z", "info", "backend", "note.teleportation.achieved"),
        ])
        doc = fx.scan()
        unreg = [a for a in doc["anomalies"] if a["type"] == "unregistered"]
        self.assertTrue(unreg, "событие вне инвентаря обязано быть находкой")
        self.assertGreater(doc["unexpected"], 0)

    def test_noise_outside_cases(self):
        """error/warn вне границ всех случаев — фоновая аномалия; внутри случая — нет."""
        fx = Fixture(self.tmp)
        fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ]))
        fx.write_events("kg-test-backend", [
            # внутри окна случая — дело случая (обратный случай валидации), не аномалия
            ev("2026-12-28T10:00:30Z", "warn", "backend", "note.create.rejected"),
            # после последнего случая — фон, аномалия
            ev("2026-12-28T10:09:00Z", "error", "backend", "note.create.rejected"),
        ])
        doc = fx.scan()
        noises = [a for a in doc["anomalies"] if a["type"] == "noise"]
        self.assertEqual(len(noises), 1, f"ровно одна шумовая аномалия — внешняя: {noises}")
        self.assertEqual(noises[0]["event"], "note.create.rejected")

    def test_queue_window_mutation_silence(self):
        """Мутация §5: окно очереди отключено — случай заявляет ОЧЕРЕДЬ, а событий очереди
        в harvest нет: доказательство постановки задачи не собрано, silence-находка,
        проверка не может быть «подтверждено»."""
        fx = Fixture(self.tmp)
        fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP", "ОЧЕРЕДЬ"]),
        ]))
        # harvest собран, но события worker/queue отсутствуют — окно отключено мутацией
        fx.write_events("kg-test-backend", [
            ev("2026-12-28T10:00:30Z", "info", "backend", "note.create.accepted"),
        ])
        doc = fx.scan()
        silences = [a for a in doc["anomalies"] if a["type"] == "silence" and a.get("window") == "ОЧЕРЕДЬ"]
        self.assertTrue(silences, "заявленная ОЧЕРЕДЬ без событий — silence-находка")
        self.assertGreater(doc["unexpected"], 0)

    def test_queue_window_present_no_silence(self):
        """Контроль мутации: события очереди в границах случая есть — молчания нет."""
        fx = Fixture(self.tmp)
        fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP", "ОЧЕРЕДЬ"]),
        ]))
        fx.write_events("kg-test-worker", [
            ev("2026-12-28T10:00:30Z", "info", "worker", "worker.task.started"),
        ])
        doc = fx.scan()
        silences = [a for a in doc["anomalies"] if a["type"] == "silence"]
        self.assertEqual(silences, [], f"ложное молчание: {silences}")

    def test_traceback_in_unparsed_tail(self):
        """Многострочный traceback живёт в unparsed-хвосте — и там обязан быть найден."""
        fx = Fixture(self.tmp)
        fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ]))
        fx.write_events("kg-test-nlp", [])
        fx.write_unparsed("kg-test-nlp", [
            "Traceback (most recent call last):",
            '  File "app/main.py", line 42, in embed',
            "ValueError: model exploded",
        ])
        doc = fx.scan()
        panics = [a for a in doc["anomalies"] if a["type"] == "panic"]
        self.assertTrue(panics, "traceback в хвосте — аномалия")

    def test_traceback_in_tail_unexpected_even_with_control_case(self):
        """Граница приближения (ревью №90, Б3): строки unparsed-хвоста не имеют меток
        времени, атрибуция к окну контрольного случая невозможна — traceback хвоста
        консервативно expected=false даже при объявленном контроле. Это осознанный
        консерватизм: контрольная поломка, оставившая многострочный traceback, краснит
        шаблон тишины, и владелец шаблона обязан знать границу заранее."""
        fx = Fixture(self.tmp)
        fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "контроль", "2026-12-28T10:01:00Z", ["HTTP"]),
        ]))
        fx.write_events("kg-test-nlp", [])
        fx.write_unparsed("kg-test-nlp", [
            "Traceback (most recent call last):",
            '  File "app/main.py", line 42, in embed',
            "ValueError: control-induced failure",
        ])
        doc = fx.scan()
        panics = [a for a in doc["anomalies"] if a["type"] == "panic"]
        self.assertTrue(panics, "traceback в хвосте найден")
        self.assertTrue(all(not a["expected"] for a in panics),
                        "хвост без меток времени консервативно не ожидаем даже в контроле — задокументированная граница")


class TestPureLogic(unittest.TestCase):
    def test_classify_window(self):
        self.assertEqual(anomalies.classify_window("worker.task.started", "worker"), "ОЧЕРЕДЬ")
        self.assertEqual(anomalies.classify_window("queue.note_task.enqueued", "backend"), "ОЧЕРЕДЬ")
        self.assertEqual(anomalies.classify_window("nlp.embed.completed", "nlp"), "NLP")
        self.assertEqual(anomalies.classify_window("note.create.accepted", "backend"), "ЛОГ")
        self.assertEqual(anomalies.classify_window("autopush.completed", "operations"), "ПЛАН")

    def test_is_panic_text(self):
        self.assertTrue(anomalies.is_panic_text("panic: runtime error"))
        self.assertTrue(anomalies.is_panic_text("Traceback (most recent call last):"))
        self.assertTrue(anomalies.is_panic_text("fatal error: concurrent map writes"))
        self.assertFalse(anomalies.is_panic_text("normal info message"))
        self.assertFalse(anomalies.is_panic_text("worker.task.completed"))

    def test_parse_inventory(self):
        with tempfile.TemporaryDirectory() as d:
            p = os.path.join(d, "inv.md")
            with open(p, "w", encoding="utf-8") as f:
                f.write(INVENTORY)
            events, errors = anomalies.parse_inventory(p)
        self.assertIn("note.create.accepted", events)
        self.assertIn("worker.task.completed", events)
        self.assertEqual(errors, [])
        self.assertNotIn("note.teleportation.achieved", events)


class TestCli(unittest.TestCase):
    def test_exit_codes(self):
        """rc: 0 чисто / 1 неожиданные аномалии / 2 ошибка разбора — код механический, не вердикт."""
        tmp = tempfile.mkdtemp(prefix="anomalies-cli-")
        try:
            fx = Fixture(tmp)
            fx.write_journal(journal("2026-12-28T10:00:00Z", [
                ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
            ]))
            fx.write_events("kg-test-backend", [
                ev("2026-12-28T10:05:00Z", "fatal", "backend", "note.create.accepted", "panic: x"),
            ])
            rc = anomalies.main(["--harvest", fx.harvest, "--inventory", fx.inv,
                                 "--journal", fx.journal_path])
            self.assertEqual(rc, 1)
            # разбор сломан — rc 2
            rc = anomalies.main(["--harvest", fx.harvest, "--inventory", os.path.join(tmp, "absent.md"),
                                 "--journal", fx.journal_path])
            self.assertEqual(rc, 2)
        finally:
            shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    unittest.main()

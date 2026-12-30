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
import protected_snapshot  # noqa: E402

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


def journal(start_ts, cases, start_extra=None, refs_by_case=None):
    """cases: (id, kind, ts, obs-windows) — минимальный журнал по схеме.
    start_extra/refs_by_case — машиночитаемые расширения детектора решения 160."""
    start = {"type": "start", "run": "test-run", "ts": start_ts,
             "tests": "abc", "build": "b", "order": [c[0] for c in cases],
             "registry": [], "changes": []}
    start.update(start_extra or {})
    lines = [json.dumps(start, ensure_ascii=False)]
    for cid, kind, ts, windows in cases:
        lines.append(json.dumps({
            "type": "case", "run": "test-run", "n": 1, "id": cid, "case": kind,
            "ts": ts, "tests": "abc",
            "obs": [w + ": наблюдение" for w in windows],
            "expected": "x", "actual": "x", "verdict": "confirmed",
            "ref": (refs_by_case or {}).get(cid, []), "attempts": 1,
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

    def scan(self, **kwargs):
        return anomalies.scan(self.harvest, self.inv, self.journal_path, **kwargs)


def prot_note(oid, title="заметка", content="текст", deleted_at=None):
    return {"id": oid, "title": title, "content": content, "type": "star",
            "metadata": {}, "deleted_at": deleted_at}


def prot_link(oid, deleted_at=None):
    return {"id": oid, "source_note_id": "n1", "target_note_id": "n2",
            "link_type": "reference", "source_type": "user", "weight": 1.0,
            "metadata": {}, "deleted_at": deleted_at}


def prot_suppression(oid):
    return {"id": oid, "note_a_id": "n1", "note_b_id": "n2", "link_type": None}


def prot_projection(notes=None, links=None, suppressions=None):
    return {"notes": notes or [], "links": links or [],
            "link_suppressions": suppressions or []}


def write_protected(path, projection):
    protected_snapshot.write_snapshot(path, projection)
    snap = protected_snapshot.read_snapshot(path)
    return snap["projection_sha256"]


def rewrite_snapshot_header(path, **updates):
    """Меняет только заголовок снимка. captured_at/database не входят в projection hash,
    поэтому это валидная фикстура provenance, а не подделка содержимого."""
    with open(path, encoding="utf-8") as f:
        lines = f.readlines()
    header = json.loads(lines[0])
    header.update(updates)
    lines[0] = protected_snapshot.canonical_json(header) + "\n"
    with open(path, "w", encoding="utf-8") as f:
        f.writelines(lines)


def manifest_doc(notes=None, links=None, suppressions=None):
    return {"kind": "verify-run-manifest", "version": 1, "run": "test-run",
            "notes": notes or [], "links": links or [], "link_suppressions": suppressions or []}


def snapshot_case_refs(before_path, before_hash, after_path, after_hash):
    """Канонические refs решения 160 в финальном случае: after-снимок физически не
    существует при start, поэтому ссылка живёт в case ref, а не в стартовой записи."""
    return [
        {"src": "БД", "req": anomalies.PROTECTED_REF_BEFORE,
         "value": os.path.basename(before_path), "projection_sha256": before_hash},
        {"src": "БД", "req": anomalies.PROTECTED_REF_AFTER,
         "value": os.path.basename(after_path), "projection_sha256": after_hash},
    ]


class TestProtectedProjectionFixtures(unittest.TestCase):
    """Фикстуры Б1 VERIFY-PROFILE-1: явный манифест + парные read-only снимки.
    Каждая проверка отвечает на атаку из постановки §5/решения 160."""

    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="anomalies-protected-")
        self.fx = Fixture(self.tmp)
        # Пустой events-файл нужен, чтобы у сканера был читаемый harvest-каталог.
        self.fx.write_events("kg-test-backend", [])

    def tearDown(self):
        shutil.rmtree(self.tmp, ignore_errors=True)

    def path(self, name):
        return os.path.join(self.tmp, name)

    def write_pair(self, before_proj, after_proj):
        before_path = self.path("protected-before.jsonl")
        after_path = self.path("protected-after.jsonl")
        before_hash = write_protected(before_path, before_proj)
        after_hash = write_protected(after_path, after_proj)
        return before_path, before_hash, after_path, after_hash

    def write_journal_with_protected(self, manifest, before_path, before_hash, after_path, after_hash):
        refs = snapshot_case_refs(before_path, before_hash, after_path, after_hash)
        self.fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ], start_extra={"ownership_manifest": manifest}, refs_by_case={"C-1": refs}))

    def test_clean_pair_is_checked_and_green(self):
        """Позитивный контроль: манифест + неизменившиеся снимки → protected=checked,
        protected-change аномалий нет."""
        proj = prot_projection(notes=[prot_note("n1")], links=[prot_link("l1")],
                               suppressions=[prot_suppression("s1")])
        before_path, before_hash, after_path, after_hash = self.write_pair(proj, dict(proj))
        self.write_journal_with_protected(manifest_doc(), before_path, before_hash, after_path, after_hash)
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "checked", doc["protected"])
        self.assertEqual(doc["protected"]["differences"], 0)
        self.assertEqual([a for a in doc["anomalies"] if a["type"] == "protected-change"], [])

    def test_modified_outside_manifest_is_machine_readable_anomaly(self):
        """Изменение чужой заметки — аномалия с типом/id/действием/полем и ref на строку снимка."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1", content="до")]),
            prot_projection(notes=[prot_note("n1", content="после")]),
        )
        self.write_journal_with_protected(manifest_doc(), before_path, before_hash, after_path, after_hash)
        doc = self.fx.scan()
        hits = [a for a in doc["anomalies"] if a["type"] == "protected-change"]
        self.assertEqual(len(hits), 1, doc["anomalies"])
        hit = hits[0]
        self.assertEqual(hit["object_type"], "notes")
        self.assertEqual(hit["object_id"], "n1")
        self.assertEqual(hit["action"], "modified")
        self.assertEqual(hit["fields"], ["content"])
        self.assertEqual(hit["ref"]["file"], after_path)
        self.assertEqual(hit["ref"]["line"], 2, "ref обязан указывать на первичную строку after-снимка")
        self.assertGreater(doc["unexpected"], 0)
        self.assertEqual(doc["protected"]["status"], "checked")

    def test_manifest_not_name_prefix(self):
        """Префикс не владение: non-e2e объект из манифеста зелёный, e2e-looking объект
        вне манифеста красный. Мутация «сопоставление заменено префиксом» краснит тест."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(notes=[prot_note("ordinary-id", content="до"),
                                   prot_note("e2e-looking-id", content="до")]),
            prot_projection(notes=[prot_note("ordinary-id", content="после"),
                                   prot_note("e2e-looking-id", content="после")]),
        )
        self.write_journal_with_protected(manifest_doc(notes=["ordinary-id"]),
                                          before_path, before_hash, after_path, after_hash)
        doc = self.fx.scan()
        hits = [a for a in doc["anomalies"] if a["type"] == "protected-change"]
        self.assertEqual([(h["object_id"], h["action"]) for h in hits], [("e2e-looking-id", "modified")])

    def test_deleted_manual_link_and_suppression_are_anomalies(self):
        """Мутация «чужие удаления не считаются» краснит тест: soft-delete/manual rows —
        тоже защищённые изменения, а не только изменение content заметки."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(links=[prot_link("l1")], suppressions=[prot_suppression("s1")]),
            prot_projection(),
        )
        self.write_journal_with_protected(manifest_doc(), before_path, before_hash, after_path, after_hash)
        doc = self.fx.scan()
        hits = {(a["object_type"], a["object_id"], a["action"])
                for a in doc["anomalies"] if a["type"] == "protected-change"}
        self.assertIn(("links", "l1", "deleted"), hits)
        self.assertIn(("link_suppressions", "s1", "deleted"), hits)

    def test_added_outside_manifest_is_anomaly(self):
        """Созданный вне манифеста объект тоже незадокументированная модификация стенда."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(),
            prot_projection(notes=[prot_note("new-note")]),
        )
        self.write_journal_with_protected(manifest_doc(), before_path, before_hash, after_path, after_hash)
        doc = self.fx.scan()
        hits = [a for a in doc["anomalies"] if a["type"] == "protected-change"]
        self.assertEqual([(h["object_id"], h["action"]) for h in hits], [("new-note", "added")])

    def test_missing_manifest_is_not_checked_even_with_valid_pair(self):
        """Без явного манифеста сравнение не имеет права угадывать владение по именам."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1")]),
            prot_projection(notes=[prot_note("n1")]),
        )
        refs = snapshot_case_refs(before_path, before_hash, after_path, after_hash)
        self.fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ], refs_by_case={"C-1": refs}))
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "not-checked")
        self.assertTrue(any("манифест" in r for r in doc["protected"]["reasons"]), doc["protected"])

    def test_missing_snapshots_are_not_checked_not_green(self):
        """Нет пары снимков — статус not-checked и причина, а не молчаливый зелёный контроль."""
        self.fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ], start_extra={"ownership_manifest": manifest_doc()}))
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "not-checked")
        self.assertTrue(any("before" in r or "after" in r for r in doc["protected"]["reasons"]),
                        doc["protected"])
        self.assertEqual([a for a in doc["anomalies"] if a["type"] == "protected-change"], [])

    def test_broken_snapshot_is_not_checked(self):
        """Битый снимок — не проверено: scanner не обязан угадывать по испорченным данным."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1")]),
            prot_projection(notes=[prot_note("n1")]),
        )
        with open(after_path, encoding="utf-8") as f:
            lines = f.readlines()
        lines[-1] = lines[-1].replace("заметка", "подделано", 1)
        with open(after_path, "w", encoding="utf-8") as f:
            f.writelines(lines)
        self.write_journal_with_protected(manifest_doc(), before_path, before_hash, after_path, after_hash)
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "not-checked")
        self.assertTrue(any("projection_sha256" in r for r in doc["protected"]["reasons"]), doc["protected"])

    def test_journal_snapshot_hash_mismatch_is_not_checked(self):
        """Подмена журнального ref/hashes ловится пересчётом: журнал не является источником истины."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1")]),
            prot_projection(notes=[prot_note("n1")]),
        )
        refs = snapshot_case_refs(before_path, before_hash, after_path, "0" * 64)
        self.fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ], start_extra={"ownership_manifest": manifest_doc()}, refs_by_case={"C-1": refs}))
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "not-checked")
        self.assertTrue(any("journal" in r or "журнала" in r for r in doc["protected"]["reasons"]), doc["protected"])

    def test_reversed_snapshot_pair_is_not_checked(self):
        """Перепутанные местами before/after не становятся ложным зелёным или красным diff'ом:
        provenance времени проверяется до сравнения."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1")]),
            prot_projection(notes=[prot_note("n1")]),
        )
        rewrite_snapshot_header(before_path, captured_at="2026-12-28T10:02:00Z")
        rewrite_snapshot_header(after_path, captured_at="2026-12-28T10:01:00Z")
        self.write_journal_with_protected(manifest_doc(), before_path, before_hash, after_path, after_hash)
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "not-checked")
        self.assertTrue(any("перепутана" in r for r in doc["protected"]["reasons"]), doc["protected"])

    def test_snapshot_database_mismatch_is_not_checked(self):
        """Снимки разных БД — не пара одного контура; scanner не сравнивает их как before/after."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1")]),
            prot_projection(notes=[prot_note("n1")]),
        )
        rewrite_snapshot_header(after_path, database="knowledge_dev")
        self.write_journal_with_protected(manifest_doc(), before_path, before_hash, after_path, after_hash)
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "not-checked")
        self.assertTrue(any("разным database" in r for r in doc["protected"]["reasons"]), doc["protected"])

    def test_snapshot_ref_without_hash_is_not_checked(self):
        """Решение требует снимки с хешами: ref без projection_sha256 не является доказательством,
        даже если сам файл внутренне согласован."""
        before_path, _before_hash, after_path, _after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1")]),
            prot_projection(notes=[prot_note("n1")]),
        )
        refs = [
            {"src": "БД", "req": anomalies.PROTECTED_REF_BEFORE, "value": os.path.basename(before_path)},
            {"src": "БД", "req": anomalies.PROTECTED_REF_AFTER, "value": os.path.basename(after_path)},
        ]
        self.fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ], start_extra={"ownership_manifest": manifest_doc()}, refs_by_case={"C-1": refs}))
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "not-checked")
        self.assertTrue(any("projection_sha256" in r for r in doc["protected"]["reasons"]), doc["protected"])

    def test_non_object_snapshot_jsonl_is_not_checked_not_scanner_crash(self):
        """Ревью №101: `[]`, `null` или число в JSONL-снимке — битое доказательство.
        Сканер обязан деградировать в protected=not-checked, а не падать AttributeError."""
        proj = prot_projection(notes=[prot_note("n1")])
        for line_index, payload in ((0, "[]"), (0, "null"), (1, "[]"), (1, "null")):
            with self.subTest(line_index=line_index, payload=payload):
                before_path, before_hash, after_path, after_hash = self.write_pair(proj, dict(proj))
                with open(after_path, encoding="utf-8") as f:
                    lines = f.readlines()
                lines[line_index] = payload + "\n"
                with open(after_path, "w", encoding="utf-8") as f:
                    f.writelines(lines)
                self.write_journal_with_protected(manifest_doc(), before_path, before_hash, after_path, after_hash)
                doc = self.fx.scan()
                self.assertEqual(doc["protected"]["status"], "not-checked", doc["protected"])
                self.assertTrue(any("не объект" in r for r in doc["protected"]["reasons"]), doc["protected"])
                self.assertEqual([a for a in doc["anomalies"] if a["type"] == "protected-change"], [])

    def test_file_manifest_ref_without_sha256_is_not_checked(self):
        """Ревью №101 🟡: ссылка на манифест без sha256 не привязывает журнал к байтам
        манифеста и потому не является доказательством владения."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1")]),
            prot_projection(notes=[prot_note("n1")]),
        )
        manifest_path = self.path("ownership-manifest.json")
        with open(manifest_path, "w", encoding="utf-8") as f:
            json.dump(manifest_doc(), f, ensure_ascii=False)
        refs = snapshot_case_refs(before_path, before_hash, after_path, after_hash)
        self.fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ], start_extra={"ownership_manifest_ref": {
            "path": os.path.basename(manifest_path),
        }}, refs_by_case={"C-1": refs}))
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "not-checked", doc["protected"])
        self.assertTrue(any("sha256" in r and "манифест" in r for r in doc["protected"]["reasons"]),
                        doc["protected"])

    def test_snapshot_file_sha256_is_validated_as_file_hash(self):
        """sha256 не подменяет projection_sha256: это отдельный хеш байтов артефакта,
        и корректная file-hash привязка тоже даёт checked."""
        before_path, _before_hash, after_path, _after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1")]),
            prot_projection(notes=[prot_note("n1")]),
        )
        refs = [
            {"src": "БД", "req": anomalies.PROTECTED_REF_BEFORE,
             "value": os.path.basename(before_path), "sha256": anomalies.sha256_file(before_path)},
            {"src": "БД", "req": anomalies.PROTECTED_REF_AFTER,
             "value": os.path.basename(after_path), "sha256": anomalies.sha256_file(after_path)},
        ]
        self.fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ], start_extra={"ownership_manifest": manifest_doc()}, refs_by_case={"C-1": refs}))
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "checked", doc["protected"])
        self.assertEqual(doc["protected"]["differences"], 0)

    def test_file_manifest_ref_with_sha256(self):
        """Манифест может быть артефактом по ссылке из start; sha256 файла пересчитывается."""
        before_path, before_hash, after_path, after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1")]),
            prot_projection(notes=[prot_note("n1")]),
        )
        manifest_path = self.path("ownership-manifest.json")
        with open(manifest_path, "w", encoding="utf-8") as f:
            json.dump(manifest_doc(), f, ensure_ascii=False)
        refs = snapshot_case_refs(before_path, before_hash, after_path, after_hash)
        self.fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ], start_extra={"ownership_manifest_ref": {
            "path": os.path.basename(manifest_path),
            "sha256": anomalies.sha256_file(manifest_path),
        }}, refs_by_case={"C-1": refs}))
        doc = self.fx.scan()
        self.assertEqual(doc["protected"]["status"], "checked", doc["protected"])
        self.assertEqual(doc["protected"]["differences"], 0)

    def test_cli_overrides_supply_pair_for_dry_recheck(self):
        """CLI override нужен ручному пересчёту/сухим фикстурам, но журнальный refs остаются основным контрактом."""
        before_path, _before_hash, after_path, _after_hash = self.write_pair(
            prot_projection(notes=[prot_note("n1")]),
            prot_projection(notes=[prot_note("n1")]),
        )
        self.fx.write_journal(journal("2026-12-28T10:00:00Z", [
            ("C-1", "прямой", "2026-12-28T10:01:00Z", ["HTTP"]),
        ], start_extra={"ownership_manifest": manifest_doc()}))
        doc = self.fx.scan(protected_before=before_path, protected_after=after_path)
        self.assertEqual(doc["protected"]["status"], "checked", doc["protected"])
        self.assertEqual(doc["protected"]["snapshots"]["before"]["origin"], "cli")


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
            out_json = os.path.join(tmp, "anomalies.json")
            rc = anomalies.main(["--harvest", fx.harvest, "--inventory", fx.inv,
                                 "--journal", fx.journal_path, "--out", out_json])
            self.assertEqual(rc, 1)
            with open(out_json, "rb") as f:
                self.assertNotIn(bytes((13, 10)), f.read(), "scanner JSON пишется LF, как требует .gitattributes")
            # разбор сломан — rc 2
            rc = anomalies.main(["--harvest", fx.harvest, "--inventory", os.path.join(tmp, "absent.md"),
                                 "--journal", fx.journal_path])
            self.assertEqual(rc, 2)
        finally:
            shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    unittest.main()

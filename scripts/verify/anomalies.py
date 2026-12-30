#!/usr/bin/env python3
"""anomalies.py — сканер фоновых аномалий прогона (VERIFY-PROFILE-1, постановка §3).

Вход: собранные harvest окна (*.events.jsonl + *.unparsed.log рекурсивно), инвентарь событий
VERIFY-INVENTORY-1, журнал прогона (границы и виды случаев). Выход — машиночитаемый список
аномалий с ref на первичную строку: файл, строка, цитата. Сканер НЕ выносит вердикт прогона —
это вход инварианта фоновой тишины и данных для check-run/ревью; код выхода 1 означает лишь
«есть аномалии без пометки expected» для механической цепочки, не «прогон не доказан».

Правила чтения (каталог профиля KG):
- panic/fatal/traceback — аномалия всюду, кроме границ случая вида «контроль» — там она
  ожидаемый фон объявленной поломки: видна в списке с expected=true, не проглатывается молча;
- error/warn вне границ всех случаев — фоновая аномалия; внутри случая — дело случая;
- событие вне инвентаря VERIFY-INVENTORY-1 — находка независимо от уровня и места;
- молчание окна: случай заявляет наблюдение журнальным окном (ОЧЕРЕДЬ/ЛОГ/NLP/ПЛАН) в obs,
  а в его границах нет ни одного события этого окна — заявленное не подтверждено первичными.

Границы случаев — механическое приближение, записанное честно: журнал хранит ts записи случая
(завершения), поэтому окно случая i — (ts предыдущей записи, ts случая i]; первого — от ts start.
События после последнего случая и до start — вне всех окон. Приближение консервативно для
фонового шума: шум между случаями атрибутируется следующему случаю, а не пропадает.

Использование:
  python scripts/verify/anomalies.py --harvest <dir> --inventory docs/verify/decision-inventory.md \
      --journal <run.jsonl> [--out anomalies.json]
"""

import argparse
import hashlib
import json
import os
import re
import sys

import protected_snapshot

# окна-журналы, чьё молчание проверяется: метка окна в obs → классификация событий
JOURNAL_WINDOWS = ("ОЧЕРЕДЬ", "ЛОГ", "NLP", "ПЛАН")

PANIC_PATTERNS = (
    "panic:",
    "Traceback (most recent call last)",
    "FATAL",
    "fatal error:",
)


def classify_window(event_name, service):
    """Событие → окно профиля по смыслу: жизненный цикл задач — ОЧЕРЕДЬ, контур nlp — NLP,
    планировщик — ПЛАН, остальные решения backend/graph — ЛОГ. Классификация семантическая,
    а не по файлу-источнику: окно читается из любого потока."""
    if event_name.startswith(("queue.", "worker.")):
        return "ОЧЕРЕДЬ"
    if event_name.startswith("nlp."):
        return "NLP"
    if service == "operations" or event_name.startswith(("autopush.", "scheduler.")):
        return "ПЛАН"
    return "ЛОГ"


def parse_inventory(path):
    """Инвентарь — машиночитаемая таблица markdown: имена событий в backticks в колонке event.
    Возвращает (множество имён, список ошибок разбора)."""
    events = set()
    errors = []
    try:
        with open(path, encoding="utf-8") as f:
            for ln, line in enumerate(f, 1):
                if not line.startswith("| DP-"):
                    continue
                cells = [c.strip() for c in line.strip().strip("|").split("|")]
                if len(cells) < 7:
                    errors.append(f"строка {ln}: меньше 7 колонок")
                    continue
                ev = cells[6].strip("`")
                if ev:
                    events.add(ev)
    except OSError as e:
        errors.append(f"инвентарь не читается: {e}")
    if not events and not errors:
        errors.append("в инвентаре не найдено ни одной строки DP- — проверьте путь")
    return events, errors


def parse_journal_records(path):
    """Журнал прогона → (start record, [cases], errors). case: id, kind, ts,
    obs windows и refs — refs нужны детектору парных снимков решения 160.
    Битые строки — ошибка разбора, а не молчание: журнал — основа границ."""
    cases = []
    start = None
    errors = []
    try:
        with open(path, encoding="utf-8") as f:
            for ln, line in enumerate(f, 1):
                line = line.strip()
                if not line:
                    continue
                try:
                    rec = json.loads(line)
                except ValueError:
                    errors.append(f"журнал строка {ln}: битый JSON")
                    continue
                if rec.get("type") == "start":
                    if start is None:
                        start = rec
                elif rec.get("type") == "case":
                    windows = []
                    for obs in rec.get("obs", []):
                        m = re.match(r"^([A-ZА-ЯЁ]+):", obs)
                        if m:
                            windows.append(m.group(1))
                    cases.append({
                        "id": rec.get("id", "?"),
                        "kind": rec.get("case", ""),
                        "ts": rec.get("ts", ""),
                        "windows": windows,
                        "refs": rec.get("ref", []),
                        "_file": path,
                    })
    except OSError as e:
        errors.append(f"журнал не читается: {e}")
    return start, cases, errors


def parse_journal(path):
    """Совместимый вид для старых вызовов: (start_ts, [cases], errors)."""
    start, cases, errors = parse_journal_records(path)
    return (start or {}).get("ts"), cases, errors


# Канонические req ссылок журнала для парного снимка решения 160. Основная привязка —
# содержательный projection_sha256; sha256 байтов файла тоже проверяется как отдельный вид хеша.
PROTECTED_REF_BEFORE = "verify/protected-snapshot/before"
PROTECTED_REF_AFTER = "verify/protected-snapshot/after"


def sha256_file(path):
    h = hashlib.sha256()
    try:
        with open(path, "rb") as f:
            for chunk in iter(lambda: f.read(65536), b""):
                h.update(chunk)
        return h.hexdigest()
    except OSError:
        return None


def resolve_artifact_path(journal_path, artifact):
    """Артефакты прогона разрешаются от каталога журнала: перенос каталога результата
    не ломает ссылки. Абсолютные пути допустимы для живого прогона, но относительные —
    воспроизводимая форма."""
    if not artifact:
        return None
    artifact = str(artifact)
    if os.path.isabs(artifact):
        return os.path.normpath(artifact)
    return os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(journal_path)), artifact))


def descriptor_path_hash(desc):
    """Ссылка на артефакт → (path, sha256 файла). Используется для манифеста;
    у protected snapshot есть отдельный содержательный projection_sha256."""
    if isinstance(desc, str):
        return desc, None
    if not isinstance(desc, dict):
        return None, None
    path = desc.get("path") or desc.get("value") or desc.get("file")
    return path, desc.get("sha256")


def descriptor_snapshot_hashes(desc):
    """Ссылка на protected snapshot → (path, projection_sha256, sha256 файла).
    Хеши не взаимозаменяемы: первый игнорирует captured_at, второй — байты артефакта."""
    if isinstance(desc, str):
        return desc, None, None
    if not isinstance(desc, dict):
        return None, None, None
    path = desc.get("path") or desc.get("value") or desc.get("file")
    return path, desc.get("projection_sha256"), desc.get("sha256")


def extract_ownership_manifest(start, journal_path, override_path=None):
    """Манифест владения прогона → (sets, info, problems).

    Источники по контракту VERIFY-PROFILE-1: inline `start.ownership_manifest`,
    ссылка `start.ownership_manifest_ref` или осознанный override CLI для сухих
    фикстур/ручного пересчёта. Префикс имени здесь ничего не значит.
    """
    problems = []
    info = {"source": "absent"}
    desc = None
    origin = None
    if override_path:
        desc = override_path
        origin = "cli"
    elif isinstance(start, dict):
        if "ownership_manifest" in start:
            desc = start.get("ownership_manifest")
            origin = "start.ownership_manifest"
        elif "ownership_manifest_ref" in start:
            desc = start.get("ownership_manifest_ref")
            origin = "start.ownership_manifest_ref"

    if desc is None:
        problems.append("нет манифеста прогона: ни start.ownership_manifest, ни start.ownership_manifest_ref")
        return None, info, problems

    # Inline-манифест отличается от ссылки наличием списков защищённых таблиц.
    if isinstance(desc, dict) and any(table in desc for table in protected_snapshot.PROTECTED_TABLES):
        try:
            manifest = protected_snapshot.validate_manifest(desc, origin)
        except ValueError as e:
            problems.append(str(e))
            return None, info, problems
        info = {
            "source": origin,
            "inline": True,
            "counts": {table: len(manifest[table]) for table in protected_snapshot.PROTECTED_TABLES},
        }
        return manifest, info, problems

    path, expected_hash = descriptor_path_hash(desc)
    if not path:
        problems.append(f"{origin}: манифест задан не списками и не путём — форма не распознана")
        return None, info, problems
    resolved = resolve_artifact_path(journal_path, path)
    if not expected_hash and origin != "cli":
        problems.append(
            f"{origin}: ссылка на манифест не содержит sha256 — нет tamper-evident привязки журнала"
        )
        return None, {**info, "source": origin, "path": resolved}, problems
    if expected_hash:
        actual_hash = sha256_file(resolved)
        if actual_hash != expected_hash:
            problems.append(
                f"{origin}: sha256 манифеста {actual_hash} не совпадает с журнальным {expected_hash}"
            )
            return None, {**info, "source": origin, "path": resolved}, problems
    try:
        manifest = protected_snapshot.load_manifest(resolved)
    except ValueError as e:
        problems.append(str(e))
        return None, {**info, "source": origin, "path": resolved}, problems
    info = {
        "source": origin,
        "path": resolved,
        "counts": {table: len(manifest[table]) for table in protected_snapshot.PROTECTED_TABLES},
    }
    if expected_hash:
        info["sha256"] = expected_hash
    return manifest, info, problems


def extract_snapshot_descriptors(start, cases, journal_path, before_override=None, after_override=None):
    """Находит ссылки на снимки «до»/«после» в start или case refs журнала.
    Последняя корректная ссылка выигрывает: финальный случай фоновой тишины может
    дописать after-снимок, которого физически не существовало при start."""
    refs = {"before": None, "after": None}
    problems = []

    def put(which, desc, origin):
        path, projection_hash, file_hash = descriptor_snapshot_hashes(desc)
        if not path:
            problems.append(f"{origin}: ссылка на {which}-снимок не содержит path/value")
            return
        if not projection_hash and not file_hash and origin != "cli":
            problems.append(f"{origin}: ссылка на {which}-снимок не содержит projection_sha256/sha256 — нет tamper-evident привязки журнала")
            return
        refs[which] = {
            "path": resolve_artifact_path(journal_path, path),
            "projection_sha256": projection_hash,
            "sha256": file_hash,
            "origin": origin,
        }

    if isinstance(start, dict) and isinstance(start.get("protected_snapshots"), dict):
        pair = start["protected_snapshots"]
        if "before" in pair:
            put("before", pair["before"], "start.protected_snapshots.before")
        if "after" in pair:
            put("after", pair["after"], "start.protected_snapshots.after")

    for case in cases:
        for ref in case.get("refs", []):
            if not isinstance(ref, dict):
                continue
            req = ref.get("req")
            if req == PROTECTED_REF_BEFORE:
                put("before", ref, f"case {case.get('id', '?')} ref")
            elif req == PROTECTED_REF_AFTER:
                put("after", ref, f"case {case.get('id', '?')} ref")

    if before_override:
        put("before", before_override, "cli")
    if after_override:
        put("after", after_override, "cli")
    return refs, problems


def scan_protected(journal_path, start, cases, ownership_manifest_path=None,
                   protected_before=None, protected_after=None):
    """Сравнение защищённой проекции. → (protection_doc, anomaly dicts).

    Отсутствующий или битый снимок/манифест — «не проверено», а не аномалия и не
    ошибка разбора остального журнала: сканер не выносит вердикт, но обязан честно
    сказать, что эта часть доказательства отсутствует.
    """
    protection = {
        "status": "not-checked",
        "reasons": [],
        "manifest": {},
        "snapshots": {},
        "compared": {},
        "differences": 0,
    }
    out = []

    manifest, manifest_info, manifest_problems = extract_ownership_manifest(
        start, journal_path, ownership_manifest_path
    )
    protection["manifest"] = manifest_info
    refs, ref_problems = extract_snapshot_descriptors(
        start, cases, journal_path, protected_before, protected_after
    )
    protection["snapshots"] = {k: v for k, v in refs.items() if v}
    reasons = list(manifest_problems) + list(ref_problems)
    if manifest is None and not manifest_problems:
        reasons.append("манифест прогона не читается")
    for which in ("before", "after"):
        if refs.get(which) is None:
            reasons.append(f"нет {which}-снимка защищённой проекции")

    snaps = {}
    if not reasons:
        for which in ("before", "after"):
            desc = refs[which]
            try:
                snap = protected_snapshot.read_snapshot(desc["path"])
                expected = desc.get("projection_sha256")
                if expected and expected != snap["projection_sha256"]:
                    raise ValueError(
                        f"{which}-снимок {desc['path']}: projection_sha256 журнала {expected} "
                        f"не совпадает с пересчитанным {snap['projection_sha256']}"
                    )
                expected_file = desc.get("sha256")
                actual_file = sha256_file(desc["path"])
                if expected_file and expected_file != actual_file:
                    raise ValueError(
                        f"{which}-снимок {desc['path']}: sha256 журнала {expected_file} "
                        f"не совпадает с пересчитанным {actual_file}"
                    )
                snaps[which] = snap
            except ValueError as e:
                reasons.append(str(e))
    if not reasons:
        before_at = protected_snapshot.parse_captured_at(
            snaps["before"]["header"].get("captured_at"), "before-снимок"
        )
        after_at = protected_snapshot.parse_captured_at(
            snaps["after"]["header"].get("captured_at"), "after-снимок"
        )
        if after_at < before_at:
            reasons.append(
                f"after-снимок старше before-снимка: {snaps['after']['header'].get('captured_at')} < "
                f"{snaps['before']['header'].get('captured_at')} — пара перепутана местами"
            )
        for key in ("database", "container", "user"):
            bval = snaps["before"]["header"].get(key)
            aval = snaps["after"]["header"].get(key)
            if bval is not None and aval is not None and bval != aval:
                reasons.append(
                    f"снимки относятся к разным {key}: before={bval!r}, after={aval!r} — это не пара одного контура"
                )
    if reasons:
        protection["reasons"] = reasons
        return protection, out

    diffs = protected_snapshot.compare_snapshots(snaps["before"], snaps["after"], manifest)
    ignored = {}
    for snap in snaps.values():
        for table, count in snap.get("ignored_tables", {}).items():
            ignored[table] = ignored.get(table, 0) + count
    protection.update({
        "status": "checked",
        "compared": {
            table: len(snaps["before"]["keyed"][table])
            for table in protected_snapshot.PROTECTED_TABLES
        },
        "differences": len(diffs),
        "snapshots": {
            which: {
                "path": snaps[which]["path"],
                "projection_sha256": snaps[which]["projection_sha256"],
                "origin": refs[which].get("origin"),
            }
            for which in ("before", "after")
        },
    })
    if ignored:
        protection["ignored_tables"] = ignored

    table_names = {
        "notes": "заметка",
        "links": "ручная связь",
        "link_suppressions": "подавление связи",
    }
    action_names = {"modified": "изменён", "deleted": "удалён", "added": "создан"}
    for d in diffs:
        detail = (
            f"защищённый объект {table_names.get(d['table'], d['table'])} "
            f"{d['table']}/{d['id']} {action_names.get(d['action'], d['action'])} "
            f"вне манифеста прогона"
        )
        if d["fields"]:
            detail += " (поля: " + ", ".join(d["fields"]) + ")"
        quote = protected_snapshot.canonical_json({
            "action": d["action"],
            "fields": d["fields"],
            "before": d["before"],
            "after": d["after"],
        })
        out.append({
            "kind": "protected-change",
            "detail": detail,
            "ref_file": d["ref_file"],
            "ref_line": d["ref_line"],
            "quote": quote,
            "extra": {
                "object_type": d["table"],
                "object_id": d["id"],
                "action": d["action"],
                "fields": d["fields"],
            },
        })
    return protection, out


def load_windows(harvest_dir):
    """Все *.events.jsonl и *.unparsed.log рекурсивно → события и неразобранные строки
    с привязкой к файлу/строке для ref. Битая jsonl-строка — находка разбора."""
    events = []
    unparsed = []
    errors = []
    for root, _dirs, files in os.walk(harvest_dir):
        for name in sorted(files):
            fp = os.path.join(root, name)
            if name.endswith(".events.jsonl"):
                try:
                    with open(fp, encoding="utf-8", errors="replace") as f:
                        for ln, line in enumerate(f, 1):
                            line = line.strip()
                            if not line:
                                continue
                            try:
                                obj = json.loads(line)
                            except ValueError:
                                errors.append(f"{fp}:{ln}: битая строка events.jsonl")
                                continue
                            obj["_file"] = fp
                            obj["_line"] = ln
                            obj["_raw"] = line
                            events.append(obj)
                except OSError as e:
                    errors.append(f"{fp}: не читается: {e}")
            elif name.endswith(".unparsed.log"):
                try:
                    with open(fp, encoding="utf-8", errors="replace") as f:
                        for ln, line in enumerate(f, 1):
                            if line.strip():
                                unparsed.append({"_file": fp, "_line": ln, "_raw": line.rstrip()})
                except OSError as e:
                    errors.append(f"{fp}: не читается: {e}")
    return events, unparsed, errors


def case_window_index(cases, start_ts):
    """Границы окон случаев: (начало, конец] для каждого случая по порядку записей."""
    windows = []
    prev = start_ts or ""
    for c in cases:
        windows.append({"case": c, "start": prev, "end": c["ts"]})
        prev = c["ts"]
    return windows


def locate(ts, windows):
    """Случай, в чьём окне ts, или None. Сравнение строк ISO лексикографично и корректно
    для одного формата с Z; разнобой форматов — ограничение приближения, записано выше."""
    if not ts:
        return None
    for w in windows:
        if w["start"] < ts <= w["end"]:
            return w["case"]
    return None


def is_panic_text(text):
    t = text.lower()
    return any(p.lower() in t for p in PANIC_PATTERNS)


def scan(harvest_dir, inventory_path, journal_path, ownership_manifest_path=None,
         protected_before=None, protected_after=None):
    """Чистая логика сканера — возвращает документ аномалий. Не читает argv, не пишет файлы."""
    doc = {"journal": journal_path, "harvest": harvest_dir, "anomalies": [], "errors": []}

    registered, errs = parse_inventory(inventory_path)
    doc["errors"] += errs
    start, cases, errs = parse_journal_records(journal_path)
    doc["errors"] += errs
    start_ts = (start or {}).get("ts")
    events, unparsed, errs = load_windows(harvest_dir)
    doc["errors"] += errs

    windows = case_window_index(cases, start_ts)
    doc["cases"] = len(cases)
    doc["events"] = len(events)

    def add(kind, detail, ref_file, ref_line, quote, expected, extra=None):
        a = {
            "type": kind,
            "detail": detail,
            "ref": {"file": ref_file, "line": ref_line, "quote": quote[:300]},
            "expected": expected,
        }
        if extra:
            a.update(extra)
        doc["anomalies"].append(a)

    # 1-3. события: инвентарь, panic, фоновой шум
    for e in events:
        ev = e.get("event", "")
        level = (e.get("level") or "").lower()
        ts = e.get("ts", "")
        msg = e.get("msg", "") or ""
        owner = locate(ts, windows)
        in_control = owner is not None and owner["kind"] == "контроль"

        if ev and ev not in registered:
            add("unregistered",
                f"событие {ev} вне инвентаря VERIFY-INVENTORY-1 — незарегистрированное решение",
                e["_file"], e["_line"], e["_raw"], in_control,
                {"event": ev, "service": e.get("service", ""), "ts": ts,
                 "case": owner["id"] if owner else None})

        if level == "fatal" or is_panic_text(msg) or is_panic_text(e["_raw"][:200]):
            add("panic",
                "panic/fatal/traceback в потоке событий" + (" — ожидаемо в контрольном случае" if in_control else " вне контрольного случая"),
                e["_file"], e["_line"], e["_raw"], in_control,
                {"event": ev, "service": e.get("service", ""), "ts": ts,
                 "case": owner["id"] if owner else None})
        elif level in ("error", "warn") and owner is None:
            add("noise",
                f"{level} вне границ всех случаев — фоновая аномалия, не относящаяся ни к одному случаю",
                e["_file"], e["_line"], e["_raw"], False,
                {"event": ev, "service": e.get("service", ""), "ts": ts})
        elif level in ("error", "warn") and in_control:
            # контрольная поломка видна в списке с expected — не проглатывается молча (постановка §3)
            add("noise",
                f"{level} в границах объявленного контрольного случая — ожидаемый фон поломки",
                e["_file"], e["_line"], e["_raw"], True,
                {"event": ev, "service": e.get("service", ""), "ts": ts,
                 "case": owner["id"]})

    # panic в неразобранных хвостах — traceback'и многострочны и живут именно там
    for u in unparsed:
        if is_panic_text(u["_raw"]):
            # время хвоста неизвестно — атрибуция по окну невозможна, консервативно вне контроля
            add("panic",
                "panic/traceback в неразобранном хвосте лога — многострочный сбой вне конверта событий",
                u["_file"], u["_line"], u["_raw"], False)

    # 4. молчание окон: заявленное наблюдение обязано подтверждаться собранными событиями
    by_window = {}
    for e in events:
        w = classify_window(e.get("event", ""), e.get("service", ""))
        by_window.setdefault(w, []).append(e)
    for wcase in windows:
        c = wcase["case"]
        for label in dict.fromkeys(c["windows"]):
            if label not in JOURNAL_WINDOWS:
                continue
            proof = [e for e in by_window.get(label, []) if wcase["start"] < e.get("ts", "") <= wcase["end"]]
            if not proof:
                add("silence",
                    f"случай {c['id']} заявляет наблюдение окном {label}, но в его границах нет ни одного события этого окна — заявленное не подтверждено первичными данными",
                    c.get("_file", journal_path), 0, f"case {c['id']} kind={c['kind']}",
                    False, {"case": c["id"], "window": label})

    # 5. защищённая проекция решения 160: пары read-only снимков «до/после»
    # сравниваются по явному манифесту владения. Отсутствие пары — не проверено,
    # а не молчаливо зелёный контроль.
    protection, protected_hits = scan_protected(
        journal_path, start, cases,
        ownership_manifest_path=ownership_manifest_path,
        protected_before=protected_before,
        protected_after=protected_after,
    )
    doc["protected"] = protection
    for hit in protected_hits:
        add(hit["kind"], hit["detail"], hit["ref_file"], hit["ref_line"], hit["quote"],
            False, hit.get("extra"))

    doc["unexpected"] = sum(1 for a in doc["anomalies"] if not a["expected"])
    doc["expected_count"] = sum(1 for a in doc["anomalies"] if a["expected"])
    return doc


def main(argv=None):
    ap = argparse.ArgumentParser(description="сканер фоновых аномалий прогона VERIFY-PROFILE-1")
    ap.add_argument("--harvest", required=True, help="каталог окон harvest (рекурсивно *.events.jsonl, *.unparsed.log)")
    ap.add_argument("--inventory", required=True, help="docs/verify/decision-inventory.md")
    ap.add_argument("--journal", required=True, help="журнал прогона run.jsonl")
    ap.add_argument("--ownership-manifest", default=None,
                    help="override пути манифеста владения (обычно читается из start журнала)")
    ap.add_argument("--protected-before", default=None,
                    help="override снимка protected projection до прогона (обычно ref журнала)")
    ap.add_argument("--protected-after", default=None,
                    help="override снимка protected projection после прогона (обычно ref журнала)")
    ap.add_argument("--out", default=None, help="куда писать anomalies.json (по умолчанию только stdout)")
    args = ap.parse_args(argv)

    doc = scan(args.harvest, args.inventory, args.journal,
               ownership_manifest_path=args.ownership_manifest,
               protected_before=args.protected_before,
               protected_after=args.protected_after)
    text = json.dumps(doc, ensure_ascii=False, indent=2)
    if args.out:
        os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
        with open(args.out, "w", encoding="utf-8", newline="") as f:
            f.write(text + "\n")
    print(f"anomalies: случаев {doc['cases']}, событий {doc['events']}, "
          f"аномалий {len(doc['anomalies'])} (неожиданных {doc['unexpected']}, ожидаемых {doc['expected_count']}), "
          f"protected={doc.get('protected', {}).get('status', 'not-checked')}")
    for a in doc["anomalies"]:
        mark = "expected" if a["expected"] else "ANOMALY"
        print(f"  [{mark}] {a['type']}: {a['detail'][:120]}")
    if doc["errors"]:
        print("ошибки разбора:", file=sys.stderr)
        for e in doc["errors"]:
            print(f"  {e}", file=sys.stderr)
        return 2
    # код 1 — механический сигнал цепочке, не вердикт прогона: список — вход инварианта тишины
    return 1 if doc["unexpected"] else 0


if __name__ == "__main__":
    sys.exit(main())

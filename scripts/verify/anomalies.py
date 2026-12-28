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
import json
import os
import re
import sys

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


def parse_journal(path):
    """Журнал прогона → (start_ts, [cases]). case: id, kind, ts, obs windows.
    Битые строки — ошибка разбора, а не молчание: журнал — основа границ."""
    cases = []
    start_ts = None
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
                    start_ts = rec.get("ts")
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
                        "_file": path,
                    })
    except OSError as e:
        errors.append(f"журнал не читается: {e}")
    return start_ts, cases, errors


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


def scan(harvest_dir, inventory_path, journal_path):
    """Чистая логика сканера — возвращает документ аномалий. Не читает argv, не пишет файлы."""
    doc = {"journal": journal_path, "harvest": harvest_dir, "anomalies": [], "errors": []}

    registered, errs = parse_inventory(inventory_path)
    doc["errors"] += errs
    start_ts, cases, errs = parse_journal(journal_path)
    doc["errors"] += errs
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

    doc["unexpected"] = sum(1 for a in doc["anomalies"] if not a["expected"])
    doc["expected_count"] = sum(1 for a in doc["anomalies"] if a["expected"])
    return doc


def main(argv=None):
    ap = argparse.ArgumentParser(description="сканер фоновых аномалий прогона VERIFY-PROFILE-1")
    ap.add_argument("--harvest", required=True, help="каталог окон harvest (рекурсивно *.events.jsonl, *.unparsed.log)")
    ap.add_argument("--inventory", required=True, help="docs/verify/decision-inventory.md")
    ap.add_argument("--journal", required=True, help="журнал прогона run.jsonl")
    ap.add_argument("--out", default=None, help="куда писать anomalies.json (по умолчанию только stdout)")
    args = ap.parse_args(argv)

    doc = scan(args.harvest, args.inventory, args.journal)
    text = json.dumps(doc, ensure_ascii=False, indent=2)
    if args.out:
        os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
        with open(args.out, "w", encoding="utf-8") as f:
            f.write(text + "\n")
    print(f"anomalies: случаев {doc['cases']}, событий {doc['events']}, "
          f"аномалий {len(doc['anomalies'])} (неожиданных {doc['unexpected']}, ожидаемых {doc['expected_count']})")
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

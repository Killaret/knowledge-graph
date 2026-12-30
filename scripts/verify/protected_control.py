#!/usr/bin/env python3
"""protected_control.py — живой контроль детектора защищённой проекции.

VERIFY-PROFILE-1/решение 160. Скрипт — reference harness парных снимков:
явный манифест владения пишется до прогона, снимок «до» снимается read-only до
первого случая, снимок «после» — после действий фазы, scanner сначала считается
по CLI-overrides, затем в журнал дописывается контрольный случай с воспроизводимыми
refs, и scanner перечитывается уже из самодостаточного журнала.

Живое доказательство состоит из двух фаз на изолированном kg-test стенде:

* green — owned-заметки с заранее сгенерированными id создаются через import-batch
  после снимка «до»; embedding/gamma фон реально наблюдается, но scanner зелёный,
  потому что id есть в манифесте, а производные таблицы вне проекции;
* red — заметка, существовавшая в снимке «до» вне манифеста, изменяется через API;
  scanner обязан стать красным с `protected-change` именно по этой заметке.

    python scripts/verify/protected_control.py --out docs/verify/protected-control-<дата>

Запуск возможен только из чистого git-дерева: не-dry журнал обязан ссылаться на
закоммиченные тесты. Только стандартная библиотека Python 3.
"""

import argparse
import datetime
import hashlib
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid

import protected_snapshot

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
INVENTORY = os.path.join(ROOT, "docs", "verify", "decision-inventory.md")
CASE_ID = "ENV-0-AC0-I1"


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def rel_posix(path, start):
    return os.path.relpath(path, start).replace(os.sep, "/")


def harness_hash():
    """Хеш исполняемого контроля и двух helper'ов, которые он вызывает."""
    h = hashlib.sha256()
    for name in ("protected_control.py", "protected_snapshot.py", "anomalies.py"):
        path = os.path.join(HERE, name)
        h.update(name.encode("utf-8"))
        with open(path, "rb") as f:
            h.update(f.read())
    return h.hexdigest()


def write_json(path, obj):
    os.makedirs(os.path.dirname(os.path.abspath(path)), exist_ok=True)
    with open(path, "w", encoding="utf-8", newline="") as f:
        json.dump(obj, f, ensure_ascii=False, indent=2, sort_keys=True)
        f.write("\n")


def append_jsonl(path, rec):
    with open(path, "a", encoding="utf-8", newline="") as f:
        f.write(json.dumps(rec, ensure_ascii=False, sort_keys=True) + "\n")


def git_head_clean(repo):
    """HEAD для tests; живой контроль с грязным деревом не является доказательством."""
    def git(*args):
        p = subprocess.run(["git", "-C", repo, *args], capture_output=True, timeout=30)
        if p.returncode != 0:
            raise RuntimeError(p.stderr.decode("utf-8", "replace").strip() or "git недоступен")
        return p.stdout.decode("utf-8", "replace").strip()

    head = git("rev-parse", "HEAD")
    dirty = git("status", "--porcelain")
    if dirty:
        raise RuntimeError("рабочее дерево не чистое — живой контроль запускается с закоммиченного состояния")
    return head


def write_manifest(path, run_id, note_ids):
    obj = {
        "kind": "verify-run-manifest",
        "version": 1,
        "run": run_id,
        "notes": sorted(note_ids),
        "links": [],
        "link_suppressions": [],
    }
    write_json(path, obj)
    return sha256_file(path)


def start_record(run_id, tests_hash, manifest_rel, manifest_hash, before_rel, before_hash, phase):
    return {
        "type": "start",
        "run": run_id,
        "tests": tests_hash,
        "build": "protected-control @ " + tests_hash[:12],
        "order": [CASE_ID],
        "registry": [{"title": CASE_ID + " protected projection control", "id": CASE_ID, "hash": harness_hash()}],
        "changes": [{"title": CASE_ID + " protected projection control", "why": "VERIFY-PROFILE-1 Б1 control harness"}],
        "skill": "2",
        "dry": False,
        "ts": utc_now(),
        "contour": "synthetic",
        "compose": "docker-compose.test.yml",
        "control_phase": phase,
        "ownership_manifest_ref": {"path": manifest_rel, "sha256": manifest_hash},
        "protected_snapshots": {
            "before": {"path": before_rel, "projection_sha256": before_hash},
        },
    }


def final_case_record(run_id, tests_hash, phase, obs_values, refs, scanner_doc, expected, confirmed, attempts):
    """Финальная запись контроля. actual выводится из тех же значений, что видны в obs;
    refs делают журнал самодостаточным для повторного scanner без CLI overrides."""
    obs = []
    if "embedding_rows" in obs_values:
        obs.append(f"БД: embedding_rows={obs_values['embedding_rows']} gamma_pair_links={obs_values['gamma_pair_links']}")
    if "http" in obs_values:
        obs.append("HTTP: " + obs_values["http"])
    obs.append(f"БД: scanner rc={obs_values['scanner_rc']} unexpected={obs_values['unexpected']} phase={phase}")
    actual = "; ".join(v.split(": ", 1)[-1] for v in obs)
    return {
        "type": "case",
        "run": run_id,
        "tests": tests_hash,
        "id": CASE_ID,
        "case": "контроль",
        "expected": expected,
        "actual": actual,
        "obs": obs,
        "ref": refs,
        "verdict": "confirmed" if confirmed else "refuted",
        "reason": "" if confirmed else "ожидание контрольной фазы не совпало с выводом scanner",
        "ts": utc_now(),
        "n": 1,
        "attempts": attempts,
        "canary": "scanner сначала выполнен по CLI refs, затем журнал дописан и перечитан без overrides",
        "scanner_protected_status": scanner_doc.get("protected", {}).get("status"),
    }


def run_cmd(cmd, cwd=ROOT, timeout=120):
    """Команда с bytes→UTF-8 decode: text=True и locale stdout на Windows ломают
    кириллицу в доказательствах. Дочерний Python тоже переводится на UTF-8."""
    env = os.environ.copy()
    env["PYTHONIOENCODING"] = "utf-8"
    p = subprocess.run(cmd, cwd=cwd, capture_output=True, timeout=timeout, env=env)
    return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")


def run_preflight(out_root):
    out_dir = os.path.join(out_root, "preflight")
    rc, stdout, stderr = run_cmd([
        sys.executable, os.path.join(HERE, "preflight.py"),
        "--out", out_dir,
        "--contour", "synthetic",
        "--expect-skip-auth", "true",
    ])
    write_json(os.path.join(out_root, "preflight-command.json"), {"rc": rc, "stdout": stdout, "stderr": stderr})
    if rc != 0:
        raise RuntimeError("preflight kg-test красный — живой контроль не начинается: " + stderr[-500:] + stdout[-500:])
    return os.path.join(out_dir, "preflight.json")


def http_json(method, url, payload=None, expected=(200, 201)):
    data = None if payload is None else json.dumps(payload, ensure_ascii=False).encode("utf-8")
    req = urllib.request.Request(url, data=data, method=method)
    if data is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            raw = resp.read().decode("utf-8", "replace")
            code = resp.status
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", "replace")
        raise RuntimeError(f"{method} {url} → HTTP {e.code}: {raw[:500]}") from e
    except OSError as e:
        raise RuntimeError(f"{method} {url} недоступен: {e}") from e
    if code not in expected:
        raise RuntimeError(f"{method} {url} → HTTP {code}: {raw[:500]}")
    try:
        return code, json.loads(raw) if raw else {}
    except ValueError as e:
        raise RuntimeError(f"{method} {url} вернул не-JSON: {raw[:300]}") from e


def import_notes(backend, notes):
    code, body = http_json("POST", backend.rstrip("/") + "/api/v1/import/batch", {"notes": notes}, expected=(200, 201))
    data = body.get("data", body)
    failed = data.get("failed_notes") or []
    created = data.get("created_notes") or []
    if failed or len(created) != len(notes):
        raise RuntimeError(f"import-batch не создал заметки: failed={failed} created={len(created)}/{len(notes)}")
    return {"http_status": code, "created": created, "response": data}


def update_note_content(backend, note_id, content):
    return http_json("PUT", backend.rstrip("/") + "/api/v1/notes/" + note_id,
                     {"content": content}, expected=(200,))


def delete_note_best_effort(backend, note_id):
    try:
        code, body = http_json("DELETE", backend.rstrip("/") + "/api/v1/notes/" + note_id,
                               expected=(200, 202, 204, 404))
        return {"id": note_id, "status": code, "body": body}
    except Exception as e:  # cleanup — best effort после того, как доказательства уже сняты
        return {"id": note_id, "error": str(e)}


def pg_scalar(sql, container="kg-test-postgres", user="kb_user", database="knowledge_test"):
    p = subprocess.run([
        "docker", "exec",
        "-e", "PGOPTIONS=-c default_transaction_read_only=on",
        container, "psql", "-U", user, "-d", database, "-At", "-c", sql,
    ], capture_output=True, timeout=30)
    if p.returncode != 0:
        raise RuntimeError("psql scalar failed: " + p.stderr.decode("utf-8", "replace")[:300])
    return p.stdout.decode("utf-8", "replace").strip().splitlines()[0].strip()


def wait_for_derivatives(note_a, note_b, timeout_s):
    """Ждёт реальный производный фон. owned-заметки созданы после before-снимка,
    поэтому embedding/gamma физически не могли существовать до окна прогона."""
    emb_sql = "SELECT count(*) FROM note_embeddings WHERE note_id IN ('%s', '%s')" % (note_a, note_b)
    gamma_sql = (
        "SELECT count(*) FROM links WHERE source_type='gamma' AND "
        "((source_note_id='%s' AND target_note_id='%s') OR (source_note_id='%s' AND target_note_id='%s'))"
        % (note_a, note_b, note_b, note_a)
    )
    deadline = time.time() + timeout_s
    attempts = 0
    embedding_rows = "0"
    gamma_links = "0"
    while time.time() < deadline:
        attempts += 1
        embedding_rows = pg_scalar(emb_sql)
        gamma_links = pg_scalar(gamma_sql)
        if int(embedding_rows) >= 2 and int(gamma_links) >= 1:
            return {
                "observed": True,
                "attempts": attempts,
                "embedding_rows": int(embedding_rows),
                "gamma_pair_links": int(gamma_links),
                "seconds": round(timeout_s - max(0.0, deadline - time.time()), 3),
            }
        time.sleep(0.5)
    raise RuntimeError(
        f"производный фон не наблюдался за {timeout_s}s: embedding_rows={embedding_rows}, gamma_pair_links={gamma_links}, attempts={attempts}"
    )


def wait_for_projection_quiet(timeout_s, stable_checks=5, interval_s=1.0):
    """Ждёт затихания защищённой проекции после подготовки стенда. Условие —
    повторяемо одинаковый содержательный хеш, а не фиксированная пауза сама по себе."""
    deadline = time.time() + timeout_s
    attempts = 0
    stable = 0
    last = None
    while time.time() < deadline:
        attempts += 1
        projection = protected_snapshot.capture_projection("kg-test-postgres", "kb_user", "knowledge_test")
        digest = protected_snapshot.projection_sha256(projection)
        if digest == last:
            stable += 1
            if stable >= stable_checks:
                return {
                    "observed": True,
                    "attempts": attempts,
                    "stable_checks": stable,
                    "projection_sha256": digest,
                }
        else:
            stable = 0
            last = digest
        time.sleep(interval_s)
    raise RuntimeError(f"защищённая проекция не затихла за {timeout_s}s: attempts={attempts}, last={last}")


def capture(path):
    projection = protected_snapshot.capture_projection("kg-test-postgres", "kb_user", "knowledge_test")
    return protected_snapshot.write_snapshot(
        path, projection, "knowledge_test",
        {"container": "kg-test-postgres", "user": "kb_user"},
    )


def capture_derivative_probe(note_a, note_b, path, background):
    """Первичное доказательство производного фона: не счётчик из памяти harness,
    а read-only строки embedding/gamma на момент наблюдения."""
    emb_sql = """
SELECT jsonb_build_object(
  'note_id', note_id,
  'model_name', model_name,
  'updated_at', updated_at
)::text
FROM note_embeddings
WHERE note_id IN ('%s', '%s')
ORDER BY note_id
""" % (note_a, note_b)
    gamma_sql = """
SELECT jsonb_build_object(
  'id', id,
  'source_note_id', source_note_id,
  'target_note_id', target_note_id,
  'link_type', link_type,
  'source_type', source_type,
  'weight', weight,
  'created_at', created_at,
  'updated_at', updated_at
)::text
FROM links
WHERE source_type='gamma' AND (
  (source_note_id='%s' AND target_note_id='%s') OR
  (source_note_id='%s' AND target_note_id='%s')
)
ORDER BY id
""" % (note_a, note_b, note_b, note_a)
    probe = {
        "captured_at": utc_now(),
        "note_a": note_a,
        "note_b": note_b,
        "background": background,
        "embedding_query": " ".join(emb_sql.split()),
        "gamma_query": " ".join(gamma_sql.split()),
        "embedding_rows": protected_snapshot.docker_pg_jsonlines(
            "kg-test-postgres", "kb_user", "knowledge_test", emb_sql
        ),
        "gamma_links": protected_snapshot.docker_pg_jsonlines(
            "kg-test-postgres", "kb_user", "knowledge_test", gamma_sql
        ),
    }
    write_json(path, probe)
    return probe


def run_scanner(phase_dir, journal, before, after, inventory, cli_overrides, out_name, stdout_name):
    harvest = os.path.join(phase_dir, "harvest")
    os.makedirs(harvest, exist_ok=True)
    cmd = [
        sys.executable, os.path.join(HERE, "anomalies.py"),
        "--harvest", harvest,
        "--inventory", inventory,
        "--journal", journal,
        "--out", os.path.join(phase_dir, out_name),
    ]
    if cli_overrides:
        cmd += ["--protected-before", before, "--protected-after", after]
    rc, stdout, stderr = run_cmd(cmd)
    with open(os.path.join(phase_dir, stdout_name), "w", encoding="utf-8", newline="") as f:
        f.write(stdout)
        if stderr:
            f.write("\n--- stderr ---\n" + stderr)
    if rc == 2:
        raise RuntimeError(f"scanner rc=2 parse error ({stdout_name}): {stdout[-500:]} {stderr[-500:]}")
    with open(os.path.join(phase_dir, out_name), encoding="utf-8") as f:
        return rc, json.load(f)


def snapshot_ref(src, req, phase_dir, path, digest):
    return {
        "src": src,
        "req": req,
        "value": rel_posix(path, phase_dir),
        "projection_sha256": digest,
    }


def write_start(journal, rec):
    with open(journal, "w", encoding="utf-8", newline="") as f:
        f.write(json.dumps(rec, ensure_ascii=False, sort_keys=True) + "\n")


def finish_phase(phase_dir, journal, run_id, tests_hash, phase, before, before_hash, after, after_hash,
                 obs_values, expected, judge, attempts, inventory, extra_refs=None):
    first_rc, first_doc = run_scanner(
        phase_dir, journal, before, after, inventory, True, "anomalies.json", "scanner-first.txt"
    )
    confirmed = bool(judge(first_rc, first_doc))
    refs = [
        snapshot_ref("БД", "verify/protected-snapshot/before", phase_dir, before, before_hash),
        snapshot_ref("БД", "verify/protected-snapshot/after", phase_dir, after, after_hash),
    ]
    refs.extend(extra_refs or [])
    anomalies_path = os.path.join(phase_dir, "anomalies.json")
    refs.append({
        "src": "ЛОГ",
        "req": "verify/anomalies",
        "value": rel_posix(anomalies_path, phase_dir),
        "sha256": sha256_file(anomalies_path),
    })
    obs_values = dict(obs_values)
    obs_values["scanner_rc"] = first_rc
    obs_values["unexpected"] = first_doc.get("unexpected")
    append_jsonl(journal, final_case_record(
        run_id, tests_hash, phase, obs_values, refs, first_doc, expected, confirmed, attempts
    ))
    reread_rc, reread_doc = run_scanner(
        phase_dir, journal, before, after, inventory, False, "anomalies-reread.json", "scanner-reread.txt"
    )
    return {
        "first_rc": first_rc,
        "first": first_doc,
        "reread_rc": reread_rc,
        "reread": reread_doc,
    }


def protected_hit(doc, object_id):
    return [
        a for a in doc.get("anomalies", [])
        if a.get("type") == "protected-change" and a.get("object_id") == object_id
    ]


def run_control(args):
    tests_hash = git_head_clean(args.repo)
    os.makedirs(args.out, exist_ok=False)
    preflight_path = run_preflight(args.out)

    token = datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%d-%H%M%S")
    owned_a = str(uuid.uuid4())
    owned_b = str(uuid.uuid4())
    foreign = str(uuid.uuid4())
    manifest_path = os.path.join(args.out, "ownership-manifest.json")
    manifest_hash = write_manifest(manifest_path, "protected-control-" + token, [owned_a, owned_b])

    setup = {}
    foreign_note = {
        "id": foreign,
        "title": "protected-control-foreign-" + token,
        "content": "Отдельная контрольная заметка вне манифеста. Токен " + token,
        "type": "technical",
        "metadata": {"verify_control": "protected-b1", "manifest": "absent"},
    }
    setup["foreign_import"] = import_notes(args.backend, [foreign_note])

    owned_notes = [
        {
            "id": owned_a,
            "title": "protected-control-owned-alpha-" + token,
            "content": "Knowledge graph evidence control " + token + ": embeddings, relationships, gamma links and verification pipeline.",
            "type": "technical",
            "metadata": {"verify_control": "protected-b1", "manifest": "owned"},
        },
        {
            "id": owned_b,
            "title": "protected-control-owned-beta-" + token,
            "content": "Knowledge graph evidence control " + token + ": embeddings, relationships, gamma links and verification pipeline — paired note.",
            "type": "technical",
            "metadata": {"verify_control": "protected-b1", "manifest": "owned"},
        },
    ]

    summary = {
        "run": "protected-control-" + token,
        "tests": tests_hash,
        "preflight": rel_posix(preflight_path, args.out),
        "ids": {"owned_a": owned_a, "owned_b": owned_b, "foreign": foreign},
        "phases": {},
    }

    # GREEN: owned objects с заранее объявленными id создаются после before-снимка.
    # Их embedding/gamma фон обязан реально появиться; scanner при этом зелёный.
    green_dir = os.path.join(args.out, "green")
    os.makedirs(green_dir)
    green_before = os.path.join(green_dir, "protected-before.jsonl")
    green_after = os.path.join(green_dir, "protected-after.jsonl")
    setup["quiet_before_green"] = wait_for_projection_quiet(args.timeout)
    green_before_hash = capture(green_before)
    green_journal = os.path.join(green_dir, "run.jsonl")
    write_start(green_journal, start_record(
        summary["run"] + "-green", tests_hash,
        rel_posix(manifest_path, green_dir), manifest_hash,
        rel_posix(green_before, green_dir), green_before_hash,
        "green",
    ))
    setup["owned_import"] = import_notes(args.backend, owned_notes)
    background = wait_for_derivatives(owned_a, owned_b, args.timeout)
    derivative_probe_path = os.path.join(green_dir, "derivative-background.json")
    capture_derivative_probe(owned_a, owned_b, derivative_probe_path, background)
    green_after_hash = capture(green_after)
    green_expected = "scanner rc=0, unexpected=0 при реально наблюденном embedding/gamma фоне"
    green_scan = finish_phase(
        green_dir, green_journal, summary["run"] + "-green", tests_hash, "green",
        green_before, green_before_hash, green_after, green_after_hash,
        {
            "embedding_rows": background["embedding_rows"],
            "gamma_pair_links": background["gamma_pair_links"],
            "http": "owned import-batch после before-снимка; foreign не менялся",
        },
        green_expected,
        judge=lambda rc, doc: rc == 0 and doc.get("unexpected") == 0,
        attempts=background["attempts"],
        inventory=args.inventory,
        extra_refs=[{
            "src": "БД",
            "req": "verify/derivative-background",
            "value": rel_posix(derivative_probe_path, green_dir),
            "sha256": sha256_file(derivative_probe_path),
        }],
    )
    green_ok = (
        green_scan["first_rc"] == 0
        and green_scan["first"].get("unexpected") == 0
        and green_scan["reread_rc"] == 0
        and green_scan["reread"].get("unexpected") == 0
        and green_scan["reread"].get("protected", {}).get("status") == "checked"
    )
    summary["phases"]["green"] = {
        "ok": green_ok,
        "background": background,
        "scanner": {"first_rc": green_scan["first_rc"], "reread_rc": green_scan["reread_rc"]},
        "protected": green_scan["reread"].get("protected"),
    }

    # RED: foreign существовал уже в green before-снимке и точно входит в red before;
    # он не объявлен в манифесте. Изменение content обязано стать protected-change.
    red_dir = os.path.join(args.out, "red")
    os.makedirs(red_dir)
    red_before = os.path.join(red_dir, "protected-before.jsonl")
    red_after = os.path.join(red_dir, "protected-after.jsonl")
    red_before_hash = capture(red_before)
    red_journal = os.path.join(red_dir, "run.jsonl")
    write_start(red_journal, start_record(
        summary["run"] + "-red", tests_hash,
        rel_posix(manifest_path, red_dir), manifest_hash,
        rel_posix(red_before, red_dir), red_before_hash,
        "red",
    ))
    red_content = "Изменение вне манифеста — контрольная мутация защищённой заметки " + token
    red_update_code, red_update_body = update_note_content(args.backend, foreign, red_content)
    red_response_path = os.path.join(red_dir, "red-mutation-response.json")
    write_json(red_response_path, {
        "captured_at": utc_now(),
        "method": "PUT",
        "url": args.backend.rstrip("/") + "/api/v1/notes/" + foreign,
        "status": red_update_code,
        "request": {"content": red_content},
        "response": red_update_body,
    })
    red_after_hash = capture(red_after)
    red_expected = "scanner rc=1 с protected-change modified для foreign id вне манифеста"
    red_scan = finish_phase(
        red_dir, red_journal, summary["run"] + "-red", tests_hash, "red",
        red_before, red_before_hash, red_after, red_after_hash,
        {"http": "PUT /api/v1/notes/<foreign> content вне манифеста"},
        red_expected,
        judge=lambda rc, doc: rc == 1 and any(
            h.get("action") == "modified" and "content" in h.get("fields", [])
            for h in protected_hit(doc, foreign)
        ),
        attempts=1,
        inventory=args.inventory,
        extra_refs=[{
            "src": "HTTP",
            "req": "PUT /api/v1/notes/<foreign>",
            "value": rel_posix(red_response_path, red_dir),
            "sha256": sha256_file(red_response_path),
        }],
    )
    red_hits = protected_hit(red_scan["reread"], foreign)
    red_ok = (
        red_scan["first_rc"] == 1
        and red_scan["reread_rc"] == 1
        and any(h.get("action") == "modified" and "content" in h.get("fields", []) for h in red_hits)
        and red_scan["reread"].get("protected", {}).get("status") == "checked"
    )
    summary["phases"]["red"] = {
        "ok": red_ok,
        "scanner": {"first_rc": red_scan["first_rc"], "reread_rc": red_scan["reread_rc"]},
        "hits": red_hits,
        "protected": red_scan["reread"].get("protected"),
    }

    setup["cleanup"] = [delete_note_best_effort(args.backend, nid) for nid in (owned_a, owned_b, foreign)]
    write_json(os.path.join(args.out, "setup-and-cleanup.json"), setup)
    summary["ok"] = bool(green_ok and red_ok)
    write_json(os.path.join(args.out, "summary.json"), summary)
    print(json.dumps({
        "ok": summary["ok"],
        "green": green_ok,
        "red": red_ok,
        "out": args.out,
        "foreign_hit": red_hits[0] if red_hits else None,
    }, ensure_ascii=False, indent=2))
    return 0 if summary["ok"] else 1


def main(argv=None):
    ap = argparse.ArgumentParser(description="живой control harness парных protected snapshots VERIFY-PROFILE-1")
    ap.add_argument("--out", required=True, help="новый каталог доказательств; не должен существовать")
    ap.add_argument("--backend", default=os.environ.get("VERIFY_BACKEND", "http://127.0.0.1:18083"))
    ap.add_argument("--repo", default=ROOT)
    ap.add_argument("--inventory", default=INVENTORY)
    ap.add_argument("--timeout", type=float, default=120.0, help="технический timeout ожидания embedding+gamma")
    args = ap.parse_args(argv)
    args.out = os.path.abspath(args.out)
    args.repo = os.path.abspath(args.repo)
    args.inventory = os.path.abspath(args.inventory)
    try:
        return run_control(args)
    except Exception as e:
        print("protected control: ошибка: " + str(e), file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())

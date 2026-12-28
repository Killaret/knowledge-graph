#!/usr/bin/env python3
"""Контрольный прогон канарейки VERIFY-ENV-1: работа пригвождается красным,
когда очередь отключена ПОСЛЕ успешного preflight (ревью №89, Б4).

Механика: preflight пишет preflight.json в конце своей работы. Наблюдатель ждёт
появления файла и немедленно приостанавливает kg-test-worker (docker pause) —
окно между концом preflight и началом опроса составляет доли секунды, а embedding
контрольной заметки обычно занимает ~1с, поэтому задача ещё не выполнена.
Ожидание: журнал красный (refuted), код выхода 1. После прогона worker
возобновляется (unpause) и проверяется возврат в строй.

Запуск из корня репозитория при поднятом тест-стеке:
    python docs/verify/env-canary/control-worker-pause.py <out-dir>

Сам скрипт — артефакт доказательства: он не часть прогоняемых тестов, а запись
контрольной мутации; журналы прогонов лежат рядом в этом каталоге.
"""
import json
import os
import subprocess
import sys
import time

sys.stdout.reconfigure(encoding="utf-8", errors="replace")

def main():
    out = sys.argv[1] if len(sys.argv) > 1 else None
    if not out:
        print("usage: control-worker-pause.py <out-dir>")
        return 2
    os.makedirs(out, exist_ok=True)
    backend_dir = os.path.join(os.getcwd(), "backend")
    if not os.path.isdir(backend_dir):
        print("запуск из корня репозитория")
        return 2

    proc = subprocess.Popen(
        ["go", "run", "./cmd/verify-env", "--out", out, "--repo", "..", "--timeout", "45s"],
        cwd=backend_dir,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
        encoding="utf-8",
        errors="replace",
    )

    pf_path = os.path.join(out, "preflight", "preflight.json")
    paused_at = None
    deadline = time.time() + 120
    while time.time() < deadline:
        if os.path.exists(pf_path):
            # preflight завершён — бьём очередь до старта опроса канарейки
            r = subprocess.run(["docker", "pause", "kg-test-worker"],
                               capture_output=True, text=True)
            if r.returncode == 0:
                paused_at = time.time()
                print("control: kg-test-worker paused после успешного preflight")
            else:
                print("control: pause не удался:", r.stderr[:200])
            break
        if proc.poll() is not None:
            print("control: раннер завершился до конца preflight — мутация не состоялась")
            break
        time.sleep(0.1)

    out_text, _ = proc.communicate()
    rc = proc.returncode

    # worker обязан вернуться в строй независимо от исхода
    subprocess.run(["docker", "unpause", "kg-test-worker"], capture_output=True)
    print("control: kg-test-worker unpaused")

    journal = os.path.join(out, "run.jsonl")
    verdict = None
    if os.path.exists(journal):
        for line in open(journal, encoding="utf-8"):
            try:
                rec = json.loads(line)
            except json.JSONDecodeError:
                continue
            if rec.get("type") == "case":
                verdict = rec.get("verdict")

    print("--- runner output (tail) ---")
    print(chr(10).join((out_text or "").strip().splitlines()[-4:]))
    print("--- control summary ---")
    print("pause landed:", paused_at is not None)
    print("runner exit code:", rc)
    print("journal verdict:", verdict)
    if rc == 1 and verdict == "refuted" and paused_at is not None:
        print("CONTROL PROVEN: канарейка красная при отключённой очереди")
        return 0
    print("CONTROL INCONCLUSIVE: мутация не доказала краснение — см. журнал")
    return 1

if __name__ == "__main__":
    sys.exit(main())

# Одноразовая адаптация test-guards.sh и фикстур под раскладку KG (OVERLAY-1, этап 10).
# Механические замены: пути scripts/ -> scripts/ai/, docs/ai/ -> docs/, формат дат фикстур
# ДД.ММ -> ISO, держатели AgentA/B/C -> Devin/DeepSeek. Секции board-status.py и rotate-log
# удалены: эти инструменты в KG не перенесены (board-status.mjs вместо .py — KG-BOARD-1;
# rotate-log не принят — ротация журнала KG удалением в git-историю).
import re
import io

ROOT = 'D:/knowledge-graph-ai-agents'


def rw(path, fn):
    with io.open(path, encoding='utf-8') as f:
        t = f.read()
    t2 = fn(t)
    if t2 != t:
        with io.open(path, 'w', encoding='utf-8', newline='\n') as f:
            f.write(t2)
    return t2 != t


# ---------- 1. check-board.py: паттерны папок агентов KG ----------
def fix_cb(t):
    t = t.replace('AGENT_WT = ("project-agentb-", "project-agenta-")',
                  'AGENT_WT = ("kg-devin-", "kg-deepseek-")')
    return t
print('check-board AGENT_WT:', rw(ROOT + '/scripts/ai/check-board.py', fix_cb))


# ---------- 2. test-guards.sh ----------
def fix_tg(t):
    # ROOT — корень репозитория, а не scripts/ (файл лежит в scripts/ai/)
    t = t.replace('ROOT="$(cd "$(dirname "$0")/.." && pwd)"',
                  'ROOT="$(cd "$(dirname "$0")/../.." && pwd)"')
    # песочница T: раскладка scripts/ai
    t = t.replace('mkdir -p "$T/.githooks" "$T/scripts" \\\n    && cp "$HOOK" "$T/.githooks/pre-commit" && cp scripts/ai/check-board.py "$T/scripts/"',
                  'mkdir -p "$T/.githooks" "$T/scripts/ai" \\\n    && cp "$HOOK" "$T/.githooks/pre-commit" && cp scripts/ai/check-board.py "$T/scripts/ai/"')
    t = t.replace('cp scripts/ai/session-claim.sh "$T/scripts/"',
                  'cp scripts/ai/session-claim.sh "$T/scripts/ai/"')
    t = t.replace('cp scripts/ff-agent-folders.sh "$T/scripts/"',
                  'cp scripts/ai/ff-agent-folders.sh "$T/scripts/ai/"')
    t = t.replace('"$T/scripts/ff-agent-folders.sh"', '"$T/scripts/ai/ff-agent-folders.sh"')
    # песочница T3: docs/ вместо docs/ai/, фикстуры из scripts/ai/tests
    t = t.replace('mkdir -p "$T3/.githooks" "$T3/scripts" "$T3/docs/ai"',
                  'mkdir -p "$T3/.githooks" "$T3/scripts/ai" "$T3/docs"')
    t = t.replace('cp scripts/tests/fixtures/board/base.md "$T3/docs/ai/AI_HANDOFF.md"',
                  'cp scripts/ai/tests/fixtures/board/base.md "$T3/docs/AI_HANDOFF.md"')
    t = t.replace('sed -i \'s/| 20.10 |$/| 21.10 |/\' "$T3/docs/ai/AI_HANDOFF.md"; G -C "$T3" add docs/ai/AI_HANDOFF.md',
                  'sed -i \'s/20\\.10/21.10/\' "$T3/docs/AI_HANDOFF.md"; G -C "$T3" add docs/AI_HANDOFF.md')
    # heal
    t = t.replace('sh scripts/heal-analyst-folder.sh', 'sh scripts/ai/heal-analyst-folder.sh')
    # песочница T9
    t = t.replace('mkdir -p "$T9/.githooks" "$T9/scripts" "$T9/docs/ai/tasks"',
                  'mkdir -p "$T9/.githooks" "$T9/scripts/ai" "$T9/docs/tasks"')
    t = t.replace('cp scripts/ai/check-board.py scripts/check-skills.py "$T9/scripts/"',
                  'cp scripts/ai/check-board.py scripts/ai/check-skills.py "$T9/scripts/ai/"')
    t = t.replace('cp scripts/tests/fixtures/board/base.md "$T9/docs/ai/AI_HANDOFF.md"',
                  'cp scripts/ai/tests/fixtures/board/base.md "$T9/docs/AI_HANDOFF.md"')
    t = t.replace('printf \'# Журнал\\n\' > "$T9/docs/ai/AI_LOG.md"',
                  'printf \'# Журнал\\n\' > "$T9/docs/AI_LOG.md"')
    # идентичность: агент в нашем хуке — Devin/DeepSeek
    t = t.replace('IDR "$T9" AgentA agenta@project.local\nexpect 1 "агентская идентичность на ветке main — отказ"',
                  'IDR "$T9" Devin devin@project.local\nexpect 1 "агентская идентичность на ветке main — отказ"')
    t = t.replace('IDR "$T9" AgentA agenta@project.local\nexpect 0 "агентская идентичность на detached HEAD — проходит"',
                  'IDR "$T9" Devin devin@project.local\nexpect 0 "агентская идентичность на detached HEAD — проходит"')
    # verify-by-spec: скрипты в scripts/verify/
    t = t.replace('VBS="$ROOT/skills/verify-by-spec/scripts"', 'VBS="$ROOT/scripts/verify"')
    # claim-probe-check
    t = t.replace('sh scripts/tests/claim-probe-check.sh', 'sh scripts/ai/tests/claim-probe-check.sh')
    # merge=union песочница: docs/ вместо docs/ai/
    t = t.replace('mkdir -p docs/ai && cp', 'mkdir -p docs && cp')
    t = t.replace('docs/ai/AI_LOG.md', 'docs/AI_LOG.md')
    t = t.replace('docs/ai/AI_HANDOFF.md', 'docs/AI_HANDOFF.md')
    # worktree-сверка: папки kg-*, доска с держателем Devin
    t = t.replace('## На AgentA\\n', '## На Devin\\n')
    t = t.replace('в работе — AgentA', 'в работе — Devin')
    t = t.replace('for d in project-agentb project-agenta project-agentb-beta project-agenta-gamma project-legacy-alpha; do',
                  'for d in kg-deepseek kg-devin kg-deepseek-beta kg-devin-gamma project-legacy-alpha; do')
    t = t.replace("grep -q 'project-agentb-beta: нет строки на доске'", "grep -q 'kg-deepseek-beta: нет строки на доске'")
    t = t.replace("grep -q 'project-agenta-gamma: нет строки на доске'", "grep -q 'kg-devin-gamma: нет строки на доске'")
    t = t.replace("! echo \"$OUT\" | grep -q 'worktree project-agentb:'", "! echo \"$OUT\" | grep -q 'worktree kg-deepseek:'")
    t = t.replace("! echo \"$OUT\" | grep -q 'worktree project-agenta:'", "! echo \"$OUT\" | grep -q 'worktree kg-devin:'")
    # реестр чатов фикстура: AgentC -> DeepSeek
    t = t.replace('открытых строк трека инфраструктура у AgentC: 2', 'открытых строк трека инфраструктура у DeepSeek: 2')
    # check-skills вызовы
    t = t.replace('python scripts/check-skills.py', 'python scripts/ai/check-skills.py')
    # неоднозначная ссылка: в KG docs/AI_HANDOFF.md
    t = t.replace('неоднозначная ссылка docs/ai/AI_HANDOFF.md', 'неоднозначная ссылка docs/AI_HANDOFF.md')
    # untracked-постановки: docs/tasks
    t = t.replace('mkdir -p "$T6/docs/ai/tasks"', 'mkdir -p "$T6/docs/tasks"')
    t = t.replace('echo "# probe" > "$T6/docs/ai/tasks/probe-01.md"', 'echo "# probe" > "$T6/docs/tasks/probe-01.md"')
    t = t.replace('git add docs/ai/tasks/probe-01.md', 'git add docs/tasks/probe-01.md')

    # удалить секцию board-status.py (строки от 'echo "== board-status' до 'echo "== session-claim')
    i = t.find('echo "== board-status: фикстуры =="')
    j = t.find('echo "== session-claim: базовые заявки =="')
    assert i != -1 and j != -1 and i < j
    t = t[:i] + '# Секция board-status.py проекта-источника не перенесена: в KG сводка доски —\n' \
        '# scripts/testing/board-status.mjs (KG-BOARD-1), свой набор тестов board-status.test.mjs.\n\n' + t[j:]

    # удалить секцию rotate-log
    i = t.find('echo "== rotate-log =="')
    j = t.find('echo "== merge=union =="')
    assert i != -1 and j != -1 and i < j
    t = t[:i] + '# Секция rotate-log не перенесена: ротация журнала в KG — удаление в git-историю\n' \
        '# (модель владельца), инструмент не принят.\n\n' + t[j:]
    return t

print('test-guards:', rw(ROOT + '/scripts/ai/test-guards.sh', fix_tg))


# ---------- 3. фикстуры: даты ДД.ММ -> ISO, держатели, docs/ai -> docs ----------
import os
import glob

def convert_fixture(t):
    # дата-ячейки вида «| 27.10 |» -> «| 2026-10-27 |»
    def dt(m):
        return '| 2026-%s-%s |' % (m.group(2).zfill(2), m.group(1).zfill(2))
    t = re.sub(r'\|\s*(\d{1,2})\.(\d{1,2})\s*\|', dt, t)
    # держатели
    t = t.replace('## На AgentA', '## На Devin')
    t = t.replace('## На AgentB', '## На DeepSeek')
    t = t.replace('## На AgentC', '## На DeepSeek')
    t = t.replace('## На аналитике', '## На человеке')
    t = t.replace('— AgentA', '— Devin')
    t = t.replace('— AgentB', '— DeepSeek')
    t = t.replace('— AgentC', '— DeepSeek')
    t = t.replace('· AgentC ·', '· DeepSeek ·')
    t = t.replace('· AgentA ·', '· Devin ·')
    t = t.replace('· AgentB ·', '· DeepSeek ·')
    t = t.replace('docs/ai/', 'docs/')
    return t

n = 0
for f in glob.glob(ROOT + '/scripts/ai/tests/fixtures/**/*', recursive=True):
    if os.path.isfile(f):
        if rw(f, convert_fixture):
            n += 1
print('fixtures converted:', n)

# ---------- 4. claim-probe-check.sh ----------
def fix_cp(t):
    t = t.replace('scripts/session-claim.sh', 'scripts/ai/session-claim.sh')
    return t
p = ROOT + '/scripts/ai/tests/claim-probe-check.sh'
if os.path.exists(p):
    print('claim-probe:', rw(p, fix_cp))
print('done')

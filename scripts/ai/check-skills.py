#!/usr/bin/env python
# Карта скиллов (housekeeping-37): оригиналы .devin/skills/<name>/SKILL.md,
# списки README и AGENTS.md «Использование skills», указатели .agents/skills/*,
# локальные ссылки и однозначные пути в обратных кавычках. Фронтматтер указателя —
# копия оригинала (name, description, triggers); указатель обязателен для каждого
# скилла. Код 0 — карта согласована; 1 — расхождения.
import argparse, re, sys
import yaml
from pathlib import Path

# UTF-8 в консолях Windows с legacy-кодовой страницей.
for stream in (sys.stdout, sys.stderr):
    try:
        stream.reconfigure(encoding="utf-8")
    except (AttributeError, OSError, ValueError):
        pass

ap = argparse.ArgumentParser()
ap.add_argument("--root", default=str(Path(__file__).resolve().parent.parent.parent))
ROOT = Path(ap.parse_args().root)
SK = ROOT / ".devin" / "skills"
issues = []
def err(msg): issues.append(msg); print("check-skills:", msg)

def frontmatter(path):
    t = path.read_text(encoding="utf-8")
    m = re.match(r"---\n(.*?)\n---\n", t, re.S)
    fm = m.group(1) if m else ""
    if fm:
        try:
            yaml.safe_load(fm)
        except yaml.YAMLError as e:
            err(f"{path}: фронтматтер невалиден как YAML — {str(e).splitlines()[0]}")
    name = re.search(r'^name:\s*"?([^"\n]+)"?\s*$', fm, re.M)
    desc = re.search(r'^description:\s*"?(.+?)"?\s*$', fm, re.M)
    trig = re.search(r'^triggers:((?:\n[ \t]*-[ \t]*[^\n]*)+)', fm, re.M)
    return (name.group(1).strip() if name else None,
            desc.group(1).strip() if desc else "",
            trig.group(1) if trig else "")

# 1. Оригиналы и frontmatter
skills = {}
if not SK.is_dir():
    err("нет каталога .devin/skills")
for d in sorted(SK.iterdir() if SK.is_dir() else []):
    f = d / "SKILL.md"
    if not d.is_dir() or d.name == "README.md":
        continue
    if not f.is_file():
        err(f"{d.name}: нет .devin/skills/{d.name}/SKILL.md"); continue
    name, desc, _ = frontmatter(f)
    if name != d.name:
        err(f"{d.name}/SKILL.md: name «{name}» != каталогу «{d.name}»")
    if not desc:
        err(f"{d.name}/SKILL.md: пустой description в frontmatter")
    skills[d.name] = f

# 2. README — ссылки вида [name](name/SKILL.md)
readme_path = SK / "README.md"
if readme_path.is_file():
    readme = readme_path.read_text(encoding="utf-8")
    listed = set(re.findall(r"\[([a-z0-9-]+)\]\(([a-z0-9-]+)/SKILL\.md\)", readme))
    listed = {a for a, b in listed if a == b}
    for n in sorted(skills.keys() - listed):
        err(f"README: нет строки для скилла {n}")
    for n in sorted(listed - skills.keys()):
        err(f"README: строка {n} без оригинала .devin/skills/{n}/SKILL.md")

# 3. AGENTS.md «Использование skills» — буллеты `name`
ag_path = ROOT / "AGENTS.md"
if ag_path.is_file():
    ag = ag_path.read_text(encoding="utf-8")
    sec = re.search(r"## (?:Использование skills|Проектные скиллы)\n(.*?)(?:\n## |\Z)", ag, re.S)
    agents = set(re.findall(r"^- `([a-z0-9-]+)`", sec.group(1), re.M)) if sec else set()
    for n in sorted(skills.keys() - agents):
        err(f"AGENTS.md: скилл {n} не перечислен в «Использование skills»")
    for n in sorted(agents - skills.keys()):
        err(f"AGENTS.md: «Использование skills» упоминает {n} без оригинала")

# 4. Указатели .agents/skills/* для AgentB: текст называет свой оригинал, цель
# существует (ревью hk-37, круг 1, № 1 и 6), без разделов «## …», до ~40 строк.
# Сверка фронтматтера с оригиналом — для каждого указателя.
def check_pointer(path, original_rel, strict_fm=False):
    t = path.read_text(encoding="utf-8")
    rel = path.relative_to(ROOT).as_posix()
    orig = ROOT / original_rel
    if not orig.is_file():
        err(f"{rel}: цель указателя {original_rel} не существует")
        return
    if original_rel not in t:
        err(f"{rel}: нет ссылки на оригинал {original_rel}")
    if len(t.splitlines()) > 40:
        err(f"{rel}: указатель длиннее 40 строк — похож на копию текста")
    if re.search(r"^## ", t, re.M):
        err(f"{rel}: разделы «## …» — указатель не должен содержать нормативный текст")
    if not strict_fm:
        return
    # К1 (hk-50): фронтматтер указателя — копия фронтматтера оригинала: name, description
    # и блок triggers (если есть в оригинале) совпадают дословно.
    pname, pdesc, ptrig = frontmatter(path)
    oname, odesc, otrig = frontmatter(orig)
    if oname is not None and pname != oname:
        err(f"{rel}: name «{pname}» != оригиналу «{oname}»")
    if pdesc != odesc:
        err(f"{rel}: description не совпадает с оригиналом {original_rel}")
    if otrig and ptrig != otrig:
        err(f"{rel}: блок triggers не совпадает с оригиналом {original_rel}")

cl = ROOT / ".agents" / "skills"
if cl.is_dir():
    for f in cl.glob("*/SKILL.md"):
        check_pointer(f, f".devin/skills/{f.parent.name}/SKILL.md", strict_fm=True)

for n in sorted(skills):
    if not (ROOT / ".agents" / "skills" / n / "SKILL.md").is_file():
        err(f".agents/skills/{n}/SKILL.md: нет указателя для скилла {n}")

# 4б. Указатели .claude/skills/* — второй контур harness (Claude Code /
# DeepSeek Harness читают .claude/). Лакуна 2026-11-30: kg-work жил только
# в .claude/commands/, при удалении команды по ревью KG-BOARD-1 исчез из
# контура целиком — сторож этого не видел, потому что проверял лишь
# согласованность существующих указателей. Исключение — knowledge-graph:
# скилл рабочего процесса Devin, в контуре .claude ему делать нечего.
CLAUDE_EXEMPT = {"knowledge-graph"}
cld = ROOT / ".claude" / "skills"
if cld.is_dir():
    for f in cld.glob("*/SKILL.md"):
        check_pointer(f, f".devin/skills/{f.parent.name}/SKILL.md", strict_fm=True)
for n in sorted(skills):
    if n in CLAUDE_EXEMPT:
        continue
    if not (cld / n / "SKILL.md").is_file():
        err(f".claude/skills/{n}/SKILL.md: нет указателя для скилла {n}")

# 5. Локальные ссылки и однозначные пути в обратных кавычках в оригиналах и
# README. База не угадывается: Markdown-ссылка — от каталога файла (№ 3: «битая
# от файла, живая от корня» — отдельное сообщение «неоднозначная»); бэктик-путь
# с префиксом .devin/, .agents/, docs/, scripts/ — от корня, <скилл>/… — от
# .devin/skills/ (№ 2). Шаблоны (<…>, «…», *, :, {}) не считаются путями.
def check_links(path):
    rel = path.relative_to(ROOT).as_posix()
    for i, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        for tgt in re.findall(r"\]\(([^)#\s]+)", line):
            if tgt.startswith(("http", "mailto:", "#")) or any(
                c in tgt for c in "<…*"
            ):
                continue
            if not re.search(r"[./]", tgt):  # не путь
                continue
            if tgt.startswith("/"):
                if not (ROOT / tgt.lstrip("/")).exists():
                    err(f"{rel}:{i}: битая ссылка {tgt}")
                continue
            if (path.parent / tgt).exists():
                continue
            if not tgt.startswith("..") and (ROOT / tgt.lstrip("./")).exists():
                err(
                    f"{rel}:{i}: неоднозначная ссылка {tgt} — от каталога файла "
                    f"битая, от корня есть; уточнить базу"
                )
            else:
                err(f"{rel}:{i}: битая ссылка {tgt}")

TICK_PATH = re.compile(r"`([.\w-]+(?:/[.\w-]+)+/?)`")
ROOT_PREFIXES = (".devin/", ".agents/", "docs/", "scripts/")

def check_ticks(path):
    rel = path.relative_to(ROOT).as_posix()
    for i, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        for tok in TICK_PATH.findall(line):
            if any(c in tok for c in "<…*{}:"):
                continue
            if tok.startswith(ROOT_PREFIXES):
                if not (ROOT / tok).exists():
                    err(f"{rel}:{i}: битый путь `{tok}` — нет от корня репозитория")
            elif tok.split("/", 1)[0] in skills and not (SK / tok).exists():
                err(f"{rel}:{i}: битый путь `{tok}` — нет в .devin/skills/")

for f in list(skills.values()) + ([SK / "README.md"] if readme_path.is_file() else []):
    check_links(f)
    check_ticks(f)


print(f"check-skills: {'OK' if not issues else 'FAIL'} ({len(skills)} скиллов, {len(issues)} расхождений)")
sys.exit(1 if issues else 0)

# AGENTS-1: перестройка обвязки под пару Devin + DeepSeek Harness

**Статус:** на ревью (исполнено — Devin, 2026-11-28)
**Заказчик:** владелец
**Исполнитель:** Devin
**Проверяет:** владелец (DeepSeek Harness ещё не подключён к репозиторию на момент работ)

## Что решали

Второй агент с доступом к репозиторию — DeepSeek Harness (dsh) вместо Claude Code.
Обвязка строилась под пару Devin + Claude Code и содержит: роли и подписи с именем
Claude, `.claude/` с хуком сохранности данных, зеркала kg-work в двух форматах,
разделы доски «На Claude Code». Требуется агент-нейтральная структура без дублей.

## Принятые решения (владелец, 2026-11-28)

1. **Общие скилы — в `.agents/skills/`**. Каталог — открытый стандарт agents.md,
   читается нативно обеими платформами (подтверждено документацией dsh — пакет
   `dsh-skill-filesystem`, ранги корней 100/200/400/500 — и документацией Devin CLI).
   Туда переезжают kg-work (v2, агент-нейтральный), kg-backup, kg-regression,
   kg-graph-3d, kg-layers. Devin-специфика остаётся в `.devin/skills/knowledge-graph/`.
2. **Пользовательские скиллы collab и verify-by-spec — в `~/.agents/skills`**,
   чтобы их видели оба агента.
3. **Корневой `AGENTS.md`** заменяет `CLAUDE.md` как входную инструкцию; читается
   обеими платформами нативно и отправляет к `.windsurfrules` (dsh его нативно не
   читает).
4. **Хук guard-personal-data** переносится из `.claude/settings.json` в
   `.devin/hooks.v1.json` с двуформатным выводом (нативный `decision: block` +
   Claude-формат `permissionDecision` — каждый потребитель читает свои ключи).
5. **У dsh механизма хуков нет** (исследование app.asar v0.2.2-rc.5: пакеты
   `dsh-permission-presets`, `dsh-user-approval`, песочница с ACL; `hook packages: []`).
   Барьер для dsh мягкий: режим подтверждения команд человеком + норма kg-backup.
   Различие принято осознанно.
6. **Подпись DeepSeek в git:** `DeepSeek <noreply@deepseek.com>`.
   Раздел доски: «На DeepSeek».
7. **kg-work v2** — агент-нейтральный: впитывает work-entry (синхронизация без
   force/reset, «работа передана = коммит в удалённой ветке»), board-summary
   (read-only сводка), chat-handoff (критерии нового чата, «вне репозитория ничего
   не остаётся») из обезличенной выгрузки `agent-skills-export.7z`. Режим ревью —
   богатая версия из `.claude/commands/kg-work.md`.
8. **Удаляются:** `.claude/` целиком, `CLAUDE.md`, `.devin/config.yml` (мёртвый
   конфиг), `.devin/test_permissions.txt` (мусор), `.devin/skills/kg-work` и
   `.devin/skills/{kg-backup,kg-regression,kg-graph-3d,kg-layers}` (переехали
   в `.agents/skills`).

## Модель проверки (A+C, решение владельца)

Ревьюер — другой агент; плюс машинные сторожа общие для обоих
(check-agent-session-tree, check-board-limits, check-commit-authorship).

## Критерии приёмки

1. `/kg-work` стартует сессию любого из двух агентов без единой операционной
   ссылки на Claude (исторические реплики/архив/журнал не переписываются).
2. Хук из `.devin/hooks.v1.json` блокирует деструктивную команду — проверено
   исполнением: `docker volume prune` → deny, `docker compose ps` → pass;
   `test_guard_personal_data.py` зелёный (39 проверок).
3. `check-board-limits.mjs` зелёный с разделами «На Devin»/«На DeepSeek».
4. Норма и производные согласованы: таксономия шести системных типов
   (`technical`, `unknown`, `reality_rift`, `chromatic_maw`, `void_whisper`,
   `cosmic_abomination`) в `.windsurfrules`; пути `docs/tasks/BATCH-TEST-1-strategy.md`
   и `.\scripts\devops\backup-personal.ps1` исправлены в норме и промптах.
5. Вводный курс по обвязке — `docs/agents/SCAFFOLDING.md`.

## Что сознательно не входит

- Переписывание истории: реплики, архив доски, журнал, authorship-corrections
  остаются как есть — они описывают, что было.
- Настройка самого dsh (permission-presets, подключение к репозиторию) — отдельная
  задача с участием владельца.

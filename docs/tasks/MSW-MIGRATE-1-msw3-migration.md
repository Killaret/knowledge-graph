# MSW-MIGRATE-1: миграция тестового слоя моков на msw 3

## Статус

Бэклог. Постановка зафиксирована 2026-12-21 по результатам эксперимента Devin.
Ignore-правило Dependabot (`msw >= 3.0.0` в `.github/dependabot.yml`) стоит до закрытия этой задачи.

## Контекст

Dependabot регулярно предлагает `msw` 3.x (актуально 3.0.13). Мажор дважды откатывался
вместе с typescript 7 / eslint 10 (консолидация PR #63, затем afd843f от 2026-12-12),
но в отличие от двух других у msw 3 **нет peer-блокеров**: peers — `vite >=6`, `typescript >=5.9`
— проекту подходят. Блокер поведенческий, и 2026-12-21 он подтверждён экспериментом.

## Эксперимент 2026-12-21 (Devin)

Площадка: scratch-worktree от `origin/ai-agents` (`b383fa5`), в `frontend/package.json`
поставлено `msw ^3.0.13`, установка `--legacy-peer-deps`, прогон `vitest run`.

**Результат: 77 из 1756 тестов красные**, все — в файлах, работающих через моки API:

- `src/shared/api/graph.test.ts` (23 падения)
- `src/shared/api/links.test.ts`, `notes.test.ts`, `users.test.ts`, `sharing.test.ts`,
  `import.test.ts`, `src/entities/achievement/api/service.test.ts`

Корневой симптом одинаковый:

```
NetworkError: Cross-Origin Request Blocked: The Same Origin Policy disallows
reading the remote resource at "http://localhost:8080/api/v1/links".
```

**Диагноз: перехват запросов молча не работает** — запросы уходят в реальную сеть
(и падают о CORS/отсутствие сервера). Механика перехвата v3 несовместима с текущей
обвязкой v2: мок-сервер поднимается, но ни один handler не срабатывает. Это не
точечные правки assertions — переписывается сам слой моков.

## Объём работы

1. Разбор breaking changes msw 2 → 3 (перехват в Node: `setupServer`, `http`/`HttpResponse`,
   lifecycle-хуки в `src/shared/test-utils` и `vitest.setup`).
2. Переписывание обвязки мок-сервера и хендлеров в 7+ тестовых файлах.
3. Каждый файл сначала красный на v3, потом зелёный — это и есть доказательство миграции.
4. Полная верификация по норме: vitest 1756/1756, lint, svelte-check, check:circular, BDD-tsc.
5. Снятие ignore-правила `msw >= 3.0.0` из `.github/dependabot.yml` в том же коммите.

## Критерии приёмки

- `msw ^3` в `frontend/package.json`, vitest 1756/1756 зелёные без скипов.
- Ни одного запроса мимо моков в реальную сеть (контрольный тест с недоступным хостом).
- Ignore-правило снято, CI зелёный.

## Связанное

- `docs/tasks/FE-DEPS-106-frontend-toolchain-update.md` — первый разбор мажоров (2026-09).
- Журнал 2026-12-20/21 — откаты, ignore-правила, эксперимент мажоров.
- typescript 7 — отдельный апстрим-блокер (typescript-eslint peer `<6.1.0`), к этой задаче не относится.

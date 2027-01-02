# FB-69 — отчёт исполнителя: 404 заметки и явный переход на login

- **Автор:** владелец — прямое замечание при осмотре Personal
- **Исполнитель:** Devin
- **Ревьюер:** DeepSeek
- **Дата:** 2027-01-02
- **Источник:** прямое замечание владельца при осмотре Personal

**Реестр дефекта:** [`DEFECT-BACKLOG-1-found-defects-and-risks.md`](DEFECT-BACKLOG-1-found-defects-and-risks.md), раздел FB-69

## Краткий итог

Дефект воспроизведён на живом Personal без остановки стека: анонимный прямой переход на
несуществующий note URL давал backend 404, layout за 500 мс уводил на `/auth/login?redirect=...`,
а старый таймер страницы заметки через 4 секунды дополнительно уводил пользователя с login на `/`.
Состояние 404 не содержало явного действия входа.

Исправление следует модели PUB-1/ADR-018: публичная note detail page читается анонимно,
`/notes/new` и `/notes/{id}/edit` остаются за login guard, а private/foreign/nonexistent notes
по-прежнему неразличимо скрываются backend-ответом 404. Безусловный таймер удалён. В 404-состоянии
аноним видит пояснение, явный **Log in** с возвратом на тот же URL и **Go home**. Create child
скрыт вместе с Edit/Delete для анонимного читателя публичной заметки.

## Что изменено

- `frontend/src/routes/+layout.svelte` и `frontend/src/shared/utils/route-match.ts` — точное
  исключение только для `/notes/{id}`; create/edit не стали публичными.
- `frontend/src/routes/notes/[id]/+page.svelte` — нет автоматического перехода из 404; добавлены
  login/home actions; create-child закрыт auth-проверкой.
- `frontend/src/shared/utils/i18n/messages/notes.ts` — EN/RU тексты подсказки и кнопки home.
- `docs/product/FRONTEND_FEATURES.md` и `docs/operations/TESTING.md` — описано observable
  поведение анонимного detail и 404.
- Регрессии: `frontend/src/routes/notes/[id]/page.spec.ts`, `frontend/src/routes/layout.spec.ts`,
  `frontend/src/shared/utils/route-match.test.ts`.

## Доказательства

| Проверка | Итог |
|---|---|
| Красные регрессии до исправления | 5 failed / 16 passed: detail redirect, отсутствие `isNoteDetailPath`, отсутствие login/home actions |
| Targeted tests после исправления | 21/21 зелёные; после детерминирования layout-ожидания layout+route-match 15/15 зелёные |
| Полный frontend unit | 188 файлов, 1997/1997 зелёные |
| Статические проверки | `svelte-check` 0 errors / 0 warnings; eslint без ошибок; circular-check чистый; prettier на изменённых frontend-файлах зелёный |
| Production build | `npm run build` зелёный; только уже существующие предупреждения alias/tsconfig и large chunk |
| Мутации на реальном пути | 3/3 красные: удаление route-исключения → redirect на login; возврат таймера → `goto("/")`; удаление auth-гейта → видимый Create child у анонима |
| Живой read-only probe | dev-server текущего фронтенда против Personal backend: invalid note URL остаётся на месте дольше старой 3-секундной границы, login ведёт на `/auth/login?redirect=%2Fnotes%2F...`, home — на `/` |
| Personal-стек | не останавливался и не изменялся; запросы были read-only |

## Мутационный журнал

1. Убрано `!isNoteDetailPath(currentPath)` из layout guard — тест анонимного note detail красный:
   `goto("/auth/login?redirect=%2Fnotes%2Fnote-1")`.
2. Возвращён `setTimeout(() => goto("/"), 3000)` в 404 — тест красный: после 3,5 секунд есть
   `goto("/")`.
3. Убран auth-gate вокруг Create child — тест анонимного читателя красный: кнопка видна.

Первичная попытка мутации в конце предыдущего контекста была недействительной из-за неверного cwd
(`cp` не нашёл файл). Она не использовалась как доказательство; все три мутации выше прогнаны заново
с verified restore.

## Границы проверки

Формальный isolated e2e на `docker-compose.test.yml` не запускался: норма требует остановить
Personal перед e2e, а владелец явно попросил Personal не останавливать. Поэтому live-проверка
выполнена read-only на временном dev-server текущего фронтенда против уже запущенного Personal
backend; она не заменяет RELEASE-TEST-2/VERIFY-MASTER-1. В Personal не было доступной публичной
заметки для безопасного read-only просмотра, поэтому публичный happy-path анонимного читателя
покрыт component/unit regression, а живой probe проверял concealed 404 и навигационные действия.

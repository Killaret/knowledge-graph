# SEC-SSE-1. SSE без токена в URL: cookie/заголовок, код возврата при разрыве, без query-фолбэка

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
**Дата:** 2027-01-01
**Статус:** бэклог — после 1.0; закрыть до публичного пробного деплоя

## Зачем

Промежуточное ревью Gordon (2027-01-01, `REVIEW-FULL-1-findings.md`, п. 18, 68, 72) и
проверка на `997bfcb` подтверждают: backend после `AUD-3` больше не принимает JWT из
query, но graph-service SSE (`GET /api/v1/graph/events`) продолжает принимать
`?access_token=`, и фронтенд сам кладёт access JWT в URL EventSource. Токен попадает в
историю браузера, access-логи nginx и Referer-политику; это расхождение политики между
сервисами. Дополнительно SSE-цикл игнорирует ошибки записи в поток и может не завершаться
после разрыва клиента.

## Что подтверждено по коду

- [`services/graph-service/cmd/server/main.go`](../../services/graph-service/cmd/server/main.go)
  строка 99: `/api/v1/graph/events` регистрируется напрямую `eventsBroker.SSEHandler(cfg)`,
  без `AuthMiddleware` (комментарий в `sse.go` строки 145–147 объясняет это заголовком
  EventSource).
- [`services/graph-service/internal/api/sse.go`](../../services/graph-service/internal/api/sse.go):
  - `SSEHandler` (строки 148–207) при `cfg.SkipAuth == false` сначала вызывает
    `authenticateRequest`, а затем при отсутствии пользователя читает
    `r.URL.Query().Get("access_token")` и валидирует его `JWTSecret` (строки 153–157);
  - `authenticateRequest` (`auth.go` строки 57–71) принимает только `Authorization:
    Bearer` и `X-Internal-Auth`, cookie не читает;
  - запись событий `fmt.Fprintf(w, ...)`/`fmt.Fprint` в строках 190–203: ошибки первых
    двух записей не проверяются; при разрыве соединения цикл продолжает пытаться писать
    до следующего события/heartbeat и не снимает подписку сразу.
- Frontend [`graphEvents.ts`](../../frontend/src/shared/services/graphEvents.ts) строка 78:
  `new EventSource(\`${base}/v1/graph/events?access_token=${encodeURIComponent(token)}\`)`;
  тест `graphEvents.test.ts` строки 66–67 прямо закрепляет наличие `access_token` в URL.
- Backend уже признаёт `access_token` валидным транспортом в HttpOnly cookie
  (`backend/internal/interfaces/api/middleware/jwt.go` строки 36, 48, 78–79, 185–186);
  тот же cookie доступен на same-origin EventSource через SvelteKit-прокси
  (`frontend/src/hooks.server.ts` строки 106–135 пересылает `cookie` и добавляет
  internal-auth для SSR-прокси).

`SKIP_AUTH` в graph-service — отдельная задача [`SKIP-AUTH-1`](SKIP-AUTH-1-reduce-to-dev-only.md);
здесь он не меняется.

## Что сделать

### 1. Убрать query-токен из SSE и принимать cookie/заголовок

1. В `authenticateRequest` graph-service добавить чтение HttpOnly cookie
   `access_token` (имя то же, что в backend) и валидировать её тем же `validateJWT` с
   `JWTSecret` и требованием `token_type=access`. Порядок: `Authorization: Bearer` →
   cookie `access_token` → `X-Internal-Auth` (или эквивалент, не ослабляющий внутренний
   тракт).
2. В `SSEHandler`:
   - удалить ветку `r.URL.Query().Get("access_token")` полностью;
   - для не-`SkipAuth` запроса без валидного пользователя отвечать `401` (как сейчас),
     даже если в URL есть `access_token`;
   - не логировать query/заголовок с токеном.
3. Frontend `subscribeGraphEvents`: не добавлять `access_token` в URL EventSource.
   Браузер шлёт same-origin HttpOnly cookie сам (через `/graph-service` прокси
   SvelteKit); если EventSource открывается на другом origin — явно передать
   `withCredentials: true` или оставить только same-origin путь. Убедиться, что
   SvelteKit-прокси не подменяет/не удаляет cookie `access_token` и что при прямом
   обращении к graph-service через nginx cookie также проходит (nginx не должен
   снимать эту cookie).
4. Проверить все места, которые подписываются на SSE (home page/graph page/etc.):
   после удаления query-параметра события доставляются владельцу, reconnect работает,
   SSR/прокси не ломаются. Обновить/удалить параметр `token` в сигнатуре
   `subscribeGraphEvents`, если он больше не нужен вызывающим; все вызовы и тесты
   компилируются.

### 2. Обрабатывать ошибки записи SSE

1. Проверять ошибку каждого `fmt.Fprintf`/`Fprint` (включая `id:` и `event:`/`data:`).
   При ошибке записи немедленно выходить из цикла, вызывая `unsubscribe` через `defer`,
   не дожидаясь heartbeat.
2. Если используется `http.ResponseController`, выставить корректные write-deadline/
   обработку разрыва; не менять формат SSE-событий (`id:`, `event: graph`, `data:`).
3. Добавить тест с ResponseWriter, который возвращает ошибку на первой/второй записи:
   handler завершается без паники и подписка удаляется (subscriberCount возвращается к 0).
   **Мутация:** вернуть игнорирование ошибки — тест должен покраснеть.

### 3. Тесты и доказательство

- graph-service unit/handler:
  - `GET /api/v1/graph/events?access_token=<валидный JWT>` без cookie/заголовка → `401`;
  - тот же запрос с валидной cookie `access_token` → поток открывается и получает
    события только своего пользователя;
  - с `Authorization: Bearer` → работает как раньше (существующий тест сохранить);
  - невалидная/чужая cookie → `401`;
  - ошибка записи → handler возвращается, подписка снята;
  - `SkipAuth` тесты не ломаются (отдельная политика SKIP-AUTH-1).
- frontend unit: `graphEvents.test.ts` проверяет, что URL не содержит токен и что
  EventSource создаётся с корректным путём; обновить ожидания.
- **Мутации:** вернуть query-ветку — тест `?access_token` красный; игнорировать ошибку
  записи — тест разрыва красный. Восстановить файлы через `git checkout`.
- Прогнать релевантные Go-тесты graph-service и `npm run test:unit` (фронт), не запускать
  Personal-стек.

## Что приложить к результату

- До/после: вывод `curl` без cookie/заголовка с `?access_token` (до — поток/200, после —
  401) и с cookie (200/stream).
- Вывод тестов graph-service и фронтового unit-теста; отдельно — результат мутаций.
- Список изменённых файлов и подтверждение, что в frontend URL больше нет `access_token`.

## Что не делать

- Не менять `SKIP_AUTH`/`APP_ENV`-политику (это `SKIP-AUTH-1`) и не ослаблять её.
- Не вводить токен в query для других эндпоинтов и не «успокаивать» это одной
  Referrer-Policy.
- Не менять формат событий и контракт `X-Accel-Buffering`.
- Не запускать Personal-стек и не менять его данные.

## Критерии приёмки

1. Ни один путь graph-service SSE не принимает токен из query; запрос только с
   `?access_token=` получает `401`.
2. Браузерный EventSource аутентифицируется HttpOnly cookie `access_token` (same-origin),
   а `Authorization: Bearer` продолжает работать; чужой пользователь получает только
   свои события.
3. Frontend не помещает JWT в URL; тесты URL/событий обновлены и зелёные.
4. Ошибки записи SSE обрабатываются: handler завершается, подписка снимается; мутация с
   игнорированием ошибки красная.
5. В отчёте есть доказательства до/после и результаты тестов/мутаций; `SKIP-AUTH-1` не
   ослаблена.

## Связи

- [`SKIP-AUTH-1-reduce-to-dev-only.md`](SKIP-AUTH-1-reduce-to-dev-only.md) — `SKIP_AUTH`
  и `APP_ENV` graph-service.
- [`AUD-3-token-transport.md`](AUD-3-token-transport.md) — удаление query-токена в backend,
  чьё правило здесь распространяется на graph-service.
- [`SEC-INTERNAL-AUTH-1-graph-service-auth-boundaries.md`](SEC-INTERNAL-AUTH-1-graph-service-auth-boundaries.md) —
  разделение ключей и доверие `X-User-Id`; не смешивать с этим изменением.

# SEC-INTERNAL-AUTH-1. Границы внутренней аутентификации graph-service: ключи, `X-User-Id`, `GRAPH_SERVICE_TRUST_USER_HEADER`

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
**Дата:** 2027-01-01
**Статус:** бэклог — после 1.0; закрыть до публичного пробного деплоя

## Зачем

Промежуточное ревью Gordon (2027-01-01, `REVIEW-FULL-1-findings.md`, п. 6, 13, 20, 66–69,
110) и проверка на `997bfcb` показали, что внутренний контур graph-service принимает
`X-User-Id` при включённом `GRAPH_SERVICE_TRUST_USER_HEADER`, а этот флаг выставлен
`"true"` во всех compose-файлах (dev, personal, deploy, test), хотя код по умолчанию
`false` и документация обещает явное opt-in. Тот же внутренний токен сейчас принимается
как HMAC-ключ для JWT, а raw `X-User-Id` при утечке токена даёт подмену пользователя.
Это отдельный вопрос от `SKIP_AUTH` (SKIP-AUTH-1) и от транспорта SSE (SEC-SSE-1).

## Что подтверждено по коду

- [`services/graph-service/internal/api/auth.go`](../../services/graph-service/internal/api/auth.go):
  - `authenticateRequest` (строки 57–71) после Bearer идёт в
    `validateInternalAuthWithRequest`;
  - `validateInternalAuthWithRequest` (строки 109–130): при точном совпадении
    `X-Internal-Auth` с `cfg.InternalAuthToken` и `cfg.TrustUserHeader` возвращает
    переданный клиентом `X-User-Id` (строки 118–123); иначе пытается
    `validateJWT(token, cfg.InternalAuthToken)` (строка 129);
  - `validateInternalAuth` (строки 132–140) — отдельная функция с той же логикой, которая
    не имеет вызовов (мёртвый код по ревью);
  - gRPC-ветка `grpcAuth` (строки 144–175) повторяет доверие `x-user-id` (168–170) и
    `validateJWT(vals[0], cfg.InternalAuthToken)` (строка 175);
  - `validateJWT` (строки 73–107) требует `token_type=access` и берёт `secret` переданным
    аргументом — поэтому JWT, подписанный внутренним токеном, принимается как
    пользовательский.
- Конфиг graph-service
  [`internal/config/config.go`](../../services/graph-service/internal/config/config.go)
  строка 158: `TrustUserHeader` по умолчанию `false` из env
  `GRAPH_SERVICE_TRUST_USER_HEADER`.
- Compose-файлы на `997bfcb`:
  `docker-compose.yml:152`, `docker-compose.personal.yml:90`,
  `docker-compose.deploy.yml:149`, `docker-compose.test.yml:162` — все четыре задают
  `GRAPH_SERVICE_TRUST_USER_HEADER: "true"`.
- Backend-клиент [`backend/internal/infrastructure/graph/client.go`](../../backend/internal/infrastructure/graph/client.go)
  строки 64–69 отправляет `X-Internal-Auth` (сырой токен) и `X-User-Id` из контекста;
  frontend SSR [`hooks.server.ts`](../../frontend/src/hooks.server.ts) строки 106–135
  пересылает `authorization`/`cookie` и добавляет `x-internal-auth`, но не `x-user-id`.
- Документация [`docs/architecture/GRAPH_SERVICE_AUTH.md`](../architecture/GRAPH_SERVICE_AUTH.md)
  и `PROJECT_REVIEW_AI_AGENTS.md` описывают доверие `X-User-Id` как включаемое явно и
  только во внутренней сети; фактическая конфигурация всех контуров — `true`.

## Что сделать

### 1. Разделить назначение ключей

1. Пользовательский access JWT проверять **только** с `JWT_SECRET` и `token_type=access`.
   Внутренний токен не должен быть взаимозаменяем с ключом пользовательских JWT.
2. Внутреннюю аутентификацию разделить на два явных случая:
   - **сырой сервисный токен** (`X-Internal-Auth`) удостоверяет только сервис и не даёт
     права представлять пользователя;
   - **пользовательский контекст от сервиса** передаётся подписанным краткоживущим
     внутренним утверждением (отдельный секрет/ключ, отдельные `token_type`/`audience`,
     `user_id`, короткий срок) либо, если решено оставить `X-User-Id`, только при
     `GRAPH_SERVICE_TRUST_USER_HEADER=true` и в сети, где публичный nginx снимает
     заголовок; **выбор и обоснование зафиксировать в отчёте**.
3. Удалить `validateJWT(token, cfg.InternalAuthToken)` как способ получить пользователя;
   удалить мёртвую `validateInternalAuth` или использовать её по прямому назначению.
   Если внутренние JWT остаются — ввести отдельный ключ/секрет, не равный
   `JWT_SECRET` и не равный сырому `X-Internal-Auth`, и проверять `token_type`/`aud`.
4. Убедиться, что `JWT_SECRET`/внутренние секреты не печатаются в лог/ошибки; при пустом
   секрете внутренний тракт закрыт (401), а не работает «по совпадению пустых строк».

### 2. Привести конфигурацию контуров к безопасному умолчанию

1. Для dev, personal, deploy и test выставить
   `GRAPH_SERVICE_TRUST_USER_HEADER: "false"` (или убрать переменную) после перевода
   backend-клиента на подписанное утверждение. Исключение — только явно необходимый
   тестовый стенд, и оно должно быть названо и покрыто отдельным тестом; по умолчанию
   false.
2. Backend-клиент (`backend/internal/infrastructure/graph/client.go`) не должен
   отправлять голый `X-User-Id` при `TrustUserHeader=false`; если подписанное внутреннее
   утверждение не вводится в этой поставке — согласовать с владельцем и отразить
   остаточный риск отдельной записью, не оставляя молчаливый `true`.
3. Проверить все вызывающие graph-service: backend (рекомендации/фолбэки), frontend SSR,
   worker/фоновые задачи, тесты. Каждый получает пользовательский scope либо по своему
   JWT/cookie, либо по подписанному внутреннему утверждению; анонимный SSR не должен
   становиться чужим пользователем.
4. Публичный nginx по-прежнему обнуляет `X-Internal-Auth` и `X-User-Id`; проверить, что
   новые заголовки/утверждения также не проходят снаружи.

### 3. Тесты и доказательства

- graph-service unit/handler:
  - валидный пользовательский JWT с `JWT_SECRET` → проходит;
  - JWT, подписанный внутренним токеном (как раньше), не даёт пользовательского доступа;
  - сырой `X-Internal-Auth` + `X-User-Id` при `TrustUserHeader=false` → `401` для
    приватного графа; при `true` — только если это явно разрешённый тестовый случай;
  - подписанное внутреннее утверждение с `user_id` → доступ к данным ровно этого
    пользователя; просроченное/с неверным `aud`/типом — отказ;
  - утечка/пустой внутренний токен → отказ, без паники.
- Live-проверка (по образцу AUD-5): запрос через публичный nginx с подделанными
  `X-Internal-Auth`/`X-User-Id` не отдаёт чужих данных; browser real-auth и SSR не
  сломаны. Приложить `curl -D -` до/после.
- **Мутации:** вернуть доверие `X-User-Id` при `false`; вернуть приём JWT с внутренним
  ключом как пользовательского; вернуть `true` в compose — соответствующий тест/сторож
  обязан покраснеть.
- Прогнать релевантные `go test ./...`/`go vet ./...` в graph-service/backend и
  frontend unit; не запускать Personal-стек.

## Что приложить к результату

- Таблица «ключ/заголовок → кто выпускает → что удостоверяет → чем проверяется»;
- значения `GRAPH_SERVICE_TRUST_USER_HEADER` во всех compose и обоснование;
- результаты live-проверки через nginx и unit/integration-тестов, мутации.

## Что не делать

- Не менять `SKIP_AUTH`/`APP_ENV` (SKIP-AUTH-1) и не ослаблять проверки `AuthMiddleware`.
- Не трогать SSE-транспорт/`?access_token=` (SEC-SSE-1) в этой же задаче, кроме общего
  cookie-механизма, если он нужен как зависимость; зафиксировать пересечение.
- Не включать `GRAPH_SERVICE_TRUST_USER_HEADER=true` «просто чтобы заработало» без
  проверки всех контуров.
- Не запускать Personal-стек и не менять его данные.

## Критерии приёмки

1. Пользовательский JWT и внутренний токен разведены по ключам и назначению; сырой
   внутренний токен не даёт пользовательского доступа, JWT с внутренним ключом не
   принимается как пользовательский.
2. `GRAPH_SERVICE_TRUST_USER_HEADER` не является `true` по умолчанию ни в одном
   не-тестовом compose; если тестовый стенд требует `true`, это явное исключение с
   тестом.
3. Backend/frontend/worker сохраняют доступ к своим данным пользователя через
   утверждённый механизм; аноним не получает чужой scope.
4. Публичный nginx-периметр не пропускает подмену; live-доказательство приложено.
5. Тесты и мутации красные на возврате небезопасного поведения; `go test`/`go vet`
   зелёные; мёртвая функция удалена или обоснована.
6. Документация (`GRAPH_SERVICE_AUTH.md`, `PROJECT_REVIEW_AI_AGENTS.md`/`DEPLOY*` при
   необходимости) соответствует фактической конфигурации.

## Связи

- [`AUD-5-perimeter-separation.md`](AUD-5-perimeter-separation.md) — исходное разделение
  периметра и сознательное включение `true` в тестовом стеке; здесь устраняется
  расхождение с остальными контурами.
- [`SEC-SSE-1-sse-token-transport.md`](SEC-SSE-1-sse-token-transport.md) — cookie/SSE
  транспорт, не смешивать с моделью ключей.
- [`SKIP-AUTH-1-reduce-to-dev-only.md`](SKIP-AUTH-1-reduce-to-dev-only.md) — SKIP_AUTH и
  APP_ENV guard.

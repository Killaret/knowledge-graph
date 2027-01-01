# SEC-REDIS-1. Redis без пароля: закрыть сетевой доступ, ввести обязательную аутентификацию

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
**Дата:** 2027-01-01
**Статус:** бэклог — после 1.0; закрыть до публичного пробного деплоя

## Зачем

При разборе вопроса владельца «что мешает вызвать технические endpoint’ы напрямую»
обнаружено: Redis во всех compose-контурах запущен без аутентификации, а в deploy ещё и
опубликован на хосте (`127.0.0.1:16379:6379`). Redis — не только кеш: через него идут
очереди Asynq, служебные ключи сессий (`auth:*`: refresh-токены, blacklist,
password-reset, state/PKCE) и кеши графа/рекомендаций. Это не пользовательский scope и
не покрывается `SEC-ACCESS-1` (тот закрывал порты Postgres/Mongo/NLP и вводил токен NLP)
или `SEC-CREDS-1` (пароли/DSN/Mongo auth); нужна отдельная постановка.

## Что подтверждено по коду и compose

- [`docker-compose.yml`](../../docker-compose.yml): сервис `redis` (строки ~28–36)
  использует `image: redis:7-alpine`, публикует `127.0.0.1:16379:6379`, не задаёт
  `requirepass`/ACL/`command`; healthcheck — `redis-cli ping` без пароля.
- [`docker-compose.personal.yml`](../../docker-compose.personal.yml): `redis_personal`,
  `127.0.0.1:16380:6379`, без аутентификации.
- [`docker-compose.deploy.yml`](../../docker-compose.deploy.yml): `redis`,
  `127.0.0.1:16379:6379`, без аутентификации (при этом Postgres/Mongo/NLP/NLP-порты уже
  закрыты `SEC-ACCESS-1`; Redis остался).
- [`docker-compose.test.yml`](../../docker-compose.test.yml): `redis-test`,
  `127.0.0.1:16381:6379`, без аутентификации — явный тестовый контур, его можно оставить
  test-only с явным тестовым паролем.
- Во всех контурах DSN по умолчанию без пароля: `REDIS_URL: ${REDIS_URL:-redis:6379}`
  (dev/deploy), `redis_personal:6379`, `redis-test:6379`; конфиг клиентов не требует
  credentials.
- [`backend/internal/auth/redis_store.go`](../../backend/internal/auth/redis_store.go):
  - `RedisTokenStore` хранит в Redis `auth:blacklist:<hash>`, `auth:refresh:<hash>` с
    полями `user_id`/`created`, `auth:password_reset:<hash>` → `user_id` (строки 39–137),
    state/PKCE OAuth; пароль/сброс пароля читает `userID` из Redis
    (`auth/handler.go:604-642`).
  - `ValidatePasswordResetToken` доверяет значению ключа `auth:password_reset:*` как
    `userID`; запись в Redis с известным `user_id` (например, из refresh-ключа) позволяет
    подложить свой reset-токен и сменить пароль пользователя. Это не «просто кеш».
  - Другие потребители: Asynq-очереди задач, Redis-кеши графа/рекомендаций, счётчики
    блокировок; скомпрометированный Redis позволяет читать/менять очереди и ключи.
- Сеть: все сервисы находятся в одной compose-сети; `127.0.0.1` защищает только от
  внешнего интерфейса хоста, но не от процессов на хосте и не от других контейнеров
  этой сети. В deploy Redis опубликован на loopback хоста, значит доступен любому
  локальному процессу/пользователю хоста без пароля; при облачной VM это существенная
  граница, а не «внутренний» сервис.

## Что сделать

### 1. Включить обязательную аутентификацию Redis

1. В dev/personal/deploy включить `requirepass`/ACL для Redis (Redis 7): сильный секрет
   только из env/секрета, без значения в compose/коде и без fallback; при отсутствии
   секрета Redis не стартует / клиенты не стартуют с явной ошибкой (fail closed).
2. Все клиенты (backend, worker, graph-service, backup/CLI, если используют Redis)
   перевести на аутентифицированный `REDIS_URL`/`REDIS_PASSWORD`; убедиться, что в
   логах и ошибках пароль не печатается. Проверить, что `REDIS_URL` без credentials
   отклоняется, а не трактуется как валидный.
3. Healthcheck Redis должен работать с аутентификацией, не светя пароль в command line;
   использовать `REDISCLI_AUTH`/аналог. Проверить `docker compose config` и реальный
   старт стеков (dev/test; personal не поднимать).
4. `docker-compose.test.yml` может сохранить явный тестовый пароль (`TEST_*`/test-only),
   но он должен быть явно помечен и не совпадать с production; тестовые клиенты
   обновлены.

### 2. Убрать лишнюю host-публикацию и закрепить периметр

1. В `docker-compose.deploy.yml` убрать `ports` у Redis полностью: сервис доступен
   только внутри compose-сети; наружу данных-портов нет. Убедиться, что от этого не
   ломается healthcheck/приложение (они ходят по имени `redis:6379`).
2. В dev/personal оставить `127.0.0.1`-публикацию только если она действительно нужна
   для локальной отладки; иначе убрать. Ни в одном контуре не допускать Redis на
   `0.0.0.0`/публичном интерфейсе. Тест — не публиковать наружу.
3. Если возможно без ломки compose — изолировать Redis (и другие data-services) в
   отдельную внутреннюю сеть/сетевые сегменты, чтобы frontend/nginx не имели к нему
   прямого доступа. Если сеть остаётся общей — это осознанный остаточный риск:
   скомпрометированный контейнер сети всё ещё сможет дойти до Redis, но без пароля
   уже не сможет читать/менять данные; зафиксировать это в отчёте.
4. Проверить, что nginx не имеет маршрута к Redis/БД/NLP (сейчас `/api/`,
   `/graph-service/`, статика/health/swagger); не добавлять такой маршрут.

### 3. Проверки и мутации

- Поведенческий тест/смоук: без пароля `redis-cli`/клиент получает `NOAUTH`/отказ; с
  правильным паролем `PING`/операции работают; неверный пароль — отказ. Проверить
  `docker compose config` для deploy: у `redis` нет host-портов; для dev/personal —
  только loopback.
- Статический сторож (по образцу `check-compose-port-exposure`): падает, если Redis в
  deploy публикует host-порт или compose Redis не требует аутентификации; мутация
  «вернуть `127.0.0.1:16379`/убрать пароль» — красная.
- Unit-тест конфигурации: `REDIS_URL`/`REDIS_PASSWORD` без секрета не допускает
  passwordless-клиент; клиент с секретом подключается. Не использовать реальные секреты
  в тестах.
- Проверить, что при смене пароля/рестарте существующие данные Redis (если том сохранён)
  не теряются; для Personal-стека смену пароля/перезапуск выполнять только с владельцем
  и после бэкапа. Не удалять тома и не запускать Personal-стек в рамках задачи.

### 4. Отчёт и документация

- Обновить `.env.example`, `docs/operations/CONFIGURATION_RU.md`/EN (при наличии),
  `docs/operations/DEPLOY*`/`DOCKER.md` и `TESTING.md`: Redis требует пароль, deploy не
  публикует порт, тестовый контур — явный.
- В отчёте: какие контуры изменены, где хранится секрет, результаты проверки
  неавторизованного/авторизованного доступа, compose-config, тестов и мутаций;
  отдельно — остаточный риск общей Docker-сети.

## Что приложить к результату

- До/после: `redis-cli -h 127.0.0.1 -p 16379 ping` без пароля (до — `PONG`, после —
  `NOAUTH`/нет порта), с паролем — `PONG`.
- Вывод `docker compose -f docker-compose.deploy.yml config` для `redis` (нет `ports`)
  и dev/personal (только loopback).
- Результаты unit/static тестов и мутаций; подтверждение, что backend/worker/graph-service
  работают с аутентифицированным Redis.

## Что не делать

- Не оставлять `requirepass`/ACL пустым и не использовать дефолтный пароль; не коммитить
  секрет.
- Не удалять Redis-тома и не поднимать Personal-стек; ротацию/рестарт Personal
  согласовать с владельцем после бэкапа.
- Не заменять аутентификацию только firewall-правилом/loopback: нужны и сетевой
  периметр, и пароль.
- Не превращать Redis в публичный endpoint ради отладки; не добавлять его в nginx.
- Не менять `SEC-ACCESS-1`-порты Postgres/Mongo/NLP и NLP-токен; только сослаться.

## Критерии приёмки

1. Redis в dev/personal/deploy требует пароль/ACL; без credentials подключение
   отклоняется; пустой пароль не допускает запуск/подключение.
2. В deploy у Redis нет host-публикации; в dev/personal — только loopback (или нет
   публикации); nginx не проксирует Redis.
3. Backend, worker, graph-service и healthcheck работают с аутентифицированным Redis;
   пароль не виден в логах/командной строке.
4. Статический сторож и поведенческие тесты/мутации подтверждают защиту; документация
   и `.env.example` обновлены; Personal-стек и его данные не тронуты.
5. В отчёте честно указан остаточный риск общей compose-сети и что сделано для
   изоляции.

## Связи

- [`SEC-ACCESS-1-network-and-service-auth.md`](SEC-ACCESS-1-network-and-service-auth.md) —
  порты Postgres/Mongo/NLP и внутренний токен NLP; Redis туда не входил.
- [`SEC-CREDS-1-default-credentials-and-secrets.md`](SEC-CREDS-1-default-credentials-and-secrets.md) —
  предсказуемые пароли/DSN/Mongo auth; Redis-аутентификация не покрыта.
- [`SEC-INTERNAL-AUTH-1-graph-service-auth-boundaries.md`](SEC-INTERNAL-AUTH-1-graph-service-auth-boundaries.md) —
  разделение ключей внутреннего контура; не смешивать.
- [`CLOUD-PREP-1-cloud-deploy-blockers.md`](CLOUD-PREP-1-cloud-deploy-blockers.md) —
  публичный деплой; Redis без пароля — блокер до него.

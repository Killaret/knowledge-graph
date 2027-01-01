# BUILD-HYGIENE-1. Гигиена образов и сборок: test-seed, пины, кэш и healthcheck

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
**Дата:** 2027-01-01
**Статус:** бэклог — после 1.0; до публичного пробного деплоя

## Зачем

Аудит 2027-01-01 подтвердил набор инфраструктурных дефектов сборки и
compose. Часть из них — высокие (тестовый бинарь в production-образе,
неподходящий Playwright-образ), часть — средние и низкие (плавающие теги,
незакреплённые зависимости, плохой кэш, отсутствие healthcheck worker).
Ни один пункт не меняет бизнес-логику, но влияет на воспроизводимость,
безопасность поставки и скорость диагностики. Отдельно отмечены случаи,
где аудит был неточен: их не надо «исправлять» по ложной тревоге.

## Подтверждённые факты и границы

### 1. `test-seed` попадает в production-образ `server`

[`backend/Dockerfile`](../../backend/Dockerfile) собирает `test-seed`
строкой 9 и копирует его в стадию `server` строкой 22. Тестовый стек
использует этот образ и `docker exec kg-test-backend ./test-seed`:
[`scripts/testing/seed-test-data.ps1`](../../scripts/testing/seed-test-data.ps1)
строка 91 и
[`seed-test-data.sh`](../../scripts/testing/seed-test-data.sh)
строка 87; `backend-test` собирает target `server`
([`docker-compose.test.yml`](../../docker-compose.test.yml), строки 87–92).
Значит, просто удалить `test-seed` нельзя — сломается сидинг тест-стека.
Нужен отдельный тестовый target или иной механизм доставки сидера
только в тестовый образ.

### 2. Playwright-образ: несовпадение версий есть, но файл не используется

[`Dockerfile.frontend-test`](../../Dockerfile.frontend-test) основан на
`mcr.microsoft.com/playwright:v1.40.0-jammy`, тогда как
[`frontend/package-lock.json`](../../frontend/package-lock.json) фиксирует
`@playwright/test`/`playwright` `1.66.0`. **Однако** по compose и workflows
этот Dockerfile не вызывается: `frontend-test` в
[`docker-compose.test.yml`](../../docker-compose.test.yml) (строки 182–190)
собирается из `frontend/Dockerfile`. Упоминания остались в исторических
разборах DEPENDABOT-4. Поэтому утверждение «текущие контейнерные тесты
уже идут на неподходящем браузере» не подтверждается; риск — в мёртвом
файле, который могут включить позже. Нужно решение: удалить файл как
неиспользуемый или синхронизировать его с версией клиента и явно
подключить только тестовым контуром.

### 3. Плавающие теги

- Dockerfiles: `golang:1.26-alpine` и `alpine:3.19`
  ([`backend/Dockerfile`](../../backend/Dockerfile) строки 1 и 16;
  [`services/graph-service/Dockerfile`](../../services/graph-service/Dockerfile)
  строки 1 и 12), `node:24-alpine`
  ([`frontend/Dockerfile`](../../frontend/Dockerfile) строки 2 и 35),
  `python:3.11-slim`
  ([`nlp-service/Dockerfile`](../../nlp-service/Dockerfile) строки 2 и 46).
- Compose-сервисы: `pgvector/pgvector:pg16`, `redis:7-alpine`, `mongo:7`,
  `nginx:alpine` — теги мажорных линий без патча/дайджеста.
- [`docker-compose.deploy.yml`](../../docker-compose.deploy.yml) для пяти
  приложений по умолчанию берёт `:${KG_IMAGE_TAG:-main}`: строки 71, 97,
  139, 175, 212. Это особенно опасно для deploy: без явной переменной
  разворачивается плавающая ветка `main`, а не проверенный выпуск.

### 4. Незакреплённые Python-зависимости

[`nlp-service/Dockerfile`](../../nlp-service/Dockerfile) строка 20
устанавливает `torch` без версии, строка 23 — `transformers`, `tqdm`,
`scikit-learn`, `scipy`, `sentencepiece` без версий; часть остальных
зависимостей закреплена в
[`nlp-service/requirements.txt`](../../nlp-service/requirements.txt).
`--no-deps sentence-transformers==5.6.0` делает ручной набор
транзитивных пакетов особенно чувствительным к дрейфу.

### 5. Плохой порядок кэша backend

[`backend/Dockerfile`](../../backend/Dockerfile) делает `COPY . /app`
(строка 3) **до** `go mod download` (строка 5) и сборки. Любое изменение
файла в контексте инвалидирует слой зависимостей; [`.dockerignore`](../../.dockerignore)
есть, но контекст всё равно шире необходимого. Для сравнения,
graph-service сначала копирует `go.mod`/`go.sum` и только затем исходники
(строки 7–9 своего Dockerfile).

### 6. Healthcheck worker и NLP

- `worker` в [`docker-compose.yml`](../../docker-compose.yml) (строки
  171–209), `worker_personal` в
  [`docker-compose.personal.yml`](../../docker-compose.personal.yml)
  (строки 147–186) и `worker` в
  [`docker-compose.deploy.yml`](../../docker-compose.deploy.yml)
  (строки 174–208) не имеют `healthcheck`.
- `worker-test` в [`docker-compose.test.yml`](../../docker-compose.test.yml)
  **уже** имеет healthcheck `pgrep -f 'worker'` (строки 270–275) — это
  опровергает обобщение «worker без healthcheck везде»; нужно привести
  остальные контуры к этой проверке.
- В [`nlp-service/Dockerfile`](../../nlp-service/Dockerfile) строка 76
  задаёт `HEALTHCHECK ... --start-period=600s`; в compose у nlp стоит
  `start_period: 180s` (например, `docker-compose.yml` строка 79). Дефект
  относится только к standalone-образу; compose уже использует 180 с.
  Нужно согласовать значение и объяснить, почему оно такое.

## Что сделать

1. **Развести production и test-сидинг.** Добавить отдельную стадию
   (например, `server-test`) с `test-seed` и переключить `backend-test` на
   неё, либо иной явный способ доставки сидера только тестовому контуру.
   В production-стадии `server` не должно быть `test-seed`; `server`,
   `worker`, `seed`, `cli` и миграции собираются и работают как раньше.
   Проверить машинно/в образе отсутствие `test-seed` и успешный сидинг
   тест-стека.

2. **Решить судьбу `Dockerfile.frontend-test`.** Если файл не нужен —
   удалить и убрать/обновить ложные ожидания в разборах; если нужен —
   синхронизировать базовый образ Node/Playwright с фактическим
   `frontend/package-lock.json` (`1.66.0`) и держать это тестовым target.
   Не оставлять старый образ как «резервный» без проверки. В отчёте
   указать, что сейчас контейнерные e2e используют `frontend/Dockerfile`.

3. **Закрепить образы.**
   - Базовые образы Dockerfiles — с конкретным патчем и/или digest;
   - инфраструктурные образы compose (`pgvector`, `redis`, `mongo`,
     `nginx`) — с закреплёнными версиями, а не только мажорной линией;
     учитывать совместимость с текущими тестами;
   - `docker-compose.deploy.yml` не должен по умолчанию подставлять
     `main`: `KG_IMAGE_TAG` обязателен и должен указывать на выпущенный
     проверенный тег/дайджест. Ошибка при отсутствии тега должна быть
     явной.
   - Зафиксировать выбранные пины в документации или в самих манифестах;
     обновление — отдельной задачей, не «последний тег».

4. **Закрепить Python-зависимости NLP.** Внести точные версии
   `torch`, `transformers`, `tqdm`, `scikit-learn`, `scipy`,
   `sentencepiece` (и необходимые транзитивные) в requirements/constraints
   с учётом совместимости с `sentence-transformers==5.6.0`, убрать
   плавающую установку в Dockerfile. Проверить сборку и offline-загрузку
   модели; зафиксировать результат `pip freeze`/lock для воспроизводимости.

5. **Улучшить кэш backend-сборки.** Сначала копировать `backend/go.mod` и
   `backend/go.sum`, выполнять `go mod download`, затем копировать
   исходники и конфигурационные файлы, необходимые стадиям. Убедиться, что
   `.dockerignore` исключает лишнее и не ломает доступ к нужным файлам.
   Критерий: повторная сборка после изменения только Go-кода не
   перескачивает модули; контекст не содержит лишних больших каталогов.

6. **Добавить healthcheck worker в dev/personal/deploy.** Использовать
   проверку процесса, аналогичную `worker-test` (`pgrep -f 'worker'` или
   более точную), с интервалом/таймаутом в стиле test-стека. Проверить,
   что healthcheck действительно краснеет при остановленном/зависшем
   worker (мутация: удалить процесс/подменить команду) и не путает
   worker с другим процессом.

7. **Согласовать NLP healthcheck.** Привести standalone `HEALTHCHECK` в
   [`nlp-service/Dockerfile`](../../nlp-service/Dockerfile) к 180 с
   (как в compose) либо обосновать другое значение с учётом времени
   загрузки модели; повторить проверку, что контейнер не считается
   healthy до готовности. Не ухудшать время обнаружения падения.

8. **Проверки и доказательства.** Добавить/расширить тесты:
   - статическая проверка, что production-target не содержит `test-seed`,
     а тестовый target содержит и сидинг работает;
   - поиск неподвижных/запрещённых тегов и `:-main` в deploy (мутация
     возвращает тег — тест краснеет);
   - проверка закреплённых версий NLP (например, `pip freeze`/статический
     разбор Dockerfile);
   - healthcheck-тест worker для не-тестовых compose/запуска;
   - фиксация кэш-эффекта: сравнение логов/времени сборки до и после без
     ложного требования к абсолютному времени.
   Полный регресс не запускать без запроса; достаточно релевантных
   тестов и сборок, отчёт — в review-findings.

## Что не делать

- Не удалять `test-seed` без замены тестовому сидингу и без проверки
  `seed-test-data.*`.
- Не менять `frontend-test`-сборку, скрывая реальную проблему: сначала
  подтвердить, что файл не используется (это уже проверено на 2027-01-01),
  и только потом удалять/обновлять.
- Не закреплять образы «просто в последний тег» без проверки; не
  ломать воспроизводимость тест-стека и существующие модели.
- Не включать в эту задачу `autopush.sh`-зависимость от GNU-утилит
  (низкая находка, отдельное решение о переносимости) и логику доступа к
  данным — для неё есть [`DATA-SCOPE-1`](DATA-SCOPE-1-note-repository-boundaries.md).
- Не поднимать Personal-стек и не менять его тома.

## Критерии приёмки

1. Production-стадия `server` не содержит `test-seed`; тестовый образ
   содержит его и `seed-test-data.ps1`/`.sh` успешно создают тестового
   пользователя. Все прежние target-сборки зелёные.
2. `Dockerfile.frontend-test` либо удалён, либо синхронизирован с
   Playwright/клиентом и покрыт проверкой; в отчёте зафиксировано, что
   сейчас e2e используют `frontend/Dockerfile`.
3. Базовые/инфраструктурные образы закреплены (тег+digest или явная
   патч-версия); deploy не имеет дефолта `main`, а без `KG_IMAGE_TAG`
   явно отказывает до запуска.
4. Все прямые Python-зависимости NLP, включая `torch` и пять пакетов
   из строки 23, имеют закреплённые версии; сборка и smoke NLP проходят,
   состав зависимостей воспроизводим.
5. Backend-сборка копирует модули до `go mod download`; повторная сборка
   после изменения исходников не перекачивает зависимости, контекст
   уменьшен, нужные файлы доступны.
6. Worker имеет healthcheck в dev/personal/deploy, проверка ловит
   неработающий worker; NLP standalone healthcheck согласован с compose
   (180 с) или обоснован.
7. Новые проверки и мутации проходят; в отчёте перечислены изменённые
   Dockerfile/compose, результаты сборок и тестов, а также честно указаны
   оставшиеся плавающие версии, если их нельзя закрепить сейчас.

## Связи

- [`SEC-CREDS-1`](SEC-CREDS-1-default-credentials-and-secrets.md) —
  секреты и обязательные переменные при сборке/запуске;
- [`SEC-ACCESS-1`](SEC-ACCESS-1-network-and-service-auth.md) — порты и
  токен NLP;
- [`DATA-SCOPE-1`](DATA-SCOPE-1-note-repository-boundaries.md) — отдельная
  задача по репозиторию заметок;
- [`BOARD-LIMITS-1`](BOARD-LIMITS-1-return-to-3-and-5.md) и
  [`RULES-UNIFY-1`](RULES-UNIFY-1-rules-single-source.md) — соседние
  после-1.0 задачи, не смешивать изменения;
- [`.windsurfrules`](../../.windsurfrules) — Docker и тестирование;
- [`docs/operations/TESTING.md`](../operations/TESTING.md) — описание
  тест-стека и healthcheck.

# NLP-SCORES-1. Одна шкала similarity/keywords и обязательный cosine-guard в normalize

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
**Дата:** 2027-01-01
**Статус:** бэклог — после 1.0

## Зачем

Промежуточное ревью Gordon (2027-01-01, `REVIEW-FULL-1-findings.md`, п. 3 первого прохода,
36) и код на `997bfcb` показывают два несогласованных контракта NLP-сервиса:

1. `/similarity` переводит косинус из `[-1,1]` в `[0,1]` формулой `(s+1)/2`, а
   `/extract_keywords` клампит исходный косинус в `[0,1]` без перевода. Два сервисных
   score называют «similarity/weight», но живут на разных шкалах; это влияет на
   link-weight, gamma/recommendations и на пороги, использующие weights.
2. При вызове `normalize` без `embed_fn` cosine-guard молча выключается
   (`embed_fn is None`), и семантическая проверка не выполняется. В продакшене функция
   передаётся, но API/тесты допускают небезопасный режим без явного решения.

Это не блокер публичного деплоя, но должно быть закрыто до того, как на результаты
keyword/semantic весов будут опираться новые фичи.

## Что подтверждено по коду

- [`nlp-service/app/nlp_utils.py`](../../nlp-service/app/nlp_utils.py):
  - `extract_keywords` — строка 363: `weight = max(0.0, min(1.0, float(score)))`, где
    `score` — косинус из `sims` (строки 353–356), т.е. отрицательные значения просто
    обнуляются, положительные остаются как есть;
  - `_cosine_similarity` — строка 386: `return max(0.0, min(1.0, (similarity + 1.0) / 2.0))`;
  - `compute_similarity` — строки 395–401 использует `_cosine_similarity`.
- [`nlp-service/app/core/normalization.py`](../../nlp-service/app/core/normalization.py):
  - `embed_fn: Optional[EmbedFn] = None  # None disables the cosine guard` (строка 61);
  - `_guard_cosine` строки 191–196: при `embed_fn is None` возвращает `None`, проверка
    не выполняется.
- Потребители: `backend/internal/application/recommendation/keyword_similarity.go`
  (weighted_jaccard/cosine используют weights), `backend/internal/infrastructure/nlp/client.go`
  (`Similarity` комментарий «косинусная близость [0, 1]», `ExtractKeywords` возвращает
  `weight`), `backend/internal/application/linkweight/service.go` (weight = similarity).
  Поэтому смена шкалы — не косметика: нужны анализ влияния и фиксация решения.

## Что сделать

### 1. Зафиксировать единый контракт score

1. В `docs/architecture/` (NLP/ARCHITECTURE_SUMMARY или профильный документ) и в
   `nlp-service/openapi.yaml` явно описать шкалу:
   - что возвращает `/similarity` (сейчас `(cos+1)/2`, `[0,1]`);
   - что означает `weight` в `/extract_keywords` и как он используется backend’ом
     (weighted_jaccard/cosine, link weight, gamma).
2. Выбрать и реализовать одно согласованное преобразование:
   - либо `extract_keywords` использует ту же `[0,1]`-нормализацию `(cos+1)/2`, что и
     `/similarity` (с обновлением потребителей/порогов, если они ожидают clamped cosine);
   - либо `/similarity` и keywords приводятся к другому единому контракту, но без
     «двух шкал под одним именем».
   Решение обосновать замером на существующем корпусе/юнит-примерах: как меняются
   ранжирование keywords, weighted_jaccard/cosine, link weight/gamma пороги; если
   меняется поведение рекомендаций — зафиксировать в отчёте и не менять пороги
  Production молча.
3. Обновить/добавить тесты на граничные значения: cos = -1, 0, +1 для `extract_keywords`
   и `/similarity`; для весов keywords проверить, что они лежат в `[0,1]` и согласованы
   с объявленной шкалой. При изменении шкалы — обновить ожидания существующих тестов
   осознанно, а не подгонкой.

### 2. Сделать cosine-guard обязательным (fail-closed)

1. В `normalize`/`_guard_cosine` запретить молчаливый пропуск проверки: если
   `embed_fn` отсутствует, либо возвращать явную ошибку/`422` (в API), либо требовать
   явный opt-out только для тестов/отдельного режима с громким флагом. В production
   вызов без `embed_fn` должен быть невозможен.
2. В `main.py` убедиться, что все пути `/normalize` передают `embed_fn`; если функция
   используется вне FastAPI, дать явный параметр `skip_guard` только для unit-тестов с
   документированием.
3. Тесты: `normalize` без `embed_fn` → отказ (или явно обозначенный opt-out-путь не
   используется в production wiring); с `embed_fn` guard работает (низкий cosine →
   отказ/пересчёт по текущей логике). **Мутация:** вернуть `None`/молчаливый пропуск —
   тест должен покраснеть.

### 3. Проверки

- `cd nlp-service && pytest tests/ -q` (учитывать известные плавающие perf-тесты
  `test_chunking.py`: отдельно назвать их в отчёте, не выдавать за регрессию задачи).
- Релевантные Go-тесты backend (client/keyword/linkweight), если меняется шкала или
  контракт ответа.
- В отчёте — таблица «до/после» для score на примерах и явное решение по порогам.

## Что не делать

- Не менять модель эмбеддингов и не перепрошивать векторы в этой задаче.
- Не менять пороги gamma/рекомендаций молча; если замер требует смены — отдельным
  решением с записью в `DECISIONS.md`/постановке.
- Не трогать auth/порты NLP (SEC-ACCESS-1) и не поднимать Personal-стек.
- Не «стабилизировать» плавающие perf-тесты удалением проверок; это отдельная тема.

## Критерии приёмки

1. У similarity и keyword weight один документированный контракт; в коде нет двух
   несогласованных шкал под одним смыслом. Тесты на граничные значения подтверждают
   контракт.
2. Влияние на потребителей измерено и описано; если поведение меняется, это видимо в
   тестах и отчёте, а не скрыто.
3. `normalize` без `embed_fn` не проходит молча в production-пути; есть явный отказ или
   документированный opt-out только для тестов; мутация снятия guard красная.
4. `pytest` (и релевантные Go-тесты, если затронуты) зелёные с честным списком
   известных perf-флаков; документация/OpenAPI синхронизированы.

## Связи

- [`NLP-3-nlp-service-structure-review.md`](NLP-3-nlp-service-structure-review.md) —
  устройство NLP-сервиса и вызывающие.
- [`MODEL-2-CAL-2-gamma-v1-policy.md`](MODEL-2-CAL-2-gamma-v1-policy.md) — пороги gamma,
  которые нельзя менять молча.
- [`SEC-ACCESS-1-network-and-service-auth.md`](SEC-ACCESS-1-network-and-service-auth.md) —
  сетевая/auth-граница NLP, уже закрывается отдельно.

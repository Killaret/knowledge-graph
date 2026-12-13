# JAVA-REVIEW-1. Архитектурная подготовка к ревью `source-text-handler`

**Статус:** основной текст — подготовка к ревью владельца; §7.9 — отдельная сессия независимой проверки, не решение о приёмке.

**Ветка:** `origin/java-source-text-handler`  
**Коммит:** `441151f10115d07305892f72909dbf5af61f3a22` (`441151f`, 2026-12-04)  
**Локальный код ветки:** worktree `D:\kg-build-cache\java-source-text-handler-441151f` (detached HEAD на `441151f`) на машине владельца  
**ТЗ:** [`TZ-Java-source-text-handler-2026-08-30.md`](../../TZ-Java-source-text-handler-2026-08-30.md), статус «согласовано, ожидает реализации»; blob одинаков в `main`, `ai-agents` и `java-source-text-handler`.  
**Дополнительная интеграционная постановка:** `SMART-CREATE-1` в `origin/ai-agents`: контракт Java берётся буквально из ТЗ §§3/4/11, Go под расходящийся Java-код не подстраивается.

> Порядок чтения: разделы 1–3 — ожидаемая архитектура из ТЗ и роли anti-corruption layer. Разделы 4–6 — фактическая архитектура ветки. Раздел 7 — сравнение архитектурного ключа Java-сервиса и backend Knowledge Graph. Таблица в разделе 8 — только стыковочная карта фактов, без severity и без разбора дефектов.

### 0.1. Легенда к схемам

Русский референс к терминам на диаграммах — одним словом:

| Термин | Читать как |
|---|---|
| ACL | Прослойка |
| Facade | Фасад |
| Gateway | Шлюз |
| Validation | Валидация |
| Inbound | Вход |
| Outbound | Выход |
| Core | Ядро |
| Adapter | Адаптер |
| Port | Порт |
| Batch | Пакет |
| Heartbeat | Пульс |
| Liveness | Живость |
| Readiness | Готовность |
| SMART | Годный |
| RAW | Карантин |
| Worker | Обработчик |
| Pipeline | Конвейер |
| Contract | Контракт |
| Use case | Сценарий |
| Composition root | Сборка |
| Retry | Повтор |
| Circuit breaker | Предохранитель |

---

## 1. Системная архитектура по ТЗ и замыслу ACL

### 1.1. Роль сервиса в проекте

`source-text-handler` по ТЗ — не просто чанкер. В продуктовой архитектуре это **интеграционный bounded context** и **anti-corruption layer (ACL)** между внешним миром и ядром Knowledge Graph.

Он должен:

1. принять внешний ненадёжный источник: текст, URL, файл; в перспективе — Telegram и другие интеграции;
2. перевести его в канонический внутренний контракт проекта;
3. отсечь опасное и невалидное до ядра: схема, размер, тип, SSRF, encoding, невалидный контент;
4. отсечь семантический мусор до ядра: boilerplate, обрывки, бессвязные фрагменты, неполные предложения;
5. вернуть ядру два безопасных потока:
   - `SMART` чанки — готовые канонические заметки через backend;
   - `RAW` чанки — карантин с метриками, не заметки;
6. изолировать технические сбои внешнего мира: retry, circuit breaker, timeout, структурные ошибки, correlation id.

Ядро Go остаётся владельцем бизнес-инвариантов: пользователь и авторизация, persistence, статус задачи, NLP pipeline, рекомендации, связи, graph/outbox/cache. ACL не должен «протаскивать» внутрь модели Telegram, HTML, Tika, Redis или HTTP — только переведённые контракты.

### 1.2. Контекстная диаграмма потоков

```mermaid
flowchart LR
    subgraph SRC["Внешние источники"]
        UI["Web UI<br/>Умное создание"]
        TG["Telegram<br/>будущая интеграция"]
        OTHER["Другие внешние<br/>источники"]
    end

    subgraph EDGE["Пользовательский край Knowledge Graph"]
        FE["SvelteKit frontend"]
        GOAPI["Go API<br/>POST /api/v1/import/document<br/>GET availability/status"]
    end

    REDIS[("Redis<br/>plain JSON lists")]

    subgraph ACL["Java source-text-handler — ACL / facade / validation layer"]
        IN["Inbound queue adapter<br/>BLPOP import:document:pending"]
        VAL["Protocol + security validation<br/>schema, size, type, SSRF, encoding"]
        P1["Pass 1: parser + structure map<br/>Tika, headings, paragraphs, sentences"]
        P2["Pass 2: coherence map<br/>keywords, punctuation, cohesion, repetition"]
        SCORE["Smart gate<br/>score, hard rules, title generation"]
        SPLIT["Split decision<br/>SMART notes / RAW quarantine"]
        BATCH["Backend batch client<br/>POST /api/v1/import/batch"]
        OUT["Result publisher<br/>RPUSH import:responses:pending"]
        STATE["Idempotency state<br/>event_id claim/result"]
        LIVE["Listener heartbeat<br/>source-text-handler:alive"]
    end

    subgraph CORE["Ядро Knowledge Graph"]
        BEP["Go batch/import endpoint"]
        NOTES["Note domain + PostgreSQL"]
        WORKER["Go worker<br/>document result reader"]
        STATUS["Import status cache<br/>task_id = correlation_id"]
        NLP["Asynq/NLP pipeline<br/>keywords, embeddings, links, recommendations"]
    end

    UI --> FE --> GOAPI
    TG -. "future source-specific adapter" .-> GOAPI
    OTHER -. "future adapters" .-> GOAPI

    GOAPI -->|"validate auth/input; RPUSH task §3"| REDIS
    REDIS -->|"BLPOP plain JSON task"| IN
    IN --> VAL --> P1 --> P2 --> SCORE --> SPLIT

    SPLIT -->|"SMART chunks only"| BATCH
    BATCH -->|"canonical title/content/type/metadata<br/>Bearer user JWT"| BEP
    BEP --> NOTES
    BEP --> NLP

    SPLIT -->|"RAW chunks + metrics<br/>do not create notes"| OUT
    BATCH -->|"created note ids / item errors"| OUT
    OUT -->|"RPUSH result §4"| REDIS
    REDIS -->|"BLPOP result"| WORKER
    WORKER --> STATUS
    GOAPI --> STATUS

    IN --- STATE
    IN --- LIVE
```

### 1.3. Что именно является anti-corruption layer

| Функция ACL | Проявление в этом сервисе | Что не должно попадать в ядро |
|---|---|---|
| Translation / translation map | `FILE/URL/TEXT` → `ParsedDocument` → `DocumentChunk` → canonical note item; результат → `ImportResult` | Модели Telegram, HTML DOM, Tika metadata, Redis JSON, HTTP DTO |
| Facade / gateway | Один вход для document-import, единый результат и correlation id | Разрозненные протоколы источников внутри Go core |
| Validation layer | JSON schema, типы, размеры, content-type, encoding, обязательные поля | Мусорные/битые запросы и частично применимые данные |
| Security boundary | SSRF policy, запрет private/link-local, redirect policy, size limits, no secret logging | SSRF, internal network scan, утечка JWT/base64 в логи |
| Semantic quality gate | structure map, coherence map, smart score, hard rules | Boilerplate, меню сайтов, обрывки, несвязный текст как заметки |
| Failure isolation | retry/circuit breaker на backend write, structured PARTIAL/FAILED, timeout на стороне Go | Падение ядра из-за внешнего сайта или тяжёлого файла |
| Observability boundary | correlation id/event id, метрики качества, health/liveness/readiness | Необъяснимые пустые импорты и потерянные задачи |

### 1.4. Распределение ответственности между Java ACL и Go core

```mermaid
flowchart TB
    subgraph JAVA_OWN["Java ACL владеет"]
        J1["Извлечение контента<br/>file/url/text"]
        J2["Очистка и структурирование<br/>heading/paragraph/sentence"]
        J3["Когезия, punctuation, keywords<br/>smart_score, hard rules"]
        J4["Решение SMART vs RAW"]
        J5["Title candidates"]
        J6["Идемпотентность обработки event_id"]
        J7["Валидация внешнего источника<br/>и SSRF policy"]
    end

    subgraph CONTRACT["Канонический контракт"]
        C1["Task §3<br/>import:document:pending"]
        C2["Batch notes<br/>POST /api/v1/import/batch"]
        C3["Result §4<br/>import:responses:pending"]
        C4["Heartbeat<br/>source-text-handler:alive"]
    end

    subgraph GO_OWN["Go core владеет"]
        G1["Authentication/authorization<br/>и пользовательский JWT"]
        G2["Persistence notes/import status"]
        G3["Post-processing<br/>ExtractKeywords, ComputeEmbedding,<br/>NormalizeNote, RecalculateLinkWeights"]
        G4["Recommendations, links, graph,<br/>outbox, SSE/cache"]
        G5["Raw chunks reprocessing<br/>отдельной задачей"]
        G6["User-facing status/polling"]
    end

    JAVA_OWN --> CONTRACT --> GO_OWN
```

---

## 2. Внутренняя архитектура Java-сервиса, которая следует из ТЗ

ТЗ фактически описывает hexagonal/clean architecture внутри Java-сервиса: внешние адаптеры снаружи, use case в application, независимые правила качества в domain.

```mermaid
flowchart TB
    subgraph ADAPTERS_IN["Inbound adapters / infrastructure"]
        RIN["Redis inbound adapter<br/>BLPOP import:document:pending"]
        HTTPHEALTH["HTTP health adapter<br/>/health, /health/liveness,<br/>/health/readiness"]
        FUTURETG["Future Telegram adapter<br/>optional, outside MVP"]
    end

    subgraph PORTS["Application ports"]
        PIN["InboundQueuePort"]
        POUT["OutboundQueuePort"]
        PNOTE["NoteCreatorPort<br/>preferably BatchNoteCreatorPort"]
        PSTATE["ImportStateRepository"]
        PLIVE["LivenessPort"]
    end

    subgraph APP["Application layer"]
        UC["ImportDocumentHandler<br/>use case orchestration"]
        TX["Idempotency/claim lifecycle<br/>claim → process → publish → mark"]
    end

    subgraph DOMAIN["Domain services and value objects"]
        VT["ImportTask / ImportResult<br/>DocumentChunk / ImportOptions<br/>TaskType / Link"]
        DP["DocumentParser interface"]
        CS["ChunkingStrategy interface"]
        SM["StructureMapBuilder<br/>sections/headings/sentences"]
        CM["CoherenceAnalyzer<br/>keywords/cohesion/repetition"]
        SG["SmartScorer<br/>weights, penalties, hard rules"]
        TG["TitleGenerator"]
        UV["UrlPolicy / SSRF validator"]
    end

    subgraph ADAPTERS_OUT["Outbound adapters / infrastructure"]
        TIKA["TikaDocumentParser"]
        TXT["TextDocumentParser"]
        CHUNK["Hybrid semantic chunker"]
        REDISOUT["Redis result publisher"]
        REDISSTATE["Redis state repository"]
        HEART["Redis heartbeat writer"]
        HTTPBATCH["Go backend batch client<br/>/api/v1/import/batch"]
        RESIL["Retry + circuit breaker<br/>Resilience4j"]
    end

    RIN --> PIN
    PIN --> UC
    UC --> TX
    UC --> DP
    UC --> CS
    UC --> SG
    UC --> PNOTE
    UC --> POUT
    UC --> PSTATE
    UC --> PLIVE

    DP -.implemented by.-> TIKA
    DP -.implemented by.-> TXT
    CS -.implemented by.-> CHUNK
    POUT -.implemented by.-> REDISOUT
    PSTATE -.implemented by.-> REDISSTATE
    PLIVE -.implemented by.-> HEART
    PNOTE -.implemented by.-> HTTPBATCH
    HTTPBATCH --> RESIL

    VT --- UC
    SM --> SG
    CM --> SG
    UV --> UC
    TG --> SG
```

### 2.1. Ключевые инварианты постановки

1. **SMART-only в ядро.** В `POST /import/batch` уходят только чанки, прошедшие score/hard rules.
2. **RAW никогда не становятся заметками.** Они возвращаются в `ImportResult.raw_chunks[]` с метриками.
3. **Links не создаются Java.** `links` всегда пустой массив в §4.
4. **Один документ — сквозная трассировка.** `event_id` для idempotency, `correlation_id` для статуса.
5. **Backend остаётся владельцем post-processing.** Java проверяет факт/признак постановки, но не ставит NLP-задачи сама.
6. **Listener availability — сигнал живого цикла чтения**, а не просто живого процесса.

---

## 3. Ожидаемый end-to-end sequence

```mermaid
sequenceDiagram
    autonumber
    participant U as User/Frontend
    participant G as Go API /import/document
    participant R as Redis
    participant J as Java source-text-handler ACL
    participant B as Go /api/v1/import/batch
    participant D as PostgreSQL + NLP pipeline
    participant W as Go worker/result reader

    U->>G: POST /api/v1/import/document (TEXT/URL/FILE)
    G->>R: EXISTS source-text-handler:alive

    alt listener is not alive
        G-->>U: 503 source_text_handler_unavailable
    else listener is alive
        G->>G: validate auth, input type, size, URL policy
        G->>R: RPUSH import:document:pending task§3
        G-->>U: 202 {task_id = correlation_id}

        loop listener heartbeat
            J->>R: SET source-text-handler:alive now EX 15
        end

        J->>R: BLPOP import:document:pending
        J->>R: SET import:event:{event_id} processing NX EX
        J->>J: validate schema/content/URL/SSRF
        J->>J: parse document and build structure map
        J->>J: build coherence map and metrics
        J->>J: split chunks into SMART/RAW
        J->>J: generate titles for SMART chunks

        alt smart chunks exist
            J->>B: POST /api/v1/import/batch<br/>Bearer user JWT, canonical items
            B->>D: save notes + enqueue keywords/embedding/normalize/link weights/recommendations
            B-->>J: created/failed items + post-processing evidence
        end

        J->>R: RPUSH import:responses:pending result§4<br/>COMPLETED/PARTIAL/FAILED, note_ids, raw_chunks, links=[], errors
        W->>R: BLPOP import:responses:pending
        W->>W: map result by correlation_id
        W->>G: store status done/failed, notes, raw_chunks_count, errors
        U->>G: GET /api/v1/import/{task_id}/status
        G-->>U: owner-only task status
    end
```

---

## 4. Фактическая архитектура реализации на `441151f`

### 4.1. Runtime/component diagram

```mermaid
flowchart TB
    MAIN["Main.java"] --> CFG["AppConfig<br/>manual constructor wiring"]

    CFG --> RC["Lettuce RedisClient"]
    CFG --> OM["Jackson ObjectMapper<br/>snake_case, ignore unknown fields"]
    CFG --> HC["HealthCheckService<br/>com.sun.net.httpserver :8081"]
    CFG --> WT["worker Thread<br/>async-worker"]

    WT --> INA["AsynqInboundAdapter"]
    INA -->|"BLPOP import:document:pending"| REDIS[("Redis")]
    INA --> IH["ImportDocumentHandler"]

    IH --> STATE["RedisImportStateRepository<br/>import:event:{eventId}<br/>claim TTL 60s, result TTL 7d"]
    IH --> PF["ParserFactory"]
    PF -->|FILE/URL| TIKA["TikaDocumentParser<br/>AutoDetectParser"]
    PF -->|TEXT| TXT["TextDocumentParser"]
    TIKA --> UV["UrlValidator"]
    TXT --> UV

    IH --> CH["HybridChunker<br/>paragraphs + BreakIterator<br/>word sliding window + overlap"]
    CH --> CHUNKS["List&lt;DocumentChunk&gt;"]

    IH --> RNC["ResilientNoteCreator<br/>Resilience4j Retry + CircuitBreaker"]
    RNC --> NCC["NoteCreatorHttpClient"]
    NCC -->|"POST /api/v1/notes<br/>once per chunk<br/>Bearer JWT"| GO["Go backend"]

    IH --> OUTA["AsynqOutboundAdapter"]
    OUTA -->|"RPUSH import:responses:pending"| REDIS

    HC --> H1["GET /health"]
    HC --> H2["GET /health/liveness"]
    HC --> H3["GET /health/readiness<br/>Redis ping"]

    subgraph UNUSED["Present but not wired into use case"]
        CV["ChunkValidator"]
        LD["LinkDetector / NoOpLinkDetector<br/>commented out"]
    end
```

### 4.2. Фактический sequence

```mermaid
sequenceDiagram
    autonumber
    participant R as Redis
    participant W as Java worker thread
    participant H as ImportDocumentHandler
    participant S as RedisImportStateRepository
    participant P as ParserFactory/Tika/Text
    participant C as HybridChunker
    participant N as NoteCreatorHttpClient
    participant G as Go backend /api/v1/notes
    participant O as AsynqOutboundAdapter

    W->>R: BLPOP import:document:pending, 5s
    R-->>W: plain JSON task
    W->>H: handle(ImportTask)
    H->>S: tryClaim(event_id), NX EX 60

    alt already claimed/processed
        S-->>H: false
        H-->>W: return silently
    else claimed
        S-->>H: true
        H->>P: select parser by type
        alt FILE
            P-->>H: Tika parse(base64 decoded content, metadata)
        else URL
            P->>P: UrlValidator.validate(url)
            P-->>H: Tika fetch+parse(url)
        else TEXT
            P-->>H: UTF-8 text as ParsedDocument
        end

        H->>C: chunk(text, ImportOptions)
        C-->>H: DocumentChunk[]

        loop every chunk
            H->>N: createNote(chunk, jwt)
            N->>N: title = first 100 chars of text
            N->>G: POST /api/v1/notes<br/>{title, content, type, metadata}
            G-->>N: 200/201 {data:{id}}
            N-->>H: note id
        end

        H->>H: COMPLETED if all created,<br/>PARTIAL if some failed,<br/>FAILED if none created
        H->>O: publish ImportResult
        O->>R: RPUSH import:responses:pending
        H->>S: markProcessed(event_id, result), EX 7d
    end
```

### 4.3. Фактические данные реализации

Входная модель Java `ImportTask` содержит:

```text
eventId, correlationId, userId, jwt, type, content, contentType,
importOptions, metadata
```

`ImportOptions` в реализации:

```text
chunkSize, overlap, minChunkLength, maxRetries, createLinks
```

`ImportResult` в реализации:

```text
correlationId, eventId, userId, status,
noteIds, links, errors, processedAt
```

Фактический HTTP request в Go:

```json
{
  "title": "first 100 chars of chunk text",
  "content": "chunk text",
  "type": "unknown",
  "metadata": {}
}
```

### 4.4. Deployment-факт ветки

```mermaid
flowchart LR
    subgraph DEV["docker-compose.yml dev stack"]
        BE["backend<br/>Go"]
        RD["redis"]
        TH["text-handler<br/>build ./source-text-handler<br/>port 8081:8081<br/>no compose healthcheck"]
    end

    TH -->|"REDIS_URI=redis://redis:6379/0"| RD
    TH -->|"BACKEND_URL=http://backend:8080/api/v1"| BE

    TEST["docker-compose.test.yml<br/>нет text-handler"]
    PERSONAL["docker-compose.personal.yml<br/>нет text-handler"]
```

---

## 5. Как реализация соотносится со слоями внутри Java

```mermaid
flowchart TB
    subgraph DOMAIN_NOW["domain model/interfaces — есть"]
        DM["records: ImportTask, ImportResult,<br/>DocumentChunk, ImportOptions, Link,<br/>ParsedDocument, TaskType"]
        DI["interfaces: DocumentParser,<br/>ChunkingStrategy, ImportStateRepository"]
    end

    subgraph APP_NOW["application — есть"]
        UC["ImportDocumentHandler"]
        PORTS["ports: InboundQueuePort,<br/>OutboundQueuePort, NoteCreatorPort"]
    end

    subgraph INFRA_NOW["infrastructure — есть и wired"]
        A1["AsynqInboundAdapter"]
        A2["AsynqOutboundAdapter"]
        A3["RedisImportStateRepository"]
        A4["TikaDocumentParser / TextDocumentParser"]
        A5["HybridChunker"]
        A6["NoteCreatorHttpClient / ResilientNoteCreator"]
        A7["HealthCheckService"]
    end

    subgraph EXPECTED_BUT_NOT_WIRED["требуемые постановкой части не видны в потоке"]
        E1["StructureMapBuilder"]
        E2["CoherenceAnalyzer"]
        E3["SmartScorer + smart_weights"]
        E4["RAW chunk pathway"]
        E5["TitleGenerator по §10"]
        E6["BatchNoteCreator /import/batch"]
        E7["Heartbeat source-text-handler:alive"]
        E8["Language detection / boilerplate cleanup"]
    end

    DM --- UC
    DI --- UC
    UC --> A1
    UC --> A2
    UC --> A3
    UC --> A4
    UC --> A5
    UC --> A6
    UC --> A7
```

---

## 6. ACL-взгляд на целевую эволюцию: Telegram и другие интеграции

Если развивать сервис в направлении, которое вы описали, архитектурно правильно не делать Telegram-специфику внутри Go core. Вместо этого появляется конвейер адаптеров:

```mermaid
flowchart LR
    subgraph EXT["External worlds"]
        TGA["Telegram Bot API"]
        WEB["Web pages / URL"]
        FILES["Files/Documents"]
        FUT["Future external systems"]
    end

    subgraph EDGEAD["Source-specific adapters"]
        TA["Telegram adapter<br/>updates, files, captions, chat metadata"]
        UA["URL adapter<br/>fetch policy, readability extraction"]
        FA["File adapter<br/>mime/type/size decode"]
        OA["Future adapters"]
    end

    subgraph ACLCORE["Canonical ACL pipeline"]
        NORM["Normalize to CanonicalDocument"]
        V["Validate/security gate"]
        Q["Semantic quality gate"]
        T["Transform to canonical notes/raw chunks"]
    end

    subgraph KG["Knowledge Graph core"]
        API["Go API/batch"]
        DOM["Domain/persistence"]
        NLP["NLP/recommendations/graph"]
    end

    TGA --> TA
    WEB --> UA
    FILES --> FA
    FUT --> OA

    TA --> NORM
    UA --> NORM
    FA --> NORM
    OA --> NORM

    NORM --> V --> Q --> T --> API --> DOM
    API --> NLP
```

Ключевое архитектурное правило:

- Telegram-адаптер может знать про chat id, message id, file id, caption, telegram mime types.
- После нормализации внутрь дальше идёт только `CanonicalDocument`/`ImportTask` проекта.
- Go core не должен увидеть Telegram-модель, HTML-модель, Tika-модель или Redis-модель.
- Если внешний источник сломан/вредоносен/шумный, проблема останавливается в ACL в виде structured error/raw quarantine, а не доходит до note domain.

---

## 7. Сравнение архитектурного ключа Java-сервиса и backend Knowledge Graph

### 7.1. Короткий вывод для постановщика

На уровне замысла Java-сервис действительно движется в том же ключе, что backend Knowledge Graph: есть `domain`, `application`, `infrastructure`, constructor injection, порты и адаптеры. Но реализация пока не полностью совпадает с проектной Clean Architecture:

- use case в `application` напрямую импортирует `infrastructure.parser.ParserFactory` — это обратная зависимость от внутреннего слоя к внешнему;
- нет явного inbound/interface слоя: Redis listener и health endpoint лежат в `infrastructure`, хотя по роли это driving/input adapters;
- транспортные контракты и domain model частично совмещены: `ImportTask` одновременно является JSON-сообщением очереди и входом use case;
- конфигурация не вынесена в типизированный `config`-слой уровня проекта: env/defaults/queue names собираются внутри `AppConfig` и в точках wiring;
- нет архитектурного теста, который бы фиксировал границы, как это делает проверка слоёв в основном проекте.

Это архитектурное сравнение, а не полный список findings ревью.

### 7.2. Общая схема «канонический ключ Go backend ↔ текущая форма Java-сервиса»

```mermaid
flowchart LR
    subgraph GO["Knowledge Graph backend — проектный Clean Architecture key"]
        direction TB
        G_IFACE["interfaces/api<br/>thin HTTP handlers, DTO mapping"]
        G_APP["application<br/>use cases, orchestration,<br/>narrow ports"]
        G_DOMAIN["domain<br/>entities, value objects,<br/>domain-owned repository interfaces"]
        G_INFRA["infrastructure<br/>PostgreSQL/Redis/Mongo/web implementations"]
        G_CMD["cmd/server + cmd/worker<br/>composition root"]

        G_IFACE --> G_APP --> G_DOMAIN
        G_INFRA -. "depends inward /<br/>implements inner ports" .-> G_APP
        G_INFRA -. "depends inward /<br/>implements inner ports" .-> G_DOMAIN
        G_CMD --> G_IFACE
        G_CMD --> G_INFRA
    end

    subgraph JAVA["source-text-handler — фактическая форма 441151f"]
        direction TB
        J_IN["implicit inbound delivery<br/>infrastructure/queue listener<br/>+ infrastructure HealthCheck"]
        J_APP["application<br/>ImportDocumentHandler<br/>+ application ports"]
        J_DOMAIN["domain<br/>records with constructor validation,<br/>service/repository interfaces"]
        J_INFRA["infrastructure<br/>Redis/Tika/HTTP/chunking/validation"]
        J_CMD["Main + config/AppConfig<br/>manual composition root"]

        J_IN --> J_APP --> J_DOMAIN
        J_INFRA -. "depends inward /<br/>implements inner ports" .-> J_APP
        J_INFRA -. "depends inward /<br/>implements inner ports" .-> J_DOMAIN
        J_CMD --> J_IN
        J_CMD --> J_INFRA
        J_APP -. "actual direct dependency:<br/>infrastructure.parser.ParserFactory" .-> J_INFRA
    end
```

### 7.3. Построчное соответствие архитектурных ролей

| Архитектурная роль | В backend Knowledge Graph | В Java-сервисе `441151f` | Совпадение ключа |
|---|---|---|---|
| Composition root | `cmd/server/main.go`, `cmd/worker/main.go`: ресурсы создаются снаружи, `run(...)` получает их и вручную связывает зависимости | `Main.java` + `config/AppConfig.java`: ручная сборка Redis/HTTP/parsers/chunker/repositories | ✅ концептуально совпадает |
| Inbound delivery / interface adapters | `interfaces/api`: тонкие Gin handlers, DTO, auth/middleware, никакой бизнес-логики | Явного `interfaces` нет. Redis listener лежит в `infrastructure/queue`, health — в `infrastructure/HealthCheckService` | 🟡 роль есть, слой не выделен |
| Application use case | `application/import/Service` и другие services: оркестрация, статусы, узкие порты | `application/ImportDocumentHandler`: claim → parse → chunk → create notes → publish/result | ✅ роль совпадает |
| Application-owned ports | Пример: `DocumentQueue` объявлен в `application/import`, Redis adapter его реализует | `application/port`: `InboundQueuePort`, `OutboundQueuePort`, `NoteCreatorPort` | ✅ хорошее совпадение |
| Domain model | Rich domain: `note.Note`, `Title`, `Content`, инварианты через constructors/value objects | Java records с compact-constructor validation; инварианты есть, но модели одновременно являются JSON contract, а защита коллекций местами view, а не copy | 🟡 частично |
| Domain/inward-owned ports | `domain/note.Repository` — persistence port для aggregate; `application/import.DocumentQueue` — инфраструктурный порт use case | `domain/repository.ImportStateRepository`; `domain/service.DocumentParser`, `ChunkingStrategy` | 🟡 идея та же, владение портами спорное |
| Outbound adapters | `infrastructure/db/postgres`, `infrastructure/queue`, `infrastructure/web` реализуют внутренние порты | `infrastructure/db`, `queue`, `http`, `parser`, `chunking` реализуют внутренние interfaces | ✅ концептуально совпадает |
| Dependency rule | Правило: `domain → application → infrastructure → interfaces`; инфраструктура зависит внутрь, не наоборот | В целом задумано так, но `ImportDocumentHandler` импортирует `infrastructure.parser.ParserFactory` напрямую | ❌ есть прямое нарушение |
| Configuration | `internal/config`: typed config, defaults, env/file precedence | `AppConfig` читает env напрямую; часть значений hardcoded в wiring | ❌ не тот же ключ |
| Error handling | Go: explicit `(value, error)`, wrapping, sentinel errors (`ErrDocumentUnavailable`) | Java: checked/unchecked exceptions + `RuntimeException` в адаптерах | 🟡 идиоматично для языка, но таксономия не унифицирована |
| Observability | structured log messages, middleware/metrics/health в server/worker | SLF4J + простые health endpoints; метрик и сквозного correlation logging нет | 🟡 частично |
| Тестовый стиль | fakes for ports, table-driven tests, narrow unit/integration tests, handler tests | Mockito/AssertJ unit tests, WireMock для HTTP; тесты похожего уровня есть | 🟡 частично |
| Проверка архитектурных границ | Проектная норма + проверки слоёв/импортов | Нет ArchUnit или аналогичной проверки зависимостей | ❌ не закреплено |
| Naming | Порты называются по роли, не по технологии (`DocumentQueue`, `TaskQueue`) | `AsynqInboundAdapter`/`AsynqOutboundAdapter` называются именем чужой очередной модели, хотя контракт — plain JSON lists | ❌ терминологически не в ключе ACL |

### 7.4. Где именно текущая Java-структура совпадает, а где уходит из проектного ключа

```mermaid
flowchart TB
    subgraph SAME["Уже в том же ключе"]
        S1["constructor injection<br/>без глобальных singletons"]
        S2["ports объявлены во внутренних слоях"]
        S3["Redis/Tika/HTTP вынесены в infrastructure"]
        S4["domain records immutable<br/>и частично defensive copies"]
        S5["unit tests через mocks/fakes портов"]
        S6["graceful shutdown как эксплуатационное требование"]
    end

    subgraph DRIFT["Уход из проектного ключа"]
        D1["application → infrastructure:<br/>ImportDocumentHandler знает ParserFactory"]
        D2["input adapter не выделен:<br/>queue listener лежит в infrastructure"]
        D3["wire DTO = domain model:<br/>ImportTask одновременно JSON и domain input"]
        D4["technology leakage в именах:<br/>Asynq* при plain-JSON контракте"]
        D5["config не типизирован централизованно:<br/>env и defaults разнесены по wiring"]
        D6["нет executable architecture check:<br/>ArchUnit/dependency test отсутствует"]
    end

    SAME -. "целевая архитектура должна сохранить" .-> TARGET["целевой Java ACL"]
    DRIFT -. "целевая архитектура должна убрать или осознанно зафиксировать" .-> TARGET
```

### 7.5. Что значит «в одном ключе» без буквального копирования Go

Одинаковым должен быть **архитектурный ключ**, а не синтаксис языка.

Должно совпадать:

1. **Правило зависимостей.** Domain не знает о Redis/Tika/Spring/HTTP; application знает только порты; infrastructure зависит внутрь и реализует порты.
2. **Composition root.** Все concrete bindings собираются на краю приложения: в Go это `cmd/server`/`cmd/worker`, в Java — `Main`/`@Configuration`.
3. **Порты по роли.** Имя описывает потребность use case (`ImportResultPublisher`, `BatchNoteCreator`, `DocumentParserRegistry`), а не чужую технологию (`Asynq*`) и не конкретный клиент.
4. **Тонкие входные адаптеры.** Redis listener, future Telegram listener и health endpoint только принимают/нормализуют вход и вызывают use case; они не содержат пайплайн обработки.
5. **Явная граница contract/domain.** JSON message/DTO маппится в domain command/model на входе; domain не сериализуется напрямую «как есть» во внешний мир.
6. **Инварианты рядом с моделью.** Как в Go `Title`, `Content`, `Note` защищают инварианты, в Java это могут делать records/value objects с compact constructors.
7. **Ошибки как часть контракта.** Go использует sentinel errors и wrapping; Java может использовать checked/unchecked exceptions, но должна иметь такую же явную таксономию: validation error, remote service error, parse error, infrastructure error.
8. **Тесты через порты.** Use case тестируется без Redis/HTTP/Tika; адаптеры — отдельно через WireMock/Testcontainers; границы — ArchUnit.

Может и должно отличаться идиоматично:

- Java records вместо Go structs с getters;
- exceptions вместо `error` return;
- Spring Boot configuration/health/metrics вместо manual server lifecycle, если выберем Spring;
- Maven/Gradle и ArchUnit вместо Go tooling;
- Java package naming вместо механического копирования каталогов Go.

### 7.6. Целевая package-структура Java-сервиса в проектном ключе

Возможны два равно допустимых варианта именования: либо зеркалить `domain/application/infrastructure/interfaces`, либо использовать Java-idiomatic hexagonal naming `domain/application/adapter.in/adapter.out`. Важнее не имена папок, а правило зависимостей и владение портами.

Пример зеркального варианта:

```text
com.alximac.knowledgegraph.texthandler
├── Main.java / SourceTextHandlerApplication.java      # composition root only
├── config/                                            # typed configuration, outer layer
│   ├── RedisProperties.java
│   ├── BackendProperties.java
│   └── ImportPipelineProperties.java
├── domain/
│   ├── model/                                         # canonical domain model
│   │   ├── CanonicalDocument.java
│   │   ├── DocumentChunk.java
│   │   ├── RawChunk.java
│   │   ├── SmartScore.java
│   │   └── ImportJob.java
│   └── service/                                       # pure domain services/interfaces
│       ├── StructureMapBuilder.java
│       ├── CoherenceAnalyzer.java
│       ├── SmartScorer.java
│       └── TitleGenerator.java
├── application/
│   ├── ImportDocumentService.java                     # use case orchestration
│   ├── port/in/
│   │   └── ImportDocumentUseCase.java                 # input port for queue/Telegram/API
│   └── port/out/
│       ├── DocumentParserPort.java
│       ├── ParserRegistryPort.java
│       ├── BatchNoteCreatorPort.java
│       ├── ImportResultPublisherPort.java
│       ├── ImportStatePort.java
│       └── ListenerLivenessPort.java
├── interfaces/
│   ├── queue/                                         # driving/input adapter
│   │   ├── RedisImportTaskListener.java
│   │   ├── ImportTaskMessage.java                     # wire DTO, snake_case mapping
│   │   └── ImportTaskMessageMapper.java               # DTO → application command
│   ├── telegram/                                      # future driving adapter
│   └── health/                                        # only if not replaced by Actuator
└── infrastructure/
    ├── redis/                                         # low-level Redis implementations
    ├── parser/tika/
    ├── parser/text/
    ├── backend/http/
    ├── chunking/
    └── validation/url/
```

Ключевые перемены относительно текущей формы:

- `ParserFactory` не импортируется в use case как infrastructure class; application получает `ParserRegistryPort`/`DocumentParserPort`;
- `ImportTaskMessage` — отдельный wire DTO; после маппинга use case работает с `ImportDocumentCommand`/`ImportJob`;
- Redis listener становится входным адаптером и вызывает `ImportDocumentUseCase`, а не просто передаёт `Consumer<ImportTask>` из infrastructure;
- `ImportStateRepository` логичнее рассматривать как application port, потому что idempotency обработки — concern use case, а не aggregate repository уровня `note.Repository` в Go;
- health/liveness разделяются: process health — инфраструктурный endpoint, listener liveness — результат живого цикла чтения очереди.

### 7.7. Минимальный architecture fitness function для Java

Чтобы архитектура не держалась на памяти ревьюеров, нужен автоматический тест уровня ArchUnit. Он должен проверять примерно следующее:

```text
domain:
  must not depend on infrastructure, interfaces, config, Spring, Jackson, Lettuce, Tika

application:
  must not depend on infrastructure concrete classes
  may depend on domain and application ports

interfaces:
  may depend on application input ports and DTO mappers
  must not bypass the use case into infrastructure services

infrastructure:
  may implement application/domain ports
  must not be imported by application/domain

composition root/config:
  is the only place allowed to wire concrete infrastructure implementations
```

Это тот же смысл, который в проекте несёт `kg-layers` для Go/frontend, только исполненный идиоматично для Java.

### 7.7.1. ArchUnit конкретно для этого сервиса

**ArchUnit** — Java-библиотека, которая сканирует скомпилированные классы и проверяет архитектурные правила как обычный unit-тест. Это не статический анализ «на качество кода» и не замена ревью: она отвечает на узкий вопрос — **какие пакеты и классы реально зависят друг от друга**.

Для `source-text-handler` её роль такая же, как у проверок `kg-layers` в Go/frontend: если разработчик случайно импортирует `infrastructure` из `application` или Tika из `domain`, тест падает в CI/локальном `mvn test`.

#### Что добавить в `pom.xml`

Актуальная стабильная линия на момент подготовки документа — `1.5.x`; версия `1.5.1` опубликована более двух месяцев назад и поддерживает современные JDK, при этом работает с Java 17:

```xml
<dependency>
    <groupId>com.tngtech.archunit</groupId>
    <artifactId>archunit-junit5</artifactId>
    <version>1.5.1</version>
    <scope>test</scope>
</dependency>
```

Отдельно обновлять JUnit ради этого не нужно: проект уже использует JUnit 5.

#### Минимальный тест, который полезен уже сейчас

```java
package com.alximac.knowledgegraph.texthandler.architecture;

import com.tngtech.archunit.core.importer.ImportOption;
import com.tngtech.archunit.junit.AnalyzeClasses;
import com.tngtech.archunit.junit.ArchTest;
import com.tngtech.archunit.lang.ArchRule;

import static com.tngtech.archunit.lang.syntax.ArchRuleDefinition.noClasses;

@AnalyzeClasses(
    packages = "com.alximac.knowledgegraph.texthandler",
    importOptions = ImportOption.DoNotIncludeTests.class
)
class ArchitectureTest {

    @ArchTest
    static final ArchRule domain_must_not_depend_on_outer_layers =
        noClasses()
            .that().resideInAPackage("..domain..")
            .should().dependOnClassesThat().resideInAnyPackage(
                "..application..",
                "..infrastructure..",
                "..interfaces..",
                "..config..",
                "com.fasterxml.jackson..",
                "io.lettuce..",
                "org.apache.tika..",
                "org.springframework.."
            );

    @ArchTest
    static final ArchRule application_must_not_depend_on_infrastructure =
        noClasses()
            .that().resideInAPackage("..application..")
            .should().dependOnClassesThat().resideInAPackage("..infrastructure..");
}
```

Важно: на текущей ветке второе правило **должно падать**, потому что `ImportDocumentHandler` импортирует `infrastructure.parser.ParserFactory`. Это не причина не добавлять тест — наоборот, он сразу фиксирует архитектурный дефект. Правильная последовательность:

1. добавить тест и увидеть красный прогон;
2. ввести application-owned `ParserRegistryPort`/`DocumentParserPort`;
3. перенести выбор конкретного parser в composition root или infrastructure adapter;
4. добиться зелёного прогона;
5. дальше уже никто не сможет вернуть прямую зависимость незаметно.

#### Какие правила имеет смысл закрепить после выбора целевой package-структуры

Не надо слепо копировать примеры из интернета: сначала владелец/команда фиксирует целевые пакеты, затем правила записывают именно их. Практический минимум для этого сервиса:

| Правило | Что ловит |
|---|---|
| `domain` не зависит от `infrastructure`, `interfaces`, `config` | утечку Redis/Tika/Jackson/Spring в доменную модель |
| `domain` не зависит от фреймворков | Jackson-аннотации, Spring annotations, Lettuce types в records/domain services |
| `application` не зависит от конкретных `infrastructure` классов | повторение текущего `ParserFactory`-нарушения |
| `application` использует только свои порты и domain | бизнес-оркестрация не знает про Redis/HTTP/Tika |
| `interfaces` не вызывает инфраструктурные сервисы мимо use case | входной adapter обходит application и начинает сам дёргать parser/backend |
| `infrastructure` реализует внутренние порты, но не импортируется внутренними слоями | обратная зависимость от внутреннего слоя к внешнему |
| только `config`/composition root связывает concrete implementations | размазанный `new InfrastructureClass()` по всему коду |

#### Пример более полного набора под целевую структуру

```java
@AnalyzeClasses(
    packages = "com.alximac.knowledgegraph.texthandler",
    importOptions = ImportOption.DoNotIncludeTests.class
)
class HexagonalArchitectureTest {

    @ArchTest
    static final ArchRule domain_is_pure =
        noClasses().that().resideInAPackage("..domain..")
            .should().dependOnClassesThat().resideInAnyPackage(
                "..application..", "..infrastructure..", "..interfaces..", "..config..",
                "org.springframework..", "com.fasterxml.jackson..",
                "io.lettuce..", "org.apache.tika.."
            );

    @ArchTest
    static final ArchRule application_does_not_know_infrastructure =
        noClasses().that().resideInAPackage("..application..")
            .should().dependOnClassesThat().resideInAPackage("..infrastructure..");

    @ArchTest
    static final ArchRule input_adapters_call_only_input_ports =
        noClasses().that().resideInAPackage("..interfaces..")
            .should().dependOnClassesThat().resideInAnyPackage(
                "..infrastructure.parser..",
                "..infrastructure.backend.."
            );

    @ArchTest
    static final ArchRule domain_services_do_not_use_io =
        noClasses().that().resideInAPackage("..domain.service..")
            .should().accessClassesThat().resideInAnyPackage(
                "java.io..", "java.net..", "java.net.http.."
            );
}
```

Последний пример не следует включать буквально до обсуждения: например, `interfaces` может законно зависеть от transport client, если так решит команда. Ценность ArchUnit не в универсальном шаблоне, а в том, что **проектные границы формулируются явно и затем охраняются автоматически**.

#### Что ArchUnit не доказывает

ArchUnit не доказывает correctness и не заменяет contract/e2e тесты:

- не проверит, что JSON поля совпадают с ТЗ — это contract test;
- не проверит, что `raw_chunks` правильно посчитаны — это unit/integration test;
- не проверит, что Go backend принимает batch — это WireMock/e2e;
- не докажет, что архитектура хороша сама по себе — он проверяет только соответствие зафиксированным правилам.

Но он закрывает класс ошибок, который уже есть в ветке: архитектурная граница может быть нарушена одним импортом, код при этом компилируется и unit-тесты могут остаться зелёными.

#### Рекомендуемый порядок внедрения

1. Сначала согласовать целевую package-структуру из раздела 7.6.
2. Добавить ArchUnit одной тестовой зависимостью.
3. Ввести два минимальных правила: чистый `domain`, `application` без `infrastructure`.
4. Исправить `ParserFactory` через порт.
5. После выделения `interfaces`/input adapters добавить правила входных адаптеров.
6. В CI и локальной проверке считать падение ArchUnit архитектурным дефектом, а не «красным тестом ради теста».

**Кто внедряет.** Само добавление зависимости технически тривиально, но внедрение ArchUnit как рабочего правила — задача автора Java-сервиса, а не ревьюера. Причина: библиотека бессмысленна без выбора целевой package-структуры и рефакторинга текущего нарушения `application -> infrastructure` через parser port. Ревью может зафиксировать это как рекомендацию/требование и проверить acceptance criteria: тест добавлен, первое правило сначала воспроизводит нарушение, после рефакторинга прогон зелёный, правила не отключены и не ослаблены без комментария.

### 7.8. Обновлённое практическое заключение по «одному ключу» с учётом бэклога

Целевой Java-сервис не обязан выглядеть как Go-код, но должен читаться как тот же архитектурный язык:

- у каждого внешнего механизма есть адаптер;
- у каждой потребности use case есть порт;
- domain не знает о транспорте и фреймворках;
- composition root — единственное место, где разрешено знать всё;
- граница внешнего контракта и внутренней модели видна в коде;
- архитектурное правило проверяется тестом, а не только обсуждением.

При этом заключение по текущей ветке надо формулировать аккуратнее, чем просто «не реализованы чанки/веса/правила». В проекте уже есть отдельные задачи, которые прямо влияют на Java-сервис и сознательно отложены:

- `JAVA-HANDOVER-1` — передача Java-разработчику наработок по чанкам, ложным концам предложений, медленным regex, нормализации, URL-заголовкам и batch API;
- `CHUNK-1` — структурный чанкер и правила, которые позже должны быть портированы в Java;
- `NOTE-QUALITY-1` — этап 1 без весов; калибровка весов и порогов по разметке владельца только в этапе 2, контракт с Java в этапе 3;
- `URL-HEADING-1` — извлечение заголовков/структуры и фильтрация шума, часть знаний для будущего Java-контура;
- `NLP-4` — нормализация и предохранители, которые тоже должны быть переданы отдельным пакетом;
- `BATCH-1/BATCH-DESIGN-1` — уточнение batch-контракта, особенно ссылок, после 1.0 вместе с Java-сервисом.

Поэтому отсутствие в `441151f` полноценного структурного чанкера, калиброванных весов, mature quality scoring, ложных границ предложений и продвинутой очистки **не является само по себе неожиданным или доказанным нарушением плана**: эти правила и числа ещё не переданы Java-команде как стабильный пакет.

Но из этого не следует, что ветку можно считать архитектурно готовой к их принятию. Не отложены и уже действуют как integration baseline:

- plain JSON §3/§4 без asynq-конверта;
- полный набор `import_options`, включая `smart_threshold` и `smart_weights`;
- heartbeat `source-text-handler:alive`;
- `raw_chunks` как часть ответа, даже если их дальнейшая доработка на Go-стороне отложена;
- разделение потока SMART/RAW хотя бы на уровне расширяемого каркаса;
- batch client к `/import/batch` для notes-only потока;
- порты/extension points, в которые позже вставляются `CHUNK-1`, `NOTE-QUALITY-1`, `URL-HEADING-1` и `NLP-4` без переписывания use case.

Обновлённый вывод: ветка выглядит как **ранний hexagonal каркас в правильном направлении**, но пока не как готовый носитель проектных правил качества. Её главная архитектурная проверка — не наличие всех отложенных алгоритмов, а наличие правильной рамки, контрактов и точек расширения для них. Именно поэтому нарушения границ слоёв, слияние wire DTO с domain model и отсутствие architecture fitness function важнее, чем кажутся на текущем маленьком объёме кода: если их не исправить, отложенные правила из бэклога придётся внедрять в хрупкую структуру.

Отдельно фиксируется: внедрение ArchUnit и связанного рефакторинга границ относится к зоне ответственности автора Java-сервиса. Ревьюерская сторона может сформулировать требование и проверить его выполнение, но не должна «доставить библиотеку» поверх архитектуры, которую автор ещё не выбрал и не выровнял.

Точная степень критичности, что чинить до интеграции, а что переносить в JAVA-HANDOVER-1 — уже предмет отдельного ревью и решения владельца.

### 7.9. Независимая сверка — сессия Devin, 2026-12-13

Объект проверки: Java `441151f`, сторона Go `b1785f9`. Ниже только дополнения к §§4–8. Контракт очередей проверен на собранном по Dockerfile JAR, отдельном Redis 7 и записывающей HTTP-заглушке; это не сквозной прогон с Go и PostgreSQL.

**Что уточнить в схемах и выводах:**

- **Зависимости и вызовы — разные стрелки.** В §5 `UC → A1` и `UC → A7` не отражают вызовы: `AppConfig.start` передаёт `handler::handle` слушателю, а health-сервер работает независимо. `jdeps` на `target/classes` показал зависимость `ImportDocumentHandler → infrastructure.parser.ParserFactory`; вызовы публикации и создания заметок, напротив, идут через внутренние порты. Само размещение входного адаптера в каталоге `infrastructure` не нарушает направление зависимости. Выделение `interfaces`, ArchUnit и Spring — варианты реализации, а не условия совместимости протокола.
- **Идемпотентность в §8 подтверждена только для захвата `event_id`, не для записи заметок.** Когда заглушка приняла `POST /notes` и закрыла соединение до ответа, тот же чанк пришёл второй раз; в `note_ids` попал только ID второй попытки. При невозможности `RPUSH` результата (в тестовом Redis ключ ответов имел неверный тип) запрос создания уже был принят, входная очередь была пуста, ключ захвата снят. Слушатель записал `Failed to parse incoming JSON task` после успешного разбора. Источники: `AsynqInboundAdapter.java:38–69`, `ImportDocumentHandler.java:131–142`. Восстановление доставки ответа и повтор записи заметок требуют разных гарантий.
- **Работающему обработчику нужен отдельный сигнал доступности.** В одном прогоне `/health/readiness` ответил `UP`, Java обработала задачи из очереди, а `EXISTS source-text-handler:alive` вернул `0`. Кроме отсутствия ключа есть ограничение целевой схемы §3: обновление `EX 15` только между синхронными вызовами `handle` не сохраняет доступность занятого слушателя при обработке дольше 15 с. Это противоречит решению 106 «занят, но принимает в очередь». Последнее — вывод из устройства цикла, не измерение времени обработки.
- **Переход на batch — не замена строки URL.** Реальный Go принимает `notes[]` (до 50 за запрос), возвращает HTTP 200 и `created_notes`/`failed_notes` в данных ответа. Вариант `items[]`/`request_id` из §11 ТЗ — проектный пример, а не фактический DTO Go. Ошибка постановки постобработки логируется, но её подтверждения в ответе нет (`note_handler.go:254–275,564–589,830–836`). Нужны договорённости о повторе, результате по элементам и документе с более чем 50 SMART-чанками; одного WireMock-теста клиента для доказательства совместимости недостаточно.
- **`PARTIAL` означает разное на двух сторонах.** В прогоне один принятый чанк и один HTTP 422 дали `PARTIAL`, один `note_id`, ошибку и отсутствие `raw_chunks`; неизменённый запрос с 422 отправлен трижды. Go для `PARTIAL` ставит `done`, считает RAW и не переносит `errors` (`document.go:284–292`). Для пользователя частичная потеря может выглядеть как успех без остатка. Отдельно: цифровой текст дал `COMPLETED`; в теле `POST` была пустая `metadata`, хотя во входе было `filename`. Это потеря исходных сведений до HTTP-клиента, не вопрос калибровки весов.

**Границы сборочной проверки.** Образ собрался, но Dockerfile выполняет `mvn package -DskipTests`. Отдельный `mvn -B -ntp test` на Java 17 с изолированным Redis на порту 16379: 82 теста, 3 падения, 0 ошибок, 0 пропусков. Все три остановились до вызова Tika: в коммите нет `sample.pdf` и `corrupted.pdf`, которые загружаются из classpath (`TikaDocumentParserTest.java:32–34,53–55,85–87`). Это не доказательство поломки PDF-парсера. В готовом JAR проверены версии `tika-core` и `tika-parser-pdf-module`: обе `2.9.2`, обе входят в диапазон [бюллетеня Apache CVE-2025-66516](https://lists.apache.org/thread/s5x3k93nhbkqzztp1olxotoyjpdlps9k). Обновлять нужно согласованно; проверялся состав артефакта, эксплуатация уязвимости не проверялась.

**Продолжение тестами, 2026-12-13.** Образ `kg-arch-review:441151f` (`sha256:84ff1b881f20…`), новый Redis без томов и сетевого доступа наружу, HTTP-заглушка возвращает `201` и новый ID на каждую запись. Вход — plain JSON через `RPUSH`, наблюдения — содержимое HTTP-запросов, исходящая очередь и значение `import:event:<event_id>`.

| Контроль | Что наблюдалось | Что он доказывает |
|---|---|---|
| `FILE`, одностраничный PDF 1.4 с текстом `Independent PDF control.`, base64, `metadata.filename=control.pdf` | Один `POST /api/v1/notes` с точным текстом и Bearer из задачи; `COMPLETED`, один ID. В запросе `metadata={}`, в ответе нет ключа `raw_chunks` | В упакованном JAR действительно работает извлечение текста этого PDF. Пустые метаданные и отсутствие обязательного массива воспроизводятся не только для `TEXT`. Это не проверка всех форматов. |
| `FILE` с некорректным base64 `%%%` | `FAILED` с исходным `correlation_id`, непустой `errors`; счётчик HTTP-запросов не изменился | Ошибка декодирования не приводит к записи заметки; это другой путь, не тест испорченного PDF. |
| Повтор того же успешного `FILE` с тем же `event_id`; следом контрольная задача `TEXT` с другим ID | Следующий ответ относится к `TEXT`; всего два HTTP-запроса (PDF и контроль), очередь ответов пуста, исходный ID заметки сохранён в ключе события | Обычный повтор после `markProcessed` не создаёт дубля, но и не публикует сохранённый результат повторно. Контрольная задача показывает, что слушатель уже прошёл повтор, а не просто ещё не успел его взять. Это не гарантия при сбое между записью и публикацией. |

Отдельно прогнаны существующие тесты **стороны Go** (`71e21c7`; в двух пакетах нет изменений относительно `b1785f9`): все 13 выбранных тестов прошли без кеша. Для повтора из `backend`:

```sh
go test -count=1 -v -run '^(TestDocumentAvailability|TestSubmitDocument_(NoListener|TaskContract|FileBase64)|TestApplyDocumentResult_(Completed|Partial|Failed)|TestImportDocument_(NoListener|TextAccepted)|TestImportBatch_(NotesOnly|TooManyNotes|ClientIDCollisionWithExisting|PreservesSourceURL))$' ./internal/application/import ./internal/interfaces/api/notehandler
```

Два раздельных прогона не доказывают совместимость Java и Go: в Java-пробе вместо Go отвечала заглушка, а в Go-тестах не участвовал Java-процесс. Результаты не заменяют проверку совместного импорта на тест-стеке.

---

## 8. Стыковочная карта «постановка ↔ реализация» — без ревью

Это не приоритезированные findings, а факты, которые помогают читать схемы.

| Область | По постановке | В реализации `441151f` |
|---|---|---|
| Входная очередь | `import:document:pending`, plain JSON §3 | Совпадает: `BLPOP import:document:pending`, plain JSON |
| Состав `import_options` | `chunk_size`, `overlap`, `min/max length`, retries, links, `smart_threshold`, `smart_weights` | Модель содержит только `chunkSize`, `overlap`, `minChunkLength`, `maxRetries`, `createLinks`; unknown fields Jackson игнорирует |
| Listener availability | Heartbeat `source-text-handler:alive` в Redis | HTTP `/health*` есть; Redis heartbeat в потоке не виден |
| Двухпроходный анализ | Pass 1 structure map + Pass 2 coherence map | Tika/Text → plain text; HybridChunker на paragraphs/BreakIterator/sliding window |
| Smart/raw разделение | score/hard rules; RAW в `raw_chunks` | Каждый полученный чанк отправляется на создание заметки |
| `raw_chunks` в результате | обязательное поле §4 | В `ImportResult` такого поля нет |
| Создание заметок | пакетом через `/api/v1/import/batch` по SMART-CREATE-1 | по одному через `/api/v1/notes` |
| Post-processing evidence | Java проверяет `post_processing_queued` или косвенный признак | Клиент читает только `data.id` ответа |
| Title generation | heading → first sentence → first 100 chars | всегда first 100 chars |
| Links | Java не создаёт, `links=[]` | Фактически совпадает: `List.of()`, LinkDetector закомментирован |
| Idempotency | `event_id` уникален | Redis `SET NX EX` + `markProcessed` есть |
| SSRF | схема/host/private/loopback/link-local | `UrlValidator` есть, redirects запрещены; в коде зафиксирован TOCTOU caveat |
| Graceful shutdown | требуется | shutdown hook + worker join есть |
| Compose | позже dev/personal/test | в ветке есть только dev-compose block |

### 8.1. Уточнение по бэклогу: что является отложенной постановкой, а что уже действующим контрактом

После сверки с `JAVA-HANDOVER-1`, `CHUNK-1`, `NOTE-QUALITY-1`, `URL-HEADING-1`, `NLP-4`, `BATCH-1` и `SMART-CREATE-1` расхождения надо читать не одинаково. Есть три разных класса.

| Область | Статус в проектных задачах | Как читать отсутствие в Java `441151f` |
|---|---|---|
| Продвинутый структурный чанкер: заголовки, код, таблицы, `heading_path`, токенные окна, ложные концы предложений, быстрые правила вместо медленных regex | `JAVA-HANDOVER-1` — бэклог «после 1.0, вместе с Java-сервисом»; передаётся пакет наработок из `CHUNK-1`, `CHUNK-PERF-1`, `NLP-4` | **Отложено осознанно.** Отсутствие этой полной механики нельзя считать самостоятельным провалом Java-разработчика: пакет правил ещё не передан |
| Калиброванные веса качества, пороги, `verdict`/`reasons` | `NOTE-QUALITY-1`: этап 1 без весов; этап 2 — подбор весов по разметке владельца; этап 3 — контракт с Java | **Числа отложены осознанно.** Но сам каркас классификации SMART/RAW и поля контракта из ТЗ не отменены |
| Нормализация текста и устойчивость к boilerplate | `NLP-4` и `JAVA-HANDOVER-1`: правила передаются позже; замеры пересчитаются после изменения корпуса | **Отложено осознанно как полный ruleset.** Базовая необходимость чистки всё равно заложена в роль ACL |
| Извлечение заголовков и структуры URL, фильтрация шума | `URL-HEADING-1` этап A реализован/развивается на Go-стороне; передача Java — строка в `JAVA-HANDOVER-1` | **Перенос в Java отложен.** Но title generation по ТЗ и структурная карта остаются частью целевой модели |
| Контракт ссылок в `/import/batch` | `BATCH-1/BATCH-DESIGN-1`: дизайн после 1.0 вместе с Java-сервисом | **Не блокер.** Java по ТЗ связи не создаёт, поэтому нерешённый контракт ссылок не мешает минимальной интеграции |
| Хранение и доработка `raw_chunks` на Go-стороне | `SMART-CREATE-1`, решение 7: доработка позже, сейчас хранится только `raw_chunks_count` | **Доработка отложена.** Но само поле `raw_chunks` в ответе Java — действующий контракт §4, а не бэклог |
| `smart_weights` и `smart_threshold` во входном JSON | `SMART-CREATE-1` уже формирует их в Go по ТЗ §3 | **Не отложено.** Даже если алгоритм калибровки позже, Java должна контрактно принимать/не терять эти поля |
| Heartbeat `source-text-handler:alive` | дополнение к ТЗ в `SMART-CREATE-1`; Go уже проверяет ключ перед постановкой задачи | **Не отложено.** Это минимум интеграции, без него текущая Go-сторона считает сервис недоступным |
| Plain JSON §3/§4, статусы, `correlation_id`, `note_ids`, `errors` | действующий контракт `SMART-CREATE-1`, проверенный на заглушке | **Не отложено.** Это integration baseline |
| Batch-создание заметок через `/import/batch` | endpoint существует; `SMART-CREATE-1` предписывает использовать его | **Не отложено для notes-only потока.** Детали ссылок/post-processing evidence могут уточняться отдельно |

Итоговое разделение:

1. **Нельзя требовать от ветки уже готовую «энциклопедию качества»**: точные веса, причины вердиктов, перенос CHUNK-1, ложные границы предложений, устойчивые правила нормализации и URL-структура ещё живут в бэклоге/этапах передачи.
2. **Можно и нужно требовать каркас, в который эти правила вставляются без переписывания**: полные `import_options`, разделение SMART/RAW, `raw_chunks`, batch client, heartbeat, contract DTO, extension points для scorer/chunker/title generator.
3. Поэтому обновлённый критерий зрелости ветки не «в ней уже нет всех алгоритмов», а **«есть ли у неё правильная архитектура и контрактная рамка для отложенных алгоритмов»**.

---

## 9. Целевой технологический ориентир на Spring — не ревью, а рамка для обсуждения

Актуальный ориентир на 2026-12-06: **Spring Boot 4.2.x**, минимум Java 17; текущий LTS JDK — **Java 25**. Для проекта разумно обсуждать не «переписать ради Spring», а перейти к Spring Boot как к инфраструктурной оболочке вокруг уже намеченных слоёв.

| Слой | Возможная реализация |
|---|---|
| Runtime | Java 25 LTS или Java 17/21 как промежуточный шаг; Spring Boot 4.2.x |
| Dependency injection | Spring `@Configuration` + explicit beans вместо manual `AppConfig` |
| Config | `@ConfigurationProperties` с validation (`redis.uri`, `backend.url`, queue names, timeouts) |
| HTTP server | Spring Boot Actuator: `/actuator/health/liveness`, `/actuator/health/readiness` |
| Redis | Spring Data Redis / Lettuce, controlled connection lifecycle |
| Backend HTTP | `RestClient` или `WebClient` + Resilience4j annotations/config |
| Validation | Jakarta Bean Validation на input models + custom validators |
| Observability | Micrometer metrics, structured logs, correlation id propagation |
| Graceful shutdown | Spring lifecycle + configurable timeout |
| Tests | JUnit 5, AssertJ, Mockito, WireMock, Testcontainers Redis, ArchUnit для слоёв |
| Build | Maven или Gradle; dependency constraints через Spring Boot BOM |

Что Spring должен дать именно здесь:

1. убрать ручное управление потоками/соединениями там, где это инфраструктура, а не бизнес-логика;
2. сделать readiness зависимым от реального queue listener, а не только от процесса/Redis ping;
3. ввести конфигурацию типобезопасно и тестируемо;
4. подключить ArchUnit/тесты границ, чтобы domain не зависел от Tika/Redis/Spring;
5. сохранить hexagonal structure: Spring — только outer shell, не domain framework.

---

## 10. Что смотреть в первую очередь как постановщику

Рекомендуемый порядок без погружения в каждую строку Java:

1. **Системная схема из раздела 1.2** — совпадает ли она с задумкой о сервисе-прослойке?
2. **Карта ответственности из раздела 1.4** — правильно ли, что Java владеет качеством/карантином, а Go — persistence/NLP/graph?
3. **Sequence из раздела 3** — тот ли это поток данных для умного создания и будущего Telegram?
4. **Фактическая runtime-схема из раздела 4.1** — какие части сейчас реально существуют в потоке.
5. **Сравнение архитектурного ключа из раздела 7** — совпадает ли реализация с Clean Architecture проекта и что должно означать «один ключ» для Java.
6. **Стыковочная карта из раздела 8** — где реализация концептуально идёт по ТЗ, а где постановочная модель не появилась в потоке.

После подтверждения или правки целевой модели следующим шагом можно делать уже настоящее ревью: contract conformance, security, correctness, integration compile/deploy, тестовые доказательства и modernization plan.

---

## 11. Источники для чтения кода

Основные файлы, из которых построена фактическая схема:

- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/Main.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/config/AppConfig.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/application/ImportDocumentHandler.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/infrastructure/queue/AsynqInboundAdapter.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/infrastructure/queue/AsynqOutboundAdapter.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/infrastructure/http/NoteCreatorHttpClient.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/infrastructure/http/ResilientNoteCreator.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/infrastructure/chunking/HybridChunker.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/infrastructure/parser/TikaDocumentParser.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/infrastructure/parser/TextDocumentParser.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/infrastructure/db/RedisImportStateRepository.java`
- `source-text-handler/src/main/java/com/alximac/knowledgegraph/texthandler/infrastructure/HealthCheckService.java`

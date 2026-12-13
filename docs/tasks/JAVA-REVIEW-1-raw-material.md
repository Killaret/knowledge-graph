# JAVA-REVIEW-1-raw. Сырой материал по `source-text-handler` для анализа владельца

**Назначение:** только факты в одном файле — исходная постановка, фактическое устройство реализации `441151f`, наблюдения независимой прогонки. Здесь нет сравнений, выводов, заключений, соответствий критериям и рекомендаций: анализ и вердикты делает владелец.
**Что убрано из этого файла:** архитектурные сравнения, оценки соответствия слоёв, классификации расхождений, итоговые заключения и порядок ревью. Всё это не удалено, а оставлено во внутреннем треке — `JAVA-REVIEW-1-architecture-prep.md` (первичная версия) и `JAVA-REVIEW-1-architecture-dossier@e0e6f67` (сведённая версия с интегрированными материалами двух моделей); любой кусок можно вернуть по слову владельца.
**Ветка:** `origin/java-source-text-handler`, коммит `441151f10115d07305892f72909dbf5af61f3a22` (2026-12-04). Локальный код: worktree `D:\kg-build-cache\java-source-text-handler-441151f`.
**Источники постановки:** `TZ-Java-source-text-handler-2026-08-30.md`, интеграционная постановка SMART-CREATE-1, решения владельца 100/106/115/138, бэклог-задачи JAVA-HANDOVER-1, CHUNK-1, NOTE-QUALITY-1, URL-HEADING-1, NLP-4, BATCH-1.

> Состав файла: разделы 1–3 — постановка как была сформулирована. Разделы 4–6 — факты устройства и потоков реализации. Раздел 7 — факты независимой прогонки потока второй моделью (GPT): наблюдения на собранном JAR с изолированным Redis и HTTP-заглушкой. Раздел 8 — места, где текст постановки не даёт ответа (факт наличия пробелов, без оценки). Приложение — легенда терминов и источники.

---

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

> **Уточнение независимой проверки (GPT, 2026-12-13).** Стрелки на схеме выше читать как зависимости, а не вызовы: связь use case с входным слушателем и health-сервером в реальности обратная по управлению — composition root передаёт обработчик слушателю, health-сервер работает независимо. Размещение входного адаптера в каталоге `infrastructure` само по себе не меняет направление зависимостей. Зафиксированный факт зависимостей: application-слой напрямую ссылается на конкретный класс parser-фабрики инфраструктуры (подтверждено `jdeps` на собранных классах); вызовы публикации и создания заметок, напротив, идут через внутренние порты.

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

## 7. Стыковочная карта «постановка ↔ реализация» — без ревью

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

---

## 8. Факты независимой прогонки потока — вторая модель (GPT), сессия Devin 2026-12-13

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

## 10. Открытые вопросы постановки — точки, где решать постановщику

Это не дефекты реализации, а места, где постановка молчит, устарела или уже столкнулась с ограничением целевой схемы. Именно они всплывут при любом исполнителе, поэтому их удобно закрыть одним проходом вместе с архитектурным ревью.

### 10.1. Доступность занятого обработчика против решения 106

Постановка (дополнение SMART-CREATE-1) предлагает heartbeat `source-text-handler:alive` с `EX 15`, обновляемый каждые 5 секунд. Целевая схема взаимодействия при этом синхронная: слушатель берёт задачу и обрабатывает её в том же цикле. Если обработка одного документа длится дольше 15 секунд (большой файл, Tika, медленный backend), heartbeat, обновляемый «между» задачами, истечёт — и Go сочтёт сервис недоступным в момент, когда он занят, но жив. Решение 106 фиксирует противоположное желаемое поведение: «занят, но принимает в очередь». Вопросы постановщику: heartbeat должен означать «жив» или «свободен»; допустима ли очередь ожидания на стороне Java и какого размера; кто отвечает за backpressure — Java, Go или сама Redis-очередь.

### 10.2. Batch-контракт: реальный Go против примера в ТЗ

В §11 ТЗ batch-показан проектным примером (`items[]`/`request_id`); фактический Go endpoint принимает `notes[]` с потолком 50 за запрос и отвечает структурой `created_notes`/`failed_notes` без `request_id`. Из этого следуют незакрытые вопросы постановки: что делать Java с документом, дающим больше 50 SMART-чанков — несколько batch-запросов или ограничение постановки; как сопоставлять поэлементные отказы с чанками; семантика повтора частично принятого пакета; нужен ли `request_id`/идемпотентный ключ пакета в контракте или это забота более позднего BATCH-DESIGN-1.

### 10.3. Семантика `PARTIAL` на двух сторонах

В ответе Java `PARTIAL` означает «часть чанков принята, часть нет», с перечнем ошибок. Go сейчас трактует `PARTIAL` как `done`, не переносит `errors` пользователю и считает только RAW-количество. То есть частичная потеря контента в текущей стыковке внешне выглядит успехом. Постановке надо решить: частичный результат — это успех с остатком, карантин или ошибка импорта; где пользователь видит недошедшее; должен ли `raw_chunks`/перечень отказов доходить до UI.

### 10.4. Наследование исходных сведений заметкой

Входная задача несёт `metadata` (например, `filename` для файлов), но в создаваемой заметке эти сведения не появляются — ни в каком виде. Для бизнес-процесса это вопрос происхождения данных: должна ли заметка помнить имя файла, URL, источник импорта и в каком поле — content, metadata, отдельный атрибут; отвечает ли за это Java (передаёт) или Go (извлекает из задачи сам). Это решение постановки, а не калибровки.

### 10.5. Статус отложенных правил в первой интеграционной версии

Бэклог (JAVA-HANDOVER-1, CHUNK-1, NOTE-QUALITY-1 этапы 2–3, URL-HEADING-1, NLP-4) передаёт алгоритмы позже, но постановке стоит явно зафиксировать минимум первой версии: какой чанкинг считается допустимым на старте; разделение SMART/RAW — обязательно ли уже в первой интеграции или допустимо «все чанки SMART» с контрактно пустым `raw_chunks`; какой title generation входит в первую версию — текущий «первые 100 символов» или схема ТЗ «заголовок → первое предложение → 100 символов». От ответа зависит, что вообще считать расхождением с постановкой, а что согласованным упрощением этапа.

### 10.6. Heartbeat и health-endpoints: две системы сигналов или одна

В реализации есть HTTP `/health/live` и `/health/readiness`, а постановка опирается на Redis-ключ. Они дублируют смысл, но видимы разным сторонам: HTTP-доступность знает оркестратор/оператор, Redis-ключ — Go backend. Постановке стоит решить, какая из них каноническая для интеграционного решения «ставить задачу или нет» и не нужно ли убрать одну из двух, чтобы не расходились представления о живости.

---

---

## 11. Источники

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

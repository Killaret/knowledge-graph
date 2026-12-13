# Knowledge Graph — обзорные схемы

Читаемая версия диаграмм из [`knowledge-graph-overview.drawio`](knowledge-graph-overview.drawio): Mermaid рендерится прямо в markdown, отдельная программа не нужна.

**Источник правок — drawio-файл.** Этот документ — производная для чтения: после изменения диаграмм в draw.io их нужно перенести сюда. Сторож в `scripts/testing/check-docs-links.mjs` проверяет, что весь текст из drawio присутствует в этом файле, и падает при рассинхроне.

## Knowledge Graph — обзор системы

Логические взаимодействия без технических деталей.

```mermaid
%%{init: {'theme': 'base', 'themeVariables': {'background': '#0F172A', 'primaryColor': '#1E293B', 'primaryTextColor': '#F8FAFC', 'primaryBorderColor': '#64748B', 'lineColor': '#CBD5E1', 'edgeLabelBackground': '#0F172A', 'clusterBkg': '#0B1220', 'clusterBorder': '#64748B', 'titleColor': '#F8FAFC'}}}%%
flowchart LR
    user["Пользователь"]

    subgraph browser["Браузер"]
        app["Веб-приложение<br/><br/>заметки · граф · кокпит<br/><br/>держит свой кэш графа,<br/>рисует и перестраивает сцену"]
    end

    nginx["nginx<br/>единая входная точка"]

    subgraph services["Сервисы приложения"]
        svcBackend["Backend<br/><br/>API и бизнес-логика:<br/>заметки, связи, профиль,<br/>импорт, достижения"]
        svcGraph["Graph Service<br/><br/>граф как продукт:<br/>раскладка, версии, дельты,<br/>push-уведомления"]
        svcWorker["Worker<br/><br/>фоновые задачи:<br/>эмбеддинги, автосвязи,<br/>веса, доставка событий"]
        svcNlp["NLP Service<br/><br/>смысловой анализ:<br/>эмбеддинги, ключевые<br/>слова, похожесть"]
    end

    subgraph data["Хранилища"]
        dbPostgres[("PostgreSQL<br/><br/>заметки, связи,<br/>журнал событий,<br/>векторы")]
        dbRedis[("Redis<br/><br/>очередь задач,<br/>кэш графа,<br/>канал событий")]
        dbMongo[("MongoDB<br/><br/>черновики")]
    end

    user -->|"работает"| app
    app -->|"все запросы"| nginx
    nginx -->|"API"| svcBackend
    nginx -->|"граф API, push-канал"| svcGraph
    svcBackend -->|"данные и события в одной транзакции"| dbPostgres
    svcBackend -.->|"черновики"| dbMongo
    svcBackend -->|"постановка задач"| dbRedis
    svcWorker -->|"забирает задачи, публикует события"| dbRedis
    svcWorker -->|"результаты: автосвязи, веса"| dbPostgres
    svcWorker -->|"анализ текста"| svcNlp
    svcGraph -->|"читает граф"| dbPostgres
    svcGraph -->|"кэш графа, подписка на события"| dbRedis
    svcBackend -.->|"рекомендации (запасной путь)"| svcGraph
    svcGraph -.->|"push: «граф изменился»"| app

    classDef frontend fill:#1E3A8A,stroke:#60A5FA,color:#F8FAFC
    classDef service fill:#14532D,stroke:#4ADE80,color:#F8FAFC
    classDef datastore fill:#7F1D1D,stroke:#F87171,color:#F8FAFC
    classDef highlight fill:#854D0E,stroke:#FBBF24,color:#F8FAFC
    class app frontend
    class svcBackend,svcGraph,svcWorker,svcNlp service
    class dbPostgres,dbRedis,dbMongo datastore
    class nginx highlight
```

Сплошные стрелки — синхронные запросы, пунктир — асинхронные потоки и push. Пользователь не ждёт анализ: всё тяжёлое происходит после ответа, в фоне.

## Жизнь заметки — от создания до автосвязей

Пользователь получает ответ сразу; смысловой анализ и связи достраиваются в фоне за секунды.

```mermaid
%%{init: {'theme': 'base', 'themeVariables': {'background': '#0F172A', 'primaryColor': '#1E293B', 'primaryTextColor': '#F8FAFC', 'primaryBorderColor': '#64748B', 'lineColor': '#CBD5E1', 'edgeLabelBackground': '#0F172A', 'clusterBkg': '#0B1220', 'clusterBorder': '#64748B', 'titleColor': '#F8FAFC'}}}%%
flowchart LR
    pg2[("PostgreSQL")]
    rd2[("Redis<br/>очередь и события")]
    nlp2["NLP Service"]

    s1["1 · Заметка создана<br/><br/>пользователь пишет;<br/>черновик синхронизируется сам"]
    s2["2 · Сохранение<br/><br/>заметка и событие об изменении —<br/>в одной транзакции:<br/>потерять событие нельзя"]
    s3["3 · Задачи в очередь<br/><br/>эмбеддинг, ключевые слова,<br/>автосвязи — всё асинхронно,<br/>ответ уже у пользователя"]
    s4["4 · Worker обогащает<br/><br/>эмбеддинг → поиск похожих →<br/>автосвязи и веса<br/>записываются в базу"]
    s5["5 · События доставлены<br/><br/>ретранслятор публикует события;<br/>Graph Service сбрасывает<br/>устаревший кэш — точечно"]
    s6["6 · Граф обновляется сам<br/><br/>push в браузер → запрос дельты →<br/>изменения ложатся по месту,<br/>без перестройки и мигания"]

    s1 --> s2
    s2 --> s3
    s3 --> s4
    s4 --> s5
    s5 --> s6
    s2 -.->|"заметка + событие"| pg2
    s3 -.->|"задачи"| rd2
    s4 -.->|"автосвязи, веса"| pg2
    s4 -.->|"текст заметки"| nlp2
    s5 -.->|"pub/sub события"| rd2

    classDef frontend fill:#1E3A8A,stroke:#60A5FA,color:#F8FAFC
    classDef service fill:#14532D,stroke:#4ADE80,color:#F8FAFC
    classDef datastore fill:#7F1D1D,stroke:#F87171,color:#F8FAFC
    classDef highlight fill:#854D0E,stroke:#FBBF24,color:#F8FAFC
    class s1,s6 frontend
    class s2,s3,s4 service
    class s5 highlight
    class pg2,rd2 datastore
    class nlp2 service
```

Ключевой принцип: пользователь не ждёт анализ. Если процесс упадёт между сохранением и доставкой — ретранслятор допубликует событие после перезапуска.

## Граф — кэш, загрузка и синхронизация

Мгновенный показ из кэша, точечные обновления по дельте, полная замена только когда сервер забыл версию клиента.

```mermaid
%%{init: {'theme': 'base', 'themeVariables': {'background': '#0F172A', 'primaryColor': '#1E293B', 'primaryTextColor': '#F8FAFC', 'primaryBorderColor': '#64748B', 'lineColor': '#CBD5E1', 'edgeLabelBackground': '#0F172A', 'clusterBkg': '#0B1220', 'clusterBorder': '#64748B', 'titleColor': '#F8FAFC'}}}%%
flowchart LR
    %% Зоны объявлены в обратном порядке намеренно: при внешнем LR mermaid размещает первую объявленную зону нижней.
    subgraph bandB["Б · Синхронизация изменений — цикл, живущий всё время сессии"]
        direction LR
        bTrig["Сигнал об изменении<br/><br/>push по открытому каналу — мгновенно;<br/>опрос раз в 30 с — запасной путь"]
        bAsk["Браузер просит дельту,<br/>называя свою версию"]
        bQ{"Сервер помнит<br/>версию клиента?<br/>снимок живёт 15 минут<br/>и переживает сбросы кэша"}
        bDelta["Точечная дельта<br/><br/>ложится по месту в живой граф:<br/>позиции узлов принадлежат клиенту<br/>и никогда не перезаписываются"]
        bResync["resync — полная замена<br/><br/>версия забыта: клиент берёт граф<br/>целиком и перестраивает сцену —<br/>кандидат прикрываться туманом"]

        bTrig --> bAsk
        bAsk --> bQ
        bQ -->|"да"| bDelta
        bQ -->|"нет"| bResync
        bDelta -.->|"ждёт следующего сигнала"| bTrig
    end

    subgraph bandA["А · Первая загрузка"]
        direction LR
        aOpen["Открытие<br/>приложения"]
        aQ1{"Кэш браузера<br/>свежий?<br/>5 минут"}
        aShow["Мгновенный показ<br/>граф виден сразу,<br/>свежесть догонит дельта"]
        aServer["Запрос на сервер<br/>кэш раскладки валиден → отдать;<br/>иначе пересчитать — это дёшево,<br/>тяжёлая физика только в браузере"]
        aReveal["Проявление из тумана<br/>крупные графы — порциями:<br/>самые связанные узлы первыми,<br/>раскладка не перезапускается"]

        aOpen --> aQ1
        aQ1 -->|"да"| aShow
        aQ1 -->|"нет"| aServer
        aServer --> aReveal
    end

    classDef frontend fill:#1E3A8A,stroke:#60A5FA,color:#F8FAFC
    classDef service fill:#14532D,stroke:#4ADE80,color:#F8FAFC
    classDef datastore fill:#7F1D1D,stroke:#F87171,color:#F8FAFC
    classDef highlight fill:#854D0E,stroke:#FBBF24,color:#F8FAFC
    class aOpen,aReveal frontend
    class aShow,bDelta service
    class aQ1,aServer,bQ,bTrig highlight
    class bResync datastore
```

### В · Правила, которые это держат

- **Событие не теряется** — запись данных и события — одна транзакция; доставка гарантирована ретранслятором.
- **Снимки неизменяемы** — версии клиентов не сбрасываются событиями — только по своему сроку жизни; дельта всегда считается от версии клиента, а не от текущего состояния.
- **Позиции — клиентские** — сервер даёт лишь стартовую расстановку; физика раскладки и координаты живут в браузере, поэтому правки не дёргают граф.
- **Туман — инструмент маскировки** — сегодня: атмосфера и порции при первой загрузке; записанная идея — прикрывать им и перестройки при обновлениях (resync, пересчёт кластеров).

-- Малая обезличенная копия для проверки механизма copy-контура (VERIFY-ENV-1 §3,
-- критерий 5). Содержимое синтетическое от первого байта: никаких реальных данных
-- владельца здесь нет и не было — файл доказывает механизм изоляции и восстановления,
-- а не переносит пользовательское содержимое. Боевая копия реальных данных создаётся
-- только по отдельной процедуре владельца и backup-правилам.

CREATE TABLE IF NOT EXISTS notes (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL,
    title TEXT NOT NULL,
    content TEXT,
    type TEXT NOT NULL DEFAULT 'unknown',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS links (
    id UUID PRIMARY KEY,
    source_note_id UUID NOT NULL,
    target_note_id UUID NOT NULL,
    link_type TEXT NOT NULL DEFAULT 'reference',
    weight FLOAT NOT NULL DEFAULT 1.0
);

-- Синтетический пользователь копии: фиксированные UUID, example-почта отсутствует
-- намеренно — даже технический email здесь не нужен для проверки механизма.
CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY,
    login TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO users (id, login) VALUES
    ('aaaaaaaa-0000-0000-0000-000000000001', 'copyuser1'),
    ('aaaaaaaa-0000-0000-0000-000000000002', 'copyuser2');

INSERT INTO notes (id, user_id, title, content, type) VALUES
    ('bbbbbbbb-0000-0000-0000-000000000001', 'aaaaaaaa-0000-0000-0000-000000000001',
     'Синтетическая заметка копии о графе знаний',
     'Обезличенное содержимое фикстуры: граф знаний связывает заметки через embedding-конвейер.', 'star'),
    ('bbbbbbbb-0000-0000-0000-000000000002', 'aaaaaaaa-0000-0000-0000-000000000001',
     'Синтетическая заметка копии о связях',
     'Обезличенное содержимое фикстуры: связи строятся автоматически после обогащения.', 'planet'),
    ('bbbbbbbb-0000-0000-0000-000000000003', 'aaaaaaaa-0000-0000-0000-000000000002',
     'Синтетическая заметка копии о проверке',
     'Обезличенное содержимое фикстуры: доказательный прогон читает копию read-only.', 'technical');

INSERT INTO links (id, source_note_id, target_note_id, link_type, weight) VALUES
    ('cccccccc-0000-0000-0000-000000000001',
     'bbbbbbbb-0000-0000-0000-000000000001', 'bbbbbbbb-0000-0000-0000-000000000002',
     'reference', 0.91);

# Шпаргалка: Связи в Knowledge Graph

## 🎨 Типы связей (актуальные цвета, LINK-TYPES-1)

| Тип | Цвет | Стиль | Weight multiplier |
|-----|------|-------|-------------------|
| `related` (default) | `#999999` (серый) | Сплошная или `[6, 4]` если weight<0.3 | ×1.0 |
| `dependency` | `#ff6600` (оранжевый) | `[10, 3]`, пунктир бежит по направлению | ×1.0 |
| `parent` / `child` | `#2dd4bf` / `#f472b6` | Сплошная | ×1.0 |
| автосвязь (`source_type=gamma`) | `#4ade80` (зелёный) | Сплошная, тонкая | ×0.55 ширина, ×0.45 прозрачность |

Устаревшие `reference` и `custom` API принимает, но сохраняет как `related`
(миграция 037 сливает их, пары-дубликаты остаются одной связью с большим весом).
Из выбора, фильтров и легенды они убраны. Цикл `dependency` рисуется красным
(`#ef4444`), цепочка подсвечивается в обе стороны от заметки под курсором до
глубины `frontend.graph.dependency_highlight_depth` (по умолчанию 10).

**Файл:** `frontend/src/entities/graph-canvas/lib/link-renderers.ts`

---

## ⚖️ Расчёт веса

### Пользовательские связи
```text
weight = задаётся вручную (по умолчанию 0.5)
```

### Рекомендации (автоматические)
```text
final_weight = α×graph + β×semantic + γ×keyword
```

> **Не реализовано в таком виде — DOC-AUDIT-2, 2026-12-06.** Ни один исполнительный
> путь сейчас не использует эту трёхкомпонентную формулу целиком. Graph-service
> сочетает graph proximity и embedding similarity без keyword-gamma; fallback в
> backend worker имеет keyword-gamma, но semantic component жёстко равен нулю;
> `LinkWeightService` записывает саму NLP similarity как вес связи. Владельцу
> решить: реализовать формулу или переписать раздел.

| Параметр | Значение | Описание |
|----------|----------|----------|
| **α (alpha)** | 0.5 | BFS-обход графа (decay=0.5) |
| **β (beta)** | 0.5 | Косинусное сходство (pgvector) |
| **γ (gamma)** | 0.2 | Jaccard similarity (ключевые слова) |

**Файл:** `knowledge-graph.config.json` → `backend.recommendation`

---

## 📏 Визуализация

### Толщина линии
```typescript
lineWidth = max(1, weight × 4)
// Без множителей для типов
```

| weight | толщина (px) |
|--------|--------------|
| 0.1 | 1.0 |
| 0.5 | 2.0 |
| 0.8 | 3.2 |
| 1.0 | 4.0 |

### Прозрачность
```typescript
opacity = 0.4 + weight × 0.4
```

| weight | opacity |
|--------|---------|
| 0.1 | 0.44 |
| 0.5 | 0.60 |
| 0.8 | 0.72 |
| 1.0 | 0.80 |

---

## 🔐 Безопасность прокси

### ✅ Разрешено
```typescript
['accept', 'content-type', 'x-request-id', 'authorization', 'cookie']
```

### ❌ Заблокировано
```typescript
['connection', 'proxy-', 'transfer-encoding',
 'keep-alive', 'upgrade', 'te']
```

**Почему:** `authorization` и `cookie` пробрасываются намеренно — real-auth
идёт через same-origin прокси `/api` и `/graph-service/api` (hooks.server.ts);
блокируются только hop-by-hop заголовки.

**Файл:** `frontend/src/hooks.server.ts`

---

## 📁 Файлы

| Компонент | Файл |
|-----------|------|
| **Рендеринг** | `frontend/src/entities/graph-canvas/lib/renderer.ts` |
| **Расчёт веса** | `backend/internal/application/recommendation/refresh_service.go` |
| **Jaccard** | `backend/internal/application/recommendation/keyword_similarity.go` |
| **BFS** | `backend/internal/domain/graph/bfs.go` |
| **Конфиг** | `knowledge-graph.config.json` |
| **Прокси** | `frontend/src/hooks.server.ts` |

---

## 🧪 Тесты

```bash
npm run test:unit -- GraphCanvas.links
```

| Файл | Описание |
|------|----------|
| `GraphCanvas.links.spec.ts` | Базовые тесты |
| `GraphCanvas.rendering.spec.ts` | Визуальные тесты |
| `GraphCanvas.links.connection.spec.ts` | Тесты соединений |
| `GraphCanvas.links-detailed.spec.ts` | Детальные тесты |

---

## 🔗 Ссылки

- [Полная документация](GRAPH_LINKS_VISUALIZATION.md)
- [Recommendation Architecture](../architecture/RECOMMENDATION_ARCHITECTURE.md)
- [Recommendation Troubleshooting](../architecture/RECOMMENDATION_TROUBLESHOOTING.md)

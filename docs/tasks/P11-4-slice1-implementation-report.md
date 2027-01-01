# P11-4 slice 1 — отчёт исполнителя

**Исполнитель:** Devin
**Дата:** 2027-01-01
**Постановка:** [`P11-4-graph-clustering.md`](P11-4-graph-clustering.md)
**База прогонов:** `origin/ai-agents @ 0c98385` плюс изменения slice 1

## Краткий итог

Slice 1 реализован как чистый in-memory engine в `services/graph-service/internal/engine`:
модель веса `w(i,j) = alpha·sem(i,j) + beta·rel(i,j)`, локальный детерминированный Louvain,
два продуктовых уровня и наследование id через максимальное пересечение. В layout/API/Redis/UI
engine в этом slice намеренно не подключён; хранение прежнего разбиения, пересчёт по событиям,
имена, масштаб и производительность — следующие slices P11-4.

## Принятые проектные решения внутри недосказанности постановки

1. **Слои Louvain.** Подкластеры — первый слой Louvain, кластеры — второй. Это буквально даёт
   отношение «подкластеры берутся с предыдущего слоя того же расчёта». Вариант
   «предпоследний/последний слой» отвергнут: при стабилизации Louvain последний проход часто
   является терминальным no-op, и оба продуктовых уровня вырождались бы даже там, где содержательная
   иерархия уже найдена. Если граф вообще не агрегируется, оба уровня честно совпадают — это
   ожидаемое вырождение малых данных, а не скрытая фильтрация.
2. **kNN.** Пара становится семантическим ребром, если входит в top-k хотя бы одного конца
   (union направленного kNN в неориентированный граф). Порог `tau` включительный.
3. **Агрегация `rel` по паре.** Несколько строк связей на одной неориентированной паре не
   суммируются: берётся максимальный вклад `base(link_type)·origin(source_type)`. Иначе дубликаты
   и системные пары parent/child механически умножали бы вес без нового доказательства.
4. **Происхождение связи.** Классификация только по `source_type`; `GammaOrigin`/metadata не
   используется. Подтверждённая пользователем gamma-связь уже promoted в `user` и потому является
   ручным доказательством. Неизвестное не-`user` происхождение трактуется консервативно как
   автоматическое: само ребро не создаёт.
5. **Шкала косинуса.** `sem` — сырой косинус векторов. Числа P11-2 в журнале были записаны в
   шкале NLP `/similarity` `(cos+1)/2`; для тех же векторов сырой косинус одной темы ≈0.930,
   несвязанных ≈0.105–0.197, поэтому стартовый `tau=0.7` разделяет их с запасом.

## Что изменено

- `engine/clustering_weight.go` — построение взвешенных рёбер: cosine, порог, kNN, вклад
  ручных/автоматических связей, каноническая неориентированная пара; `links.weight` не читается.
- `engine/clustering_louvain.go` — локальный Louvain без новых зависимостей: канонизация входа,
  фиксированный порядок float-сумм, локальный xorshift-порядок узлов из configured seed,
  агрегация уровней, выбор первых двух продуктовых уровней.
- `engine/clustering.go` — orchestration, наследование id one-to-one по максимальному пересечению,
  детерминированные UUID-shaped id для новых групп, инвариант вложенности подкластеров.
- `engine/testdata/crosslingual_embeddings.json` — разовая фикстура реальных векторов
  `paraphrase-multilingual-MiniLM-L12-v2` из офлайн model cache проекта. Сырые косинусы:
  ru/en «machine learning» = **0.93045177**, ru ML/ru borscht = **0.19680782**,
  en ML/ru borscht = **0.10411364**.
- `internal/config/config.go`, `config/graph_service.json`, `knowledge-graph.config.json` —
  JSON-only параметры `graph_service.clustering.*`; missing key сохраняет engine default,
  явный ноль является калибровочным значением.
- `docs/architecture/ARCHITECTURE_SUMMARY.md`, `docs/operations/CONFIGURATION_EN.md`,
  `docs/operations/CONFIGURATION_RU.md`, `docs/operations/CONFIG_REGISTRY.md` — поведение и
  конфигурация записаны.

## Доказательные тесты

Команды прогонов:

```
cd services/graph-service && go test ./internal/engine ./internal/config -count=10
cd services/graph-service && go test ./... -count=1
cd services/graph-service && go vet ./...
```

Покрытие по критериям slice 1:

| Проверка | Тест |
|---|---|
| два пересчёта и перестановка входа дают тот же результат | `TestClusterGraphDeterministicRepeatedAndPermuted`, `TestDeterministicLouvainInputOrderAndDuplicateEdges`, `TestBuildClusteringEdgesInputPermutationIsDeterministic` |
| ru/en одна тема на векторах финальной модели вместе | `TestClusterGraphCrossLingualSameTopicFinalModelVectors` |
| добавление заметки не переименовывает несвязанный кластер | `TestClusterGraphAddingNotePreservesUnrelatedClusterIDs` |
| больший осколок split сохраняет id | `TestInheritClusterIDsSplitLargerFragmentKeepsID` |
| равный split не отдаёт один id двум осколкам | `TestInheritClusterIDsEqualSplitIsOneToOneAndDeterministic` |
| новые id стабильны и различны по namespace | `TestInheritClusterIDsNewIDsAreDeterministicAndNamespaced` |
| повреждённое прежнее состояние не дублирует один id | `TestInheritClusterIDsDuplicatePreviousIDCannotBeUsedTwice` |
| `links.weight` не участвует | `TestBuildClusteringEdgesLinkWeightIsIgnored` |
| автосвязь одна ребро не создаёт, но усиливает semantic/manual | `TestBuildClusteringEdgesAutomaticLinkAloneCreatesNoEdge`, `TestBuildClusteringEdgesAutomaticLinkStrengthensSemanticEdge` |
| promoted gamma остаётся ручной по `source_type` | `TestBuildClusteringEdgesPromotedGammaIsManualBySourceType` |
| ровно два уровня, не вырожденные на иерархической фикстуре | `TestClusterGraphTwoLevelsAreNestedAndNonDegenerate`, `TestLouvainFirstTwoLayersAreFineThenCoarse` |
| каждый подкластер целиком в родителе | `TestClusterGraphTwoLevelsAreNestedAndNonDegenerate`, `TestLouvainHierarchyIsNested` |
| граница tau включительна | `TestBuildClusteringEdgesThresholdBoundaryIsInclusive` |
| NaN/Inf embeddings не создают semantic edge | `TestBuildClusteringEdgesNonFiniteEmbeddingCreatesNoSemanticEdge` |
| config missing/zero semantics | `TestLoadClusteringParamsPartialJSONKeepsDefaultsAndHonorsZero`, `TestLoadClusteringParamsFixedTypeAndOriginValues` |

## Мутационные пробы (каждая на реальном пути, файл восстановлен)

| Мутация | Проверяющий тест | Итог |
|---|---|---|
| `links.weight` умножает `rel(i,j)` в `relationalContribution` | `TestBuildClusteringEdgesLinkWeightIsIgnored` | **красная** |
| автосвязь с положительным `rel` может создать ребро без semantic/manual | `TestBuildClusteringEdgesAutomaticLinkAloneCreatesNoEdge` | **красная** |
| promoted gamma классифицируется как автоматическая по `GammaOrigin` | `TestBuildClusteringEdgesPromotedGammaIsManualBySourceType` | **красная** |
| при split id получает меньший фрагмент (обратное сравнение overlap) | `TestInheritClusterIDsSplitLargerFragmentKeepsID` | **красная** |
| уровень кластера вырожден в уровень подкластера | `TestClusterGraphTwoLevelsAreNestedAndNonDegenerate` | **красная** |
| порог tau становится строгим | `TestBuildClusteringEdgesThresholdBoundaryIsInclusive` | **красная** |

Новых дефектов adversarial-фаза после этих атак не нашла; зелёных мутаций на реальном пути нет.

## Границы slice 1

- Нет чтения прежнего разбиения из Redis/БД: `ClusterGraph` принимает `previous` явным входом,
  поэтому наследование уже доказуемо чисто, а интеграция хранения остаётся следующему slice.
- Нет изменения `LayoutNode`, `/graph/full`, дельты и кэша — их hash/delta semantics нужно
  проектировать отдельно, а не смешивать с доказательством ядра.
- Нет производительного замера на 1000 заметках. Текущее построение semantic frontier — `O(n²·dim)`
  по времени и `O(n²)` worst-case по памяти кандидатов; это осознанно приемлемо для первого
  доказательного ядра, но критерий 9 замеряется и, при необходимости, оптимизируется отдельно.
- Имена кластеров, команда принудительного пересчёта, API и отрисовка не входят в slice 1.

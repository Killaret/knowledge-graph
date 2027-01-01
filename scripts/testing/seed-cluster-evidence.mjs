// P11-4 criterion 7 evidence seeding: thematic notes through the real import
// path (POST /api/v1/import/batch) so clustering has a genuine signal — four
// themes with mixed ru/en content and intra-theme manual links. Then polls
// graph-service until cluster assignments appear (event-driven recompute) and
// reports what the pipeline produced. A screenshot run without this seed shows
// the degenerate near-identical template seed, which proves nothing about
// cluster rendering.
//
// Usage: node scripts/testing/seed-cluster-evidence.mjs   (test stack up)

const BACKEND = process.env.BACKEND_URL ?? "http://127.0.0.1:18083";
const GRAPH_SERVICE = process.env.GRAPH_SERVICE_URL ?? "http://127.0.0.1:29091";
const POLL_TIMEOUT_MS = Number(process.env.CLUSTER_POLL_TIMEOUT_MS ?? 8 * 60 * 1000);

const THEMES = [
  {
    key: "astro",
    notes: [
      { title: "Чёрные дыры и горизонт событий", content: "Чёрная дыра — область пространства-времени, где гравитация настолько сильна, что даже свет не может покинуть её. Горизонт событий marks the boundary beyond which nothing returns. Масса чёрной дыры определяет радиус Шварцшильда, а аккреционный диск разогревается до рентгеновских температур." },
      { title: "Star formation in molecular clouds", content: "Stars form inside cold molecular clouds when gravity overcomes gas pressure. A protostar accretes matter from the surrounding envelope until fusion ignites in the core. Рождение звёзд происходит в плотных молекулярных облаках, где пыль экранирует ультрафиолет." },
      { title: "Экзопланеты и метод транзитов", content: "Экзопланета — планета за пределами Солнечной системы. Транзитный метод регистрирует периодическое падение блеска звезды, когда планета проходит по её диску. Thousands of exoplanets confirmed, many in habitable zones where liquid water could exist on the surface." },
      { title: "Dark matter and galaxy rotation", content: "Galaxy rotation curves stay flat far beyond the visible disk, implying unseen mass. Тёмная материя не излучает свет, но её гравитация удерживает галактики от распада. Кандидаты включают слабо взаимодействующие массивные частицы и первичные чёрные дыры." },
      { title: "Телескопы нового поколения", content: "Космические телескопы в инфракрасном диапазоне видят сквозь пылевые облака к первым галактикам. Adaptive optics corrects atmospheric distortion for ground observatories. Разрешение зависит от диаметра зеркала и длины волны наблюдения." },
      { title: "Galaxy collisions and mergers", content: "Galaxies collide over hundreds of millions of years, triggering bursts of star formation. Слияние галактик перераспределяет звёзды, газ и тёмную материю. Млечный Путь и Андромеда сближаются и eventually will merge into a single elliptical galaxy." },
    ],
  },
  {
    key: "cooking",
    notes: [
      { title: "Хлеб на закваске", content: "Закваска — это дикие дрожжи и молочнокислые бактерии, живущие в муке и воде. Долгая холодная ферментация развивает вкус и аромат хлеба. Hydration levels change the crumb structure; wetter dough gives open pores and a crisp crust." },
      { title: "Knife skills and kitchen safety", content: "A sharp knife is safer than a dull one because it needs less force. Правильный захват — клинок большим и указательным пальцами, пальцы направляющей руки подогнуты когтем. Ровные ломтики режутся скользящим движением, а не нажимом." },
      { title: "Соусы на основе эмульсий", content: "Эмульсия — смесь несмешивающихся жидкостей, например масла и воды. Голландез и майонез держатся на лецитине желтка. Temperature control prevents the sauce from splitting; add fat slowly while whisking constantly." },
      { title: "Паста и время варки", content: "Свежая паста варится две-три минуты, сухая — восемь-двенадцать. Вода должна быть солёной как море — это единственный шанс приправить саму пасту. Reserve a cup of starchy pasta water to bind the sauce to the noodles." },
      { title: "Специи и прожаривание", content: "Сухие специи раскрываются в горячем масле — феромоны и эфирные масла растворимы в жире. Тмин, кориандр и зира терпят высокую температуру, а паприка горит. Toast whole seeds before grinding for deeper flavor in curries and stews." },
      { title: "Обжарка мяса и реакция Майяра", content: "Реакция Майяра — это потемнение и аромат при нагреве белков с сахарами выше 140 градусов. Сухая поверхность обжаривается лучше — влага отбирает тепло на испарение. Resting meat after roasting lets juices redistribute through the muscle." },
    ],
  },
  {
    key: "database",
    notes: [
      { title: "Индексы и планы запросов", content: "B-tree индекс ускоряет поиск равенства и диапазонов ценой замедления записи. Планировщик выбирает план по статистике — устаревшая статистика даёт катастрофические планы. Composite indexes follow the leftmost prefix rule for multi-column lookups." },
      { title: "Transactions and isolation levels", content: "Read committed hides uncommitted data; repeatable read freezes a snapshot per transaction. Serializable предотвращает фантомные чтения ценой конфликтов и повторов. Выбор уровня изоляции — это компромисс между корректностью и параллелизмом." },
      { title: "Репликация и отставание реплик", content: "Асинхронная репликация не замедляет мастер, но реплика может отставать на секунды. Чтение с реплики отдаёт устаревшие данные — для критичных чтений нужен мастер. Synchronous replication waits for the replica acknowledgment before committing." },
      { title: "Кэширование и инвалидация", content: "Кэш ускоряет чтение, но порождает проблему инвалидации — одну из двух трудных вещей в информатике. Cache-aside pattern reads through the cache and fills misses. Штампующее стадо при истечении ключа лечится блокировкой или ранним пересчётом." },
      { title: "Schema migrations in production", content: "Migrations must be backward-compatible because old and new code run side by side during deployment. Добавление колонки с default блокирует таблицу в старых версиях postgres. Раскатка в две фазы — расширение, потом свёртка — позволяет откат без потери данных." },
      { title: "Оптимизация медленных запросов", content: "EXPLAIN ANALYZE показывает реальное время каждого узла плана. Секвенс-скан на большой таблице — обычно пропавший индекс или несовпадение типов. Covering indexes include every column the query needs so the table itself is never touched." },
    ],
  },
  {
    key: "music",
    notes: [
      { title: "Аккордовые последовательности", content: "Каденция — это формула завершения музыкальной фразы. Ступени II-V-I образуют основу джазовой гармонии. Borrowed chords from the parallel minor add colour to a major key progression without leaving the tonal centre." },
      { title: "Counterpoint and voice leading", content: "Counterpoint is the art of independent melodies sounding together. Параллельные квинты и октавы запрещены в строгом стиле, потому что голоса теряют самостоятельность. Каждый голос должен быть мелодичен сам по себе." },
      { title: "Ритм и синкопы", content: "Синкопа смещает акцент со сильной доли на слабую и создаёт напряжение. Полиритмия накладывает несовпадающие ритмические структуры — три против двух. Swing timing stretches the off-beat instead of playing straight eighths." },
      { title: "Оркестровка и тембры", content: "Оркестровка распределяет музыкальный материал между инструментами по их тембрам и регистрам. Скрипки несут мелодию в верхнем регистре, а валторны заполняют середину. Doubling a melody across octaves and sections changes its weight and colour." },
      { title: "Гармония и обертона", content: "Обертоновый ряд — натуральные резонансы, порождающие интервалы квинты и кварты. Консонанс и диссонанс определяются отношением частот — простые дроби звучат чище. Темперация жертвует чистотой интервалов ради свободной модуляции между тональностями." },
      { title: "Acoustics of concert halls", content: "Reverberation time shapes how music sounds: too short feels dry, too long blurs fast passages. Зал обувной коробки даёт сильные боковые отражения, которые слушатель воспринимает как объём. Акустика зала — часть инструмента оркестра." },
    ],
  },
];

function uuid() {
  return crypto.randomUUID();
}

async function login() {
  for (let attempt = 0; attempt < 5; attempt++) {
    const resp = await fetch(`${BACKEND}/api/v1/auth/login`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ login: "testuser", password: "TestPassword123!" }),
    });
    if (resp.ok) return (await resp.json()).access_token;
    const reg = await fetch(`${BACKEND}/api/v1/auth/register`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        login: "testuser",
        email: "testuser@example.com",
        password: "TestPassword123!",
      }),
    });
    if (!reg.ok && reg.status !== 409 && reg.status !== 400) {
      throw new Error(`register failed: ${reg.status} ${await reg.text()}`);
    }
    await new Promise((r) => setTimeout(r, 1500));
  }
  throw new Error("testuser login failed after retries");
}

async function main() {
  const token = await login();
  const headers = { "Content-Type": "application/json", Authorization: `Bearer ${token}` };

  // Build the import payload: client-supplied UUIDs so links can reference
  // notes created in the same batch — the documented import/batch flow.
  const notes = [];
  const links = [];
  for (const theme of THEMES) {
    const ids = theme.notes.map(() => uuid());
    theme.notes.forEach((note, i) => {
      notes.push({
        id: ids[i],
        title: `[P11-4] ${note.title}`,
        content: note.content,
        type: "star",
      });
    });
    // Chain the theme's notes pairwise: the manual-link component of the
    // clustering weight must reinforce the semantic one inside each theme.
    for (let i = 0; i + 1 < ids.length; i++) {
      links.push({ source_note_id: ids[i], target_note_id: ids[i + 1], link_type: "related" });
    }
    links.push({ source_note_id: ids[ids.length - 1], target_note_id: ids[0], link_type: "related" });
  }

  console.log(`importing ${notes.length} themed notes with ${links.length} links...`);
  const resp = await fetch(`${BACKEND}/api/v1/import/batch`, {
    method: "POST",
    headers,
    body: JSON.stringify({ notes, links }),
  });
  if (!resp.ok) throw new Error(`import/batch failed: ${resp.status} ${await resp.text()}`);
  const result = await resp.json();
  const created = result?.data?.created_notes?.length ?? result?.created_notes?.length ?? 0;
  const failedNotes = result?.data?.failed_notes?.length ?? result?.failed_notes?.length ?? 0;
  console.log(`import result: created=${created} failed_notes=${failedNotes}`);
  if (failedNotes > 0) {
    console.log("failed note details:", JSON.stringify(result.data?.failed_notes ?? result.failed_notes).slice(0, 500));
  }
  if (created === 0) throw new Error("no notes created — the import path is broken, evidence impossible");

  // Poll graph-service until the event-driven recompute assigns clusters.
  // Skip-auth scope sees every note, so the direct port suffices — no proxy.
  console.log("waiting for embeddings + clustering (event-driven recompute)...");
  const deadline = Date.now() + POLL_TIMEOUT_MS;
  let last = null;
  while (Date.now() < deadline) {
    await new Promise((r) => setTimeout(r, 10000));
    try {
      const g = await fetch(`${GRAPH_SERVICE}/api/v1/graph/full?layout=2d`);
      if (!g.ok) continue;
      const body = await g.json();
      const data = body.data ?? body;
      const themed = (data.nodes ?? []).filter((n) => (n.title ?? "").startsWith("[P11-4]"));
      const clustered = themed.filter((n) => n.cluster_id);
      last = {
        totalNodes: (data.nodes ?? []).length,
        themed: themed.length,
        clustered: clustered.length,
        distinct: new Set(clustered.map((n) => n.cluster_id)).size,
        clusterMeta: (data.clusters ?? []).length,
      };
      console.log("poll:", JSON.stringify(last));
      if (clustered.length >= themed.length * 0.8 && (data.clusters ?? []).length >= 2) {
        console.log("\nclustering live. cluster names:");
        for (const c of (data.clusters ?? []).slice(0, 10)) {
          console.log(`  - ${c.id.slice(0, 8)}: "${c.name ?? ""}" color=${c.color} size=${c.size}`);
        }
        console.log("\nDONE — run the capture: cd frontend && node scripts/capture-p11-4-clusters.mjs");
        return;
      }
    } catch {
      /* stack still warming */
    }
  }
  throw new Error(
    `timed out waiting for clustering; last state: ${JSON.stringify(last)}. ` +
      "If embeddings never arrive check the worker/nlp containers; if the partition never recomputes run the forced recalc command against the test stack."
  );
}

main().catch((err) => {
  console.error(err.message ?? err);
  process.exit(1);
});

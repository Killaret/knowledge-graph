// P11-4 criterion 9 live scale measurement.
//
// The engine benchmark proves only the pure O(n²·dim) clustering core. This
// script measures the production path instead: PostgreSQL note/link/embedding
// and keyword reads, Redis previous-state/result writes, cluster naming, the
// HTTP /graph/full API path, and the documented clustering-recalc command.
//
// The fixture is synthetic but storage-shaped: 1000 real rows in 10 semantic
// blobs, 384-dimensional vectors for the configured NLP model, real keywords
// and manual related links. It is meant for a disposable test stack only.
//
// Required stand: the canonical isolated test stack started with
// GRAPH_FULL_LIMIT=1000 and SKIP_AUTH=false. The defaults below already point
// at its container names and host ports:
//   node scripts/testing/measure-p11-4-scale.mjs
//
// The graph-service container must run with SKIP_AUTH=false and
// GRAPH_SERVICE_TRUST_USER_HEADER=true so X-User-Id selects exactly the
// fixture owner's scope. Otherwise SKIP_AUTH would measure the unscoped graph.

import { spawnSync } from "node:child_process";
import { writeFileSync, mkdirSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { performance } from "node:perf_hooks";

const GRAPH_SERVICE_URL = process.env.GRAPH_SERVICE_URL ?? "http://127.0.0.1:29091";
const POSTGRES_CONTAINER = process.env.POSTGRES_CONTAINER ?? "kg-test-postgres";
const POSTGRES_USER = process.env.POSTGRES_USER ?? "kb_user";
const POSTGRES_PASSWORD = process.env.POSTGRES_PASSWORD ?? "kb_password";
const POSTGRES_DB = process.env.POSTGRES_DB ?? "knowledge_test";
const POSTGRES_PORT = process.env.POSTGRES_PORT ?? "15434";
const REDIS_PORT = process.env.REDIS_PORT ?? "16381";
const REDIS_CONTAINER = process.env.REDIS_CONTAINER ?? "kg-test-redis";
const GRAPH_SERVICE_CONTAINER = process.env.GRAPH_SERVICE_CONTAINER ?? "kg-test-graph-service";
const INTERNAL_TOKEN = process.env.GRAPH_SERVICE_INTERNAL_TOKEN ?? "test-internal-token";
const NLP_MODEL = process.env.NLP_MODEL_NAME ?? "paraphrase-multilingual-MiniLM-L12-v2";
const REPORT_PATH = process.env.REPORT_PATH ?? "tmp/p11-4-scale-measurement.json";
const RUNS = Number(process.env.MEASURE_RUNS ?? 3);
const NOTE_COUNT = 1000;
const CLUSTER_COUNT = 10;
const PER_CLUSTER = NOTE_COUNT / CLUSTER_COUNT;
const USER_ID = "11111111-1111-4111-8111-111111111111";

function fail(message) {
  console.error(`measure-p11-4-scale: ${message}`);
  process.exit(1);
}

if (!POSTGRES_DB.includes("test") && process.env.P114_SCALE_FIXTURE_ALLOW !== "1") {
  fail(
    `refusing to write the disposable fixture into non-test database ${POSTGRES_DB}; ` +
      "set P114_SCALE_FIXTURE_ALLOW=1 only if you really mean it"
  );
}

function dockerSql(sql, label) {
  const proc = spawnSync(
    "docker",
    ["exec", "-i", POSTGRES_CONTAINER, "psql", "-U", POSTGRES_USER, "-d", POSTGRES_DB, "-v", "ON_ERROR_STOP=1", "-qAt"],
    { input: sql, encoding: "utf8", maxBuffer: 32 * 1024 * 1024 }
  );
  if (proc.error) fail(`${label}: docker exec failed: ${proc.error.message}`);
  if (proc.status !== 0) fail(`${label}: psql exited ${proc.status}: ${proc.stderr || proc.stdout}`);
  return proc.stdout.trim();
}

function sqlString(value) {
  return `'${String(value).replaceAll("'", "''")}'`;
}

function noteId(index) {
  return `00000000-0000-4000-8000-${String(index).padStart(12, "0")}`;
}

function vectorFor(cluster, index) {
  // Deterministic orthogonal-ish blobs. The strong cluster dimension keeps
  // intra-cluster cosine above the 0.7 semantic threshold; small noise across
  // the remaining dimensions prevents a degenerate zero-vector fixture.
  const dims = new Array(384).fill(0);
  dims[cluster] = 0.92;
  let state = (cluster + 1) * 1000003 + index * 9176 + 42;
  for (let d = 0; d < dims.length; d++) {
    state = (state * 1664525 + 1013904223) >>> 0;
    dims[d] += ((state / 0xffffffff) - 0.5) * 0.035;
  }
  return `[${dims.map((v) => v.toFixed(6)).join(",")}]`;
}

function buildFixtureSql() {
  const themes = [
    "astrophysics", "cooking", "databases", "music", "gardening",
    "topology", "carpentry", "linguistics", "cycling", "architecture",
  ];
  const statements = [];
  statements.push("BEGIN");
  statements.push(
    `INSERT INTO users (id, login, password_hash, role) VALUES ('${USER_ID}', 'p114_scale_fixture', 'not-a-login-credential', 'user') ON CONFLICT (id) DO NOTHING`
  );
  // Re-running the measurement replaces only the rows owned by this dedicated
  // fixture user. The cascade removes fixture embeddings, keywords and links.
  statements.push(`DELETE FROM notes WHERE creator_id = '${USER_ID}'`);

  for (let c = 0; c < CLUSTER_COUNT; c++) {
    for (let j = 0; j < PER_CLUSTER; j++) {
      const index = c * PER_CLUSTER + j;
      const id = noteId(index);
      const theme = themes[c];
      const title = `P11-4 scale ${theme} ${j}`;
      const content = `Synthetic criterion-9 measurement note about ${theme}; fixture item ${j}.`;
      statements.push(
        `INSERT INTO notes (id, title, content, type, creator_id, is_public) VALUES ('${id}', ${sqlString(title)}, ${sqlString(content)}, 'star', '${USER_ID}', false)`
      );
    }
  }

  for (let c = 0; c < CLUSTER_COUNT; c++) {
    const values = [];
    for (let j = 0; j < PER_CLUSTER; j++) {
      const index = c * PER_CLUSTER + j;
      values.push(`('${noteId(index)}', '${vectorFor(c, j)}'::vector, '${NLP_MODEL}')`);
    }
    statements.push(`INSERT INTO note_embeddings (note_id, embedding, model_name) VALUES ${values.join(",")}`);
  }

  for (let c = 0; c < CLUSTER_COUNT; c++) {
    const values = [];
    const theme = themes[c];
    for (let j = 0; j < PER_CLUSTER; j++) {
      const id = noteId(c * PER_CLUSTER + j);
      values.push(`('${id}', ${sqlString(theme)}, ${sqlString(theme)}, 1.0, 'p11-4-scale-fixture')`);
      values.push(`('${id}', ${sqlString(`${theme} method`)}, ${sqlString(`${theme} method`)}, 0.8, 'p11-4-scale-fixture')`);
    }
    statements.push(`INSERT INTO note_keywords (note_id, keyword, surface, weight, extractor) VALUES ${values.join(",")}`);
  }

  for (let c = 0; c < CLUSTER_COUNT; c++) {
    const values = [];
    for (let j = 0; j < PER_CLUSTER; j++) {
      const a = noteId(c * PER_CLUSTER + j);
      const b1 = noteId(c * PER_CLUSTER + ((j + 1) % PER_CLUSTER));
      const b2 = noteId(c * PER_CLUSTER + ((j + 2) % PER_CLUSTER));
      values.push(`('${a}', '${b1}', 'related', 0.8, '${USER_ID}', 'user')`);
      values.push(`('${a}', '${b2}', 'related', 0.6, '${USER_ID}', 'user')`);
    }
    statements.push(`INSERT INTO links (source_note_id, target_note_id, link_type, weight, creator_id, source_type) VALUES ${values.join(",")}`);
  }

  statements.push("COMMIT");
  return statements.join(";\n") + ";\n";
}

function verifyCounts() {
  const out = dockerSql(
    `SELECT (SELECT count(*) FROM notes WHERE creator_id='${USER_ID}' AND deleted_at IS NULL) || '|' ||
            (SELECT count(*) FROM note_embeddings ne JOIN notes n ON n.id=ne.note_id WHERE n.creator_id='${USER_ID}' AND ne.model_name='${NLP_MODEL}') || '|' ||
            (SELECT count(DISTINCT nk.note_id) FROM note_keywords nk JOIN notes n ON n.id=nk.note_id WHERE n.creator_id='${USER_ID}') || '|' ||
            (SELECT count(*) FROM links WHERE creator_id='${USER_ID}' AND deleted_at IS NULL)`,
    "verify fixture counts"
  );
  const [notes, embeddings, keywordNotes, links] = out.split("|").map(Number);
  if (notes !== NOTE_COUNT || embeddings !== NOTE_COUNT || keywordNotes !== NOTE_COUNT || links !== NOTE_COUNT * 2) {
    fail(`fixture verification failed: notes=${notes}, embeddings=${embeddings}, keywordNotes=${keywordNotes}, links=${links}`);
  }
  return { notes, embeddings, keyword_notes: keywordNotes, links };
}

function touchEmbeddings() {
  dockerSql(
    `UPDATE note_embeddings SET updated_at = now() WHERE note_id IN (SELECT id FROM notes WHERE creator_id='${USER_ID}')`,
    "touch embedding fingerprints"
  );
}

function cleanupFixture() {
  // The measurement is storage-level and therefore cannot rely on backend
  // events. Remove only the dedicated fixture rows, then flush the disposable
  // test Redis so no direct-SQL stale layout/state can be served afterwards.
  dockerSql(`DELETE FROM notes WHERE creator_id='${USER_ID}'`, "cleanup fixture notes");
  dockerSql(`DELETE FROM users WHERE id='${USER_ID}'`, "cleanup fixture user");
  const proc = spawnSync("docker", ["exec", REDIS_CONTAINER, "redis-cli", "FLUSHDB"], {
    encoding: "utf8",
  });
  if (proc.status !== 0) {
    console.warn(`fixture cleanup: redis flush failed: ${proc.stderr || proc.stdout}`);
  }
}

function checkGraphServiceMode() {
  const proc = spawnSync("docker", ["inspect", GRAPH_SERVICE_CONTAINER, "--format", "{{json .Config.Env}}"], {
    encoding: "utf8",
  });
  if (proc.status !== 0) {
    if (process.env.P114_ASSUME_USER_SCOPE === "1") return;
    fail(`cannot inspect ${GRAPH_SERVICE_CONTAINER}; set P114_ASSUME_USER_SCOPE=1 only when the service is known to run SKIP_AUTH=false`);
  }
  const env = JSON.parse(proc.stdout);
  const skipAuth = env.find((v) => v.startsWith("SKIP_AUTH="))?.split("=").slice(1).join("=");
  const trust = env.find((v) => v.startsWith("GRAPH_SERVICE_TRUST_USER_HEADER="))?.split("=").slice(1).join("=");
  if (skipAuth !== "false" || trust !== "true") {
    fail(
      `graph-service must run with SKIP_AUTH=false and GRAPH_SERVICE_TRUST_USER_HEADER=true for the user-scope measurement; got SKIP_AUTH=${skipAuth}, TRUST=${trust}`
    );
  }
}

async function fetchFullGraph(nocache) {
  const url = `${GRAPH_SERVICE_URL}/api/v1/graph/full?limit=1000${nocache ? "&nocache=1" : ""}`;
  const started = performance.now();
  const response = await fetch(url, {
    headers: {
      "X-Internal-Auth": INTERNAL_TOKEN,
      "X-User-Id": USER_ID,
    },
  });
  const text = await response.text();
  const totalMs = performance.now() - started;
  if (!response.ok) fail(`/graph/full failed: HTTP ${response.status}: ${text.slice(0, 500)}`);
  let body;
  try {
    body = JSON.parse(text);
  } catch (error) {
    fail(`/graph/full returned non-JSON: ${error.message}`);
  }
  const data = body.data ?? body;
  const nodes = data.nodes ?? [];
  const fixtureNodes = nodes.filter((node) => String(node.title ?? "").startsWith("P11-4 scale "));
  const clustered = fixtureNodes.filter((node) => node.cluster_id);
  return {
    total_ms: totalMs,
    nodes: nodes.length,
    fixture_nodes: fixtureNodes.length,
    clustered_fixture_nodes: clustered.length,
    clusters: (data.clusters ?? []).length,
    subclusters: (data.subclusters ?? []).length,
    hash: body.meta?.hash ?? null,
    bytes: text.length,
  };
}

function assertScaleMeasurement(measurement, label) {
  if (measurement.nodes !== NOTE_COUNT || measurement.fixture_nodes !== NOTE_COUNT) {
    fail(`${label}: expected exactly 1000 fixture nodes in the measured scope, got nodes=${measurement.nodes}, fixture=${measurement.fixture_nodes}`);
  }
  if (measurement.clustered_fixture_nodes < NOTE_COUNT * 0.8 || measurement.clusters < 2) {
    fail(`${label}: clustering evidence absent/degenerate: clustered=${measurement.clustered_fixture_nodes}, clusters=${measurement.clusters}`);
  }
}

function measureRecalcCommand() {
  mkdirSync("tmp", { recursive: true });
  const binary = resolve(process.platform === "win32" ? "tmp/p114-clustering-recalc.exe" : "tmp/p114-clustering-recalc");
  const build = spawnSync("go", ["build", "-o", binary, "./cmd/clustering-recalc"], {
    cwd: "services/graph-service",
    encoding: "utf8",
  });
  if (build.status !== 0) fail(`build clustering-recalc failed: ${build.stderr || build.stdout}`);

  const env = {
    ...process.env,
    POSTGRES_URL: `postgresql://${POSTGRES_USER}:${encodeURIComponent(POSTGRES_PASSWORD)}@127.0.0.1:${POSTGRES_PORT}/${POSTGRES_DB}?sslmode=disable`,
    REDIS_URL: `127.0.0.1:${REDIS_PORT}`,
    GRAPH_FULL_LIMIT: "1000",
    NLP_MODEL_NAME: NLP_MODEL,
  };
  const started = performance.now();
  const proc = spawnSync(binary, ["-scope", USER_ID, "-force=true", "-timeout", "2m"], {
    encoding: "utf8",
    env,
  });
  const totalMs = performance.now() - started;
  const output = `${proc.stdout ?? ""}${proc.stderr ?? ""}`;
  if (proc.status !== 0) fail(`clustering-recalc failed: ${output}`);
  return { total_ms: totalMs, output: output.trim() };
}

async function main() {
  console.log("preparing 1000-note storage-shaped fixture...");
  dockerSql(buildFixtureSql(), "load fixture");
  const counts = verifyCounts();
  console.log("fixture verified:", counts);

  try {
  checkGraphServiceMode();

  const coldRuns = [];
  for (let run = 1; run <= RUNS; run++) {
    // updated_at is part of the input fingerprint. Touching it forces a real
    // recompute even though the memoized result of the previous iteration is
    // present; the fixture content itself remains unchanged.
    touchEmbeddings();
    const measurement = await fetchFullGraph(true);
    assertScaleMeasurement(measurement, `cold API run ${run}`);
    coldRuns.push(measurement);
    console.log(
      `cold API run ${run}: ${measurement.total_ms.toFixed(1)} ms, nodes=${measurement.nodes}, clusters=${measurement.clusters}, subclusters=${measurement.subclusters}`
    );
  }

  const warm = await fetchFullGraph(false);
  console.log(`warm API cache hit: ${warm.total_ms.toFixed(1)} ms, nodes=${warm.nodes}`);

  console.log("measuring documented clustering-recalc command...");
  const command = measureRecalcCommand();
  console.log(`clustering-recalc forced run: ${command.total_ms.toFixed(1)} ms`);
  console.log(command.output.split("\n").filter((line) => line.includes(USER_ID)).join("\n"));

  const sorted = coldRuns.map((m) => m.total_ms).sort((a, b) => a - b);
  const report = {
    measured_at: new Date().toISOString(),
    graph_service_url: GRAPH_SERVICE_URL,
    postgres_container: POSTGRES_CONTAINER,
    fixture: {
      user_id: USER_ID,
      notes: NOTE_COUNT,
      semantic_blobs: CLUSTER_COUNT,
      links: NOTE_COUNT * 2,
      vector_dimensions: 384,
      model: NLP_MODEL,
    },
    counts,
    api_cold_runs_ms: coldRuns.map((m) => Number(m.total_ms.toFixed(3))),
    api_cold_median_ms: Number(sorted[Math.floor(sorted.length / 2)].toFixed(3)),
    api_cold_max_ms: Number(sorted[sorted.length - 1].toFixed(3)),
    api_warm_cache_ms: Number(warm.total_ms.toFixed(3)),
    cold_details: coldRuns,
    recalc_command_ms: Number(command.total_ms.toFixed(3)),
    recalc_output: command.output,
    budget_seconds: 2,
  };
  mkdirSync(dirname(REPORT_PATH), { recursive: true });
  writeFileSync(REPORT_PATH, JSON.stringify(report, null, 2));
  console.log(`report written to ${REPORT_PATH}`);

  const over = report.api_cold_max_ms > 2000 || report.recalc_command_ms > 2000;
  console.log(
    `criterion-9 summary: API cold median=${report.api_cold_median_ms} ms max=${report.api_cold_max_ms} ms; command=${report.recalc_command_ms} ms; budget=2000 ms`
  );
  if (over) {
    console.error("criterion-9 budget exceeded");
    process.exitCode = 2;
  }
  } finally {
    if (process.env.P114_SCALE_KEEP_FIXTURE !== "1") {
      try {
        cleanupFixture();
        console.log("fixture cleanup complete");
      } catch (error) {
        console.warn(`fixture cleanup failed: ${error.message}`);
      }
    }
  }
}

main().catch((error) => fail(error.stack ?? error.message ?? String(error)));

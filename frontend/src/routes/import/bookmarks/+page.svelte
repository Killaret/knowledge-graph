<script lang="ts">
  import { goto } from "$app/navigation";
  import { onMount } from "svelte";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import { extractURLs, extractURLsFromHTML, chunk } from "$shared/utils/extract-urls";
  import { isImportable, toImportItems } from "$shared/utils/import-preview-items";
  import { isAuthenticated, initAuth } from "$shared/stores/auth.svelte.js";
  import { useRequireAuth } from "$shared/composables/auth";
  import {
    previewBookmarks,
    createBookmarksImport,
    getImportStatus,
    MAX_IMPORT_BATCH_SIZE,
    type ImportItem,
    type ImportPreviewItem,
    type ImportTaskStatus,
  } from "$shared/api/import";
  import Button from "$components/atoms/Button.svelte";
  import StateIllustration from "$components/atoms/StateIllustration.svelte";
  import ImportReviewPanel from "$features/import-review/ImportReviewPanel.svelte";

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  async function formatBackendError(e: unknown, fallback: string): Promise<string> {
    const base = e instanceof Error ? e.message : String(e);

    const httpError = e as { response?: Response } | undefined;
    if (!httpError?.response) return base || fallback;

    try {
      const body = (await httpError.response.clone().json()) as {
        message?: string;
        details?: { message?: string }[];
      };
      if (body.details?.[0]?.message) return body.details[0].message;
      if (body.message) return body.message;
    } catch {
      const text = await httpError.response.clone().text();
      if (text) return text;
    }
    return base || fallback;
  }

  import { CelestialBody } from "$entities/shared/model/celestial-body";

  let status = $state<
    "idle" | "loading" | "preview" | "importing" | "done" | "error" | "unauthorized"
  >("idle");
  let input = $state("");
  let extractContent = $state(true);
  let dragOver = $state(false);
  let previewItems = $state<ImportPreviewItem[]>([]);
  let taskIds = $state<string[]>([]);
  let taskStatus = $state<ImportTaskStatus | null>(null);
  let errorMessage = $state("");
  let pollInterval = $state<ReturnType<typeof setInterval> | null>(null);
  let reviewOpen = $state(false);
  let reviewLater = $state(false);

  onMount(async () => {
    await initAuth();

    if (!isAuthenticated()) {
      const redirect = encodeURIComponent(window.location.pathname + window.location.search);
      useRequireAuth(`/auth/login?redirect=${redirect}`);
      status = "unauthorized";
      return;
    }

    status = "idle";
  });

  function parseInput(): ImportItem[] {
    return extractURLs(input).map((it) => ({
      title: it.title,
      url: it.url,
    }));
  }

  function parseBookmarksHTML(html: string): ImportItem[] {
    return extractURLsFromHTML(html).map((it) => ({
      title: it.title,
      url: it.url,
    }));
  }

  async function buildPreview() {
    const items = parseInput();
    if (items.length === 0) {
      errorMessage = t("import.emptyList");
      status = "error";
      return;
    }

    status = "loading";
    previewItems = [];

    const batches = chunk(items, MAX_IMPORT_BATCH_SIZE);
    for (let i = 0; i < batches.length; i++) {
      try {
        const res = await previewBookmarks(batches[i], { extract_content: extractContent });
        previewItems = [...previewItems, ...res.items];
      } catch (e) {
        status = "error";
        errorMessage = await formatBackendError(e, t("import.error"));
        if (import.meta.env.DEV)
          console.error(`Preview batch ${i + 1}/${batches.length} error:`, e);
        return;
      }
    }

    status = "preview";
  }

  function removeItem(index: number) {
    previewItems = previewItems.filter((_, i) => i !== index);
  }

  function updateItemType(index: number, type: string) {
    previewItems = previewItems.map((it, i) => (i === index ? { ...it, type } : it));
  }

  function updateItemTitle(index: number, title: string) {
    previewItems = previewItems.map((it, i) => (i === index ? { ...it, title } : it));
  }

  function toggleTitleOnly(index: number) {
    previewItems = previewItems.map((it, i) =>
      i === index ? { ...it, title_only: !it.title_only } : it
    );
  }

  async function startImport() {
    const items: ImportItem[] = toImportItems(previewItems);

    if (items.length === 0) {
      errorMessage = t("import.noNewItems");
      status = "error";
      return;
    }

    status = "importing";
    taskIds = [];
    reviewOpen = false;
    reviewLater = false;

    const batches = chunk(items, MAX_IMPORT_BATCH_SIZE);
    for (let i = 0; i < batches.length; i++) {
      try {
        const res = await createBookmarksImport(batches[i]);
        taskIds = [...taskIds, res.task_id];
      } catch (e) {
        status = "error";
        errorMessage = await formatBackendError(e, t("import.error"));
        if (import.meta.env.DEV) console.error(`Import batch ${i + 1}/${batches.length} error:`, e);
        return;
      }
    }

    pollStatus();
  }

  function mergeStatuses(statuses: ImportTaskStatus[]): ImportTaskStatus {
    const progress = statuses.reduce(
      (acc, s) => ({
        total: acc.total + s.progress.total,
        processed: acc.processed + s.progress.processed,
        created: acc.created + s.progress.created,
        skipped: acc.skipped + s.progress.skipped,
        failed: acc.failed + s.progress.failed,
        needs_review: acc.needs_review + (s.progress.needs_review ?? 0),
      }),
      { total: 0, processed: 0, created: 0, skipped: 0, failed: 0, needs_review: 0 }
    );

    const allFinal = statuses.every((s) => s.status === "done" || s.status === "failed");
    const anyFailed = statuses.some((s) => s.status === "failed");

    let overallStatus: ImportTaskStatus["status"] = "pending";
    if (allFinal) {
      overallStatus = anyFailed ? "failed" : "done";
    } else if (statuses.some((s) => s.status === "processing")) {
      overallStatus = "processing";
    }

    return {
      task_id: statuses.map((s) => s.task_id).join(","),
      status: overallStatus,
      progress,
      notes: statuses.flatMap((s) => s.notes ?? []),
    };
  }

  function pollStatus() {
    if (taskIds.length === 0) return;
    if (pollInterval) clearInterval(pollInterval);

    const load = async () => {
      try {
        const statuses = await Promise.all(taskIds.map((id) => getImportStatus(id)));
        taskStatus = mergeStatuses(statuses);

        if (taskStatus.status === "done" || taskStatus.status === "failed") {
          status = "done";
          if (pollInterval) clearInterval(pollInterval);
        }
      } catch (e) {
        if (import.meta.env.DEV) console.error("Status poll error:", e);
      }
    };

    load();
    pollInterval = setInterval(load, 2000);
  }

  function handleFileDrop(event: DragEvent) {
    event.preventDefault();
    dragOver = false;
    const file = event.dataTransfer?.files[0];
    if (file) readFile(file);
  }

  function handleFileSelect(event: Event) {
    const target = event.target as HTMLInputElement;
    const file = target.files?.[0];
    if (file) readFile(file);
  }

  function readFile(file: File) {
    const reader = new FileReader();
    reader.onload = () => {
      const html = reader.result as string;
      const items = parseBookmarksHTML(html);
      if (items.length === 0) {
        errorMessage = t("import.emptyList");
        status = "error";
        return;
      }
      input = items.map((it) => `${it.title} | ${it.url}`).join("\n");
      buildPreview();
    };
    reader.onerror = () => {
      errorMessage = t("import.error");
      status = "error";
    };
    reader.readAsText(file);
  }

  function openGraph() {
    void goto("/");
  }

  function reset() {
    status = "idle";
    input = "";
    previewItems = [];
    taskIds = [];
    taskStatus = null;
    reviewOpen = false;
    reviewLater = false;
    errorMessage = "";
    if (pollInterval) clearInterval(pollInterval);
  }

  const progressPercent = $derived(
    taskStatus?.progress && taskStatus.progress.total > 0
      ? Math.min(100, Math.round((taskStatus.progress.processed / taskStatus.progress.total) * 100))
      : 0
  );

  const importableCount = $derived(previewItems.filter(isImportable).length);
  const reviewNotes = $derived(
    taskStatus?.notes?.filter((n) => n.content_status === "needs_review") ?? []
  );
  const needsReviewCount = $derived(
    Math.max(taskStatus?.progress?.needs_review ?? 0, reviewNotes.length)
  );
</script>

<div class="import-page">
  <nav class="tabs" aria-label={t("import.massTitle")}>
    <a class="tab" href="/import">{t("import.singleImport")}</a>
    <a class="tab active" href="/import/bookmarks">{t("import.massImport")}</a>
    <a class="tab" href="/graph" data-testid="back-to-graph">{t("import.backToGraph")}</a>
  </nav>

  <h1 class="import-title">{t("import.massTitle")}</h1>

  {#if status === "unauthorized"}
    <div class="state-card">
      <StateIllustration type="empty" />
      <p class="status error">{t("unauthorized")}</p>
    </div>
  {:else if status === "idle" || status === "error"}
    <div class="import-card">
      {#if status === "error"}
        <div class="state-header">
          <StateIllustration type="error" />
          <p class="status error">{errorMessage || t("import.error")}</p>
        </div>
      {/if}

      <label for="import-list" class="field-label">{t("import.pasteList")}</label>
      <textarea
        id="import-list"
        bind:value={input}
        rows="10"
        placeholder={"Example page | https://example.com\nhttps://another.example.com"}></textarea>

      <label class="extract-toggle">
        <input type="checkbox" bind:checked={extractContent} />
        <span>{t("import.extractContent")}</span>
      </label>

      <div
        class="drop-zone"
        class:drag-over={dragOver}
        role="button"
        tabindex="0"
        ondragover={(e) => {
          e.preventDefault();
          dragOver = true;
        }}
        ondragleave={() => (dragOver = false)}
        ondrop={handleFileDrop}
        onkeydown={(e) => e.code === "Enter" && document.getElementById("file-input")?.click()}
        onclick={() => document.getElementById("file-input")?.click()}
      >
        {t("import.dropFile")}
      </div>
      <input
        id="file-input"
        type="file"
        accept=".html,.htm,text/html"
        style="display: none"
        onchange={handleFileSelect}
      />

      <div class="actions">
        <Button onClick={buildPreview} data-testid="preview-import">
          {t("import.preview")}
        </Button>
      </div>
    </div>
  {:else if status === "loading"}
    <div class="state-card">
      <div class="spinner" aria-hidden="true"></div>
      <p class="status loading">{t("import.processing")}</p>
    </div>
  {:else if status === "preview"}
    <div class="import-card">
      <h2 class="section-title">{t("import.preview")}</h2>
      {#if previewItems.length === 0}
        <p class="empty-hint">{t("import.emptyList")}</p>
      {:else}
        <div class="table-wrap">
          <table class="preview-table">
            <thead>
              <tr>
                <th>{t("note.titleLabel")}</th>
                <th>URL</th>
                <th>{t("note.typeLabel")}</th>
                <th>{t("import.status")}</th>
                <th aria-label={t("cockpit.panel.close")}></th>
              </tr>
            </thead>
            <tbody>
              {#each previewItems as item, index (item.url + index)}
                <tr class:duplicate={!item.is_new} class:has-error={!!item.error}>
                  <td>
                    <input
                      type="text"
                      class="table-input"
                      value={item.title}
                      oninput={(e) => updateItemTitle(index, e.currentTarget.value)}
                      disabled={!isImportable(item)}
                    />
                    {#if item.title_candidates && item.title_candidates.length > 1}
                      <select
                        class="candidate-select"
                        data-testid="title-candidates"
                        onchange={(e) => updateItemTitle(index, e.currentTarget.value)}
                        disabled={!isImportable(item)}
                      >
                        {#if !item.title_candidates.includes(item.title)}
                          <option value={item.title} selected>{item.title}</option>
                        {/if}
                        {#each item.title_candidates as candidate (candidate)}
                          <option value={candidate} selected={candidate === item.title}>
                            {candidate}
                          </option>
                        {/each}
                      </select>
                    {/if}
                    {#if item.outline && item.outline.length > 0}
                      <details class="outline-details" data-testid="item-outline">
                        <summary>
                          {t("import.outline")} ({item.outline.length}){#if item.noise_dropped}
                            · {t("import.noiseDropped", { count: item.noise_dropped })}{/if}
                        </summary>
                        <ol class="outline-list">
                          {#each item.outline as heading, i (i)}
                            <li
                              class="outline-item"
                              style="padding-left: {(heading.level - 2) * 0.875}rem"
                            >
                              {heading.text}
                            </li>
                          {/each}
                        </ol>
                      </details>
                    {/if}
                  </td>
                  <td class="url-cell">{item.url}</td>
                  <td>
                    <select
                      class="table-select"
                      value={item.type || "asteroid"}
                      onchange={(e) => updateItemType(index, e.currentTarget.value)}
                      disabled={!isImportable(item)}
                    >
                      {#each CelestialBody.UI_TYPES as body}
                        <option
                          value={body.type}
                          title={body.example
                            ? `${body.description} — ${body.example}`
                            : body.description}
                        >
                          {t(`filter.type.${body.type}`)}
                        </option>
                      {/each}
                    </select>
                  </td>
                  <td>
                    {#if item.error}
                      <span class="badge error">{item.error}</span>
                      {#if item.is_new}
                        <label class="title-only-toggle">
                          <input
                            type="checkbox"
                            checked={!!item.title_only}
                            onchange={() => toggleTitleOnly(index)}
                          />
                          {t("import.titleOnly")}
                        </label>
                      {/if}
                    {:else if item.is_new}
                      <span class="badge new">{t("import.newBadge")}</span>
                    {:else}
                      <span class="badge duplicate">{t("import.duplicateBadge")}</span>
                    {/if}
                  </td>
                  <td>
                    <button
                      type="button"
                      class="remove-btn"
                      onclick={() => removeItem(index)}
                      aria-label={t("close")}
                    >
                      ×
                    </button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>

        <div class="actions">
          <Button onClick={startImport} disabled={importableCount === 0} data-testid="start-import">
            {t("import.importAll", { count: importableCount })}
          </Button>
          <Button variant="secondary" onClick={reset} data-testid="reset-import">
            {t("cancel")}
          </Button>
        </div>
      {/if}
    </div>
  {:else if status === "importing" || status === "done"}
    <div class="state-card">
      {#if status === "done"}
        <StateIllustration type={taskStatus?.status === "failed" ? "error" : "success"} />
      {:else}
        <div class="spinner" aria-hidden="true"></div>
      {/if}

      <h2 class="section-title" class:done-title={status === "done"}>
        {status === "done"
          ? taskStatus?.status === "failed"
            ? t("import.failed")
            : t("import.doneTitle")
          : t("import.processing")}
      </h2>

      {#if taskIds.length > 0}
        <p class="task-id">{t("import.taskAccepted", { task_id: taskIds.join(", ") })}</p>
      {/if}

      {#if taskStatus}
        <div class="progress-section progress">
          <div class="progress-bar-bg">
            <div
              class="progress-bar-fill"
              style="width: {progressPercent}%"
              class:fill-error={taskStatus.status === "failed"}
            ></div>
          </div>
          <div class="progress-value" class:error={taskStatus.status === "failed"}>
            {progressPercent}%
          </div>
          <div class="progress-counters">
            <span>{t("import.total")}: <strong>{taskStatus.progress.total}</strong></span>
            <span>{t("import.created")}: <strong>{taskStatus.progress.created}</strong></span>
            <span>{t("import.skipped")}: <strong>{taskStatus.progress.skipped}</strong></span>
            <span>{t("import.failed")}: <strong>{taskStatus.progress.failed}</strong></span>
          </div>
        </div>
      {/if}

      {#if status === "done" && needsReviewCount > 0 && !reviewOpen && !reviewLater}
        <div class="mass-review-notice" data-testid="mass-review-notice">
          <p>{t("import.needsReviewNotice", { count: needsReviewCount })}</p>
          <div class="mass-review-actions">
            <Button onClick={() => (reviewOpen = true)} data-testid="mass-review-now">
              {t("import.reviewNow")}
            </Button>
            <Button
              variant="secondary"
              onClick={() => (reviewLater = true)}
              data-testid="mass-review-later"
            >
              {t("import.reviewLater")}
            </Button>
          </div>
        </div>
      {/if}
      {#if status === "done" && reviewOpen}
        <div class="mass-review-panel">
          <ImportReviewPanel notes={reviewNotes} />
        </div>
      {/if}
      {#if status === "done" && reviewLater}
        <p class="review-postponed" data-testid="mass-review-postponed">
          {t("import.reviewPostponed")}
        </p>
      {/if}

      {#if status === "done"}
        <div class="actions">
          <Button onClick={openGraph} data-testid="import-open-graph">
            {t("import.openInGraph")}
          </Button>
          <Button variant="secondary" onClick={reset} data-testid="reset-import">
            {t("import.massTitle")}
          </Button>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .import-page {
    max-width: 1100px;
    margin: 0 auto;
    padding: 2rem 1rem 4rem;
    min-height: 100vh;
    color: var(--carbon-text, #f0f0f5);
  }

  .tabs {
    display: flex;
    gap: 0.5rem;
    margin-bottom: 1.5rem;
    border-bottom: 1px solid var(--carbon-border, #2d2d3d);
  }

  .tab {
    padding: 0.6rem 1rem;
    text-decoration: none;
    color: var(--carbon-text-muted, #8b8b9e);
    border-bottom: 2px solid transparent;
    transition: all 0.2s ease;
    font-weight: 500;
  }

  .tab:hover {
    color: var(--carbon-text, #f0f0f5);
  }

  .tab.active {
    color: var(--carbon-glow-cyan, #22d3ee);
    border-bottom-color: var(--carbon-glow-cyan, #22d3ee);
    font-weight: 600;
  }

  .import-title {
    margin: 0 0 1.25rem;
    font-size: 1.75rem;
    font-weight: 700;
    color: var(--carbon-text, #f0f0f5);
  }

  .import-card,
  .state-card {
    background: var(
      --carbon-gradient-card,
      linear-gradient(145deg, rgba(30, 30, 42, 0.7) 0%, rgba(18, 18, 26, 0.9) 100%)
    );
    border: 1px solid var(--carbon-border, #2d2d3d);
    border-radius: 14px;
    padding: 1.75rem;
    box-shadow:
      0 8px 32px rgba(0, 0, 0, 0.45),
      0 0 12px rgba(139, 92, 246, 0.06);
  }

  .state-card {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 1rem;
    text-align: center;
  }

  .state-header {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
    margin-bottom: 1.25rem;
  }

  .field-label {
    display: block;
    margin-bottom: 0.5rem;
    color: var(--carbon-text-muted, #8b8b9e);
    font-weight: 500;
    font-size: 0.95rem;
  }

  textarea {
    width: 100%;
    padding: 0.875rem 1rem;
    border: 1px solid var(--carbon-border, #2d2d3d);
    border-radius: 10px;
    background: var(--carbon-black, #050508);
    color: var(--carbon-text, #f0f0f5);
    font-family: inherit;
    box-sizing: border-box;
    font-size: 0.95rem;
    resize: vertical;
    transition:
      border-color 0.2s,
      box-shadow 0.2s;
  }

  textarea::placeholder {
    color: var(--carbon-text-dim, #7a7a8e);
  }

  textarea:focus {
    outline: none;
    border-color: var(--carbon-glow-cyan, #22d3ee);
    box-shadow: var(--carbon-focus-ring, 0 0 0 3px rgba(34, 211, 238, 0.15));
  }

  .extract-toggle {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin: 1rem 0 0;
    cursor: pointer;
    color: var(--carbon-text-muted, #8b8b9e);
  }

  .extract-toggle input[type="checkbox"] {
    width: 18px;
    height: 18px;
    accent-color: var(--carbon-glow-cyan, #22d3ee);
    cursor: pointer;
  }

  .drop-zone {
    margin-top: 1.25rem;
    padding: 2.5rem 1.5rem;
    border: 2px dashed var(--carbon-border, #2d2d3d);
    border-radius: 12px;
    text-align: center;
    color: var(--carbon-text-muted, #8b8b9e);
    cursor: pointer;
    background: var(--carbon-graphene, #12121a);
    transition: all 0.2s ease;
  }

  .drop-zone:hover,
  .drop-zone.drag-over {
    border-color: var(--carbon-glow-cyan, #22d3ee);
    background: rgba(34, 211, 238, 0.05);
    color: var(--carbon-glow-cyan, #22d3ee);
  }

  .actions {
    display: flex;
    gap: 0.75rem;
    flex-wrap: wrap;
    margin-top: 1.5rem;
  }

  .status {
    margin: 0;
    padding: 0.875rem 1.25rem;
    border-radius: 10px;
    font-weight: 500;
  }

  .status.loading {
    color: var(--carbon-glow-cyan, #22d3ee);
    background: rgba(34, 211, 238, 0.08);
    border: 1px solid rgba(34, 211, 238, 0.2);
  }

  .status.error {
    color: var(--carbon-glow-red, #ff3a2f);
    background: rgba(255, 58, 47, 0.08);
    border: 1px solid rgba(255, 58, 47, 0.2);
  }

  .spinner {
    width: 40px;
    height: 40px;
    border-radius: 50%;
    border: 3px solid var(--carbon-border, #2d2d3d);
    border-top-color: var(--carbon-glow-cyan, #22d3ee);
    box-shadow: 0 0 14px var(--carbon-glow-cyan, rgba(34, 211, 238, 0.25));
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }

  .section-title {
    margin: 0 0 1rem;
    font-size: 1.25rem;
    font-weight: 600;
    color: var(--carbon-text, #f0f0f5);
  }

  .done-title {
    margin-top: 0.5rem;
  }

  .empty-hint {
    color: var(--carbon-text-muted, #8b8b9e);
    margin: 0;
  }

  .table-wrap {
    overflow-x: auto;
    border: 1px solid var(--carbon-border, #2d2d3d);
    border-radius: 12px;
    background: var(--carbon-black, #050508);
  }

  .preview-table {
    width: 100%;
    border-collapse: collapse;
    min-width: 640px;
  }

  .preview-table th,
  .preview-table td {
    border-bottom: 1px solid var(--carbon-border, #2d2d3d);
    padding: 0.75rem;
    text-align: left;
    vertical-align: middle;
  }

  .preview-table th {
    color: var(--carbon-text-muted, #8b8b9e);
    font-weight: 600;
    font-size: 0.85rem;
    text-transform: uppercase;
    letter-spacing: 0.03em;
    background: var(--carbon-graphene, #12121a);
  }

  .preview-table tbody tr:last-child td {
    border-bottom: none;
  }

  .preview-table tbody tr.duplicate {
    opacity: 0.65;
  }

  .preview-table tbody tr.has-error {
    background: rgba(255, 58, 47, 0.05);
  }

  .table-input,
  .table-select {
    width: 100%;
    box-sizing: border-box;
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--carbon-border, #2d2d3d);
    border-radius: 8px;
    background: var(--carbon-black, #050508);
    color: var(--carbon-text, #f0f0f5);
    font-size: 0.9rem;
  }

  .table-input:disabled,
  .table-select:disabled {
    opacity: 0.5;
    background: var(--carbon-graphene, #12121a);
  }

  .table-input:focus,
  .table-select:focus {
    outline: none;
    border-color: var(--carbon-glow-cyan, #22d3ee);
  }

  .candidate-select {
    width: 100%;
    box-sizing: border-box;
    margin-top: 0.375rem;
    padding: 0.375rem 0.625rem;
    border: 1px solid var(--carbon-border, #2d2d3d);
    border-radius: 8px;
    background: var(--carbon-graphene, #12121a);
    color: var(--carbon-text-muted, #8b8b9e);
    font-size: 0.8rem;
  }

  .candidate-select:focus {
    outline: none;
    border-color: var(--carbon-glow-cyan, #22d3ee);
  }

  .candidate-select:disabled {
    opacity: 0.5;
  }

  .outline-details {
    margin-top: 0.375rem;
    font-size: 0.8rem;
    color: var(--carbon-text-muted, #8b8b9e);
  }

  .outline-details summary {
    cursor: pointer;
    user-select: none;
  }

  .outline-list {
    margin: 0.375rem 0 0;
    padding: 0 0 0 1rem;
    list-style: none;
  }

  .outline-item {
    padding: 0.125rem 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .url-cell {
    max-width: 280px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--carbon-text-dim, #7a7a8e);
    font-size: 0.85rem;
  }

  .badge {
    display: inline-flex;
    padding: 0.25rem 0.6rem;
    border-radius: 6px;
    font-size: 0.8rem;
    font-weight: 500;
  }

  .badge.new {
    color: var(--carbon-glow-emerald, #34d399);
    background: rgba(52, 211, 153, 0.1);
    border: 1px solid rgba(52, 211, 153, 0.25);
  }

  .badge.duplicate {
    color: var(--carbon-text-muted, #8b8b9e);
    background: var(--carbon-graphene, #12121a);
    border: 1px solid var(--carbon-border, #2d2d3d);
  }

  .badge.error {
    color: var(--carbon-glow-red, #ff3a2f);
    background: rgba(255, 58, 47, 0.1);
    border: 1px solid rgba(255, 58, 47, 0.25);
  }

  .title-only-toggle {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    margin-top: 0.4rem;
    font-size: 0.78rem;
    color: var(--carbon-text-muted, #8b8b9e);
    cursor: pointer;
    white-space: nowrap;
  }

  .title-only-toggle input {
    accent-color: var(--carbon-glow-cyan, #22d3ee);
    cursor: pointer;
  }

  .remove-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 28px;
    height: 28px;
    background: transparent;
    border: 1px solid var(--carbon-border, #2d2d3d);
    color: var(--carbon-text-muted, #8b8b9e);
    border-radius: 6px;
    font-size: 1.25rem;
    line-height: 1;
    cursor: pointer;
    transition: all 0.2s ease;
  }

  .remove-btn:hover {
    background: rgba(255, 58, 47, 0.1);
    border-color: var(--carbon-glow-red, #ff3a2f);
    color: var(--carbon-glow-red, #ff3a2f);
  }

  .progress-section {
    width: 100%;
    max-width: 520px;
  }

  .progress-bar-bg {
    height: 12px;
    border-radius: 6px;
    background: var(--carbon-c70, #1a1a24);
    overflow: hidden;
    border: 1px solid var(--carbon-border, #2d2d3d);
  }

  .progress-bar-fill {
    height: 100%;
    background: linear-gradient(
      90deg,
      var(--carbon-glow-cyan, #22d3ee),
      var(--carbon-glow-purple, #8b5cf6)
    );
    box-shadow: 0 0 12px rgba(34, 211, 238, 0.3);
    transition: width 0.4s ease;
  }

  .progress-bar-fill.fill-error {
    background: linear-gradient(90deg, var(--carbon-glow-red, #ff3a2f), #c2410c);
    box-shadow: 0 0 12px rgba(255, 58, 47, 0.3);
  }

  .progress-value {
    margin-top: 0.5rem;
    font-size: 1.25rem;
    font-weight: 700;
    color: var(--carbon-glow-cyan, #22d3ee);
  }

  .progress-value.error {
    color: var(--carbon-glow-red, #ff3a2f);
  }

  .mass-review-notice {
    width: 100%;
    padding: 1rem;
    border: 1px solid rgba(45, 212, 191, 0.35);
    border-radius: 10px;
    background: rgba(45, 212, 191, 0.07);
    text-align: left;
  }

  .mass-review-notice p,
  .review-postponed {
    margin: 0;
    color: var(--carbon-text, #f0f0f5);
    line-height: 1.45;
  }

  .mass-review-actions {
    display: flex;
    gap: 0.75rem;
    flex-wrap: wrap;
    margin-top: 0.75rem;
  }

  .mass-review-panel {
    width: 100%;
  }

  .review-postponed {
    width: 100%;
    color: var(--carbon-text-muted, #8b8b9e);
    text-align: left;
  }

  .progress-counters {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 0.75rem;
    margin-top: 0.75rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--carbon-border, #2d2d3d);
    font-size: 0.9rem;
    color: var(--carbon-text-muted, #8b8b9e);
  }

  .progress-counters strong {
    color: var(--carbon-text, #f0f0f5);
    display: block;
    font-size: 1.1rem;
  }

  .task-id {
    margin: 0;
    font-size: 0.85rem;
    color: var(--carbon-text-dim, #7a7a8e);
    word-break: break-all;
  }

  @media (max-width: 720px) {
    .progress-counters {
      grid-template-columns: repeat(2, 1fr);
    }

    .actions {
      flex-direction: column;
      align-items: stretch;
    }
  }

  @media (max-width: 480px) {
    .import-card,
    .state-card {
      padding: 1.25rem;
    }

    .drop-zone {
      padding: 1.5rem 1rem;
    }
  }
</style>

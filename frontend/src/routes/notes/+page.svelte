<script lang="ts">
  import { onMount } from "svelte";
  import { getNotes, type Note } from "$shared/api/notes";
  import { CelestialBody } from "$entities";
  import StateIllustration from "$components/atoms/StateIllustration.svelte";
  import { formatDate } from "$shared/utils/date";
  import { markdownToPlainText } from "$shared/utils/markdown";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  let notes = $state<Note[]>([]);
  let status = $state<"loading" | "ready" | "error">("loading");

  onMount(() => {
    void loadNotes();
  });

  async function loadNotes() {
    status = "loading";
    try {
      notes = await getNotes();
      status = "ready";
    } catch (error) {
      status = "error";
      if (import.meta.env.DEV) {
        console.error("Failed to load notes:", error);
      }
    }
  }

  function notePreview(content: string): string {
    const plain = markdownToPlainText(content).replace(/\s+/g, " ").trim();
    return plain.length > 160 ? `${plain.slice(0, 160).trimEnd()}…` : plain;
  }

  function noteType(type: string | undefined): CelestialBody {
    return CelestialBody.fromString(type);
  }
</script>

<div class="notes-page" data-testid="notes-list-page">
  <header class="notes-header">
    <div>
      <h1>{t("nav.notes")}</h1>
      <p class="notes-count" data-testid="notes-list-count">
        {status === "ready" ? notes.length : ""}
      </p>
    </div>
    <a class="create-note-link" href="/notes/new" data-testid="notes-list-create">
      + {t("create.note")}
    </a>
  </header>

  {#if status === "loading"}
    <div class="center-state" data-testid="notes-list-loading" role="status">
      <div class="spinner" aria-hidden="true"></div>
      <p>{t("page.loadingNotes")}</p>
    </div>
  {:else if status === "error"}
    <div class="center-state error-state" data-testid="notes-list-error" role="alert">
      <StateIllustration type="error" />
      <h2>{t("notes.loadError")}</h2>
      <button
        type="button"
        class="retry-button"
        onclick={() => void loadNotes()}
        data-testid="notes-list-retry"
      >
        {t("page.retry")}
      </button>
    </div>
  {:else if notes.length === 0}
    <div class="center-state empty-state" data-testid="notes-list-empty">
      <StateIllustration type="empty" />
      <h2>{t("page.emptyListNoNotes")}</h2>
      <p>{t("page.emptyListPrompt")}</p>
      <a class="create-note-link" href="/notes/new" data-testid="notes-list-empty-create">
        + {t("page.createFirstNote")}
      </a>
    </div>
  {:else}
    <ul class="notes-list" data-testid="notes-list">
      {#each notes as note (note.id)}
        {@const body = noteType(note.type)}
        {@const preview = notePreview(note.content)}
        <li class="notes-list-item" data-testid={`notes-list-item-${note.id}`}>
          <a class="note-row" href={`/notes/${note.id}`} data-testid={`notes-list-link-${note.id}`}>
            <span class="note-type-emoji" aria-hidden="true">{body.emoji}</span>
            <span class="note-main">
              <span class="note-title-row">
                <span class="note-title">{note.title}</span>
                <span class="note-type" style:color={body.toCSSColor()}>{body.label}</span>
              </span>
              {#if preview}
                <span class="note-preview">{preview}</span>
              {/if}
              <span class="note-dates">
                <span data-testid={`notes-list-created-${note.id}`}>
                  {t("note.createdLabel")}{formatDate(note.created_at)}
                </span>
                <span data-testid={`notes-list-updated-${note.id}`}>
                  {t("note.updatedLabel")}{formatDate(note.updated_at)}
                </span>
              </span>
            </span>
          </a>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .notes-page {
    max-width: 980px;
    margin: 0 auto;
    padding: 2rem 1.25rem 3rem;
    min-height: 100vh;
  }

  .notes-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    margin-bottom: 1.5rem;
  }

  h1 {
    margin: 0;
    color: var(--color-text-dark, #e8e8f0);
  }

  .notes-count {
    min-height: 1.2em;
    margin: 0.25rem 0 0;
    color: var(--color-text-secondary, rgba(232, 232, 240, 0.65));
    font-size: 0.9rem;
  }

  .create-note-link,
  .retry-button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0.65rem 1rem;
    border: 0;
    border-radius: 0.55rem;
    background: var(--carbon-gradient-primary, linear-gradient(135deg, #22d3ee 0%, #8b5cf6 100%));
    color: white;
    font-weight: 650;
    text-decoration: none;
    cursor: pointer;
    white-space: nowrap;
  }

  .create-note-link:hover,
  .retry-button:hover {
    filter: brightness(1.08);
  }

  .center-state {
    display: flex;
    min-height: 45vh;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0.85rem;
    text-align: center;
    color: var(--color-text-secondary, rgba(232, 232, 240, 0.72));
  }

  .center-state h2 {
    margin: 0;
    color: var(--color-text-dark, #e8e8f0);
  }

  .center-state p {
    margin: 0;
  }

  .spinner {
    width: 40px;
    height: 40px;
    border: 4px solid rgba(255, 255, 255, 0.12);
    border-top-color: #22d3ee;
    border-radius: 50%;
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }

  .notes-list {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .note-row {
    display: flex;
    gap: 0.85rem;
    width: 100%;
    padding: 1rem;
    border: 1px solid rgba(255, 255, 255, 0.1);
    border-radius: 0.8rem;
    background: rgba(255, 255, 255, 0.045);
    color: inherit;
    text-decoration: none;
    box-sizing: border-box;
    transition:
      border-color 0.16s ease,
      background 0.16s ease,
      transform 0.16s ease;
  }

  .note-row:hover,
  .note-row:focus-visible {
    border-color: rgba(34, 211, 238, 0.45);
    background: rgba(34, 211, 238, 0.08);
    transform: translateY(-1px);
    outline: none;
  }

  .note-type-emoji {
    flex: 0 0 auto;
    font-size: 1.4rem;
    line-height: 1.4;
  }

  .note-main {
    display: flex;
    min-width: 0;
    flex: 1;
    flex-direction: column;
    gap: 0.35rem;
  }

  .note-title-row {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.75rem;
  }

  .note-title {
    overflow: hidden;
    color: var(--color-text-dark, #e8e8f0);
    font-size: 1.05rem;
    font-weight: 700;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .note-type {
    flex: 0 0 auto;
    font-size: 0.78rem;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }

  .note-preview {
    display: -webkit-box;
    overflow: hidden;
    color: var(--color-text-secondary, rgba(232, 232, 240, 0.72));
    font-size: 0.92rem;
    line-height: 1.35;
    -webkit-box-orient: vertical;
    line-clamp: 2;
    -webkit-line-clamp: 2;
  }

  .note-dates {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem 1rem;
    color: var(--color-text-secondary, rgba(232, 232, 240, 0.55));
    font-size: 0.78rem;
  }

  .error-state {
    color: #fca5a5;
  }

  @media (max-width: 640px) {
    .notes-page {
      padding: 1rem 0.75rem 2rem;
    }

    .notes-header {
      align-items: flex-start;
      flex-direction: column;
    }

    .create-note-link {
      width: 100%;
    }

    .note-title-row {
      align-items: flex-start;
      flex-direction: column;
      gap: 0.15rem;
    }
  }
</style>

<script lang="ts">
  import Button from "$components/atoms/Button.svelte";
  import { updateNote, type Note } from "$shared/api/notes";
  import type { ImportTaskStatusNote } from "$shared/api/import";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";

  interface Props {
    notes: ImportTaskStatusNote[];
    onReviewed?: (note: Note) => void;
  }

  const { notes, onReviewed }: Props = $props();

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  let selected = $state<Record<string, boolean>>({});
  let completed = $state<Record<string, "verified" | "rejected">>({});
  let busy = $state(false);
  let actionError = $state("");
  let actionDone = $state(false);

  const pendingNotes = $derived(
    notes.filter((n) => n.content_status === "needs_review" && !completed[n.id])
  );
  const selectedIds = $derived(pendingNotes.filter((n) => selected[n.id]).map((n) => n.id));

  function reasonText(reason?: string): string {
    return reason === "thin-body"
      ? t("import.reviewReasonThin")
      : (reason ?? t("import.reviewReasonUnknown"));
  }

  function toggle(id: string, event: Event) {
    const checked = (event.target as HTMLInputElement).checked;
    selected = { ...selected, [id]: checked };
  }

  async function applyDecision(reviewed: boolean) {
    if (busy || selectedIds.length === 0) return;
    busy = true;
    actionError = "";
    actionDone = false;
    try {
      for (const id of selectedIds) {
        const updated = await updateNote(id, { reviewed });
        completed = { ...completed, [id]: reviewed ? "verified" : "rejected" };
        selected = { ...selected, [id]: false };
        onReviewed?.(updated);
      }
      actionDone = true;
    } catch {
      actionError = t("import.reviewError");
    } finally {
      busy = false;
    }
  }
</script>

{#if pendingNotes.length > 0 || actionDone}
  <section class="import-review" data-testid="import-review-panel">
    <h3>{t("import.reviewListTitle", { count: pendingNotes.length })}</h3>
    <p class="review-subtitle">{t("import.reviewListSubtitle")}</p>

    {#if pendingNotes.length > 0}
      <ul class="review-list" data-testid="import-review-list">
        {#each pendingNotes as note (note.id)}
          <li class="review-item" data-testid={`import-review-item-${note.id}`}>
            <div class="review-main">
              <span class="review-title">{note.title || note.id}</span>
              <label class="review-check">
                <input
                  type="checkbox"
                  checked={selected[note.id] ?? false}
                  disabled={busy}
                  onchange={(e) => toggle(note.id, e)}
                  data-testid={`import-review-check-${note.id}`}
                />
                <span>{t("import.reviewCheckbox")}</span>
              </label>
            </div>
            <div class="review-side">
              <a
                class="review-open"
                href={`/notes/${note.id}/edit`}
                target="_blank"
                rel="noopener noreferrer"
                data-testid={`import-review-open-${note.id}`}
              >
                {t("import.reviewOpen")}
              </a>
              <span class="review-reason" data-testid={`import-review-reason-${note.id}`}>
                {reasonText(note.reason)}
              </span>
            </div>
          </li>
        {/each}
      </ul>
    {/if}

    {#if actionError}
      <p class="review-error" data-testid="import-review-error">{actionError}</p>
    {/if}
    {#if actionDone}
      <p class="review-done" data-testid="import-review-done">{t("import.reviewDone")}</p>
    {/if}

    {#if pendingNotes.length > 0}
      <div class="review-actions">
        <Button
          onClick={() => applyDecision(true)}
          disabled={busy || selectedIds.length === 0}
          data-testid="import-review-confirm"
        >
          {t("import.reviewConfirmSelected", { count: selectedIds.length })}
        </Button>
        <Button
          variant="secondary"
          onClick={() => applyDecision(false)}
          disabled={busy || selectedIds.length === 0}
          data-testid="import-review-reject"
        >
          {t("import.reviewRejectSelected", { count: selectedIds.length })}
        </Button>
      </div>
    {/if}
  </section>
{/if}

<style>
  .import-review {
    margin-top: 1rem;
    padding: 1rem;
    border: 1px solid var(--carbon-border, #2d2d3d);
    border-radius: 12px;
    background: color-mix(in srgb, var(--carbon-glow-cyan, #22d3ee) 5%, transparent);
    text-align: left;
  }

  h3 {
    margin: 0 0 0.35rem;
    color: var(--carbon-text, #f0f0f5);
    font-size: 1rem;
  }

  .review-subtitle {
    margin: 0 0 0.85rem;
    color: var(--carbon-text-muted, #8b8b9e);
    font-size: 0.875rem;
    line-height: 1.4;
  }

  .review-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 0.5rem;
  }

  .review-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.65rem 0.75rem;
    border: 1px solid var(--carbon-border, #2d2d3d);
    border-radius: 10px;
    background: var(--carbon-black, #050508);
  }

  .review-main {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    min-width: 0;
  }

  .review-check {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    flex-shrink: 0;
    color: var(--carbon-text-muted, #8b8b9e);
    font-size: 0.8125rem;
  }

  .review-check input {
    accent-color: var(--carbon-glow-cyan, #22d3ee);
  }

  .review-title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .review-side {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    flex-shrink: 0;
  }

  .review-open {
    color: var(--carbon-glow-cyan, #22d3ee);
    font-size: 0.8125rem;
    text-decoration: none;
  }

  .review-open:hover {
    text-decoration: underline;
  }

  .review-reason {
    flex-shrink: 0;
    color: var(--carbon-text-muted, #8b8b9e);
    font-size: 0.8125rem;
  }

  .review-error {
    color: var(--carbon-danger, #f87171);
    font-size: 0.875rem;
  }

  .review-done {
    color: var(--carbon-success, #34d399);
    font-size: 0.875rem;
  }

  .review-actions {
    display: flex;
    gap: 0.75rem;
    flex-wrap: wrap;
    margin-top: 0.9rem;
  }
</style>

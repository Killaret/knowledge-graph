<script lang="ts">
  import { updateNote, getNote, type Note } from "$shared/api/notes";
  import Button from "$components/atoms/Button.svelte";
  import Modal from "$components/atoms/Modal.svelte";
  import TypeSelector from "$components/molecules/TypeSelector.svelte";
  import ApiErrorDisplay from "$components/atoms/ApiErrorDisplay.svelte";
  import CometFields from "$components/molecules/CometFields.svelte";
  import ReviewStatusFields from "$components/molecules/ReviewStatusFields.svelte";
  import {
    isoToLocalInput,
    localInputToIso,
    remindChoiceToSeconds,
    secondsToRemindChoice,
    type RemindChoice,
  } from "$shared/utils/comet";
  import type { ErrorResponse } from "$shared/types/errors";
  import { getMessage, mode } from "$shared/stores/lexicon-settings";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import { CelestialBody, Theme } from "$entities";

  /* eslint-disable prefer-const -- Svelte 5 $bindable() requires let, not const, see: https://svelte.dev/docs/svelte/$bindable */
  let {
    open = $bindable(false),
    noteId = $bindable(""),
    onSuccess,
  }: {
    open: boolean;
    noteId: string;
    onSuccess?: (note: Note) => void;
  } = $props();

  let title = $state("");
  let content = $state("");
  let type = $state<string>(CelestialBody.STAR.type);
  // COMET-1
  let dueAtLocal = $state("");
  let remindChoice = $state<RemindChoice>("none");
  let customMinutes = $state(60);
  let done = $state(false);
  let doneAtIso = $state<string | null>(null);
  let contentStatus = $state<"needs_review" | "unavailable" | null>(null);
  let reviewDecision = $state<"leave" | "verify" | "reject">("leave");
  let loading = $state(false);
  let saving = $state(false);
  let apiError = $state<ErrorResponse | null>(null);

  let currentMode = $state("standard");
  const theme = $derived(Theme.fromString(currentMode));

  const locale = getCurrentLocale();
  const t = (key: string) => formatMessage(key, locale);
  const tx = (standardKey: string, galacticKey: string) =>
    theme.isGalactic ? t(galacticKey) : t(standardKey);
  const toErrorResponse = (e: unknown, fallbackKey: string): ErrorResponse => {
    if (e && typeof e === "object") {
      const err = e as { response?: { data?: ErrorResponse } };
      if (err.response?.data) {
        return err.response.data;
      }
    }
    const message = t(fallbackKey);
    return { code: "API_ERROR", message, userMessage: message };
  };

  // Subscribe to mode changes
  $effect(() => {
    const unsubscribe = mode.subscribe((m) => (currentMode = m));
    return unsubscribe;
  });

  // Computed labels based on theme
  const modalTitle = $derived(tx("note.editTitle", "note.editTitleGalactic"));
  const titleLabel = $derived(tx("note.titleLabel", "note.titleLabelGalactic"));
  const typeLabel = $derived(tx("note.typeLabel", "note.typeLabelGalactic"));
  const contentLabel = $derived(tx("note.contentLabel", "note.contentLabelGalactic"));
  const cancelText = $derived(tx("note.cancel", "note.cancelGalactic"));
  const saveText = $derived(tx("note.save", "note.saveGalactic"));
  const savingText = $derived(tx("note.saving", "note.savingGalactic"));
  const loadingText = $derived(tx("note.loading", "note.loadingGalactic"));
  const titlePlaceholder = $derived(tx("note.titlePlaceholder", "note.titlePlaceholderGalactic"));
  const contentPlaceholder = $derived(
    tx("note.contentPlaceholder", "note.contentPlaceholderGalactic")
  );

  // Загрузка данных при открытии
  $effect(() => {
    if (open && noteId) {
      loadNote();
    }
  });

  async function loadNote() {
    loading = true;
    apiError = null;
    try {
      const note = await getNote(noteId);
      title = note.title;
      content = note.content || "";
      type = note.type || CelestialBody.STAR.type;
      // COMET-1
      dueAtLocal = isoToLocalInput(note.due_at);
      const r = secondsToRemindChoice(note.remind_before_seconds);
      remindChoice = r.choice;
      customMinutes = r.customMinutes;
      done = note.done_at != null;
      doneAtIso = note.done_at ?? null;
      contentStatus = note.content_status ?? null;
      reviewDecision = "leave";
    } catch (err: unknown) {
      apiError = toErrorResponse(err, "note.loadError");
    } finally {
      loading = false;
    }
  }

  async function handleSubmit(e: Event) {
    e.preventDefault();
    if (!title.trim()) {
      const msg = await getMessage("error", "validation", "title");
      apiError = { code: "VALIDATION_ERROR", message: msg, userMessage: msg };
      return;
    }

    saving = true;
    apiError = null;

    try {
      const note = await updateNote(noteId, {
        title: title.trim(),
        content: content.trim(),
        type: type,
        // Metadata is not edited in this form: omitting the key preserves
        // source_url and other import/extraction metadata on the backend.
        ...(reviewDecision === "verify" ? { reviewed: true } : {}),
        ...(reviewDecision === "reject" ? { reviewed: false } : {}),
        // COMET-1: у кометы форма владеет полями — шлём явно, null очищает.
        // done=true без сохранённого done_at ставит «сейчас».
        ...(type === "comet"
          ? {
              due_at: localInputToIso(dueAtLocal),
              remind_before_seconds: remindChoiceToSeconds(remindChoice, customMinutes),
              done_at: done ? (doneAtIso ?? new Date().toISOString()) : null,
            }
          : {}),
      });

      onSuccess?.(note);
      close();
    } catch (err: unknown) {
      apiError = toErrorResponse(err, "note.updateError");
    } finally {
      saving = false;
    }
  }

  function close() {
    open = false;
    apiError = null;
  }
</script>

<Modal bind:open title={modalTitle} onClose={close}>
  {#if loading}
    <div class="loading-state">
      <div class="spinner"></div>
      <span>{loadingText}</span>
    </div>
  {:else}
    <form onsubmit={handleSubmit}>
      <ApiErrorDisplay error={apiError} onClose={() => (apiError = null)} />

      <div class="form-group">
        <label for="edit-note-title">{titleLabel}</label>
        <input
          id="edit-note-title"
          type="text"
          bind:value={title}
          placeholder={titlePlaceholder}
          disabled={saving}
          data-testid="edit-title-input"
        />
      </div>

      <div class="form-group">
        <label for="edit-note-type">{typeLabel}</label>
        <TypeSelector id="edit-note-type" bind:selected={type} types={CelestialBody.UI_TYPES} />
      </div>

      {#if type === "comet"}
        <CometFields
          bind:dueAtLocal
          bind:remindChoice
          bind:customMinutes
          bind:done
          showDone
          disabled={saving}
          testIdPrefix="edit-comet"
        />
      {/if}

      <div class="form-group">
        <label for="edit-note-content">{contentLabel}</label>
        <textarea
          id="edit-note-content"
          bind:value={content}
          placeholder={contentPlaceholder}
          rows="6"
          disabled={saving}
          data-testid="edit-content-input"></textarea>
      </div>

      <ReviewStatusFields
        status={contentStatus}
        bind:decision={reviewDecision}
        disabled={saving}
        name={`edit-review-${noteId}`}
        testIdPrefix="edit-review"
      />

      <div class="modal-footer">
        <Button variant="secondary" onClick={close} disabled={saving}>
          {cancelText}
        </Button>
        <Button variant="primary" type="submit" disabled={saving}>
          {saving ? savingText : saveText}
        </Button>
      </div>
    </form>
  {/if}
</Modal>

<style>
  .loading-state {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    padding: 3rem;
    gap: 1rem;
    color: var(--carbon-text-muted, #8b8b9e);
  }

  .spinner {
    width: 32px;
    height: 32px;
    border: 3px solid var(--carbon-border, #2d2d3d);
    border-top-color: var(--carbon-glow-cyan, #22d3ee);
    border-radius: 50%;
    animation: spin 1s linear infinite;
    box-shadow: 0 0 10px var(--carbon-glow-cyan, rgba(34, 211, 238, 0.2));
  }

  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }

  .form-group {
    margin-bottom: 1rem;
  }

  label {
    display: block;
    margin-bottom: 0.5rem;
    font-weight: 500;
    color: var(--carbon-text-muted, #8b8b9e);
    font-size: 0.875rem;
  }

  input,
  textarea {
    width: 100%;
    padding: 0.625rem 0.875rem;
    border: 1px solid var(--carbon-border, #2d2d3d);
    border-radius: 10px;
    font-size: 0.875rem;
    transition:
      border-color 0.2s,
      box-shadow 0.2s;
    font-family: inherit;
    color: var(--carbon-text, #f0f0f5);
    background: var(--carbon-black, #050508);
  }

  input:focus,
  textarea:focus {
    outline: none;
    border-color: var(--carbon-glow-cyan, #22d3ee);
    box-shadow: var(--carbon-focus-ring, 0 0 0 3px rgba(34, 211, 238, 0.15));
  }

  input:disabled,
  textarea:disabled {
    background: var(--carbon-graphite, #0b0b10);
    cursor: not-allowed;
  }

  textarea {
    resize: vertical;
    min-height: 120px;
  }

  .modal-footer {
    display: flex;
    justify-content: flex-end;
    gap: 0.75rem;
    margin-top: 1.5rem;
    padding-top: 1rem;
    border-top: 1px solid var(--carbon-border, #2d2d3d);
  }
</style>

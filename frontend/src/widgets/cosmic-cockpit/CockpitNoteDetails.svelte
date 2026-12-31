<script lang="ts">
  import { getNote, updateNote, type Note } from "$shared/api/notes";
  import {
    getNoteLinks,
    deleteAllNoteLinks,
    updateLink,
    deleteLink,
    type Link,
  } from "$shared/api/links";
  import { goto } from "$app/navigation";
  import { formatDate } from "$shared/utils/date";
  import { CelestialBody, LinkType } from "$entities";
  import LinkTypeSelector from "$components/molecules/LinkTypeSelector.svelte";
  import MarkdownView from "$components/molecules/MarkdownView.svelte";
  import IconButton from "$components/atoms/IconButton.svelte";
  import Chip from "$components/atoms/Chip.svelte";
  import ConfirmModal from "$widgets/confirm/ConfirmModal.svelte";
  import {
    assessNoteQuality,
    getNoteQuality,
    refetchApply,
    refetchPreview,
    refetchRestore,
    type QualityRecord,
    type RefetchPreview,
  } from "$shared/api/quality";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import { computeDependencyCycleNodes } from "$entities/graph-canvas/lib/dependency-chain";
  import {
    needsLinkDeleteConfirm,
    linkDeleteConfirmKey,
  } from "$entities/graph-canvas/lib/link-delete";
  import { isCometSettled } from "$shared/utils/comet";

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  interface NoteItem {
    id: string;
    title: string;
    type?: string;
  }

  interface GraphLinkLike {
    source: unknown;
    target: unknown;
    link_type?: string;
  }

  interface Props {
    nodeId: string;
    onClose?: () => void;
    onEdit?: (id: string) => void;
    onDelete?: (id: string) => void;
    onCreateChildNote?: (note: Note) => void;
    /** Whole-graph data (needed to detect dependency cycles) — LINK-TYPES-1. */
    notes?: NoteItem[];
    links?: GraphLinkLike[];
    onNodeSelect?: (id: string | null) => void;
  }

  const {
    nodeId,
    onClose,
    onEdit,
    onDelete,
    onCreateChildNote,
    notes = [],
    links: graphLinks = [],
    onNodeSelect,
  }: Props = $props();

  let note = $state<Note | null>(null);
  let links = $state<Link[]>([]);
  let loading = $state(true);
  let error = $state("");
  let showDeleteLinksConfirm = $state(false);
  let editingLinkId = $state<string | null>(null);
  let editDraft = $state<{ link_type: string; weight: number } | null>(null);
  let linkActionError = $state("");
  let savingLink = $state(false);
  let deletingLinkId = $state<string | null>(null);
  let linkToDelete = $state<{ link: Link; confirmKey: string } | null>(null);
  let showLinkDeleteConfirm = $state(false);

  // LINK-TYPES-1: dependency edges split by direction — the sources the note
  // requires and the dependents that need it.
  const depRequires = $derived(
    links.filter((l) => l.link_type === "dependency" && l.target_note_id === nodeId)
  );
  const depNeededFor = $derived(
    links.filter((l) => l.link_type === "dependency" && l.source_note_id === nodeId)
  );
  const depInCycle = $derived(computeDependencyCycleNodes(graphLinks).has(nodeId));

  function noteTitle(id: string): string {
    return notes.find((n) => n.id === id)?.title ?? id.slice(0, 8);
  }

  // NOTE-QUALITY-1: quality row state
  let qualityEnabled = $state(false);
  let quality = $state<QualityRecord | null>(null);
  let qualityBusy = $state(false);
  let refetchBusy = $state(false);
  let preview = $state<RefetchPreview | null>(null);
  let qualityError = $state("");

  const tags = $derived((note?.metadata?.tags ?? []) as string[]);

  $effect(() => {
    const id = nodeId;
    loadNote(id);
    loadLinks(id);
    loadQuality(id);
  });

  async function loadNote(id: string) {
    loading = true;
    error = "";
    try {
      note = await getNote(id);
    } catch {
      error = t("cockpit.noteDetails.loadError");
      note = null;
    } finally {
      loading = false;
    }
  }

  // NOTE-QUALITY-1: the row stays hidden when the feature is off
  // ({"enabled": false}) — the check costs one request per note open.
  async function loadQuality(id: string) {
    try {
      const resp = await getNoteQuality(id);
      qualityEnabled = resp.enabled;
      quality = resp.quality;
    } catch {
      qualityEnabled = false;
      quality = null;
    }
  }

  function qualityStatusKey(q: QualityRecord): string {
    const gates = q.gates ?? [];
    if (gates.includes("mojibake")) return "cockpit.noteDetails.quality.mojibake";
    if (gates.includes("empty")) return "cockpit.noteDetails.quality.empty";
    if (q.signals?.kind === "stub") return "cockpit.noteDetails.quality.stub";
    if (q.signals?.truncated_by_import) return "cockpit.noteDetails.quality.truncated";
    return "cockpit.noteDetails.quality.ok";
  }

  // COMET-1 stage E: «прошла»/«сделано» — предлагаем убрать в debris.
  // Предлагает, само не убирает: только по клику пользователя.
  const cometSettled = $derived(
    note?.type === "comet" && isCometSettled(note.due_at, note.done_at)
  );
  let archiveBusy = $state(false);

  async function archiveComet() {
    if (!note || archiveBusy) return;
    archiveBusy = true;
    try {
      note = await updateNote(note.id, { type: "debris" });
    } catch {
      error = t("cockpit.noteDetails.loadError");
    } finally {
      archiveBusy = false;
    }
  }

  // NOTE-HEALTH-1 этап 0: the row is technical "Обработка" — visible only when
  // something is wrong; a clean note shows no row at all.
  const showQualityRow = $derived(
    qualityEnabled &&
      quality !== null &&
      qualityStatusKey(quality) !== "cockpit.noteDetails.quality.ok"
  );

  function qualityTooltip(q: QualityRecord): string {
    const s = q.signals;
    if (!s) return "";
    return [
      `words=${s.words}`,
      `prose_words=${s.prose_words}`,
      `sentences=${s.sentences}`,
      `fragment_share=${s.fragment_share.toFixed(2)}`,
      `kind=${s.kind}`,
      `verdict=${q.verdict}`,
      `attempt=${q.attempt}`,
    ].join("\n");
  }

  async function handleImprove() {
    if (!note || qualityBusy) return;
    qualityBusy = true;
    qualityError = "";
    try {
      await assessNoteQuality(note.id);
      // The worker runs async — give it a beat, then re-read.
      setTimeout(() => note && loadQuality(note.id), 1500);
    } catch {
      qualityError = t("cockpit.noteDetails.quality.error");
    } finally {
      qualityBusy = false;
    }
  }

  async function handleRefetchPreview() {
    if (!note || refetchBusy) return;
    refetchBusy = true;
    qualityError = "";
    try {
      preview = await refetchPreview(note.id);
    } catch {
      qualityError = t("cockpit.noteDetails.quality.refetchError");
    } finally {
      refetchBusy = false;
    }
  }

  async function handleRefetchApply() {
    if (!note || refetchBusy) return;
    refetchBusy = true;
    qualityError = "";
    try {
      await refetchApply(note.id, preview?.suggested_title);
      preview = null;
      await loadNote(note.id);
      await loadQuality(note.id);
    } catch {
      qualityError = t("cockpit.noteDetails.quality.refetchError");
    } finally {
      refetchBusy = false;
    }
  }

  async function handleRefetchRestore() {
    if (!note || refetchBusy) return;
    refetchBusy = true;
    qualityError = "";
    try {
      await refetchRestore(note.id);
      await loadNote(note.id);
      await loadQuality(note.id);
    } catch {
      qualityError = t("cockpit.noteDetails.quality.refetchError");
    } finally {
      refetchBusy = false;
    }
  }

  const hasPreviousContent = $derived(Boolean(note?.metadata?.previous_content));

  async function loadLinks(id: string) {
    try {
      links = await getNoteLinks(id);
    } catch {
      links = [];
    }
  }

  async function handleDeleteAllLinks() {
    try {
      await deleteAllNoteLinks(nodeId);
      links = [];
      showDeleteLinksConfirm = false;
    } catch {
      error = t("cockpit.noteDetails.deleteLinksError");
    }
  }

  function getNoteTypeIcon(type: string | undefined): string {
    return type ? CelestialBody.fromString(type).emoji : CelestialBody.STAR.emoji;
  }

  function getNoteTypeLabel(type: string | undefined): string {
    return type ? CelestialBody.fromString(type).label : t("cockpit.noteDetails.fallbackType");
  }

  function getLinkType(link: Link): LinkType {
    return LinkType.fromString(link.link_type);
  }

  function startEditLink(link: Link) {
    if (savingLink || deletingLinkId) return;
    editingLinkId = link.id;
    editDraft = { link_type: link.link_type, weight: link.weight };
    linkActionError = "";
  }

  function cancelEditLink() {
    editingLinkId = null;
    editDraft = null;
    linkActionError = "";
  }

  async function saveEditLink(link: Link) {
    if (!editDraft) return;
    savingLink = true;
    linkActionError = "";
    try {
      await updateLink(link.id, {
        link_type: editDraft.link_type,
        weight: editDraft.weight,
      });
      await loadLinks(nodeId);
      editingLinkId = null;
      editDraft = null;
    } catch {
      linkActionError = t("cockpit.noteDetails.linkUpdateError");
    } finally {
      savingLink = false;
    }
  }

  async function handleDeleteLink(link: Link) {
    // PANEL-LINKS-1 (решение 95): same warning as on the canvas. The note-links
    // API carries gamma provenance in metadata.gamma, not a gamma_origin field.
    const candidate = {
      source_type: link.source_type,
      gamma_origin: link.metadata?.gamma != null,
    };
    if (needsLinkDeleteConfirm(candidate)) {
      linkToDelete = { link, confirmKey: linkDeleteConfirmKey(candidate) };
      showLinkDeleteConfirm = true;
      return;
    }
    await performDeleteLink(link);
  }

  async function handleConfirmLinkDelete() {
    const pending = linkToDelete?.link;
    linkToDelete = null;
    showLinkDeleteConfirm = false;
    if (pending) await performDeleteLink(pending);
  }

  async function performDeleteLink(link: Link) {
    deletingLinkId = link.id;
    linkActionError = "";
    try {
      await deleteLink(link.id);
      links = links.filter((l) => l.id !== link.id);
    } catch {
      linkActionError = t("cockpit.noteDetails.linkDeleteError");
    } finally {
      deletingLinkId = null;
    }
  }

  function formatRelativeTime(iso: string | undefined): string {
    if (!iso) return "";
    const date = new Date(iso);
    const now = new Date();
    const diffMs = now.getTime() - date.getTime();
    const diffMin = Math.floor(diffMs / 60000);
    const diffHour = Math.floor(diffMin / 60);
    const diffDay = Math.floor(diffHour / 24);
    if (diffMin < 1) return t("time.justNow");
    if (diffMin < 60) return t("time.minutesAgo", { count: diffMin });
    if (diffHour < 24) return t("time.hoursAgo", { count: diffHour });
    if (diffDay < 30) return t("time.daysAgo", { count: diffDay });
    return formatDate(iso);
  }
</script>

<div class="note-details" data-testid="cockpit-note-details">
  <div class="details-header">
    <IconButton
      variant="ghost"
      size="md"
      onClick={() => onClose?.()}
      title={t("cockpit.noteDetails.close")}
    >
      ✕
    </IconButton>
    {#if note}
      <div class="actions">
        <IconButton
          size="md"
          onClick={() => onEdit?.(nodeId)}
          title={t("cockpit.noteDetails.edit")}
          aria-label={t("cockpit.noteDetails.edit")}
        >
          ✎
        </IconButton>
        <IconButton
          size="md"
          onClick={() => note && onCreateChildNote?.(note)}
          title={t("cockpit.noteDetails.createChildNote")}
          data-testid="note-details-create-child"
        >
          ＋
        </IconButton>
        <IconButton
          size="md"
          variant="ghost"
          onClick={() => {
            /* share */
          }}
          title={t("cockpit.noteDetails.share")}
          aria-label={t("cockpit.noteDetails.share")}
        >
          ⇄
        </IconButton>
        <IconButton
          size="md"
          variant="danger"
          onClick={() => onDelete?.(nodeId)}
          title={t("cockpit.noteDetails.deleteNote")}
          aria-label={t("cockpit.noteDetails.deleteNote")}
        >
          🗑
        </IconButton>
      </div>
    {/if}
  </div>

  <div class="details-content">
    {#if loading}
      <div class="loading" role="status" aria-live="polite">
        <div class="spinner" aria-hidden="true"></div>
        <p>{t("cockpit.noteDetails.loading")}</p>
      </div>
    {:else if error}
      <div class="error">{error}</div>
    {:else if note}
      <div class="note-header">
        <span class="type-icon">{getNoteTypeIcon(note.type)}</span>
        <h2 class="title">{note.title}</h2>
        <Chip
          size="sm"
          color={CelestialBody.fromString(note.type).toCSSColor()}
          borderColor={CelestialBody.fromString(note.type).toCSSColor()}
        >
          {getNoteTypeLabel(note.type)}
        </Chip>
      </div>

      <div class="meta">
        <span class="date">
          {t("cockpit.noteDetails.created", { date: formatDate(note.created_at) })}
        </span>
        <span class="date">
          {t("cockpit.noteDetails.updated", { date: formatDate(note.updated_at) })}
        </span>
      </div>

      {#if cometSettled}
        <div class="comet-archive" data-testid="comet-archive-suggestion">
          <span class="comet-archive-text">
            {note.done_at ? t("comet.settled.done") : t("comet.settled.passed")}
            {t("comet.settled.suggest")}
          </span>
          <button
            type="button"
            class="comet-archive-btn"
            disabled={archiveBusy}
            onclick={archiveComet}
            data-testid="comet-archive-btn"
          >
            {t("comet.settled.archive")}
          </button>
        </div>
      {/if}

      {#if showQualityRow && quality}
        <div class="quality-row" data-testid="quality-row">
          <span class="quality-label">{t("cockpit.noteDetails.quality.label")}</span>
          <span
            class="quality-status"
            class:warn={quality.verdict !== "create"}
            title={qualityTooltip(quality)}
            data-testid="quality-status"
          >
            {t(qualityStatusKey(quality))}
          </span>
          <button
            type="button"
            class="quality-action"
            disabled={qualityBusy}
            onclick={handleImprove}
            data-testid="quality-improve"
          >
            {t("cockpit.noteDetails.quality.improve")}
          </button>
          {#if quality.can_refetch}
            <button
              type="button"
              class="quality-action"
              disabled={refetchBusy}
              onclick={handleRefetchPreview}
              data-testid="quality-refetch"
            >
              {t("cockpit.noteDetails.quality.refetch")}
            </button>
          {/if}
          {#if hasPreviousContent}
            <button
              type="button"
              class="quality-action"
              disabled={refetchBusy}
              onclick={handleRefetchRestore}
              data-testid="quality-restore"
            >
              {t("cockpit.noteDetails.quality.restore")}
            </button>
          {/if}
          {#if qualityError}
            <span class="quality-error" role="alert">{qualityError}</span>
          {/if}
        </div>

        {#if preview}
          <div class="refetch-preview" data-testid="refetch-preview">
            <p class="preview-title">
              {t("cockpit.noteDetails.quality.previewTitle", { title: preview.suggested_title })}
            </p>
            <p class="preview-length">
              {t("cockpit.noteDetails.quality.previewLength", {
                current: preview.current_runes,
                next: preview.length_runes,
              })}
            </p>
            {#if preview.outline && preview.outline.length > 0}
              <ul class="preview-outline">
                {#each preview.outline.slice(0, 8) as h}
                  <li class={`lv${h.level}`}>{h.text}</li>
                {/each}
              </ul>
            {/if}
            <div class="preview-actions">
              <button
                type="button"
                class="quality-action primary"
                disabled={refetchBusy}
                onclick={handleRefetchApply}
                data-testid="refetch-apply"
              >
                {t("cockpit.noteDetails.quality.refetchApply")}
              </button>
              <button
                type="button"
                class="quality-action"
                onclick={() => (preview = null)}
                data-testid="refetch-cancel"
              >
                {t("cockpit.noteDetails.quality.refetchCancel")}
              </button>
            </div>
          </div>
        {/if}
      {/if}

      <div class="content"><MarkdownView source={note.content} /></div>

      {#if tags.length > 0}
        <div class="tags">
          {#each tags as tag}
            <Chip size="sm" color="var(--carbon-glow-cyan, #22d3ee)">#{tag}</Chip>
          {/each}
        </div>
      {/if}

      <div class="links-section">
        <div class="links-header">
          <h3>{t("cockpit.noteDetails.linksTitle", { count: links.length })}</h3>
          {#if links.length > 0}
            <button
              type="button"
              class="delete-all-links-btn"
              onclick={() => (showDeleteLinksConfirm = true)}
              aria-label={t("cockpit.noteDetails.deleteAllAria")}
            >
              {t("cockpit.noteDetails.deleteAll")}
            </button>
          {/if}
        </div>
        {#if linkActionError}
          <div class="link-action-error" role="alert">{linkActionError}</div>
        {/if}
        {#if depInCycle}
          <div class="dep-cycle-warning" role="alert" data-testid="dep-cycle-warning">
            ⚠️ {t("cockpit.noteDetails.depCycleWarning")}
          </div>
        {/if}
        {#if depRequires.length > 0}
          <div class="dep-line" data-testid="dep-requires">
            <span class="dep-label">{t("cockpit.noteDetails.requires")}:</span>
            {#each depRequires as l}
              <button
                type="button"
                class="dep-ref"
                onclick={() => onNodeSelect?.(l.source_note_id)}
              >
                {noteTitle(l.source_note_id)}
              </button>
            {/each}
          </div>
        {/if}
        {#if depNeededFor.length > 0}
          <div class="dep-line" data-testid="dep-needed-for">
            <span class="dep-label">{t("cockpit.noteDetails.neededFor")}:</span>
            {#each depNeededFor as l}
              <button
                type="button"
                class="dep-ref"
                onclick={() => onNodeSelect?.(l.target_note_id)}
              >
                {noteTitle(l.target_note_id)}
              </button>
            {/each}
          </div>
        {/if}
        {#if links.length === 0}
          <p class="no-links">{t("cockpit.noteDetails.noLinks")}</p>
        {:else}
          <div class="links-list">
            {#each links as link}
              {@const linkType = getLinkType(link)}
              {@const isEditing = editingLinkId === link.id}
              {@const isBusy = savingLink || deletingLinkId === link.id}
              {@const isOutgoing = link.source_note_id === nodeId}
              {@const peerId = isOutgoing ? link.target_note_id : link.source_note_id}
              <div
                class="link-item"
                class:editing={isEditing}
                class:busy={isBusy}
                data-testid="link-row-{link.id}"
              >
                {#if isEditing && editDraft}
                  <div class="link-edit-form">
                    <LinkTypeSelector
                      types={LinkType.CREATABLE_TYPES}
                      selected={editDraft.link_type}
                      size="sm"
                      showDescription={false}
                      onSelect={(type) => {
                        if (editDraft) {
                          editDraft.link_type = type;
                          editDraft.weight = LinkType.fromString(type).defaultWeight;
                        }
                      }}
                    />
                    <div class="link-weight-edit">
                      <label for="edit-link-weight-{link.id}">
                        {t("cockpit.noteDetails.linkWeight", {
                          weight: editDraft.weight.toFixed(1),
                        })}
                      </label>
                      <input
                        id="edit-link-weight-{link.id}"
                        type="range"
                        min="0.1"
                        max="1.0"
                        step="0.1"
                        bind:value={editDraft.weight}
                      />
                    </div>
                    <div class="link-edit-actions">
                      <button
                        type="button"
                        class="link-edit-save"
                        disabled={savingLink}
                        onclick={() => saveEditLink(link)}
                      >
                        {savingLink
                          ? t("cockpit.noteDetails.saving") + "..."
                          : t("cockpit.noteDetails.save")}
                      </button>
                      <button
                        type="button"
                        class="link-edit-cancel"
                        disabled={savingLink}
                        onclick={cancelEditLink}
                      >
                        {t("cockpit.noteDetails.cancel")}
                      </button>
                    </div>
                  </div>
                {:else}
                  <div class="link-info">
                    <span
                      class="link-direction"
                      data-testid="link-direction"
                      title={t(
                        isOutgoing
                          ? "cockpit.noteDetails.linkOutgoing"
                          : "cockpit.noteDetails.linkIncoming"
                      )}
                      aria-label={t(
                        isOutgoing
                          ? "cockpit.noteDetails.linkOutgoing"
                          : "cockpit.noteDetails.linkIncoming"
                      )}
                    >
                      {isOutgoing ? "→" : "←"}
                    </span>
                    <button
                      type="button"
                      class="link-peer"
                      data-testid="link-peer"
                      title={noteTitle(peerId)}
                      onclick={() => onNodeSelect?.(peerId)}
                    >
                      {noteTitle(peerId)}
                    </button>
                    <Chip
                      size="sm"
                      color={linkType.color}
                      borderColor={linkType.color}
                      background="{linkType.color}33"
                    >
                      <span class="link-type-icon">{linkType.icon}</span>
                      <span>{linkType.label}</span>
                    </Chip>
                    <span
                      class="link-weight-bar"
                      title={t("cockpit.noteDetails.weight", { weight: link.weight.toFixed(2) })}
                    >
                      <span
                        class="link-weight-fill"
                        style="width: {link.weight * 100}%; background: {linkType.color}"
                      ></span>
                      <span class="link-weight-value">{link.weight.toFixed(1)}</span>
                    </span>
                    {#if link.source_type === "gamma"}
                      <Chip
                        size="sm"
                        color="#c4b5fd"
                        borderColor="rgba(139, 92, 246, 0.3)"
                        background="linear-gradient(135deg, rgba(139, 92, 246, 0.2), rgba(168, 85, 247, 0.2))"
                      >
                        {t("linkTooltip.recommended")}
                      </Chip>
                    {/if}
                    {#if link.last_weight_update}
                      <span class="link-last-update" title={formatDate(link.last_weight_update)}>
                        {formatRelativeTime(link.last_weight_update)}
                      </span>
                    {/if}
                  </div>
                  <div class="link-actions">
                    <IconButton
                      size="sm"
                      onClick={() => startEditLink(link)}
                      title={t("cockpit.noteDetails.editLink")}
                      aria-label={t("cockpit.noteDetails.editLink")}
                      disabled={!!editingLinkId || !!deletingLinkId}
                    >
                      ✎
                    </IconButton>
                    <IconButton
                      size="sm"
                      variant="danger"
                      onClick={() => handleDeleteLink(link)}
                      title={t("cockpit.noteDetails.deleteLink")}
                      aria-label={t("cockpit.noteDetails.deleteLink")}
                      disabled={!!editingLinkId || !!deletingLinkId}
                    >
                      {deletingLinkId === link.id ? t("cockpit.noteDetails.deleting") + "..." : "🗑"}
                    </IconButton>
                  </div>
                {/if}
              </div>
            {/each}
          </div>
        {/if}
      </div>

      <div class="panel-footer">
        <button
          type="button"
          class="view-full-btn"
          onclick={() => note && goto(`/notes/${note.id}`)}
        >
          {t("cockpit.noteDetails.viewFull")}
        </button>
      </div>
    {/if}
  </div>
</div>

<ConfirmModal
  bind:open={showLinkDeleteConfirm}
  title={t("confirmModal.title")}
  message={t(linkToDelete?.confirmKey ?? "link.deleteConfirmSuppress")}
  danger={true}
  onConfirm={handleConfirmLinkDelete}
  onCancel={() => {
    linkToDelete = null;
    showLinkDeleteConfirm = false;
  }}
/>

<ConfirmModal
  bind:open={showDeleteLinksConfirm}
  title={t("cockpit.noteDetails.deleteLinksTitle")}
  message={t("cockpit.noteDetails.deleteLinksMessage", { count: links.length })}
  confirmText={t("cockpit.noteDetails.deleteAll")}
  cancelText={t("cockpit.noteDetails.cancel")}
  danger={true}
  onConfirm={handleDeleteAllLinks}
  onCancel={() => (showDeleteLinksConfirm = false)}
/>

<style>
  .note-details {
    display: flex;
    flex-direction: column;
    height: 100%;
    overflow: hidden;
  }

  .details-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 10px 14px;
    border-bottom: 1px solid rgba(45, 212, 191, 0.15);
  }

  .actions {
    display: flex;
    gap: 6px;
  }

  .details-content {
    flex: 1;
    overflow-y: auto;
    padding: 16px;
  }

  .loading {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    padding: 40px;
    color: rgba(255, 255, 255, 0.5);
  }

  .spinner {
    width: 32px;
    height: 32px;
    border: 3px solid rgba(255, 255, 255, 0.1);
    border-top-color: #2dd4bf;
    border-radius: 50%;
    animation: spin 1s linear infinite;
    margin-bottom: 12px;
  }

  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }

  .error {
    padding: 16px;
    background: rgba(248, 113, 113, 0.1);
    color: #f87171;
    border-radius: 8px;
    text-align: center;
  }

  .note-header {
    display: flex;
    flex-direction: column;
    gap: 10px;
    margin-bottom: 20px;
  }

  .type-icon {
    font-size: 32px;
  }

  .title {
    font-size: 22px;
    font-weight: 700;
    color: white;
    margin: 0;
    line-height: 1.3;
  }

  .meta {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-bottom: 20px;
    padding-bottom: 16px;
    border-bottom: 1px solid rgba(45, 212, 191, 0.1);
  }

  .date {
    font-size: 12px;
    color: rgba(255, 255, 255, 0.5);
  }

  .comet-archive {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    margin-bottom: 20px;
    padding: 10px 12px;
    border: 1px solid rgba(232, 121, 249, 0.3);
    border-radius: 8px;
    background: rgba(232, 121, 249, 0.06);
    font-size: 12px;
    color: rgba(255, 255, 255, 0.75);
  }

  .comet-archive-btn {
    padding: 4px 10px;
    font-size: 12px;
    background: rgba(232, 121, 249, 0.15);
    border: 1px solid rgba(232, 121, 249, 0.5);
    border-radius: 6px;
    color: #e879f9;
    cursor: pointer;
    white-space: nowrap;
  }

  .comet-archive-btn:hover:not(:disabled) {
    background: rgba(232, 121, 249, 0.3);
  }

  .comet-archive-btn:disabled {
    opacity: 0.5;
    cursor: default;
  }

  .quality-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    margin-bottom: 20px;
    padding-bottom: 16px;
    border-bottom: 1px solid rgba(45, 212, 191, 0.1);
    font-size: 12px;
  }

  .quality-label {
    color: rgba(255, 255, 255, 0.5);
  }

  .quality-status {
    color: rgba(255, 255, 255, 0.85);
    cursor: help;
  }

  .quality-status.warn {
    color: #fbbf24;
  }

  .quality-action {
    font-size: 12px;
    padding: 3px 10px;
    border: 1px solid rgba(45, 212, 191, 0.35);
    border-radius: 6px;
    background: transparent;
    color: rgba(255, 255, 255, 0.8);
    cursor: pointer;
  }

  .quality-action:hover:not(:disabled) {
    background: rgba(45, 212, 191, 0.15);
  }

  .quality-action:disabled {
    opacity: 0.5;
    cursor: default;
  }

  .quality-action.primary {
    border-color: rgba(45, 212, 191, 0.7);
    background: rgba(45, 212, 191, 0.12);
  }

  .quality-error {
    color: #f87171;
    font-size: 12px;
  }

  .refetch-preview {
    margin: -8px 0 20px;
    padding: 10px 12px;
    border: 1px solid rgba(45, 212, 191, 0.25);
    border-radius: 8px;
    font-size: 12px;
    color: rgba(255, 255, 255, 0.8);
  }

  .refetch-preview .preview-title {
    margin: 0 0 4px;
    font-weight: 600;
  }

  .refetch-preview .preview-length {
    margin: 0 0 8px;
    color: rgba(255, 255, 255, 0.55);
  }

  .refetch-preview .preview-outline {
    margin: 0 0 10px;
    padding-left: 14px;
    color: rgba(255, 255, 255, 0.6);
  }

  .refetch-preview .preview-actions {
    display: flex;
    gap: 8px;
  }

  .content {
    font-size: 14px;
    line-height: 1.7;
    color: rgba(255, 255, 255, 0.85);
    white-space: pre-wrap;
    margin-bottom: 20px;
  }

  .tags {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-bottom: 20px;
  }

  .links-section {
    margin-top: 20px;
    padding-top: 16px;
    border-top: 1px solid rgba(45, 212, 191, 0.1);
  }

  .links-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 10px;
  }

  .links-header h3 {
    margin: 0;
    font-size: 13px;
    font-weight: 600;
    color: white;
  }

  .delete-all-links-btn {
    padding: 4px 8px;
    border: 1px solid rgba(248, 113, 113, 0.3);
    background: rgba(248, 113, 113, 0.08);
    color: #f87171;
    border-radius: 4px;
    font-size: 11px;
    font-weight: 500;
    cursor: pointer;
    transition: background 0.2s ease;
  }

  .delete-all-links-btn:hover {
    background: rgba(248, 113, 113, 0.15);
  }

  .no-links {
    color: rgba(255, 255, 255, 0.4);
    font-size: 13px;
    margin: 0;
  }

  .links-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .link-item {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 8px 10px;
    background: rgba(255, 255, 255, 0.03);
    border: 1px solid rgba(45, 212, 191, 0.1);
    border-radius: 6px;
    font-size: 12px;
  }

  .panel-footer {
    padding-top: 20px;
    border-top: 1px solid rgba(45, 212, 191, 0.1);
  }

  .view-full-btn {
    width: 100%;
    padding: 12px;
    border: 1px solid rgba(45, 212, 191, 0.3);
    background: rgba(45, 212, 191, 0.1);
    border-radius: 8px;
    color: #2dd4bf;
    font-weight: 600;
    cursor: pointer;
    transition: background 0.2s ease;
  }

  .view-full-btn:hover {
    background: rgba(45, 212, 191, 0.2);
  }

  .link-action-error {
    padding: 8px 10px;
    margin-bottom: 10px;
    background: rgba(248, 113, 113, 0.1);
    color: #f87171;
    border: 1px solid rgba(248, 113, 113, 0.2);
    border-radius: 6px;
    font-size: 12px;
  }

  .dep-cycle-warning {
    padding: 8px 10px;
    margin-bottom: 10px;
    background: rgba(239, 68, 68, 0.12);
    color: #fca5a5;
    border: 1px solid rgba(239, 68, 68, 0.35);
    border-radius: 6px;
    font-size: 12px;
    line-height: 1.4;
  }

  .dep-line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    padding: 4px 2px 8px;
    font-size: 12px;
  }

  .dep-label {
    color: rgba(255, 255, 255, 0.6);
    font-weight: 600;
  }

  .dep-ref {
    padding: 2px 8px;
    border: 1px solid rgba(255, 102, 0, 0.4);
    border-radius: 10px;
    background: rgba(255, 102, 0, 0.12);
    color: #fdba74;
    font-size: 11px;
    cursor: pointer;
    transition: background 0.15s ease;
  }

  .dep-ref:hover {
    background: rgba(255, 102, 0, 0.25);
  }

  .link-item {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 8px;
    padding: 8px 10px;
    background: rgba(255, 255, 255, 0.03);
    border: 1px solid rgba(45, 212, 191, 0.1);
    border-radius: 6px;
    font-size: 12px;
    transition: background 0.15s ease;
  }

  .link-item:hover:not(.editing):not(.busy) {
    background: rgba(255, 255, 255, 0.06);
  }

  .link-item.busy {
    opacity: 0.6;
  }

  .link-info {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex: 1;
  }

  .link-direction {
    flex-shrink: 0;
    font-size: 13px;
    color: rgba(255, 255, 255, 0.65);
    width: 14px;
    text-align: center;
  }

  .link-peer {
    max-width: 40%;
    padding: 1px 7px;
    border: 1px solid rgba(148, 163, 184, 0.35);
    border-radius: 10px;
    background: rgba(148, 163, 184, 0.1);
    color: #e2e8f0;
    font-size: 11px;
    cursor: pointer;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    transition: background 0.15s ease;
  }

  .link-peer:hover {
    background: rgba(148, 163, 184, 0.28);
  }

  .link-type-icon {
    font-size: 12px;
  }

  .link-weight-bar {
    position: relative;
    display: inline-flex;
    align-items: center;
    width: 80px;
    height: 18px;
    background: rgba(255, 255, 255, 0.08);
    border-radius: 10px;
    overflow: hidden;
    border: 1px solid rgba(255, 255, 255, 0.1);
  }

  .link-weight-fill {
    display: block;
    height: 100%;
    border-radius: 10px;
    opacity: 0.7;
  }

  .link-weight-value {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 10px;
    font-weight: 600;
    color: white;
    text-shadow: 0 1px 2px rgba(0, 0, 0, 0.5);
  }

  .link-last-update {
    color: rgba(255, 255, 255, 0.4);
    font-size: 10px;
    white-space: nowrap;
  }

  .link-actions {
    display: flex;
    gap: 4px;
    flex-shrink: 0;
  }

  .link-edit-form {
    display: flex;
    flex-direction: column;
    gap: 10px;
    width: 100%;
  }

  .link-weight-edit {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .link-weight-edit label {
    color: rgba(255, 255, 255, 0.7);
    font-size: 12px;
  }

  .link-weight-edit input[type="range"] {
    width: 100%;
    accent-color: #fbbf24;
  }

  .link-edit-actions {
    display: flex;
    gap: 8px;
    justify-content: flex-end;
  }

  .link-edit-actions button {
    padding: 6px 12px;
    border: none;
    border-radius: 6px;
    font-size: 12px;
    font-weight: 600;
    cursor: pointer;
    transition: background 0.15s ease;
  }

  .link-edit-save {
    background: rgba(45, 212, 191, 0.2);
    color: #2dd4bf;
  }

  .link-edit-save:hover:not(:disabled) {
    background: rgba(45, 212, 191, 0.3);
  }

  .link-edit-cancel {
    background: rgba(255, 255, 255, 0.08);
    color: rgba(255, 255, 255, 0.8);
  }

  .link-edit-cancel:hover:not(:disabled) {
    background: rgba(255, 255, 255, 0.15);
  }
</style>

<script lang="ts">
  import { goto } from "$app/navigation";
  import { isAuthenticated, currentUser, logout } from "$shared/stores/auth.svelte";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import { downloadCometIcs, type Note } from "$shared/api/notes";
  import { cometsStore } from "$shared/stores/comets.svelte";

  interface NoteItem {
    id: string;
    title: string;
    type?: string;
  }

  interface Props {
    notes?: NoteItem[];
    onNoteSelect?: (id: string) => void;
    onNoteDelete?: (id: string) => void;
    onNoteEdit?: (id: string) => void;
    onCreateChildNote?: (note: NoteItem) => void;
    onImport?: () => void;
    onExport?: () => void;
    showFullGraph?: boolean;
    onToggleFullGraph?: (value: boolean) => void;
  }

  const {
    notes = [],
    onNoteSelect,
    onImport,
    onExport,
    showFullGraph = true,
    onToggleFullGraph,
  }: Props = $props();

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  const authenticated = $derived(isAuthenticated());
  const user = $derived(currentUser());

  // Note list is collapsed by default: it is long and can push the canvas
  // to the right, making the graph feel cramped.
  let noteListOpen = $state(false);

  function toggleNoteList() {
    noteListOpen = !noteListOpen;
  }

  const comets = $derived(cometsStore.groups);
  const cometsStatus = $derived(cometsStore.status);
  let cometsOpen = $state(true);

  $effect(() => {
    if (!authenticated) return;
    return cometsStore.start();
  });

  function cometDueLabel(n: Note): string {
    if (!n.due_at) return t("comet.noDate");
    return new Date(n.due_at).toLocaleString(locale);
  }

  // COMET-1 stage D: «Добавить в календарь» — скачивает .ics датированной кометы.
  async function downloadCometCalendar(event: MouseEvent, comet: Note) {
    event.stopPropagation();
    try {
      const blob = await downloadCometIcs(comet.id);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `${comet.title || comet.id}.ics`;
      a.click();
      URL.revokeObjectURL(url);
    } catch {
      // файл недоступен (нет даты, нет прав) — без всплывающей ошибки в панели
    }
  }

  const navItems = [
    { href: "/", label: t("cockpit.nav.home"), emoji: "🏠" },
    { href: "/graph", label: t("cockpit.nav.graph"), emoji: "🌌" },
    { href: "/notes", label: t("cockpit.nav.notes"), emoji: "📝" },
    { href: "/search", label: t("cockpit.nav.search"), emoji: "🔍" },
    { href: "/settings", label: t("cockpit.nav.settings"), emoji: "⚙️" },
  ];

  function navigate(href: string) {
    goto(href);
  }

  function handleLogout() {
    logout();
    goto("/auth/login");
  }

  function getNoteEmoji(type: string | undefined): string {
    // fallback to star; real mapping via CelestialBody can be added later
    const map: Record<string, string> = {
      star: "⭐",
      planet: "🪐",
      moon: "🌙",
      comet: "☄️",
      galaxy: "🌌",
      asteroid: "🌑",
      dust: "💫",
      unknown: "❓",
    };
    return map[type ?? "unknown"] || "⭐";
  }
</script>

<div class="cockpit-left-panel" data-testid="cockpit-left-panel">
  <section class="left-section" aria-labelledby="nav-heading">
    <h3 class="section-heading cockpit-gradient-text" id="nav-heading">
      {t("cockpit.left.navigation")}
    </h3>
    <nav class="nav-list">
      {#each navItems as item}
        <a
          href={item.href}
          class="nav-link"
          onclick={(e: MouseEvent) => {
            e.preventDefault();
            navigate(item.href);
          }}
        >
          <span class="nav-emoji">{item.emoji}</span>
          <span class="nav-label">{item.label}</span>
        </a>
      {/each}
    </nav>
    {#if authenticated}
      <div class="user-badge" data-testid="user-badge">
        <span class="user-avatar">{user?.email?.[0]?.toUpperCase() ?? "?"}</span>
        <span class="user-email" title={user?.email ?? ""}>
          {user?.email ?? t("cockpit.left.user")}
        </span>
      </div>
    {/if}
  </section>

  {#if onToggleFullGraph}
    <section class="left-section" aria-labelledby="graph-heading">
      <h3 class="section-heading cockpit-gradient-text" id="graph-heading">
        {t("cockpit.left.graphScope")}
      </h3>
      <label class="full-graph-toggle">
        <input
          type="checkbox"
          checked={showFullGraph}
          onchange={(e) => onToggleFullGraph?.(e.currentTarget.checked)}
          data-testid="full-graph-toggle"
        />
        <span>{t("graph.showAllNotes")}</span>
      </label>
    </section>
  {/if}

  {#if authenticated && cometsStatus === "error"}
    <section class="left-section" aria-labelledby="comets-heading" data-testid="comets-error">
      <h3 class="section-heading cockpit-gradient-text" id="comets-heading">
        {t("comet.upcoming")}
      </h3>
      <p class="comets-state-message">{t("comet.loadError")}</p>
      <button
        type="button"
        class="control-btn"
        onclick={() => void cometsStore.refresh()}
        data-testid="comets-retry"
      >
        {t("page.retry")}
      </button>
    </section>
  {:else if authenticated && comets && (comets.overdue.length > 0 || comets.upcoming.length > 0 || comets.undated.length > 0)}
    <section class="left-section" class:collapsed={!cometsOpen} aria-labelledby="comets-heading">
      <button
        type="button"
        class="section-heading section-heading--toggle cockpit-gradient-text"
        id="comets-heading"
        onclick={() => (cometsOpen = !cometsOpen)}
        aria-expanded={cometsOpen}
        aria-controls="comets-content"
      >
        <span>{t("comet.upcoming")}</span>
        <span class="toggle-icon" aria-hidden="true">{cometsOpen ? "▼" : "▶"}</span>
      </button>
      <div class="note-tree" id="comets-content" class:collapsed={!cometsOpen}>
        {#each comets.overdue as comet (comet.id)}
          <div class="comet-row">
            <button
              type="button"
              class="tree-item tree-item--overdue"
              onclick={() => onNoteSelect?.(comet.id)}
              data-testid="comet-item-overdue"
            >
              <span class="tree-emoji">☄️</span>
              <span class="tree-title">{comet.title}</span>
              <span class="comet-due comet-due--overdue">
                {cometDueLabel(comet)} · {t("comet.overdue")}
              </span>
            </button>
            <button
              type="button"
              class="comet-ics-btn"
              title={t("comet.addToCalendar")}
              aria-label={t("comet.addToCalendar")}
              onclick={(e) => downloadCometCalendar(e, comet)}
              data-testid="comet-ics-btn"
            >
              📅
            </button>
          </div>
        {/each}
        {#each comets.upcoming as comet (comet.id)}
          <div class="comet-row">
            <button
              type="button"
              class="tree-item"
              onclick={() => onNoteSelect?.(comet.id)}
              data-testid="comet-item-upcoming"
            >
              <span class="tree-emoji">☄️</span>
              <span class="tree-title">{comet.title}</span>
              <span class="comet-due">{cometDueLabel(comet)}</span>
            </button>
            <button
              type="button"
              class="comet-ics-btn"
              title={t("comet.addToCalendar")}
              aria-label={t("comet.addToCalendar")}
              onclick={(e) => downloadCometCalendar(e, comet)}
              data-testid="comet-ics-btn"
            >
              📅
            </button>
          </div>
        {/each}
        {#each comets.undated as comet (comet.id)}
          <button
            type="button"
            class="tree-item"
            onclick={() => onNoteSelect?.(comet.id)}
            data-testid="comet-item-undated"
          >
            <span class="tree-emoji">☄️</span>
            <span class="tree-title">{comet.title}</span>
            <span class="comet-due">{t("comet.noDate")}</span>
          </button>
        {/each}
      </div>
    </section>
  {:else if authenticated && cometsStatus === "loading"}
    <section class="left-section" aria-labelledby="comets-heading" data-testid="comets-loading">
      <h3 class="section-heading cockpit-gradient-text" id="comets-heading">
        {t("comet.upcoming")}
      </h3>
      <p class="comets-state-message" role="status">{t("comet.loading")}</p>
    </section>
  {/if}

  <section class="left-section" class:collapsed={!noteListOpen} aria-labelledby="note-list-heading">
    <button
      type="button"
      class="section-heading section-heading--toggle cockpit-gradient-text"
      id="note-list-heading"
      onclick={toggleNoteList}
      aria-expanded={noteListOpen}
      aria-controls="note-list-content"
    >
      <span>{t("cockpit.left.noteList")}</span>
      <span class="toggle-icon" aria-hidden="true">{noteListOpen ? "▼" : "▶"}</span>
    </button>
    <div class="note-tree" id="note-list-content" class:collapsed={!noteListOpen}>
      {#each notes as note}
        <button
          type="button"
          class="tree-item"
          onclick={() => onNoteSelect?.(note.id)}
          data-testid="cockpit-note-tree-item"
        >
          <span class="tree-emoji">{getNoteEmoji(note.type)}</span>
          <span class="tree-title">{note.title}</span>
        </button>
      {:else}
        <p class="empty-note-tree">{t("cockpit.left.noNotes")}</p>
      {/each}
    </div>
  </section>

  <section class="left-section" aria-labelledby="system-heading">
    <h3 class="section-heading cockpit-gradient-text" id="system-heading">
      {t("cockpit.left.system")}
    </h3>
    <div class="system-controls">
      {#if onImport}
        <button
          type="button"
          class="control-btn"
          onclick={() => onImport?.()}
          data-testid="menu-import"
        >
          📥 {t("controls.import")}
        </button>
      {/if}
      {#if onExport}
        <button
          type="button"
          class="control-btn"
          onclick={() => onExport?.()}
          data-testid="menu-export"
        >
          📤 {t("controls.export")}
        </button>
      {/if}
      <button
        type="button"
        class="control-btn control-btn--danger"
        onclick={handleLogout}
        data-testid="menu-logout"
      >
        ↩ {t("auth.logout")}
      </button>
    </div>
  </section>
</div>

<style>
  .cockpit-left-panel {
    display: flex;
    flex-direction: column;
    gap: 18px;
    height: 100%;
    overflow-y: auto;
    padding: 10px 12px 20px;
    box-sizing: border-box;
  }

  .left-section {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .left-section.collapsed .note-tree {
    display: none;
  }

  .section-heading {
    margin: 0;
    font-size: 11px;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.08em;
  }

  .section-heading--toggle {
    display: flex;
    align-items: center;
    justify-content: space-between;
    width: 100%;
    padding: 0;
    background: transparent;
    border: none;
    color: inherit;
    cursor: pointer;
    text-align: left;
  }

  .section-heading--toggle .toggle-icon {
    font-size: 10px;
    opacity: 0.7;
    transition: transform 0.2s ease;
  }

  .section-heading--toggle:hover .toggle-icon {
    opacity: 1;
  }

  /* Desynchronize the gradient shimmer across sections so headings don’t
     all shimmer in lockstep. */
  .left-section:nth-of-type(1) .cockpit-gradient-text {
    --cockpit-text-delay: 0s;
  }
  .left-section:nth-of-type(2) .cockpit-gradient-text {
    --cockpit-text-delay: -1.2s;
  }
  .left-section:nth-of-type(3) .cockpit-gradient-text {
    --cockpit-text-delay: -2.4s;
  }
  .left-section:nth-of-type(4) .cockpit-gradient-text {
    --cockpit-text-delay: -3.6s;
  }

  .nav-list,
  .note-tree {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .nav-link,
  .control-btn,
  .tree-item {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 10px;
    border: 1px solid rgba(45, 212, 191, 0.1);
    border-radius: 8px;
    background: rgba(255, 255, 255, 0.03);
    color: var(--color-text, #e0e0e0);
    font-size: 13px;
    text-decoration: none;
    text-align: left;
    cursor: pointer;
    transition: all 0.2s ease;
  }

  .nav-link:hover,
  .control-btn:hover,
  .tree-item:hover {
    background: rgba(45, 212, 191, 0.08);
    border-color: rgba(45, 212, 191, 0.25);
  }

  .nav-emoji,
  .tree-emoji {
    width: 20px;
    text-align: center;
  }

  .full-graph-toggle {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 10px;
    border: 1px solid rgba(45, 212, 191, 0.1);
    border-radius: 8px;
    background: rgba(255, 255, 255, 0.03);
    color: var(--color-text, #e0e0e0);
    font-size: 13px;
    cursor: pointer;
    transition: all 0.2s ease;
  }

  .full-graph-toggle:hover {
    background: rgba(45, 212, 191, 0.08);
    border-color: rgba(45, 212, 191, 0.25);
  }

  .full-graph-toggle input {
    width: 18px;
    height: 18px;
    accent-color: #2dd4bf;
    cursor: pointer;
  }

  .system-controls {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .control-btn--danger:hover {
    background: rgba(248, 113, 113, 0.12);
    border-color: rgba(248, 113, 113, 0.25);
    color: #f87171;
  }

  .user-badge {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px;
    margin-top: 6px;
    border: 1px solid rgba(45, 212, 191, 0.1);
    border-radius: 8px;
    background: rgba(255, 255, 255, 0.03);
  }

  .user-avatar {
    width: 28px;
    height: 28px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 50%;
    background: rgba(45, 212, 191, 0.2);
    color: #2dd4bf;
    font-weight: 700;
    font-size: 12px;
  }

  .user-email {
    font-size: 12px;
    color: rgba(255, 255, 255, 0.7);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 180px;
  }

  .note-tree {
    max-height: 180px;
    overflow-y: auto;
  }

  .tree-title {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .empty-note-tree {
    margin: 0;
    padding: 10px;
    color: rgba(255, 255, 255, 0.4);
    font-size: 12px;
    text-align: center;
  }

  .comets-state-message {
    margin: 0;
    padding: 8px 10px;
    color: rgba(255, 255, 255, 0.55);
    font-size: 12px;
  }

  .tree-item {
    flex-wrap: wrap;
  }

  .comet-due {
    flex-basis: 100%;
    padding-left: 24px;
    font-size: 11px;
    color: var(--carbon-text-dim, #7a7a8e);
  }

  .comet-due--overdue {
    color: var(--carbon-glow-red, #ff3a2f);
    font-weight: 600;
  }

  .tree-item--overdue {
    border-color: rgba(255, 58, 47, 0.35);
  }

  .comet-row {
    display: flex;
    align-items: stretch;
    gap: 4px;
  }

  .comet-row .tree-item {
    flex: 1;
    min-width: 0;
  }

  .comet-ics-btn {
    flex: 0 0 auto;
    padding: 0 6px;
    font-size: 13px;
    background: transparent;
    border: 1px solid var(--carbon-border, rgba(255, 255, 255, 0.1));
    border-radius: 4px;
    color: var(--carbon-text-dim, #7a7a8e);
    cursor: pointer;
  }

  .comet-ics-btn:hover {
    color: var(--carbon-text, #e8e8f0);
    border-color: var(--carbon-accent, #6cf);
  }
</style>

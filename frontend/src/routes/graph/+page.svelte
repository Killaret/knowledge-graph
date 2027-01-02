<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { browser } from "$app/env";
  import { goto } from "$app/navigation";
  import { initAuth, isAuthenticated } from "$shared/stores/auth.svelte";
  import { graphView } from "$shared/stores/graph-view.svelte";
  import { graphStore } from "$shared/stores/graph.svelte";
  import { createNote, deleteNote, getNotes, restoreNote, type Note } from "$shared/api/notes";
  import { type GraphData, type GraphDeltaData } from "$shared/api/graph";
  import { loadGraph } from "$shared/services/graphLoader";
  import {
    getPreloadedGraph,
    hasPreloadedData,
    seedGraph,
    updateGraphWithDelta,
  } from "$shared/services/PreloadService";
  import { subscribeGraphEvents, type GraphEventsHandle } from "$shared/services/graphEvents";
  import { createLink, updateLink, deleteLink } from "$shared/api/links";
  import { GraphPageShell } from "$widgets/graph-page";
  import GraphCanvas from "$widgets/graph-canvas/GraphCanvas.svelte";
  import EditNoteModal from "$widgets/notes/EditNoteModal.svelte";
  import CreateNoteModal from "$widgets/notes/CreateNoteModal.svelte";
  import SmartCreateModal from "$widgets/notes/SmartCreateModal.svelte";
  import ConfirmModal from "$widgets/confirm/ConfirmModal.svelte";
  import StateIllustration from "$components/atoms/StateIllustration.svelte";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import { CelestialBody, FilterState } from "$entities";
  import { cockpitStore } from "$features/cosmic-cockpit";
  import {
    linkDeleteConfirmKey,
    needsLinkDeleteConfirm,
  } from "$entities/graph-canvas/lib/link-delete";

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  let graphData: GraphData = $state({ nodes: [], links: [] });
  // SYNC-1: a background delta lands in the live canvas instead of rebuilding
  // the layout; null after full reloads/resyncs.
  let graphDelta = $state<GraphDeltaData | null>(null);
  let allNotes: Note[] = $state([]);
  let knowledgeCore: Note | null = $state(null);
  let searchQuery = $state("");
  let selectedType = $state("all");
  let loading = $state(true);
  let error = $state("");
  let selectedNodeId: string | null = $state(null);
  // Default to the full graph (same behavior as the main "/" page) unless the
  // caller explicitly asks for the local/centered view via ?full=false.
  let showFullGraph = $state(
    !browser || new URL(window.location.href).searchParams.get("full") !== "false"
  );
  let showEditModal = $state(false);
  let noteToEdit: string | null = $state(null);
  let showCreateModal = $state(false);
  let showSmartCreateModal = $state(false);
  let smartCreatePending = $state(false);
  let smartCreateUnread = $state(false);
  let createChildParent: { id: string; title: string; type?: string } | null = $state(null);
  let showConfirmDelete = $state(false);
  let noteToDelete: string | null = $state(null);
  let showLinkDeleteConfirm = $state(false);
  let linkToDelete: { id: string; confirmKey: string } | null = $state(null);
  let canvasController:
    | {
        focusMode: boolean;
        fogEnabled: boolean;
        resetView: () => void;
        openSearch: () => void;
        toggleFocus: () => void;
        toggleFog: () => void;
      }
    | undefined = $state(undefined);
  let authReady = $state(false);
  let deltaInterval: ReturnType<typeof setInterval> | undefined;
  let graphEventsHandle: GraphEventsHandle | null = null;
  let handleFocus: (() => void) | undefined;
  let lastRefreshAt = 0;
  let requestVersion = 0;
  let lastScopeKey: string | null = null;
  let showFullGraphInitialized = false;

  const graphTypeFilters = [
    { id: "all", label: t("filter.all"), emoji: "🌌", description: t("filter.all.description") },
    ...CelestialBody.UI_TYPES.map((body) => {
      return { id: body.type, label: body.label, emoji: body.emoji, description: body.description };
    }),
  ];

  // UX-4.1: the search box and type filter drive the same FilterState as the
  // home page — before this they were visible controls wired to noops.
  function getNoteType(note: Note): string {
    return CelestialBody.fromString(note.type).type;
  }

  const filterState = $derived(new FilterState({ selectedType, searchQuery }));
  const filteredGraphData = $derived(filterState.filterGraphData(graphData, allNotes, getNoteType));
  const canCreateNote = $derived(isAuthenticated() && graphView.mode === "personal");

  /**
   * Background sync for the full personal graph. Own mutations still refresh
   * explicitly; SSE and the slow poll cover changes arriving from elsewhere.
   */
  async function refreshAfterMutation() {
    if (!isAuthenticated() || loading || graphView.mode !== "personal" || !showFullGraph) return;
    lastRefreshAt = Date.now();
    const requestId = ++requestVersion;
    const scopeKey = graphView.scopeKey;
    const isCurrent = () => requestId === requestVersion && scopeKey === graphView.scopeKey;

    if (graphData.hash && hasPreloadedData()) {
      const previousHash = graphData.hash;
      const delta = await updateGraphWithDelta();
      if (!isCurrent()) return;
      if (delta) {
        const updated = getPreloadedGraph();
        const hasChanges =
          (delta.added_nodes?.length ?? 0) > 0 ||
          (delta.updated_nodes?.length ?? 0) > 0 ||
          (delta.removed_nodes?.length ?? 0) > 0 ||
          (delta.added_links?.length ?? 0) > 0 ||
          (delta.removed_links?.length ?? 0) > 0 ||
          (delta.added_clusters?.length ?? 0) > 0 ||
          (delta.updated_clusters?.length ?? 0) > 0 ||
          (delta.removed_clusters?.length ?? 0) > 0 ||
          (delta.added_subclusters?.length ?? 0) > 0 ||
          (delta.updated_subclusters?.length ?? 0) > 0 ||
          (delta.removed_subclusters?.length ?? 0) > 0;
        if (updated && (hasChanges || updated.hash !== previousHash)) {
          const notes = await getNotes();
          if (!isCurrent()) return;
          graphData = updated;
          allNotes = notes;
          graphDelta = delta.resync ? null : delta;
        }
        return;
      }
    }
    if (isCurrent()) await loadGraphData({ nocache: true });
  }

  async function loadGraphData({
    full = showFullGraph,
    nocache = false,
  }: { full?: boolean; nocache?: boolean } = {}) {
    const requestId = ++requestVersion;
    const scopeKey = graphView.scopeKey;
    const mode = graphView.mode;
    const isCurrent = () => requestId === requestVersion && scopeKey === graphView.scopeKey;
    loading = true;
    error = "";
    try {
      const result = await loadGraph({
        full,
        includeKnowledgeCore: true,
        fallbackToNotes: false,
        ensureNotesInGraph: false,
        viewMode: mode,
        nocache,
      });

      if (isCurrent()) {
        knowledgeCore = result.knowledgeCore;
        graphData = result.graph;
        graphDelta = null;
        allNotes = result.notes;
        // The dedicated graph page uses the same delta service as home. Seed a
        // shallow copy: PreloadService mutates its cache in place, while the
        // canvas must receive a changed object identity for Svelte reactivity.
        if (full && mode === "personal" && isAuthenticated()) {
          seedGraph({
            ...result.graph,
            nodes: [...result.graph.nodes],
            links: [...result.graph.links],
            clusters: result.graph.clusters ? [...result.graph.clusters] : undefined,
            subclusters: result.graph.subclusters ? [...result.graph.subclusters] : undefined,
          });
        }
      }

      if (import.meta.env.DEV && isCurrent()) {
        console.log(
          "[graph/+page] Graph loaded:",
          graphData.nodes.length,
          "nodes,",
          graphData.links.length,
          "links"
        );
        console.log("[graph/+page] Sample node:", graphData.nodes[0]);
        console.log("[graph/+page] Sample link:", graphData.links[0]);
      }
    } catch (e) {
      if (import.meta.env.DEV) {
        console.error("Failed to load graph:", e);
      }
      if (isCurrent()) {
        error = t("graph.loadDataError");
      }
    } finally {
      if (isCurrent()) {
        loading = false;
      }
    }
  }

  onMount(() => {
    if (!browser) return;
    // Make sure auth is initialized before loading graph data so the token is
    // available for graph-service requests.
    let disposed = false;
    (async () => {
      await initAuth();
      if (!disposed) {
        authReady = true;
        // Allow tests/URLs to force a fresh graph load (bypass graph-service cache)
        const url = new URL(window.location.href);
        await loadGraphData({ nocache: url.searchParams.has("nocache") });
      }
    })();

    // Same live-sync contract as the home page: SSE is the fast path, the
    // 30-second poll is the fallback. Public/anonymous scopes have no private
    // delta stream and therefore stay inert.
    if (graphView.mode === "personal" && isAuthenticated()) {
      deltaInterval = setInterval(() => {
        void refreshAfterMutation();
      }, 30000);
      handleFocus = () => {
        void refreshAfterMutation();
      };
      window.addEventListener("focus", handleFocus);
      graphEventsHandle = subscribeGraphEvents({
        onGraphChanged: () => {
          if (Date.now() - lastRefreshAt > 1000) void refreshAfterMutation();
        },
      });
      (window as unknown as Record<string, unknown>).__kgGraphPollingActive = true;
    } else {
      (window as unknown as Record<string, unknown>).__kgGraphPollingActive = false;
    }
    return () => {
      disposed = true;
      authReady = false;
      if (deltaInterval) clearInterval(deltaInterval);
      deltaInterval = undefined;
      if (handleFocus) window.removeEventListener("focus", handleFocus);
      handleFocus = undefined;
      graphEventsHandle?.stop();
      graphEventsHandle = null;
      (window as unknown as Record<string, unknown>).__kgGraphPollingActive = false;
      requestVersion += 1;
    };
  });

  // Watch for changes to showFullGraph and reload the graph data.
  // Skip the initial run because onMount already loads once.
  $effect(() => {
    const full = showFullGraph;
    const scopeKey = graphView.scopeKey;
    if (!authReady) return;

    if (!showFullGraphInitialized) {
      lastScopeKey = scopeKey;
      showFullGraphInitialized = true;
      return;
    }

    const scopeChanged = lastScopeKey !== null && lastScopeKey !== scopeKey;
    lastScopeKey = scopeKey;

    untrack(() => {
      graphData = { nodes: [], links: [] };
      graphDelta = null;
      allNotes = [];
      knowledgeCore = null;
      selectedNodeId = null;
      noteToEdit = null;
      showEditModal = false;
      noteToDelete = null;
      showConfirmDelete = false;
      createChildParent = null;
      showCreateModal = false;

      const url = new URL(window.location.href);
      void loadGraphData({ full, nocache: scopeChanged || url.searchParams.has("nocache") });
    });

    return () => {
      requestVersion += 1;
    };
  });

  function handleNodeSelect(nodeId: string | null, options: { openDetails?: boolean } = {}) {
    if (nodeId && options.openDetails) {
      cockpitStore.openPanel("right");
    }
    selectedNodeId = nodeId;
  }

  function handleDeleteRequest(nodeId: string) {
    noteToDelete = nodeId;
    showConfirmDelete = true;
  }

  async function handleConfirmDelete() {
    if (!noteToDelete) return;
    try {
      await deleteNote(noteToDelete);
      selectedNodeId = null;
      await loadGraphData({ nocache: true });
    } catch (e) {
      if (import.meta.env.DEV) {
        console.error("Failed to delete note:", e);
      }
    } finally {
      noteToDelete = null;
      showConfirmDelete = false;
    }
  }

  async function handleNoteRestore(nodeId: string) {
    try {
      await restoreNote(nodeId);
      await loadGraphData();
    } catch (e) {
      if (import.meta.env.DEV) {
        console.error("Failed to restore note:", e);
      }
    }
  }

  async function handleNoteCreate(data: {
    title: string;
    content: string;
    type: string;
    due_at?: string | null;
    remind_before_seconds?: number | null;
  }) {
    try {
      await createNote(data);
      await loadGraphData({ nocache: true });
    } catch (e) {
      if (import.meta.env.DEV) {
        console.error("Failed to create note:", e);
      }
    }
  }

  async function handleNoteCreatedSuccess(note: Note) {
    const scopeKey = graphView.scopeKey;
    showCreateModal = false;
    if (createChildParent) {
      try {
        await createLink({
          source_note_id: createChildParent.id,
          target_note_id: note.id,
          link_type: "parent",
          weight: 0.9,
        });
      } catch {
        if (browser) {
          alert(t("note.createChildLinkError"));
        }
      }
      if (scopeKey !== graphView.scopeKey) return;
      createChildParent = null;
    }
    if (scopeKey !== graphView.scopeKey) return;
    selectedNodeId = note.id;
    await loadGraphData({ full: showFullGraph, nocache: true });
  }

  function handleCreateChildNote(parent: { id: string; title: string; type?: string }) {
    createChildParent = parent;
    showCreateModal = true;
  }

  function handleNoteEdit(id: string) {
    noteToEdit = id;
    showEditModal = true;
  }

  async function handleLinkCreate(link: {
    source: string;
    target: string;
    link_type: string;
    weight: number;
  }) {
    try {
      await createLink({
        source_note_id: link.source,
        target_note_id: link.target,
        link_type: link.link_type,
        weight: link.weight,
      });
      await loadGraphData({ nocache: true });
    } catch (e) {
      if (import.meta.env.DEV) {
        console.error("Failed to create link:", e);
      }
    }
  }

  async function handleLinkEdit(link: {
    id?: string;
    source: string;
    target: string;
    link_type: string;
    weight: number;
  }) {
    if (!link.id) {
      if (import.meta.env.DEV) {
        console.error("Cannot edit link without id");
      }
      return;
    }
    try {
      await updateLink(link.id, {
        link_type: link.link_type,
        weight: link.weight,
      });
      await loadGraphData({ nocache: true });
    } catch (e) {
      if (import.meta.env.DEV) {
        console.error("Failed to update link:", e);
      }
    }
  }

  async function handleLinkDelete(link: {
    id?: string;
    source: string;
    target: string;
    link_type: string;
    source_type?: string;
    gamma_origin?: boolean;
  }) {
    if (!link.id) {
      if (import.meta.env.DEV) {
        console.error("Cannot delete link without id");
      }
      return;
    }
    // Rejecting a gamma proposal — or deleting a link the model once proposed
    // (gamma_origin survives promotion) — is a decision, not cleanup: the pair
    // is recorded as "not related" and will not be suggested again — explain it.
    if (needsLinkDeleteConfirm(link)) {
      linkToDelete = { id: link.id, confirmKey: linkDeleteConfirmKey(link) };
      showLinkDeleteConfirm = true;
      return;
    }
    try {
      await deleteLink(link.id);
      await loadGraphData({ nocache: true });
    } catch (e) {
      if (import.meta.env.DEV) {
        console.error("Failed to delete link:", e);
      }
    }
  }

  async function handleConfirmLinkDelete() {
    if (!linkToDelete) return;
    try {
      await deleteLink(linkToDelete.id);
      await loadGraphData({ nocache: true });
    } catch (e) {
      if (import.meta.env.DEV) {
        console.error("Failed to delete link:", e);
      }
    } finally {
      linkToDelete = null;
      showLinkDeleteConfirm = false;
    }
  }

  // Confirming a gamma link promotes it to a user link (POST /links answers
  // 200 on promotion) — the recommendation badge disappears.
  async function handleLinkConfirm(link: {
    id?: string;
    source: string;
    target: string;
    link_type: string;
    weight: number;
    source_type?: string;
  }) {
    try {
      await createLink({
        source_note_id: link.source,
        target_note_id: link.target,
        link_type: link.link_type,
        weight: link.weight,
      });
      await loadGraphData({ nocache: true });
    } catch (e) {
      if (import.meta.env.DEV) {
        console.error("Failed to confirm link:", e);
      }
    }
  }
</script>

<GraphPageShell
  view="graph"
  layoutProvider="d3"
  {searchQuery}
  {selectedType}
  typeFilters={graphTypeFilters}
  notes={graphData.nodes.map((n) => ({ id: n.id, title: n.title, type: n.type }))}
  nodeCount={filteredGraphData.nodes.length}
  linkCount={filteredGraphData.links.length}
  links={filteredGraphData.links}
  selectedNodeId={selectedNodeId ?? null}
  {canvasController}
  onSearch={(query) => (searchQuery = query)}
  onFilter={(type) => (selectedType = type)}
  onToggleView={(view) => {
    // UX-4.2: the home page reads its view mode from the shared store — set it
    // before navigating or the list intent is lost in a graph-mode reload.
    if (view === "list") {
      graphStore.currentView = "list";
      goto("/");
    } else if (view === "3d") goto("/graph/3d");
  }}
  onNoteCreate={() => (showCreateModal = true)}
  onSmartCreate={() => (showSmartCreateModal = true)}
  {smartCreatePending}
  {smartCreateUnread}
  onNoteDelete={handleDeleteRequest}
  onNoteEdit={handleNoteEdit}
  onNodeSelect={handleNodeSelect}
  onCreateChildNote={handleCreateChildNote}
  {showFullGraph}
  onToggleFullGraph={(value) => (showFullGraph = value)}
  onImport={() => goto("/import")}
  onSignIn={() => goto("/auth/login")}
  onRegister={() => goto("/auth/register")}
>
  <div class="graph-cockpit-content">
    {#if graphData.nodes.length > 0}
      <div class="graph-view-wrapper">
        <GraphCanvas
          nodes={filteredGraphData.nodes}
          links={filteredGraphData.links}
          clusters={filteredGraphData.clusters}
          subclusters={filteredGraphData.subclusters}
          delta={graphDelta ?? undefined}
          readonly={graphView.mode === "community"}
          onNodeClick={(node: { id: string }) => handleNodeSelect(node.id)}
          onViewDetails={(node: { id: string }) => handleNodeSelect(node.id, { openDetails: true })}
          onBackgroundClick={() => handleNodeSelect(null)}
          onNoteDelete={handleDeleteRequest}
          onNoteRestore={handleNoteRestore}
          onNoteCreate={handleNoteCreate}
          onCreateChildNote={handleCreateChildNote}
          onLinkCreate={handleLinkCreate}
          onLinkEdit={handleLinkEdit}
          onLinkDelete={handleLinkDelete}
          onLinkConfirm={handleLinkConfirm}
          helpContent={knowledgeCore?.content}
          showLinkTypeLegend={true}
          onClusterRenamed={() => void refreshAfterMutation()}
          bind:controller={canvasController}
        />
      </div>
      <!-- UX-1: a refresh after a mutation must not blank the canvas — a
           corner chip, never a covering layer (same contract as the home
           page's loading-chip). -->
      {#if loading}
        <div class="refresh-chip" data-testid="refresh-chip" aria-live="polite">
          <span class="spinner"></span>
          {t("graph.loading")}
        </div>
      {/if}
      {#if error}
        <div class="refresh-chip refresh-chip-error" role="alert" data-testid="refresh-error">
          {error}
          <button
            type="button"
            class="refresh-chip-close"
            aria-label={t("close")}
            onclick={() => (error = "")}
          >
            ×
          </button>
        </div>
      {/if}
    {:else if loading}
      <div class="loading-overlay" data-testid="loading-overlay">
        <div class="spinner"></div>
        <p>{t("graph.loading")}</p>
      </div>
    {:else if error}
      <div class="error">
        <p>{error}</p>
        <button onclick={() => goto("/")}>{t("graph.goHome")}</button>
      </div>
    {:else}
      <!-- UX-4.3: the empty state must say what happened and what to do —
           the create CTA is offered only when the user can actually create
           (a private note does not fill the empty community graph). -->
      <div class="empty" data-testid="graph-empty-state">
        <StateIllustration type="no-links" />
        <h2>{t("page.emptyGraphTitle")}</h2>
        <p>{t("page.emptyGraphNoNotes")}</p>
        {#if canCreateNote}
          <button
            type="button"
            class="new-note-button"
            data-testid="graph-empty-create"
            onclick={() => (showCreateModal = true)}
          >
            {t("page.createFirstNote")}
          </button>
        {/if}
      </div>
    {/if}
  </div>
</GraphPageShell>

{#if noteToEdit}
  <EditNoteModal
    bind:open={showEditModal}
    noteId={noteToEdit}
    onSuccess={() => {
      showEditModal = false;
      noteToEdit = null;
      loadGraphData({ nocache: true });
    }}
  />
{/if}

{#if showCreateModal}
  <CreateNoteModal
    bind:open={showCreateModal}
    onSuccess={handleNoteCreatedSuccess}
    onClose={() => (createChildParent = null)}
    parentNote={createChildParent ?? undefined}
    defaultType={createChildParent
      ? CelestialBody.getChildSuggestion(createChildParent.type)
      : undefined}
  />
{/if}

<SmartCreateModal
  bind:open={showSmartCreateModal}
  bind:pending={smartCreatePending}
  bind:unread={smartCreateUnread}
/>

{#if showConfirmDelete}
  <ConfirmModal
    bind:open={showConfirmDelete}
    title={t("confirmModal.title")}
    message={t("note.deleteConfirm")}
    danger={true}
    onConfirm={handleConfirmDelete}
    onCancel={() => {
      noteToDelete = null;
      showConfirmDelete = false;
    }}
  />
{/if}

{#if showLinkDeleteConfirm}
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
{/if}

<style>
  .graph-cockpit-content {
    display: flex;
    flex-direction: column;
    width: 100%;
    height: 100%;
    background: transparent;
    color: var(--color-text-dark);
    overflow: hidden;
  }

  .graph-view-wrapper {
    position: relative;
    flex: 1 1 auto;
    min-height: 0;
    width: 100%;
  }

  .refresh-chip {
    position: absolute;
    top: 16px;
    left: 50%;
    transform: translateX(-50%);
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 16px;
    background: rgba(10, 15, 30, 0.9);
    border: 1px solid rgba(45, 212, 191, 0.3);
    border-radius: 20px;
    color: #e0e0e0;
    font-size: 13px;
    z-index: 900;
  }

  .refresh-chip .spinner {
    width: 14px;
    height: 14px;
    border-width: 2px;
  }

  .refresh-chip-error {
    border-color: rgba(239, 68, 68, 0.5);
    color: #ef4444;
  }

  .refresh-chip-close {
    background: transparent;
    border: none;
    color: inherit;
    font-size: 14px;
    cursor: pointer;
    padding: 0 2px;
    line-height: 1;
  }

  .loading-overlay {
    position: absolute;
    inset: 0;
    background: rgba(0, 0, 0, 0.8);
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 16px;
    z-index: 1000;
    color: white;
  }

  .spinner {
    width: 40px;
    height: 40px;
    border: 3px solid rgba(255, 255, 255, 0.2);
    border-top-color: #3b82f6;
    border-radius: 50%;
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }

  .error {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 16px;
    color: #ef4444;
  }

  .error button {
    padding: 8px 16px;
    background: #3b82f6;
    color: white;
    border: none;
    border-radius: 6px;
    cursor: pointer;
  }

  .empty {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    color: #94a3b8;
    text-align: center;
    padding: 0 24px;
  }

  .empty h2 {
    margin: 0;
    font-size: 20px;
    font-weight: 600;
    color: #e2e8f0;
  }

  .empty p {
    margin: 0;
  }

  .empty .new-note-button {
    margin-top: 8px;
    padding: 12px 24px;
    background: linear-gradient(135deg, #3b82f6 0%, #2563eb 100%);
    color: white;
    border: none;
    border-radius: 8px;
    font-size: 16px;
    font-weight: 500;
    cursor: pointer;
    transition: all 0.2s;
  }

  .empty .new-note-button:hover {
    transform: translateY(-2px);
    box-shadow: 0 8px 20px rgba(59, 130, 246, 0.4);
  }
</style>

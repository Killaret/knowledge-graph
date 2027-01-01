import { onMount, untrack, type Component } from "svelte";
import { goto } from "$app/navigation";
import { browser } from "$app/env";
import {
  getNotes,
  createNote,
  deleteNote,
  deleteNotesBatch,
  restoreNote,
  type Note,
} from "$shared/api/notes";
import { createLink } from "$shared/api/links";
import { type GraphData } from "$shared/api/graph";
import { getGraphWithPreload } from "$features/preload/hooks/usePreloadedData";
import {
  hasPreloadedData,
  updateGraphWithDelta,
  getPreloadedGraph,
} from "$shared/services/PreloadService";
import { loadGraph } from "$shared/services/graphLoader";
import { subscribeGraphEvents } from "$shared/services/graphEvents";
import { isAuthenticated, initAuth } from "$shared/stores/auth.svelte";
import { graphStore } from "$shared/stores/graph.svelte";
import { graphView } from "$shared/stores/graph-view.svelte";
import { createLayoutProvider, toRuntimeConfig } from "$features/graph-3d";
import type { ErrorResponse } from "$shared/types/errors";
import { CelestialBody, FilterState } from "$entities";
import { formatMessage, getCurrentLocale, type MessageParams } from "$shared/utils/i18n";
import type { GraphNode, GraphLink, GraphDeltaData } from "$shared/api/graph";

interface Graph3DViewerProps {
  nodes: GraphNode[];
  links: GraphLink[];
  centerNodeId?: string | null;
  selectedNodeId?: string | null;
  onNodeClick?: (node: { id: string; title: string; type?: string }) => void;
  onNodeDoubleClick?: (node: { id: string; title: string; type?: string }) => void;
}

const locale = getCurrentLocale();
const t = (key: string, params?: MessageParams) => formatMessage(key, locale, params);

export function createHomePageState() {
  function toErrorResponse(e: unknown): ErrorResponse {
    if (e && typeof e === "object") {
      const err = e as { response?: { data?: ErrorResponse } };
      if (err.response?.data) {
        return err.response.data;
      }
    }
    const message = t("notes.loadError");
    return { code: "LOAD_ERROR", message, userMessage: message };
  }

  // State module
  let allNotes = $state<Note[]>([]);
  let filteredNotes = $state<Note[]>([]);
  let loading = $state(true);
  let apiError = $state<ErrorResponse | null>(null);
  let showCreateModal = $state(false);
  let showSmartCreateModal = $state(false);
  let smartCreatePending = $state(false);
  let smartCreateUnread = $state(false);
  let createChildParent = $state<{ id: string; title: string; type?: string } | null>(null);
  let showEditModal = $state(false);
  let noteToEdit = $state<string | null>(null);
  let showConfirmDelete = $state(false);
  let noteToDelete = $state<string | null>(null);
  let Graph3DViewer = $state<Component<Graph3DViewerProps> | null>(null);

  $effect(() => {
    if (graphStore.currentView === "3d" && !Graph3DViewer) {
      import("$widgets/graph-3d-viewer/Graph3DViewer.svelte")
        .then((mod) => {
          Graph3DViewer = mod.default;
        })
        .catch((e) => {
          if (import.meta.env.DEV) {
            console.error("[HomePage] Failed to load Graph3DViewer:", e);
          }
        });
    }
  });

  // Graph state - always show full graph on main page
  let graphData = $state<GraphData>({ nodes: [], links: [] });
  // SYNC-1 stage B: the last delta fetched by refreshAfterMutation, handed to
  // GraphCanvas so it lands in place on the live simulation instead of
  // rebuilding the layout. Null on resync/full reloads.
  let graphDelta = $state<GraphDeltaData | null>(null);
  // Timestamp of the last delta refresh — the SSE echo of our own write
  // arrives within ~400 ms and must not trigger a second identical request.
  let lastRefreshAt = 0;
  let layoutProvider = $state<"d3" | "graph-service">(toRuntimeConfig().layoutProvider);
  let searchQuery = $state("");

  // Filter and sort state
  let selectedType = $state<string>("all");
  let sortBy = $state<"created" | "updated" | "type">("created");
  let filterState = $state(
    new FilterState({
      selectedType: "all",
      sortBy: "created",
      searchQuery: "",
      currentView: "graph",
    })
  );

  $effect(() => {
    filterState = new FilterState({
      selectedType,
      sortBy,
      searchQuery,
      currentView: graphStore.currentView,
    });
  });

  $effect(() => {
    filteredNotes = filterState.applyFiltersAndSort(allNotes, getNoteType);
  });

  const selectedNoteIds = $state<Set<string>>(new Set());
  let selectionMode = $state(false);
  let lastDeletedNote = $state<Note | null>(null);
  let showUndoToast = $state(false);
  let undoToastStage = $state<"done" | "restore">("done");
  let showBulkActionsMenu = $state(false);
  let showAuthPanel = $state(false);
  let authReady = $state(false);
  let requestVersion = 0;
  let deltaInterval: ReturnType<typeof setInterval> | undefined;
  let handleFocus: (() => void) | undefined;
  let graphEventsHandle: { stop(): void } | null = null;
  let authPanelTab = $state<"login" | "register">("login");
  let lastScopeKey: string | null = null;

  function openAuthPanel(tab: "login" | "register") {
    authPanelTab = tab;
    showAuthPanel = true;
  }

  function closeAuthPanel() {
    showAuthPanel = false;
  }

  function handleAuthSuccess() {
    showAuthPanel = false;
    void loadData({ silent: true });
  }

  function filterLabel(body: CelestialBody): string {
    const key = `filter.type.${body.type}`;
    const localized = t(key);
    return localized === key ? body.label : localized;
  }

  const typeFilters = [
    {
      id: "inbox",
      label: t("filter.inbox"),
      emoji: "📥",
      description: t("filter.inbox.description"),
    },
    {
      id: "all",
      label: t("filter.all"),
      emoji: "🌌",
      description: t("filter.all.description"),
    },
    ...CelestialBody.UI_TYPES.map((body) => {
      return {
        id: body.type,
        label: filterLabel(body),
        emoji: body.emoji,
        description: body.description,
        example: body.example,
      };
    }),
  ];

  const sortOptions = [
    { id: "created", label: t("sort.created") },
    { id: "updated", label: t("sort.updated") },
    { id: "type", label: t("sort.type") },
  ];

  onMount(() => {
    if (!browser) return;

    let disposed = false;

    (async () => {
      await initAuth();
      if (!disposed) {
        authReady = true;
      }
    })();

    return () => {
      disposed = true;
      authReady = false;
    };
  });

  $effect(() => {
    const scopeKey = graphView.scopeKey;
    if (!authReady) return;

    const scopeChanged = lastScopeKey !== null && lastScopeKey !== scopeKey;
    lastScopeKey = scopeKey;

    untrack(() => {
      graphData = { nodes: [], links: [] };
      allNotes = [];
      selectedNoteIds.clear();
      graphStore.selectedNodeId = null;
      noteToDelete = null;
      showConfirmDelete = false;
      createChildParent = null;
      showBulkActionsMenu = false;
      selectionMode = false;
      apiError = null;
      noteToEdit = null;
      showEditModal = false;
      showCreateModal = false;
      lastDeletedNote = null;
      showUndoToast = false;

      const url = new URL(window.location.href);
      void loadData({ nocache: scopeChanged || url.searchParams.has("nocache") });
    });

    // Periodically sync the graph via delta updates from graph-service.
    // Public/anonymous users have no writeable graph to sync and the
    // /v1/graph/delta endpoint requires authentication, so polling it would
    // fire 401 -> auth/refresh 400 cycles and trigger unnecessary re-renders.
    if (graphView.mode === "personal" && isAuthenticated()) {
      deltaInterval = setInterval(() => {
        void refreshAfterMutation();
      }, 30000);

      handleFocus = () => {
        void refreshAfterMutation();
      };
      window.addEventListener("focus", handleFocus);

      // SYNC-1 stage C: live delivery via SSE — the server pushes a bare
      // "graph changed" signal and we fetch the delta; the 30 s poll above
      // remains the fallback while the stream is down.
      graphEventsHandle = subscribeGraphEvents({
        onGraphChanged: () => {
          // Own mutations refresh directly — the SSE echo of that same write
          // would only repeat the request a few hundred ms later.
          if (Date.now() - lastRefreshAt > 1000) {
            void refreshAfterMutation();
          }
        },
      });

      // Expose flag for E2E tests to assert background sync is gated by auth.
      (window as unknown as Record<string, unknown>).__kgGraphPollingActive = true;
    } else {
      (window as unknown as Record<string, unknown>).__kgGraphPollingActive = false;
    }

    return () => {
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

  /**
   * Single source of truth load: graph-service full graph + notes.
   * For unauthenticated users the note list is derived from the public graph.
   */
  async function loadData({
    silent = false,
    nocache = false,
  }: { silent?: boolean; nocache?: boolean } = {}) {
    const requestId = ++requestVersion;
    const scopeKey = graphView.scopeKey;
    const mode = graphView.mode;
    const isCurrent = () => requestId === requestVersion && scopeKey === graphView.scopeKey;

    try {
      apiError = null;
      if (!silent) {
        loading = true;
      }

      const { graph, notes } = await loadGraph({
        full: true,
        includeKnowledgeCore: false,
        fallbackToNotes: true,
        ensureNotesInGraph: true,
        viewMode: mode,
        nocache,
        fullGraphLoader: (bypass) => getGraphWithPreload(1000, bypass ?? nocache, mode),
        // UI-LOAD-1: the notes list becomes usable before the graph arrives.
        onNotesReady: (ready) => {
          if (!isCurrent()) return;
          allNotes = ready;
          applyFiltersAndSort();
        },
      });

      if (!isCurrent()) return;

      allNotes = notes;

      // Public graph is the single source of notes for anonymous users.
      if (mode === "community" && allNotes.length === 0 && graph.nodes.length > 0) {
        allNotes = graph.nodes.map((n) => ({
          id: n.id,
          title: n.title,
          content: "",
          metadata: {},
          type: n.type || "unknown",
          created_at: (n as GraphNode & { createdAt?: string }).createdAt ?? "",
          updated_at: "",
        }));
      }

      applyFiltersAndSort();

      if (graph.nodes.length > 0) {
        if (import.meta.env.DEV) {
          const apiTypes = [...new Set(graph.nodes.map((n) => n.type))];
          console.log(
            "[+page] Full graph loaded:",
            graph.nodes.length,
            "nodes,",
            graph.links.length,
            "links"
          );
          console.log("[+page] API node types:", apiTypes);
        }

        graphData = graph;
      } else if (!silent && allNotes.length === 0) {
        // Minimal fallback for empty/invalid graph-service result. When
        // refreshing silently in the background, keep showing the last known
        // graph instead of blanking it out on a transient empty response.
        graphData = { nodes: [], links: [] };
      } else if (silent && graphData.nodes.length > 0) {
        // Keep the existing graph on silent refreshes rather than blanking it.
      } else {
        graphData = graph;
      }
    } catch (e: unknown) {
      // Background refreshes shouldn't surface a full-page error and wipe
      // out an already-rendered graph; just log and keep the current state.
      if (!silent && isCurrent()) {
        apiError = toErrorResponse(e);
      }
      if (import.meta.env.DEV) {
        console.error(e);
      }
    } finally {
      if (!silent && isCurrent()) {
        loading = false;
      }
    }
  }

  /**
   * After mutations try to apply a graph delta first; if no hash/preloaded data
   * or delta fails, fall back to a full reload. This always runs silently so
   * the graph doesn't flash a loading overlay on periodic background syncs.
   *
   * Anonymous users have no private graph to sync; /v1/graph/delta requires
   * auth and would return 401, so we skip background sync entirely for them.
   */
  async function refreshAfterMutation() {
    if (!isAuthenticated() || loading) return;
    lastRefreshAt = Date.now();
    const requestId = ++requestVersion;
    const scopeKey = graphView.scopeKey;
    const isCurrent = () => requestId === requestVersion && scopeKey === graphView.scopeKey;
    if (graphView.mode === "community") {
      await loadData({ silent: true, nocache: true });
      return;
    }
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
          (delta.removed_links?.length ?? 0) > 0;
        if (updated && (hasChanges || updated.hash !== previousHash)) {
          // The list view derives from allNotes, not graphData, so we must
          // refresh the notes list after a delta update.
          const notes = await getNotes();
          if (!isCurrent()) return;
          graphData = updated;
          allNotes = notes;
          applyFiltersAndSort();
          // SYNC-1 stage B: a resync delta already replaced the cached graph
          // wholesale — the canvas rebuilds from the new props. A regular
          // delta is handed to the canvas so it lands in place.
          graphDelta = delta.resync ? null : delta;
        }
        return;
      }
    }
    if (isCurrent()) await loadData({ silent: true, nocache: true });
  }

  // Helper to get note type - unified with renderer.ts logic via CelestialBody
  function getNoteType(note: Note): string {
    return CelestialBody.fromString(note.type).type;
  }

  // Reactive filtered graph data based on filter state
  const filteredGraphData = $derived(filterState.filterGraphData(graphData, allNotes, getNoteType));

  function applyFiltersAndSort() {
    filteredNotes = filterState.applyFiltersAndSort(allNotes, getNoteType);
  }

  function handleSearch() {
    // Keep list and graph search consistent with client-side substring filtering.
    applyFiltersAndSort();
  }

  function handleSearchQuery(query: string) {
    filterState = filterState.with({ searchQuery: query });
    searchQuery = query;
    handleSearch();
  }

  function handleFilter(type: string) {
    filterState = filterState.with({ selectedType: type });
    selectedType = type;
    applyFiltersAndSort();
  }

  function handleSortChange(next: "created" | "updated" | "type") {
    sortBy = next;
    applyFiltersAndSort();
  }

  function handleDeleteRequest(id: string) {
    noteToDelete = id;
    showConfirmDelete = true;
  }

  async function handleDeleteConfirm() {
    if (!noteToDelete) return;

    try {
      await deleteNote(noteToDelete);
      graphStore.selectedNodeId = null;
      // Remove deleted note from local arrays immediately
      allNotes = allNotes.filter((n) => n.id !== noteToDelete);
      filteredNotes = filteredNotes.filter((n) => n.id !== noteToDelete);
      // Then reload from server to ensure sync
      await refreshAfterMutation();
    } catch {
      if (browser) {
        alert(t("page.deleteError"));
      }
    } finally {
      noteToDelete = null;
      showConfirmDelete = false;
    }
  }

  function toggleSelectionMode() {
    selectionMode = !selectionMode;
    if (!selectionMode) {
      selectedNoteIds.clear();
    }
  }

  function toggleSelectAll() {
    if (selectedNoteIds.size === filteredNotes.length) {
      selectedNoteIds.clear();
    } else {
      filteredNotes.forEach((n) => selectedNoteIds.add(n.id));
    }
  }

  function handleNoteSelect(note: Note, selected: boolean) {
    if (selected) {
      selectedNoteIds.add(note.id);
    } else {
      selectedNoteIds.delete(note.id);
    }
  }

  async function handleBatchDelete() {
    if (selectedNoteIds.size === 0) return;

    // Confirmation dialog
    if (browser) {
      const confirmed = confirm(
        `Delete ${selectedNoteIds.size} selected note${selectedNoteIds.size > 1 ? "s" : ""}? This action cannot be undone.`
      );
      if (!confirmed) return;
    }

    try {
      await deleteNotesBatch(Array.from(selectedNoteIds));
      // Remove deleted notes from local arrays
      allNotes = allNotes.filter((n) => !selectedNoteIds.has(n.id));
      filteredNotes = filteredNotes.filter((n) => !selectedNoteIds.has(n.id));
      selectedNoteIds.clear();
      selectionMode = false;
      showBulkActionsMenu = false;
      // Reload to ensure sync
      await refreshAfterMutation();
    } catch {
      if (browser) {
        alert(t("page.batchDeleteError"));
      }
    }
  }

  async function handleNoteEdit(note: Note) {
    noteToEdit = note.id;
    showEditModal = true;
  }

  async function handleNoteDelete(note: Note) {
    lastDeletedNote = note;
    await deleteNote(note.id);
    allNotes = allNotes.filter((n) => n.id !== note.id);
    filteredNotes = filteredNotes.filter((n) => n.id !== note.id);
    await refreshAfterMutation();
    showUndoToast = true;
    undoToastStage = "done";
    setTimeout(() => {
      undoToastStage = "restore";
    }, 1500);
    setTimeout(() => {
      showUndoToast = false;
      lastDeletedNote = null;
    }, 6500);
  }

  async function handleUndoRestore() {
    if (!lastDeletedNote) return;
    try {
      await restoreNote(lastDeletedNote.id);
      showUndoToast = false;
      lastDeletedNote = null;
      await refreshAfterMutation();
    } catch {
      if (browser) {
        alert(t("page.restoreError"));
      }
    }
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
      await refreshAfterMutation();
    } catch {
      if (browser) {
        alert(t("linkCreator.createFailed"));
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
      await createNote({
        title: data.title,
        content: data.content,
        type: data.type,
        due_at: data.due_at,
        remind_before_seconds: data.remind_before_seconds,
      });
      await refreshAfterMutation();
    } catch {
      if (browser) {
        alert(t("note.createError"));
      }
    }
  }

  async function handleNoteCreated(note: Note) {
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
    graphStore.selectedNodeId = note.id;
    await refreshAfterMutation();
  }

  function handleCreateChildNote(parent: { id: string; title: string; type?: string }) {
    createChildParent = parent;
    showCreateModal = true;
  }

  function resetCreateChildParent() {
    createChildParent = null;
  }

  function handleToggleView(view: "graph" | "list" | "3d") {
    graphStore.currentView = view;
  }

  async function handleToggleLayoutProvider(provider: "d3" | "graph-service") {
    if (provider === layoutProvider || loading) return;
    const requestId = ++requestVersion;
    const scopeKey = graphView.scopeKey;
    const mode = graphView.mode;
    const isCurrent = () => requestId === requestVersion && scopeKey === graphView.scopeKey;
    layoutProvider = provider;
    try {
      const runtime = { ...toRuntimeConfig(), layoutProvider: provider };
      const graph = await createLayoutProvider(runtime).load({ limit: 100, viewMode: mode });
      if (isCurrent()) {
        graphData = graph;
      }
    } catch (e) {
      if (isCurrent()) {
        apiError = toErrorResponse(e);
      }
      if (import.meta.env.DEV) {
        console.error("Failed to load 3D graph with layout provider:", provider, e);
      }
    }
  }

  function handleImport() {
    void goto("/import");
  }

  function clearApiError() {
    apiError = null;
  }

  function cancelDelete() {
    showConfirmDelete = false;
    noteToDelete = null;
  }

  function handleEditSuccess() {
    showEditModal = false;
    noteToEdit = null;
  }

  return {
    get allNotes() {
      return allNotes;
    },
    get filteredNotes() {
      return filteredNotes;
    },
    get loading() {
      return loading;
    },
    set loading(value) {
      loading = value;
    },
    get apiError(): ErrorResponse | null {
      return apiError;
    },
    get showCreateModal() {
      return showCreateModal;
    },
    set showCreateModal(value) {
      showCreateModal = value;
    },
    get showSmartCreateModal() {
      return showSmartCreateModal;
    },
    set showSmartCreateModal(value) {
      showSmartCreateModal = value;
    },
    get smartCreatePending() {
      return smartCreatePending;
    },
    set smartCreatePending(value) {
      smartCreatePending = value;
    },
    get smartCreateUnread() {
      return smartCreateUnread;
    },
    set smartCreateUnread(value) {
      smartCreateUnread = value;
    },
    get createChildParent() {
      return createChildParent;
    },
    set createChildParent(value) {
      createChildParent = value;
    },
    get showEditModal() {
      return showEditModal;
    },
    set showEditModal(value) {
      showEditModal = value;
    },
    get noteToEdit() {
      return noteToEdit;
    },
    set noteToEdit(value) {
      noteToEdit = value;
    },
    get showConfirmDelete() {
      return showConfirmDelete;
    },
    set showConfirmDelete(value) {
      showConfirmDelete = value;
    },
    get noteToDelete() {
      return noteToDelete;
    },
    set noteToDelete(value) {
      noteToDelete = value;
    },
    get Graph3DViewer() {
      return Graph3DViewer;
    },
    get graphData() {
      return graphData;
    },
    get graphDelta() {
      return graphDelta;
    },
    get layoutProvider() {
      return layoutProvider;
    },
    get searchQuery() {
      return searchQuery;
    },
    set searchQuery(value) {
      searchQuery = value;
    },
    get selectedType() {
      return selectedType;
    },
    set selectedType(value) {
      selectedType = value;
    },
    get sortBy() {
      return sortBy;
    },
    set sortBy(value) {
      sortBy = value;
    },
    get filterState() {
      return filterState;
    },
    get selectedNoteIds() {
      return selectedNoteIds;
    },
    get selectionMode() {
      return selectionMode;
    },
    set selectionMode(value) {
      selectionMode = value;
    },
    get lastDeletedNote() {
      return lastDeletedNote;
    },
    set lastDeletedNote(value) {
      lastDeletedNote = value;
    },
    get showUndoToast() {
      return showUndoToast;
    },
    set showUndoToast(value) {
      showUndoToast = value;
    },
    get undoToastStage() {
      return undoToastStage;
    },
    set undoToastStage(value) {
      undoToastStage = value;
    },
    get showBulkActionsMenu() {
      return showBulkActionsMenu;
    },
    set showBulkActionsMenu(value) {
      showBulkActionsMenu = value;
    },
    get showAuthPanel() {
      return showAuthPanel;
    },
    set showAuthPanel(value) {
      showAuthPanel = value;
    },
    get authPanelTab() {
      return authPanelTab;
    },
    set authPanelTab(value) {
      authPanelTab = value;
    },
    get filteredGraphData() {
      return filteredGraphData;
    },
    get typeFilters() {
      return typeFilters;
    },
    get sortOptions() {
      return sortOptions;
    },
    get createChildDefaultType() {
      return createChildParent
        ? CelestialBody.getChildSuggestion(createChildParent.type)
        : undefined;
    },

    t,

    openAuthPanel,
    closeAuthPanel,
    handleAuthSuccess,
    loadData,
    applyFiltersAndSort,
    handleSearch,
    handleSearchQuery,
    handleFilter,
    handleSortChange,
    handleDeleteRequest,
    handleDeleteConfirm,
    toggleSelectionMode,
    toggleSelectAll,
    handleNoteSelect,
    handleBatchDelete,
    handleNoteEdit,
    handleNoteDelete,
    handleUndoRestore,
    handleNoteCreate,
    handleLinkCreate,
    handleNoteCreated,
    handleCreateChildNote,
    resetCreateChildParent,
    handleToggleView,
    handleToggleLayoutProvider,
    handleImport,
    refreshAfterMutation,
    clearApiError,
    cancelDelete,
    handleEditSuccess,
  };
}

export type HomePageState = ReturnType<typeof createHomePageState>;

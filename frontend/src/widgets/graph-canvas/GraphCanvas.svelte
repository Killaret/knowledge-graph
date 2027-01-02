<script lang="ts">
  import { onMount } from "svelte";
  import { browser } from "$app/env";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import {
    announceExclusiveOverlay,
    EXCLUSIVE_OVERLAY_EVENT,
    shouldCloseExclusiveOverlay,
  } from "$shared/utils/exclusive-overlay";
  import { graphConfig2D, graphDependencyHighlightDepth } from "$shared/config";
  import type { GraphDeltaData } from "$shared/api/graph";
  import {
    GraphCanvasOverlay,
    GraphCanvasModals,
    LinkTypeLegend,
    ClusterLegend,
  } from "$features/graph-ui";
  import GraphNodeContextMenu from "$components/molecules/GraphNodeContextMenu.svelte";
  import LinkTargetPicker from "$components/molecules/LinkTargetPicker.svelte";
  import { graphStore } from "$shared/stores/graph.svelte";
  import HelpHotkeysModal from "$components/organisms/HelpHotkeysModal.svelte";
  import { ParticleSystem } from "$entities/graph-canvas/lib/particle-system";
  import {
    resizeCanvas,
    setupResizeObserver,
    scheduleDelayedResize,
    startSimulation,
    stopSimulation,
    clearSimulation,
    getSimulationNodes,
    type SimulationState,
    type SimulationNode,
    draw,
    resetView,
    startAnimationLoop,
    clearAnimationState,
    updateNodeAngles,
    type TransformState,
    type DragState,
    type BlackHoleState,
    createBlackHole,
    createZoneFadeStepper,
    updateBlackHolePosition,
    updateBlackHolePulse,
    updateBlackHoleZoom,
    isPointOverBlackHole,
    DEFAULT_LEGEND_WIDTH,
    DEFAULT_LEGEND_MARGIN,
    type GhostNodeState,
    updateGhostNodePosition,
    updateGhostNodePulse,
    updateGhostNodeZoom,
    type GravitySystem,
    drawFog,
    getHoveredNeighborIds,
    applyDelta as applyDeltaToSimulation,
    deltaLinkKey,
  } from "$entities/graph-canvas/lib";
  import { addNodesToSimulation } from "$entities/graph-canvas/lib/incremental";
  import { getLinkEndpointId } from "$entities/graph-canvas/lib/types";
  import { parallelTooltipInfoForLink } from "$entities/graph-canvas/lib/parallel-links";
  import { computeDependencyChain } from "$entities/graph-canvas/lib/dependency-chain";
  import { computeLabeledNodeIds } from "$entities/graph-canvas/lib/labels";
  import {
    isLightStyle,
    lightFocusTarget,
    setGraphStyle,
    lightAmbient,
    lightFrame,
    setLightAmbient,
    setLightFocusMix,
    setLightRecommendations,
    setLightSelection,
    setLightThreadFade,
    setLightClusterModel,
    setLightSimulationStable,
    setLightZoomZ,
    setLightClusterFilter,
    setLightClusterLayerVisible,
  } from "$entities/graph-canvas/lib/light/style";
  import {
    buildClusterViewModel,
    clusterModelEmpty,
  } from "$entities/graph-canvas/lib/light/clusters";
  import {
    createMorph,
    liftFog,
    morphFinished,
    morphFogLift,
    morphNoteOpacity,
    morphNodes,
    morphThreadFade,
    morphTowardList,
    type GraphListMorph,
    type ListMorphRequest,
  } from "$entities/graph-canvas/lib/light/morph";
  import { getSuggestions } from "$shared/api/notes";
  import { graphAmbientMaxNodes, graphRecommendationsOnHover } from "$shared/config";
  import { createCameraFlight, type Camera } from "$entities/graph-canvas/lib/camera";
  import { createGhostNode } from "$entities/graph-canvas/lib/ghost-node";
  import { createGravitySystem } from "$entities/graph-canvas/lib/gravity-system";

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  // FSD imports
  import {
    createDragDropState,
    type DragDropState,
  } from "$features/graph-interaction/drag-and-drop";

  import {
    createHotkeysState,
    resetInactivityTimer,
    showRandomTip,
    updateSearch,
    type HotkeysState,
  } from "$features/graph-interaction/hotkeys";
  import { createZoomPanState, type ZoomPanState } from "$features/graph-interaction/zoom-pan";
  import { graphView } from "$shared/stores/graph-view.svelte";
  import {
    attachEvents,
    type GraphCanvasEventContext,
  } from "$features/graph-interaction/event-bridge";
  import {
    createGraphCanvasState,
    isTechnicalNode,
    pinTechnicalNodes,
  } from "$features/graph-canvas/canvas-state.svelte";
  import { createFogState } from "$features/graph-canvas/fog-state.svelte";
  import { createFogWarningState, updateFogWarning } from "$features/graph-canvas/fog-warning";
  import {
    createNoteFormState,
    createNote,
    closeNoteForm,
    type NoteFormState,
  } from "$features/graph-forms/note-form";
  import {
    createLinkFormState,
    createLink,
    openLinkForm,
    closeLinkForm,
    type LinkFormState,
  } from "$features/graph-forms/link-form";

  /* eslint-disable prefer-const -- Svelte 5 props are destructured from a reactive $props() proxy; they are conventionally declared with `let` even when not reassigned locally, especially for bindable props. */
  let {
    nodes,
    links,
    clusters,
    subclusters,
    onNodeClick,
    onViewDetails,
    onBackgroundClick,
    onLinkEdit,
    onLinkDelete,
    onLinkConfirm,
    onNoteCreate,
    onLinkCreate,
    onNoteDelete,
    onNoteRestore,
    onCreateChildNote,
    helpContent,
    delta,
    disableVariation = false,
    readonly = false,
    showLinkTypeLegend = true,
    progressiveReveal = false,
    underList = false,
    className = "",
    onClusterRenamed,
    controller = $bindable<
      | {
          focusMode: boolean;
          resetView: () => void;
          openSearch: () => void;
          toggleFocus: () => void;
          fogEnabled: boolean;
          toggleFog: () => void;
        }
      | undefined
    >(),

    /** Click on empty graph space (UI-PANELS-1 — dismiss unpinned panels). */
    /** UI-LOAD-1: reveal large graphs in batches instead of all at once. */
    /** GRAPH-LIGHT-1: the canvas waits under the list view for the way back. */
    /** GRAPH-LIGHT-1: fly notes to the list cards and back; calls onDone when finished. */
  }: {
    nodes: Array<{
      id: string;
      title: string;
      type?: string;
      createdAt?: string;
      created_at?: string;
      cluster_id?: string;
      subcluster_id?: string;
    }>;
    /** P11-4: cluster metadata of the current scope; absent before the
     * clustering pipeline produces a partition — the light style then keeps
     * its pre-P11-4 type colors and draws no clouds. */
    clusters?: Array<{
      id: string;
      parent_id?: string;
      name?: string;
      color?: string;
      size?: number;
    }>;
    subclusters?: Array<{
      id: string;
      parent_id?: string;
      name?: string;
      color?: string;
      size?: number;
    }>;
    links: Array<{
      id?: string;
      source: string;
      target: string;
      weight?: number;
      link_type?: string;
      source_type?: string;
      last_weight_update?: string;
    }>;
    onNodeClick?: (node: { id: string; title: string; type?: string }) => void;
    onViewDetails?: (node: { id: string; title: string; type?: string }) => void;
    onBackgroundClick?: () => void;
    onLinkEdit?: (link: {
      id?: string;
      source: string;
      target: string;
      link_type: string;
      weight: number;
    }) => void;
    onLinkDelete?: (link: {
      id?: string;
      source: string;
      target: string;
      link_type: string;
      source_type?: string;
    }) => void;
    onLinkConfirm?: (link: {
      id?: string;
      source: string;
      target: string;
      link_type: string;
      weight: number;
      source_type?: string;
    }) => void;
    onNoteCreate?: (data: { title: string; content: string; type: string }) => void;
    onLinkCreate?: (link: {
      source: string;
      target: string;
      link_type: string;
      weight: number;
    }) => void;
    onNoteDelete?: (nodeId: string) => void;
    onNoteRestore?: (nodeId: string) => void;
    onCreateChildNote?: (node: { id: string; title: string; type?: string }) => void;
    helpContent?: string;
    delta?: GraphDeltaData;
    disableVariation?: boolean;
    readonly?: boolean;
    showLinkTypeLegend?: boolean;
    progressiveReveal?: boolean;
    underList?: boolean;
    className?: string;
    /** P11-4: called after a cluster rename so the host can refresh the graph;
     * without it the new name arrives only with the next natural reload. */
    onClusterRenamed?: () => void;
    controller?: {
      focusMode: boolean;
      resetView: () => void;
      openSearch: () => void;
      toggleFocus: () => void;
      fogEnabled: boolean;
      toggleFog: () => void;
      startMorph?: (request: ListMorphRequest) => void;
    };
  } = $props();
  /* eslint-enable prefer-const */

  let stableRender = false;
  $effect(() => {
    stableRender =
      disableVariation ||
      (browser && new URL(window.location.href).searchParams.get("stableRender") === "true");
  });

  // P11-4: API-shaped cluster metadata becomes the renderer view-model once
  // per data change, not per frame.
  const clusterViewModel = $derived(buildClusterViewModel(clusters, subclusters));

  // P11-4: a cluster metadata change (recalculation, rename) can arrive with
  // no motion at all — same counts, settled positions — yet the bitmap cache
  // and the idle gate must not keep the stale frame.
  $effect(() => {
    void clusterViewModel;
    void graphStore.clusterFilterId;
    void graphStore.clusterLayerVisible;
    needsRedraw = true;
    lastCacheKey = "";
  });

  // Debug: проверяем типы узлов при изменении (dev only)
  $effect(() => {
    if (import.meta.env.DEV && nodes.length > 0) {
      const types = nodes.map((n) => n.type || "undefined");
      const uniqueTypes = [...new Set(types)];
      if (import.meta.env.DEV) {
        console.log("[GraphCanvas] Received nodes types:", uniqueTypes, "Total:", nodes.length);
      }
      if (import.meta.env.DEV) {
        console.log("[GraphCanvas] First node:", nodes[0]);
      }
    }
  });

  let canvas: HTMLCanvasElement | null = $state(null);
  let ctx: CanvasRenderingContext2D | null = null;
  let offscreenCanvas: HTMLCanvasElement | null = null;
  let offscreenCtx: CanvasRenderingContext2D | null = null;
  let lastCacheKey = "";
  let width = 800;
  let height = 600;
  let animationLoop: { stop: () => void } | null = null;
  let resumeSimulationAfterHidden = false;
  let resizeCleanup: { clear: () => void } | null = null;
  let observerCleanup: { disconnect: () => void } | null = null;
  let detachEvents: (() => void) | null = null;
  let legendEl: { getContainer(): HTMLDivElement | null } | null = $state(null);
  let legendCollapsed = $state(true);
  const angles = new Map<string, number>();
  const speeds = new Map<string, number>();

  // NOTE: transform and dragState need reactivity for Svelte bindings,
  // but simState must NOT be $state — d3-force mutates link objects (source/target become node refs)
  // and Svelte 5 Proxy intercepts those mutations, breaking d3 internals.
  const transform: TransformState = $state({ x: 0, y: 0, k: 1 });
  const dragState: DragState = $state({
    dragging: false,
    dragStart: { x: 0, y: 0 },
  });
  const simState: SimulationState = {
    simulation: null,
    simLinks: [],
    isRunning: false,
    stable: false,
    nodeOpacity: new Map(),
    linkOpacity: new Map(),
    dyingLinks: [],
    dyingLinkOpacity: new Map(),
    fadeAnimationId: null,
  };

  // Filter links based on hidden types, minimum weight and the auto-links
  // toggle (UI-GRAPH-1): model-suggested links drop out of the simulation,
  // the rendering and the hover picking at once.
  const visibleLinks = $derived(
    links.filter((l) => {
      const typeMatch = !graphStore.hiddenLinkTypes.includes(l.link_type ?? "related");
      const weightMatch = (l.weight ?? 0.5) >= graphStore.minLinkWeight;
      const autoMatch = graphStore.showAutoLinks || l.source_type !== "gamma";
      return typeMatch && weightMatch && autoMatch;
    })
  );

  // UX-6.2: merged parallel-edge info for the hovered link's pair — the
  // tooltip lists what the counter merged. Grouped over the same filtered
  // set the simulation draws, so hidden types never inflate the count.
  const hoveredParallelInfo = $derived.by(() => {
    // Track the reactive filtered input so filter changes recompute the tooltip,
    // but group the exact simulation set the renderer draws (including incremental deltas).
    void visibleLinks;
    return parallelTooltipInfoForLink(
      simState.simLinks,
      canvasState.hoveredLink,
      (id) => nodes.find((node) => node.id === id)?.title
    );
  });

  // Для отслеживания изменений данных по содержимому (не по ссылке)
  let lastDataKey = "";
  let mounted = $state(false);
  // SYNC-1 stage B: the delta object already consumed by the in-place
  // applier. While a fresh delta is pending, the data effect below yields so
  // the change lands on the live simulation instead of re-layouting it.
  let lastAppliedDelta: GraphDeltaData | undefined;

  // UI-LOAD-1 progressive reveal: large graphs appear in batches — the most
  // linked nodes first, the rest added to the live simulation in portions
  // without restarting the layout.
  const PROGRESSIVE_MIN_NODES = 40;
  const REVEAL_FIRST_BATCH = 25;
  const REVEAL_BATCH_SIZE = 12;
  const REVEAL_INTERVAL_MS = 120;
  let revealTimer: ReturnType<typeof setInterval> | null = null;
  let revealShown = $state(0);
  let revealTotal = $state(0);
  let revealing = $state(false);

  // GRAPH-LIGHT-1: the automatic fit follows the layout until the user moves
  // the camera — the layout keeps spreading after the first fit, and progressive
  // reveal adds nodes after it.
  let autoFitTransform: { x: number; y: number; k: number } | null = null;

  function autoFit() {
    const simNodes = getSimulationNodes(simState);
    if (!ctx || simNodes.length === 0) return;
    resetView(ctx, width, height, simNodes, transform);
    autoFitTransform = { x: transform.x, y: transform.y, k: transform.k };
  }

  function refitIfUntouched() {
    const fit = autoFitTransform;
    if (fit && transform.x === fit.x && transform.y === fit.y && transform.k === fit.k) {
      autoFit();
      scheduleRedraw();
    }
  }

  /** UX-3: cached legend size so the black hole can avoid it; measured by
   * ResizeObserver instead of a forced layout read every animation frame. */
  let legendSize: { width: number; height: number } | null = null;
  function legendLayout(collapsed: boolean) {
    if (!legendSize) return null;
    return {
      expanded: !collapsed,
      width: legendSize.width || DEFAULT_LEGEND_WIDTH,
      height: legendSize.height || 40,
      margin: DEFAULT_LEGEND_MARGIN,
    };
  }

  $effect(() => {
    // (Re)observe the legend container when it binds or toggles collapsed.
    void legendCollapsed;
    const container = legendEl?.getContainer() ?? null;
    legendSize = null;
    if (!container) return;
    const measure = () => {
      const rect = container.getBoundingClientRect();
      legendSize = { width: rect.width, height: rect.height };
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(container);
    return () => observer.disconnect();
  });

  // GRAPH-LIGHT-1: the hover focus fades in and out, and the camera flies to
  // a clicked note and back to where it was on a click into empty space.
  let focusMix = 0;
  let focusNodeId: string | null = null;
  let lastLoopTimestamp = 0;
  // DEFECT-FIX-1 FB-11: fade progression is wall-clock from the armed/disarmed
  // transition, not the interval since the previous drawn frame.
  const stepBlackHoleVisibility = createZoneFadeStepper();
  function prefersReducedMotion(): boolean {
    return (
      typeof window !== "undefined" &&
      !!window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches
    );
  }

  // GRAPH-LIGHT-1: graph <-> list morph; parked at the list after "to-list".
  // `camera` holds the view around the clicked card's note on the way back; it
  // is re-applied every frame so a side panel opening mid-way keeps it centred.
  let listMorph: {
    morph: GraphListMorph;
    onDone: () => void;
    finished: boolean;
    camera: Camera | null;
  } | null = null;

  // Back on the graph without the morph (a store reset, a view switch from
  // elsewhere): drop the parked morph, or the canvas would stay blank.
  $effect(() => {
    if (!underList && listMorph?.finished) {
      listMorph = null;
      setLightThreadFade(null);
      scheduleRedraw();
    }
  });

  const cameraFlight = createCameraFlight(
    transform,
    () => ({ width, height }),
    () => performance.now(),
    prefersReducedMotion
  );

  // Decision 81: recommendations of the hovered note, loaded once a minute at most.
  const RECOMMENDATIONS_TTL_MS = 60_000;
  const recommendationCache = new Map<
    string,
    { at: number; items: Array<{ id: string; score: number }> }
  >();
  let recommendationsLoading: string | null = null;

  function recommendationsFor(id: string | null): Array<{ id: string; score: number }> {
    if (!id || readonly || !isLightStyle()) return [];
    const hit = recommendationCache.get(id);
    if (hit && Date.now() - hit.at < RECOMMENDATIONS_TTL_MS) return hit.items;
    if (recommendationsLoading !== id) {
      recommendationsLoading = id;
      getSuggestions(id, graphRecommendationsOnHover)
        .then((list) => {
          const items = (list ?? []).map((s) => ({ id: s.note_id, score: s.score }));
          recommendationCache.set(id, { at: Date.now(), items });
          scheduleRedraw();
        })
        .catch(() => recommendationCache.set(id, { at: Date.now(), items: [] }))
        .finally(() => {
          if (recommendationsLoading === id) recommendationsLoading = null;
        });
    }
    return hit?.items ?? [];
  }

  /** The view a click on a note flies to: the note in the middle, closer in. */
  function cameraOnNode(id: string): Camera | null {
    const node = getSimulationNodes(simState).find((n) => n.id === id);
    if (!node || node.x == null || node.y == null) return null;
    const baseK = autoFitTransform?.k ?? transform.k;
    return { cx: node.x, cy: node.y, k: Math.min(Math.max(transform.k, baseK * 2.2), 4) };
  }

  function flyToNode(id: string) {
    const camera = cameraOnNode(id);
    if (!camera) return;
    cameraFlight.flyTo(camera);
    scheduleRedraw();
  }

  function stopReveal() {
    if (revealTimer !== null) {
      clearInterval(revealTimer);
      revealTimer = null;
    }
    revealing = false;
  }

  // Используем утилиты для resize
  const resizeState = { width, height };

  // Double-tap zoom state (FSD)
  const zoomPanState: ZoomPanState = $state(createZoomPanState());

  const canvasState = createGraphCanvasState();
  const fogState = createFogState();

  // Expose simulation stability for visual regression tests
  $effect(() => {
    if (canvas) {
      canvas.dataset.testStable = graphStable ? "true" : "false";
    }
  });

  // Particle system
  let particleSystem: ParticleSystem | null = $state(null);

  // Time for animations
  let animationTime = $state(0);
  let graphStable = $state(false);

  // Fog warning controller: debounced one-shot toast for low-FPS adaptive mode.
  let fogWarningState = $state(createFogWarningState(0));

  // Throttle rendering: only the animation loop does actual drawing;
  // D3 ticks and input events just request a frame.
  let needsRedraw = false;
  let lastDrawTimestamp = 0;
  const IDLE_FPS = graphConfig2D.idle_fps;

  // Interactive canvas elements
  let blackHole: BlackHoleState = $state(createBlackHole(width, height));
  let ghostNode: GhostNodeState = $state(createGhostNode(width, height, []));
  let gravitySystem: GravitySystem = $state(createGravitySystem());

  // Update ghost node when nodes change
  $effect(() => {
    ghostNode = createGhostNode(width, height, nodes);
  });

  // Drag-and-drop state (FSD)
  const dragDropState: DragDropState = $state(createDragDropState());

  // Note creation form state (FSD)
  let noteFormState: NoteFormState = $state(createNoteFormState());

  // Link creation form state (FSD)
  let linkFormState: LinkFormState = $state(createLinkFormState());

  // Context menu for right-clicked node
  let contextMenu = $state<{
    visible: boolean;
    x: number;
    y: number;
    node: { id: string; title: string; type?: string } | null;
  }>({
    visible: false,
    x: 0,
    y: 0,
    node: null,
  });

  // UX-1: "Link to…" picker — choose an existing note as the link target,
  // then the regular link form opens on the selected pair.
  let linkPicker = $state<{
    visible: boolean;
    x: number;
    y: number;
    source: { id: string; title: string; type?: string } | null;
  }>({
    visible: false,
    x: 0,
    y: 0,
    source: null,
  });

  // Hotkeys state (FSD)
  const hotkeysState: HotkeysState = $state(createHotkeysState());

  // Expose controller for external control panels (e.g. public graph top bar).
  // We read the reactive values here so the controller object is recreated and
  // the top-bar active states update when focus/fog change.
  $effect(() => {
    const focusMode = canvasState.focusMode;
    const fogEnabled = fogState.enabled;
    controller = {
      focusMode,
      fogEnabled,
      resetView: () => {
        const simNodes = getSimulationNodes(simState);
        if (ctx && simNodes.length > 0) {
          resetView(ctx, width, height, simNodes, transform);
        }
      },
      openSearch: () => canvasState.handleOpenSearch(hotkeysState),
      toggleFocus: () => canvasState.handleToggleFocus(redraw),
      toggleFog: () => {
        fogState.toggle();
        scheduleRedraw();
      },
      startMorph: ({ rows, visible, direction, focusId, onDone }) => {
        const camera = direction === "to-graph" && focusId ? cameraOnNode(focusId) : null;
        if (camera) cameraFlight.jumpTo(camera);
        if (prefersReducedMotion() || !isLightStyle()) {
          listMorph = null;
          setLightThreadFade(null);
          onDone();
          scheduleRedraw();
          return;
        }
        listMorph = {
          morph: createMorph(rows, visible, direction, performance.now()),
          onDone,
          finished: false,
          camera,
        };
        scheduleRedraw();
      },
    };
  });

  onMount(() => {
    if (!browser || !canvas) return;

    // GRAPH-LIGHT-1: preview a graph style through the address,
    // e.g. /?graphStyle=light, before it becomes the default.
    const requestedStyle = new URLSearchParams(window.location.search).get("graphStyle");
    if (requestedStyle === "light" || requestedStyle === "classic") {
      setGraphStyle(requestedStyle);
    }

    // Expose for debugging
    window.__graphCanvas = {
      getSimulationNodes: () => getSimulationNodes(simState),
      getSimulationLinks: () =>
        simState.simLinks.map((link) => ({
          id: link.id,
          source: getLinkEndpointId(link.source),
          target: getLinkEndpointId(link.target),
          link_type: link.link_type,
          weight: link.weight,
          source_type: link.source_type,
        })),
      transform,
      getBlackHole: () => blackHole,
      // Test hook: park the sim into the settled/idle state (isRunning=false)
      // without a rebuild — the state SYNC-1 stage B deltas must land on.
      // TRAP: parking also cancels the opacity fade loop mid-interpolation,
      // so a hook call before the reveal completes freezes the still-fading
      // nodes dim forever (captions skip opacity ≤ 0.02). Wait for isStable()
      // first — the natural self-stop is the fade completion itself.
      stopSimulation: () => {
        stopSimulation(simState);
        graphStable = true;
      },
      // Readiness probes for evidence measurements: position stability alone
      // cannot tell warmup-fit from post-refit end state — these expose the
      // simulation lifecycle itself (VERIFY-FRONTEND-1). Alpha/isRunning are
      // observational too: graphStable is a fade callback, while measurement
      // readiness needs the physical state of the d3 timer as well.
      isStable: () => graphStable,
      isRevealing: () => revealing,
      isSimulationRunning: () => simState.isRunning,
      simulationAlpha: () => simState.simulation?.alpha() ?? 0,
      // Caption probes are the renderer's own per-frame geometry. Evidence
      // measurement must not re-implement light-style text placement in a test.
      getCaptionProbes: () => lightFrame.captionProbes.map((probe) => ({ ...probe })),
    };

    // SSR-safe: получаем контекст canvas
    ctx = canvas.getContext("2d")!;

    // Начальный resize
    resizeCanvas(canvas!, resizeState);
    width = resizeState.width;
    height = resizeState.height;

    // Initialize interactive systems
    particleSystem = new ParticleSystem(nodes.length);
    blackHole = createBlackHole(width, height);
    blackHole.label = t("graph.blackHole.tooltip");
    blackHole.dragLabel = t("graph.blackHole.drag");
    blackHole.dropLabel = t("graph.blackHole.drop");
    updateBlackHolePosition(blackHole, width, height, legendLayout(legendCollapsed));
    ghostNode = createGhostNode(width, height, nodes);
    gravitySystem = createGravitySystem();

    // ResizeObserver для отслеживания размера контейнера.
    // Setting canvas.width clears the bitmap — request a frame immediately so
    // the graph never sits blank while cockpit panels slide (UI-PANELS-1).
    observerCleanup = setupResizeObserver(canvas!, () => {
      resizeCanvas(canvas!, resizeState);
      width = resizeState.width;
      height = resizeState.height;
      cameraFlight.resized();
      scheduleRedraw();
    });

    // Отложенный resize для стабильных размеров
    resizeCleanup = scheduleDelayedResize(() => {
      resizeCanvas(canvas!, resizeState);
      width = resizeState.width;
      height = resizeState.height;
      cameraFlight.resized();
      scheduleRedraw();
    }, 100);

    // Start the animation loop. The loop ticks every rAF frame, but the
    // onUpdate callback below skips heavy work and drawing when the graph is
    // stable and the user is not interacting.
    animationLoop = startAnimationLoop((timestamp) => {
      if (!ctx) return;

      // Track FPS every frame; this is cheap and keeps performance metrics
      // accurate for the adaptive fog system.
      fogState.tick(timestamp);

      // GRAPH-LIGHT-1: parked under the list the canvas is hidden — nothing to draw.
      if (listMorph?.finished) return;

      const light = isLightStyle();
      const dtSec = lastLoopTimestamp ? Math.min(0.1, (timestamp - lastLoopTimestamp) / 1000) : 0;
      lastLoopTimestamp = timestamp;
      const flying = cameraFlight.step(timestamp);
      if (light) {
        const hovered = canvasState.hoveredNodeId;
        const selectionFocused = canvasState.selectedNodeId !== null;
        if (hovered) focusNodeId = hovered;
        // P11-4/F2: selection is a focus source of its own. Without this the
        // clouds brighten again as soon as the pointer leaves a selected note.
        // focusNodeId still belongs only to hover fade-out — a selection must
        // not resurrect the last hovered note as a fake hover.
        const target = lightFocusTarget(
          hovered,
          selectionFocused ? canvasState.selectedNodeId : null
        );
        focusMix = prefersReducedMotion()
          ? target
          : focusMix + (target - focusMix) * (1 - Math.exp(-dtSec * 12));
        if (!hovered && selectionFocused) {
          focusNodeId = null;
        }
        if (!hovered && !selectionFocused && focusMix < 0.01) {
          focusMix = 0;
          focusNodeId = null;
        }
      } else {
        focusMix = 0;
        focusNodeId = null;
      }
      const focusFading = light && focusMix > 0 && focusMix < 0.999;
      const morphing = listMorph !== null && !listMorph.finished;
      const effectiveHoverId =
        listMorph !== null
          ? null
          : light
            ? (canvasState.hoveredNodeId ?? (focusMix > 0 ? focusNodeId : null))
            : canvasState.hoveredNodeId;

      // Throttle drawing: render at full 60 fps while the graph is moving or
      // the user is interacting; otherwise fall back to idle_fps to save CPU.
      const isInteracting =
        !!canvasState.hoveredNodeId ||
        !!dragDropState.draggedNodeId ||
        dragDropState.isDraggingForLink ||
        !!dragDropState.linkPreviewTarget ||
        !!canvasState.focusMode ||
        dragState.dragging;
      const busy = !graphStable || isInteracting || flying || focusFading || morphing;
      const elapsed = timestamp - lastDrawTimestamp;
      const idleFrameInterval = 1000 / IDLE_FPS;
      // GRAPH-LIGHT-1: without background motion (reduced motion, snapshot mode,
      // a large graph) an idle light graph is drawn only when something changes.
      const ambient =
        light &&
        lightAmbient({
          reducedMotion: prefersReducedMotion(),
          snapshot: stableRender,
          nodeCount: nodes.length,
          maxNodes: graphAmbientMaxNodes,
        });
      const idleMotion = !light || ambient || hasFadingOpacity() || simState.dyingLinks.length > 0;
      const targetVisibility = blackHole.armed ? 1 : 0;
      const fadingZone = light && blackHole.visibility !== targetVisibility;
      const shouldDraw =
        busy || fadingZone || needsRedraw || (idleMotion && elapsed >= idleFrameInterval);
      if (!(shouldDraw && elapsed >= (busy || fadingZone ? 1000 / 60 : idleFrameInterval))) {
        return;
      }

      lastDrawTimestamp = timestamp;
      if (fadingZone) {
        stepBlackHoleVisibility(blackHole, timestamp, !ambient || canvasState.focusMode);
      }

      // In stable render mode keep animation time fixed for deterministic screenshots
      if (stableRender) {
        animationTime = 0;
      } else {
        animationTime = performance.now();
      }

      // Update interactive element positions, zoom scale, and pulses
      updateBlackHoleZoom(blackHole, transform.k);
      updateBlackHolePosition(blackHole, width, height, legendLayout(legendCollapsed));
      updateBlackHolePulse(blackHole, animationTime);
      updateGhostNodeZoom(ghostNode, transform.k);
      updateGhostNodePosition(ghostNode, width, height, nodes);
      updateGhostNodePulse(ghostNode, animationTime);

      // Apply subtle gravity attraction only when not taking stable screenshots
      const simNodes = getSimulationNodes(simState);
      if (!stableRender && gravitySystem.isEnabled(simNodes.length)) {
        gravitySystem.applyAttraction(simNodes);
      }

      // Update node rotation angles; these are read by draw() during redraw.
      updateNodeAngles(simNodes, angles, speeds, stableRender);

      // Build a node map once per frame for fast neighbor/radius lookups.
      const nodeMap = new Map<string, SimulationNode>();
      for (const node of simNodes) {
        nodeMap.set(node.id, node);
      }

      // Update fog center/radius for adaptive rendering.
      const hoveredNode = canvasState.hoveredNodeId
        ? (nodeMap.get(canvasState.hoveredNodeId) ?? null)
        : null;

      const hoveredNeighborIds = getHoveredNeighborIds(effectiveHoverId, simState.simLinks);
      // LINK-TYPES-1: hovering a node with dependency links highlights the
      // whole chain through it (both directions, bounded depth); when there
      // is no chain, regular neighbour highlighting applies.
      const depChain = computeDependencyChain(
        effectiveHoverId,
        simState.simLinks,
        graphDependencyHighlightDepth
      );

      fogState.update(
        width,
        height,
        transform,
        hoveredNode,
        canvasState.focusMode,
        simState.simLinks,
        nodeMap
      );

      // Manage the debounced low-FPS warning toast. It should only fire once per
      // high-load episode, stay visible for 2 seconds, and only trigger while the
      // user is actively interacting with the canvas.
      fogWarningState = updateFogWarning(
        fogWarningState,
        timestamp,
        fogState.showWarning,
        isInteracting
      );

      needsRedraw = true;
      setLightFocusMix(light ? focusMix : 1);
      setLightAmbient(ambient);
      setLightSelection(light && !listMorph ? canvasState.selectedNodeId : null);
      // P11-4: publish the cluster frame — model, normalized zoom (fit zoom is
      // the reference of the semantic zoom), simulation stability for the
      // geometry cache. During the list morph the layer is not drawn.
      const clusterVm = clusterModelEmpty(clusterViewModel) ? null : clusterViewModel;
      setLightClusterModel(listMorph ? null : clusterVm);
      const fitK = autoFitTransform?.k;
      setLightZoomZ(fitK && fitK > 0 ? transform.k / fitK : 1);
      setLightSimulationStable(graphStable);
      setLightClusterLayerVisible(graphStore.clusterLayerVisible);
      // P11-4: the legend filter hides non-member notes in place. Member ids
      // come off the live nodes — the data itself is never filtered.
      const filterId = clusterVm ? graphStore.clusterFilterId : null;
      if (filterId && clusterVm?.clusters.has(filterId)) {
        const memberIds = new Set<string>();
        for (const n of simNodes) {
          if (n.cluster_id === filterId) memberIds.add(n.id);
        }
        setLightClusterFilter(filterId, memberIds);
      } else {
        setLightClusterFilter(null, null);
      }
      setLightRecommendations(effectiveHoverId, recommendationsFor(effectiveHoverId));
      if (listMorph) {
        const { morph, camera } = listMorph;
        if (camera) cameraFlight.jumpTo(camera);
        const towardList = morphTowardList(morph, timestamp);
        const nodeOpacity = new Map(simState.nodeOpacity);
        for (const n of simNodes) {
          const fade = morphNoteOpacity(morph, n.id, towardList);
          if (fade < 1) nodeOpacity.set(n.id, (simState.nodeOpacity.get(n.id) ?? 1) * fade);
        }
        setLightThreadFade(morphThreadFade(morph, simNodes, towardList));
        // Only notes and threads travel: the fog opens instead of culling them on
        // the way to the cards (decision 85), and the canvas tools are not drawn.
        doRedraw(morphNodes(simNodes, morph, towardList, transform), new Set(), null, null, {
          nodeOpacity,
          labeled: new Set(),
          fog: liftFog(fogState.snapshot, morphFogLift(towardList), width, height),
          bare: true,
        });
        if (morphFinished(morph, timestamp)) {
          const done = listMorph.onDone;
          if (morph.direction === "to-graph") {
            listMorph = null;
            setLightThreadFade(null);
          } else {
            listMorph.finished = true;
          }
          done();
        }
      } else {
        setLightThreadFade(null);
        doRedraw(simNodes, hoveredNeighborIds, depChain, effectiveHoverId);
      }
    });

    mounted = true; // triggers $effect re-run since it's $state

    resetInactivityTimer(hotkeysState, () => showRandomTip(hotkeysState, canvasState.hotkeyLines));

    detachEvents = attachEvents(canvas!, eventContext, window);

    const onVisibilityChange = () => {
      if (document.hidden) {
        resumeSimulationAfterHidden = simState.isRunning && simState.simulation !== null;
        simState.simulation?.stop();
        if (resumeSimulationAfterHidden) {
          simState.isRunning = false;
        }
        return;
      }

      if (resumeSimulationAfterHidden && simState.simulation && !simState.stable) {
        simState.simulation.restart();
        simState.isRunning = true;
      }
      resumeSimulationAfterHidden = false;
      scheduleRedraw();
    };
    document.addEventListener("visibilitychange", onVisibilityChange);

    const closeCanvasOverlays = (event: Event) => {
      if (shouldCloseExclusiveOverlay("graph-search", event) && hotkeysState.showSearchBox) {
        canvasState.handleCloseSearch(hotkeysState, redraw);
      }
      if (shouldCloseExclusiveOverlay("node-context-menu", event) && contextMenu.visible) {
        contextMenu = { ...contextMenu, visible: false };
      }
    };
    window.addEventListener(EXCLUSIVE_OVERLAY_EVENT, closeCanvasOverlays);

    return () => {
      mounted = false; // $state
      document.removeEventListener("visibilitychange", onVisibilityChange);
      window.removeEventListener(EXCLUSIVE_OVERLAY_EVENT, closeCanvasOverlays);
      detachEvents?.();
      detachEvents = null;
      observerCleanup?.disconnect();
      resizeCleanup?.clear();
      animationLoop?.stop();
      stopReveal();
      clearSimulation(simState);
      particleSystem?.clear();
      clearAnimationState(angles, speeds);
      if (hotkeysState.inactivityTimeout) clearTimeout(hotkeysState.inactivityTimeout);
      if (canvasState.duplicateWarningTimeout) clearTimeout(canvasState.duplicateWarningTimeout);
      if (canvasState.highlightedLinkTimeout) clearTimeout(canvasState.highlightedLinkTimeout);
      if (canvasState.undoToastTimeout) clearTimeout(canvasState.undoToastTimeout);
    };
  });

  // Реактивно перезапускаем симуляцию при изменении данных
  $effect(() => {
    void mounted;
    const nodesCount = nodes.length;
    const linksCount = visibleLinks.length;
    const hiddenTypesCount = graphStore.hiddenLinkTypes.length;
    const minWeight = graphStore.minLinkWeight;
    const dataKey = `${nodesCount}-${linksCount}-${hiddenTypesCount}-${minWeight}-${graphStore.showAutoLinks}`;

    if (dataKey === lastDataKey) {
      return;
    }
    lastDataKey = dataKey;

    if (!browser || !mounted) return;

    // SYNC-1 stage B: a data change that arrived together with a fresh delta
    // is applied by the delta effect below, in place — rebuilding here would
    // throw away the layout the delta was meant to preserve. The gate is the
    // simulation object, not isRunning: a settled (stopped) sim still accepts
    // incremental updates — applyIncremental reheats it.
    if (delta && delta !== lastAppliedDelta && !delta.resync && simState.simulation) {
      return;
    }

    // A data change supersedes any in-flight reveal before a new sim starts.
    stopReveal();

    // The particle system is created once in onMount, but the node count
    // (and therefore the performance threshold) changes as data loads/filters.
    particleSystem?.updateNodeCount(nodes.length);

    graphStable = false;

    if (nodes.length === 0) {
      clearSimulation(simState);
      if (ctx) {
        ctx.clearRect(0, 0, width, height);
      }
      return;
    }

    // Очищаем для новых данных
    clearAnimationState(angles, speeds);
    clearSimulation(simState);

    // Pin technical nodes (e.g. Knowledge Core) to fixed screen positions
    const pinnedNodes = pinTechnicalNodes(nodes);

    // UI-LOAD-1: reveal large graphs in batches — hubs first, then the rest
    // joins the live simulation in portions (no layout restart per batch).
    const progressive = progressiveReveal && pinnedNodes.length > PROGRESSIVE_MIN_NODES;
    let headNodes = pinnedNodes;
    let queuedNodes: typeof pinnedNodes = [];
    if (progressive) {
      const degree = new Map<string, number>();
      for (const l of visibleLinks) {
        const s = getLinkEndpointId(l.source);
        const t = getLinkEndpointId(l.target);
        degree.set(s, (degree.get(s) ?? 0) + 1);
        degree.set(t, (degree.get(t) ?? 0) + 1);
      }
      const ordered = [...pinnedNodes].sort(
        (a, b) => (degree.get(b.id) ?? 0) - (degree.get(a.id) ?? 0)
      );
      headNodes = ordered.slice(0, REVEAL_FIRST_BATCH);
      queuedNodes = ordered.slice(REVEAL_FIRST_BATCH);
    }
    const revealedIds = new Set(headNodes.map((n) => n.id));
    const headLinks = progressive
      ? visibleLinks.filter(
          (l) =>
            revealedIds.has(getLinkEndpointId(l.source)) &&
            revealedIds.has(getLinkEndpointId(l.target))
        )
      : visibleLinks;

    // Запускаем новую симуляцию
    startSimulation(
      headNodes,
      headLinks,
      width,
      height,
      simState,
      transform,
      () => {
        redraw();
      },
      () => {
        autoFit();
      },
      () => {
        graphStable = true;
        refitIfUntouched();
      }
    );

    if (queuedNodes.length > 0) {
      revealing = true;
      revealShown = headNodes.length;
      revealTotal = pinnedNodes.length;
      const pendingLinks = visibleLinks.filter(
        (l) =>
          !(
            revealedIds.has(getLinkEndpointId(l.source)) &&
            revealedIds.has(getLinkEndpointId(l.target))
          )
      );
      revealTimer = setInterval(() => {
        const batch = queuedNodes.splice(0, REVEAL_BATCH_SIZE);
        if (batch.length === 0) {
          stopReveal();
          return;
        }
        for (const n of batch) revealedIds.add(n.id);
        const batchLinks = pendingLinks.filter(
          (l) =>
            revealedIds.has(getLinkEndpointId(l.source)) &&
            revealedIds.has(getLinkEndpointId(l.target))
        );
        for (const l of batchLinks) {
          pendingLinks.splice(pendingLinks.indexOf(l), 1);
        }
        addNodesToSimulation(simState, batch, batchLinks, width, height, () => {
          graphStable = true;
          refitIfUntouched();
        });
        revealShown = revealedIds.size;
        redraw();
        if (queuedNodes.length === 0) stopReveal();
      }, REVEAL_INTERVAL_MS);
    }
  });

  // Применяем дельта-обновления инкрементально
  $effect(() => {
    if (!delta || !browser || !mounted) {
      return;
    }
    if (delta === lastAppliedDelta) {
      return;
    }
    // Consume the delta even when there is no simulation to update: the
    // merged props already carry the change, so the regular data path builds
    // with it. A stopped-but-present sim takes the delta in place below —
    // that is the settled state of an idle graph, not a reason to rebuild.
    lastAppliedDelta = delta;
    if (!simState.simulation) {
      return;
    }

    // The canvas only holds what the current filters let through — additions
    // outside the filtered view must not land in the simulation.
    const nodeIds = new Set(nodes.map((n) => n.id));
    const visibleLinkKeys = new Set(visibleLinks.map((l) => deltaLinkKey(l)));
    const scopedDelta: GraphDeltaData = {
      ...delta,
      added_nodes: delta.added_nodes?.filter((n) => nodeIds.has(n.id)),
      added_links: delta.added_links?.filter((l) => visibleLinkKeys.has(deltaLinkKey(l))),
    };

    // Apply incremental delta updates to the simulation
    const deltaTouchedSimulation = applyDeltaToSimulation(scopedDelta, {
      nodes,
      links,
      width,
      height,
      state: simState,
      transform,
      onTick: () => {
        redraw();
      },
      onResetView: () => {
        const simNodes = getSimulationNodes(simState);
        if (ctx && simNodes.length > 0) {
          resetView(ctx, width, height, simNodes, transform);
        }
      },
    });
    if (deltaTouchedSimulation) {
      // The geometry cache may reuse centroids only while the layout is truly
      // settled. An incremental reheat moves nodes before the next end event.
      graphStable = false;
    }
  });

  function hasFadingOpacity(): boolean {
    for (const value of simState.nodeOpacity.values()) {
      if (value < 0.999) return true;
    }
    for (const value of simState.linkOpacity.values()) {
      if (value < 0.999) return true;
    }
    return false;
  }

  function buildCacheKey(): string {
    const fog = fogState.snapshot;
    return JSON.stringify({
      w: width,
      h: height,
      data: lastDataKey,
      tx: Math.round(transform.x),
      ty: Math.round(transform.y),
      tk: transform.k.toFixed(3),
      hover: canvasState.hoveredNodeId ?? "",
      sel: canvasState.selectedNodeId ?? "",
      focus: canvasState.focusMode,
      highlight: canvasState.highlightedLinkId ?? "",
      search: [...(hotkeysState.searchMatchIds ?? [])].sort().join(","),
      fog: fog.enabled
        ? `${fog.mode}:${Math.round(fog.radius / 5)}:${Math.round(fog.centerX / 5)}:${Math.round(fog.centerY / 5)}`
        : "off",
      bh: `${blackHole.armed}:${blackHole.visibility}:${blackHole.hovered}:${Math.round(blackHole.pulsePhase * 10)}`,
      gh: `${ghostNode?.hovered ? 1 : 0}:${Math.round((ghostNode?.pulsePhase ?? 0) * 10)}`,
      clf: graphStore.clusterFilterId ?? "",
      clv: graphStore.clusterLayerVisible,
      stable: stableRender,
      anim: Math.round(animationTime / 500),
    });
  }

  function canUseCache(): boolean {
    return (
      graphStable &&
      !canvasState.focusMode &&
      !canvasState.hoveredNodeId &&
      !cameraFlight.isFlying() &&
      listMorph === null &&
      focusMix === 0 &&
      !dragDropState.draggedNodeId &&
      !dragDropState.isDraggingForLink &&
      !dragDropState.linkPreviewTarget &&
      simState.dyingLinks.length === 0 &&
      simState.dyingLinkOpacity.size === 0 &&
      !hasFadingOpacity() &&
      !particleSystem?.isEnabled()
    );
  }

  function getOffscreenContext(): CanvasRenderingContext2D {
    if (!offscreenCanvas) {
      offscreenCanvas = document.createElement("canvas");
    }
    if (offscreenCanvas.width !== width || offscreenCanvas.height !== height) {
      offscreenCanvas.width = width;
      offscreenCanvas.height = height;
      // Reset context after resize
      offscreenCtx = null;
    }
    if (!offscreenCtx) {
      offscreenCtx = offscreenCanvas.getContext("2d");
    }
    return offscreenCtx!;
  }

  function doRedraw(
    simNodes: SimulationNode[],
    hoveredNeighborIds: Set<string>,
    depChain: ReturnType<typeof computeDependencyChain> = null,
    hoverId: string | null = canvasState.hoveredNodeId,
    overrides: {
      nodeOpacity?: Map<string, number>;
      labeled?: Set<string>;
      fog?: typeof fogState.snapshot;
      /** Notes and threads only: no black hole, ghost node, particles or gravity. */
      bare?: boolean;
    } = {}
  ) {
    if (!needsRedraw || !ctx) return;
    needsRedraw = false;

    const linkMousePos =
      dragDropState.draggedNodeId && !dragDropState.linkPreviewTarget
        ? {
            sourceId: dragDropState.draggedNodeId,
            x: dragDropState.mouseWorldPosition.x,
            y: dragDropState.mouseWorldPosition.y,
          }
        : null;

    const cacheKey = canUseCache() ? buildCacheKey() : "";
    if (cacheKey && offscreenCanvas && offscreenCtx && cacheKey === lastCacheKey) {
      ctx.drawImage(offscreenCanvas, 0, 0);
      return;
    }

    const targetCtx = cacheKey ? getOffscreenContext() : ctx;
    draw(
      targetCtx,
      width,
      height,
      simState.simLinks,
      simNodes,
      angles,
      transform,
      overrides.nodeOpacity ?? simState.nodeOpacity,
      simState.linkOpacity,
      simState.dyingLinks,
      simState.dyingLinkOpacity,
      stableRender,
      animationTime,
      hoverId,
      overrides.bare ? undefined : particleSystem,
      overrides.bare ? null : blackHole,
      overrides.bare ? null : ghostNode,
      overrides.bare ? undefined : gravitySystem,
      canvasState.focusMode,
      hotkeysState.searchMatchIds,
      canvasState.highlightedLinkId,
      dragDropState.linkPreviewTarget,
      linkMousePos,
      overrides.fog ?? fogState.snapshot,
      hoveredNeighborIds,
      overrides.labeled ??
        computeLabeledNodeIds(simNodes, simState.simLinks, {
          hoveredId: hoverId,
          selectedId: canvasState.selectedNodeId,
          searchMatchIds: hotkeysState.searchMatchIds,
          zoomK: transform.k,
        }),
      depChain
    );
    drawFog(targetCtx, width, height, overrides.fog ?? fogState.snapshot);

    if (cacheKey) {
      lastCacheKey = cacheKey;
      ctx.drawImage(offscreenCanvas!, 0, 0);
    }
  }

  function scheduleRedraw() {
    needsRedraw = true;
  }

  // Backwards-compatible alias: outside callers schedule a frame,
  // actual rendering happens once per animation-frame loop.
  function redraw() {
    scheduleRedraw();
  }

  const eventContext: GraphCanvasEventContext = {
    get readonly() {
      return readonly;
    },
    get browser() {
      return browser;
    },
    isTechnicalNode: (nodeId) => isTechnicalNode(nodes, nodeId),
    getCanvas: () => canvas,
    getCtx: () => ctx,
    getWidth: () => width,
    getHeight: () => height,
    transform,
    dragState,
    dragDropState,
    simState,
    hotkeysState,
    get noteFormState() {
      return noteFormState;
    },
    get linkFormState() {
      return linkFormState;
    },
    zoomPanState,
    getGhostNode: () => ghostNode,
    getBlackHole: () => blackHole,
    getGravitySystem: () => gravitySystem,
    getHoveredNodeId: () => canvasState.hoveredNodeId,
    setHoveredNodeId: (id) => {
      canvasState.hoveredNodeId = id;
    },
    getHoveredLink: () => canvasState.hoveredLink,
    setHoveredLink: (link) => {
      canvasState.hoveredLink = link;
    },
    getTooltipPosition: () => canvasState.tooltipPosition,
    setTooltipPosition: (pos) => {
      canvasState.tooltipPosition = pos;
    },
    getFocusMode: () => canvasState.focusMode,
    setFocusMode: (v) => {
      canvasState.focusMode = v;
    },
    getSelectedNodeId: () => canvasState.selectedNodeId,
    setSelectedNodeId: (id) => {
      canvasState.selectedNodeId = id;
    },
    redraw,
    toggleFocus: () => canvasState.handleToggleFocus(redraw),
    openSearch: () => canvasState.handleOpenSearch(hotkeysState),
    closeSearch: () => canvasState.handleCloseSearch(hotkeysState, redraw),
    openHelp: () => canvasState.openHelpModal(hotkeysState),
    toggleHelp: () => {
      hotkeysState.showHelpModal = !hotkeysState.showHelpModal;
      hotkeysState.showHelpTooltip = false;
    },
    setGhostNode: (node) => {
      ghostNode = node;
    },
    get onNodeClick() {
      return (node: { id: string; title: string; type?: string }) => {
        if (isLightStyle()) flyToNode(node.id);
        onNodeClick?.(node);
      };
    },
    get onBackgroundClick() {
      return () => {
        if (isLightStyle()) {
          cameraFlight.flyBack();
          scheduleRedraw();
        }
        onBackgroundClick?.();
      };
    },
    get onNodeContextMenu() {
      return (node: { id: string; title: string; type?: string }, x: number, y: number) => {
        contextMenu = { visible: true, x, y, node };
        announceExclusiveOverlay("node-context-menu");
      };
    },
    get onNoteDelete() {
      return onNoteDelete;
    },
    get onSingularityDrop() {
      return onNoteDelete;
    },
    isOverSingularity: (clientX: number, clientY: number) => {
      if (!canvas || !blackHole) return false;
      const rect = canvas.getBoundingClientRect();
      const screenX = clientX - rect.left;
      const screenY = clientY - rect.top;
      return isPointOverBlackHole(screenX, screenY, blackHole);
    },
    setSingularityHovered: (hovered: boolean) => {
      blackHole.hovered = hovered;
    },
    getKeyLines: () => canvasState.hotkeyLines,
  };
</script>

<canvas
  bind:this={canvas}
  data-testid="graph-canvas"
  class={className}
  style="width: 100%; height: 100%; cursor: grab; background: transparent;"
></canvas>

<GraphNodeContextMenu
  x={contextMenu.x}
  y={contextMenu.y}
  visible={contextMenu.visible}
  node={contextMenu.node ?? undefined}
  onClose={() => (contextMenu = { ...contextMenu, visible: false })}
  onCreateChild={() => {
    if (contextMenu.node && onCreateChildNote) {
      onCreateChildNote(contextMenu.node);
    }
    contextMenu = { ...contextMenu, visible: false };
  }}
  onLinkTo={readonly || !onLinkCreate
    ? undefined
    : () => {
        if (contextMenu.node) {
          linkPicker = {
            visible: true,
            x: contextMenu.x,
            y: contextMenu.y,
            source: contextMenu.node,
          };
        }
        contextMenu = { ...contextMenu, visible: false };
      }}
  onViewDetails={() => {
    if (contextMenu.node) {
      if (onViewDetails) {
        onViewDetails(contextMenu.node);
      } else if (onNodeClick) {
        onNodeClick(contextMenu.node);
      }
      canvasState.selectedNodeId = contextMenu.node.id;
    }
    contextMenu = { ...contextMenu, visible: false };
  }}
/>

<LinkTargetPicker
  x={linkPicker.x}
  y={linkPicker.y}
  visible={linkPicker.visible}
  sourceId={linkPicker.source?.id ?? ""}
  {nodes}
  onSelect={(target) => {
    if (linkPicker.source) {
      openLinkForm(linkFormState, linkPicker.source.id, target.id, linkPicker.x, linkPicker.y);
      scheduleRedraw();
    }
  }}
  onClose={() => (linkPicker = { ...linkPicker, visible: false })}
/>

<!-- UI-LOAD-1: unobtrusive "N of M" progress while batches still arrive -->
{#if revealing}
  <div class="reveal-progress" data-testid="reveal-progress" aria-live="polite">
    {t("graph.revealProgress", { shown: revealShown, total: revealTotal })}
  </div>
{/if}

<!-- UI-GRAPH-1: one-button show/hide for model-suggested links -->
<button
  type="button"
  class="auto-links-toggle"
  class:active={graphStore.showAutoLinks}
  data-testid="auto-links-toggle"
  aria-pressed={graphStore.showAutoLinks}
  title={graphStore.showAutoLinks ? t("graph.autoLinks.hide") : t("graph.autoLinks.show")}
  onclick={() => {
    const enabling = !graphStore.showAutoLinks;
    graphStore.toggleAutoLinks();
    if (enabling) announceExclusiveOverlay("model-suggestions");
  }}
>
  ✦ {t("graph.autoLinks.toggle")}
</button>

{#if showLinkTypeLegend}
  <LinkTypeLegend
    bind:this={legendEl}
    bind:collapsed={legendCollapsed}
    hiddenTypes={graphStore.hiddenLinkTypes}
    minWeight={graphStore.minLinkWeight}
    showMinWeight={true}
    onToggle={(type) => graphStore.toggleLinkType(type)}
    onMinWeightChange={(value) => (graphStore.minLinkWeight = value)}
  />
{/if}

{#if isLightStyle() && !underList}
  <ClusterLegend
    clusters={clusters ?? []}
    readonly={readonly || graphView.mode === "community"}
    onRenamed={onClusterRenamed}
  />
{/if}

<GraphCanvasModals
  activeForm={noteFormState.showNoteForm ? "note" : linkFormState.showLinkForm ? "link" : null}
  bind:noteFormState
  bind:linkFormState
  onSave={(form) =>
    form === "note"
      ? createNote(noteFormState, {
          onNoteCreate,
          onFormClose: redraw,
        })
      : createLink(linkFormState, links, {
          onLinkCreate,
          onFormClose: redraw,
          onDuplicateWarning: (source, target, linkType, x, y) =>
            canvasState.showDuplicateWarning(source, target, linkType, x, y),
        })}
  onCancel={(form) =>
    form === "note"
      ? (closeNoteForm(noteFormState), redraw())
      : (closeLinkForm(linkFormState), redraw())}
/>

<GraphCanvasOverlay
  {canvas}
  {nodes}
  hoveredNodeId={canvasState.hoveredNodeId}
  hoveredLink={canvasState.hoveredLink}
  parallelInfo={hoveredParallelInfo}
  tooltipPosition={canvasState.tooltipPosition}
  duplicateWarning={canvasState.duplicateWarning}
  focusMode={canvasState.focusMode}
  fogWarning={fogWarningState.kind}
  showUndoToast={canvasState.showUndoToast}
  undoToastStage={canvasState.undoToastStage}
  {hotkeysState}
  onCloseSearch={() => canvasState.handleCloseSearch(hotkeysState, redraw)}
  onRestoreDeletedNode={() => canvasState.restoreDeletedNode(onNoteRestore)}
  onCancelUndo={canvasState.cancelUndo}
  onUpdateSearch={() => {
    updateSearch(hotkeysState, getSimulationNodes(simState));
    redraw();
  }}
  onLinkEdit={onLinkEdit ? () => canvasState.handleLinkEdit(onLinkEdit) : undefined}
  onLinkDelete={onLinkDelete ? () => canvasState.handleLinkDelete(onLinkDelete) : undefined}
  onLinkConfirm={onLinkConfirm ? () => canvasState.handleLinkConfirm(onLinkConfirm) : undefined}
/>
{#if hotkeysState.showHelpModal}
  <HelpHotkeysModal
    hotkeyLines={canvasState.hotkeyLines}
    {helpContent}
    onClose={() => canvasState.closeHelpModal(hotkeysState)}
  />
{/if}

<style>
  .auto-links-toggle {
    position: absolute;
    /* top-right corner at 16px belongs to the focus-mode indicator. */
    top: 56px;
    right: 16px;
    z-index: 20;
    padding: 6px 12px;
    border-radius: 999px;
    border: 1px solid var(--carbon-border, #2d2d3d);
    background: rgba(18, 18, 26, 0.85);
    color: var(--carbon-text-dim, #7a7a8e);
    font-size: 12px;
    cursor: pointer;
    backdrop-filter: blur(4px);
    transition:
      color 0.2s ease,
      border-color 0.2s ease,
      box-shadow 0.2s ease;
  }

  .auto-links-toggle.active {
    color: var(--carbon-text, #f0f0f5);
    border-color: rgba(139, 92, 246, 0.5);
    box-shadow: 0 0 10px rgba(139, 92, 246, 0.2);
  }

  .auto-links-toggle:hover {
    border-color: rgba(139, 92, 246, 0.7);
    color: var(--carbon-text, #f0f0f5);
  }

  .reveal-progress {
    position: absolute;
    bottom: 16px;
    left: 16px;
    z-index: 20;
    padding: 4px 10px;
    border-radius: 999px;
    background: rgba(18, 18, 26, 0.75);
    color: var(--carbon-text-dim, #7a7a8e);
    font-size: 12px;
    pointer-events: none;
  }
</style>

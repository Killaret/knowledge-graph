<script lang="ts">
  import { onMount } from "svelte";
  import { goto } from "$app/navigation";
  import { LinkType, GraphMode } from "$entities";
  import { graphStore } from "$shared/stores/graph.svelte";
  import { graphView, type GraphViewMode } from "$shared/stores/graph-view.svelte";
  import { formatMessage, getCurrentLocale } from "$shared/utils/i18n";
  import {
    announceExclusiveOverlay,
    EXCLUSIVE_OVERLAY_EVENT,
    shouldCloseExclusiveOverlay,
  } from "$shared/utils/exclusive-overlay";
  import { getSmartCreateAvailability } from "$shared/api/import";
  import { isGraph3DEnabled } from "$shared/config/config";
  import GraphStats from "$features/graph-ui/GraphStats.svelte";
  import LangSwitcher from "$components/atoms/LangSwitcher.svelte";

  const locale = getCurrentLocale();
  const t = (key: string, params?: Record<string, string | number>) =>
    formatMessage(key, locale, params);

  interface Filter {
    id: string;
    label: string;
    emoji: string;
    description?: string;
    example?: string;
  }

  interface Props {
    isAuthenticated: boolean;
    currentView: "graph" | "list" | "3d";
    layoutProvider?: "d3" | "graph-service";
    searchQuery?: string;
    selectedType?: string;
    typeFilters?: Filter[];
    typeCounts?: Record<string, number>;
    nodeCount?: number;
    linkCount?: number;
    onSearch?: (query: string) => void;
    onToggleView?: (view: "graph" | "list" | "3d") => void;
    onToggleLayoutProvider?: (provider: "d3" | "graph-service") => void;
    onFilter?: (type: string) => void;
    onNoteCreate?: () => void;
    onSmartCreate?: () => void;
    smartCreatePending?: boolean;
    smartCreateUnread?: boolean;
    onSignIn?: () => void;
    onRegister?: () => void;
    canvasController?: {
      focusMode: boolean;
      fogEnabled: boolean;
      resetView: () => void;
      openSearch: () => void;
      toggleFocus: () => void;
      toggleFog: () => void;
    };
    variant?: "docked" | "floating";
  }

  const {
    isAuthenticated,
    currentView,
    layoutProvider = "d3",
    searchQuery = "",
    selectedType = "all",
    typeFilters = [],
    typeCounts = {},
    nodeCount,
    linkCount,
    onSearch = () => {},
    onToggleView = () => {},
    onToggleLayoutProvider,
    onFilter = () => {},
    onNoteCreate,
    onSmartCreate,
    smartCreatePending = false,
    smartCreateUnread = false,
    onSignIn,
    onRegister,
    canvasController,
    variant = "docked",
  }: Props = $props();

  let typeDropdownOpen = $state(false);
  let linkDropdownOpen = $state(false);

  // SMART-CREATE-1: the button is active only while the Java listener writes
  // its Redis key — the bar asks on mount and then every 15 s.
  let smartCreateAvailable = $state(false);
  $effect(() => {
    if (!isAuthenticated || !onSmartCreate) {
      smartCreateAvailable = false;
      return;
    }
    let cancelled = false;
    const check = async () => {
      try {
        const res = await getSmartCreateAvailability();
        if (!cancelled) smartCreateAvailable = res.available;
      } catch {
        if (!cancelled) smartCreateAvailable = false;
      }
    };
    void check();
    const timer = setInterval(check, 15000);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  });

  // FREEZE-3D-1: the 3D toggle disappears while frontend.graph.3d.enabled=false.
  const viewOptions = $derived(
    (
      [
        { id: "graph", label: t("controls.view2D"), icon: "◯" },
        ...(isGraph3DEnabled() ? [{ id: "3d", label: t("controls.view3D"), icon: "△" }] : []),
        { id: "list", label: t("controls.viewList"), icon: "☰" },
      ] as const
    ).map((o) => ({ ...o })) as { id: "graph" | "list" | "3d"; label: string; icon: string }[]
  );

  const layoutOptions: { id: "d3" | "graph-service"; label: string; title: string }[] = [
    { id: "d3", label: t("controls.layoutD3"), title: t("controls.layoutD3Title") },
    {
      id: "graph-service",
      label: t("controls.layoutGraphService"),
      title: t("controls.layoutGraphServiceTitle"),
    },
  ];

  const linkTypes = $derived(LinkType.UI_TYPES);
  const hiddenLinkSet = $derived(new Set(graphStore.hiddenLinkTypes));
  const areAllLinkTypesVisible = $derived(graphStore.hiddenLinkTypes.length === 0);
  const areAllLinkTypesHidden = $derived(graphStore.hiddenLinkTypes.length === linkTypes.length);
  const graphMode = $derived(
    canvasController ? GraphMode.fromFocus(canvasController.focusMode) : GraphMode.normal()
  );

  function handleSearchInput(event: Event) {
    const value = (event.target as HTMLInputElement).value;
    onSearch(value);
  }

  function handleMinWeightInput(event: Event) {
    const value = Number((event.target as HTMLInputElement).value);
    graphStore.minLinkWeight = value;
  }

  function toggleLinkType(type: string) {
    graphStore.toggleLinkType(type);
  }

  function showAllLinkTypes() {
    graphStore.hiddenLinkTypes = [];
  }

  function hideAllLinkTypes() {
    graphStore.hiddenLinkTypes = linkTypes.map((lt) => lt.type);
  }

  function selectedTypeLabel(): string {
    const filter = typeFilters.find((f) => f.id === selectedType);
    return filter ? `${filter.emoji} ${filter.label}` : t("filter.all");
  }

  function toggleTypeDropdown() {
    const wasOpen = typeDropdownOpen;
    closeDropdowns();
    typeDropdownOpen = !wasOpen;
    if (typeDropdownOpen) announceExclusiveOverlay("type-filter-dropdown");
  }

  function toggleLinkDropdown() {
    const wasOpen = linkDropdownOpen;
    closeDropdowns();
    linkDropdownOpen = !wasOpen;
    if (linkDropdownOpen) announceExclusiveOverlay("link-types-dropdown");
  }

  onMount(() => {
    const closeForOtherOverlay = (event: Event) => {
      if (shouldCloseExclusiveOverlay("type-filter-dropdown", event)) typeDropdownOpen = false;
      if (shouldCloseExclusiveOverlay("link-types-dropdown", event)) linkDropdownOpen = false;
    };
    window.addEventListener(EXCLUSIVE_OVERLAY_EVENT, closeForOtherOverlay);
    return () => window.removeEventListener(EXCLUSIVE_OVERLAY_EVENT, closeForOtherOverlay);
  });

  function handleTypeSelect(type: string) {
    typeDropdownOpen = false;
    onFilter(type);
  }

  function handleLayoutToggle(provider: "d3" | "graph-service") {
    onToggleLayoutProvider?.(provider);
  }

  function closeDropdowns() {
    typeDropdownOpen = false;
    linkDropdownOpen = false;
  }
</script>

<div class="graph-top-bar graph-top-bar--{variant}" data-testid="graph-top-bar">
  <div class="left-cluster">
    {#if isAuthenticated}
      <a
        href="/"
        class="logo"
        onclick={(e: MouseEvent) => {
          e.preventDefault();
          goto("/");
        }}
      >
        <span class="logo-icon">🌌</span>
        <span class="logo-text">KG</span>
      </a>
    {/if}

    <GraphStats {nodeCount} {linkCount} />

    <div class="view-toggle" role="group" aria-label={t("cockpit.left.view")}>
      {#each viewOptions as option}
        <button
          type="button"
          class="top-bar-btn top-bar-btn--segment"
          class:active={currentView === option.id}
          aria-pressed={currentView === option.id}
          aria-label={option.label}
          onclick={() => onToggleView(option.id)}
          data-testid="view-toggle-{option.id}"
          title={option.label}
        >
          <span aria-hidden="true">{option.icon}</span>
          <span class="view-label">{option.label}</span>
        </button>
      {/each}
    </div>

    {#if isAuthenticated}
      <div
        class="view-toggle"
        role="group"
        aria-label={t("graphView.label")}
        data-testid="graph-view-toggle"
      >
        {#each ["personal", "community"] as mode}
          <button
            type="button"
            class="top-bar-btn top-bar-btn--segment"
            class:active={graphView.mode === mode}
            aria-pressed={graphView.mode === mode}
            onclick={() => (graphView.mode = mode as GraphViewMode)}
            data-testid="graph-view-{mode}"
          >
            {t(`graphView.${mode}`)}
          </button>
        {/each}
      </div>
    {/if}

    {#if currentView === "3d" && onToggleLayoutProvider}
      <div class="layout-toggle" role="group" aria-label={t("controls.layoutProviderTitle")}>
        {#each layoutOptions as option}
          <button
            type="button"
            class="top-bar-btn top-bar-btn--segment"
            class:active={layoutProvider === option.id}
            aria-pressed={layoutProvider === option.id}
            aria-label={option.label}
            onclick={() => handleLayoutToggle(option.id)}
            data-testid="layout-provider-{option.id}"
            title={option.title}
          >
            <span class="layout-label" aria-hidden="true">{option.label}</span>
          </button>
        {/each}
      </div>
    {/if}

    {#if isAuthenticated}
      <div class="search-box">
        <input
          type="text"
          class="top-bar-input"
          value={searchQuery}
          oninput={handleSearchInput}
          placeholder={t("search.placeholder")}
          aria-label={t("search.inputAriaLabel")}
          data-testid="top-bar-search-input"
        />
      </div>
    {/if}

    {#if isAuthenticated}
      <div class="dropdown">
        <button
          type="button"
          class="top-bar-btn"
          onclick={toggleTypeDropdown}
          aria-haspopup="listbox"
          aria-expanded={typeDropdownOpen}
          data-testid="type-dropdown-toggle"
        >
          <span class="type-label">{selectedTypeLabel()}</span>
          <span class="chevron">▼</span>
        </button>
        {#if typeDropdownOpen}
          <div class="dropdown-panel">
            {#each typeFilters as filter}
              <button
                type="button"
                class="dropdown-item"
                class:active={selectedType === filter.id}
                onclick={() => handleTypeSelect(filter.id)}
                data-testid="filter-chip-{filter.id}"
              >
                <span class="dropdown-item-icon">{filter.emoji}</span>
                <span class="dropdown-item-label">{filter.label}</span>
                {#if typeCounts[filter.id] !== undefined}
                  <span class="dropdown-count">
                    {typeCounts[filter.id]}
                  </span>
                {/if}
              </button>
            {/each}
          </div>
        {/if}
      </div>

      <div class="dropdown">
        <button
          type="button"
          class="top-bar-btn"
          onclick={toggleLinkDropdown}
          aria-haspopup="true"
          aria-expanded={linkDropdownOpen}
          aria-label={t("linkLegend.title")}
          data-testid="link-dropdown-toggle"
          title={t("linkLegend.title")}
        >
          <span class="link-label">{t("linkLegend.title")}</span>
          <span class="chevron">▼</span>
        </button>
        {#if linkDropdownOpen}
          <div class="dropdown-panel dropdown-panel--right">
            <div class="dropdown-actions">
              <button
                type="button"
                class="dropdown-action"
                disabled={areAllLinkTypesVisible}
                onclick={showAllLinkTypes}
                data-testid="link-types-show-all"
              >
                {t("linkLegend.showAll")}
              </button>
              <button
                type="button"
                class="dropdown-action"
                disabled={areAllLinkTypesHidden}
                onclick={hideAllLinkTypes}
                data-testid="link-types-hide-all"
              >
                {t("linkLegend.hideAll")}
              </button>
            </div>

            <div class="dropdown-section">
              <label for="top-bar-min-weight" class="dropdown-label">
                {t("linkLegend.minWeight", { weight: graphStore.minLinkWeight.toFixed(1) })}
              </label>
              <input
                id="top-bar-min-weight"
                type="range"
                min="0"
                max="1"
                step="0.1"
                value={graphStore.minLinkWeight}
                oninput={handleMinWeightInput}
                class="top-bar-range"
                data-testid="top-bar-min-weight"
              />
            </div>

            <div class="dropdown-list">
              {#each linkTypes as lt}
                <button
                  type="button"
                  class="dropdown-item"
                  class:active={!hiddenLinkSet.has(lt.type)}
                  onclick={() => toggleLinkType(lt.type)}
                  style="--type-color: {lt.color}"
                  data-testid="link-type-chip-{lt.type}"
                >
                  <span class="dropdown-line" style="background: {lt.color};"></span>
                  <span class="dropdown-item-icon">{lt.icon}</span>
                  <span class="dropdown-item-label">{lt.label}</span>
                </button>
              {/each}
            </div>
          </div>
        {/if}
      </div>
    {/if}

    {#if canvasController}
      <div class="canvas-controls" role="group" aria-label={t("cockpit.left.graphControls")}>
        <button
          type="button"
          class="top-bar-btn top-bar-btn--icon"
          onclick={canvasController.resetView}
          title={t("graphControls.resetView")}
          data-testid="top-bar-reset"
        >
          🔄
        </button>
        <button
          type="button"
          class="top-bar-btn top-bar-btn--icon"
          onclick={canvasController.openSearch}
          title={t("graphControls.search")}
          data-testid="top-bar-open-search"
        >
          🎯
        </button>
        <button
          type="button"
          class="top-bar-btn top-bar-btn--icon"
          class:active={graphMode.isFocus}
          style="border-color: {graphMode.borderColor}; color: {graphMode.textColor};"
          onclick={canvasController.toggleFocus}
          title={graphMode.label}
          data-testid="top-bar-focus"
          aria-pressed={graphMode.isFocus}
        >
          {graphMode.icon}
        </button>
        <button
          type="button"
          class="top-bar-btn top-bar-btn--icon"
          class:active={canvasController.fogEnabled}
          onclick={canvasController.toggleFog}
          title={t("graphOverlay.fogToggleTitle")}
          aria-label={t("graphOverlay.fogToggleTitle")}
          data-testid="top-bar-fog"
          aria-pressed={canvasController.fogEnabled}
        >
          <svg
            width="18"
            height="18"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <title>{t("graphOverlay.fogToggle")}</title>
            <path d="M18 10h-1.26A8 8 0 1 0 9 20h9a5 5 0 0 0 0-10z" />
            <path d="M6 14h12M7 18h10" />
          </svg>
        </button>
      </div>
    {/if}
  </div>

  <div class="right-cluster">
    <LangSwitcher variant="dark" />

    {#if isAuthenticated && onSmartCreate}
      <button
        type="button"
        class="smart-create-btn"
        class:smart-create-btn--disabled={!smartCreateAvailable}
        onclick={() => {
          if (smartCreateAvailable || smartCreatePending || smartCreateUnread) onSmartCreate();
        }}
        title={smartCreateAvailable
          ? t("import.smartCreateTitle")
          : t("import.smartCreateUnavailable")}
        data-testid="smart-create-button"
        aria-label={smartCreateAvailable
          ? t("import.smartCreateAria")
          : t("import.smartCreateUnavailable")}
        aria-disabled={!smartCreateAvailable}
      >
        <span class="smart-create-plus" aria-hidden="true">
          <svg
            width="14"
            height="14"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2.4"
          >
            <line x1="12" y1="5" x2="12" y2="19" />
            <line x1="5" y1="12" x2="19" y2="12" />
          </svg>
        </span>
        <span class="smart-create-tiles" aria-hidden="true">
          <span class="smart-tile">
            <svg
              width="9"
              height="9"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.4"
            >
              <line x1="4" y1="6" x2="20" y2="6" />
              <line x1="4" y1="12" x2="20" y2="12" />
              <line x1="4" y1="18" x2="14" y2="18" />
            </svg>
          </span>
          <span class="smart-tile">
            <svg
              width="9"
              height="9"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.4"
            >
              <path d="M10 14a5 5 0 0 0 7.07 0l2.83-2.83a5 5 0 0 0-7.07-7.07L11 6" />
              <path d="M14 10a5 5 0 0 0-7.07 0l-2.83 2.83a5 5 0 0 0 7.07 7.07L13 18" />
            </svg>
          </span>
          <span class="smart-tile">
            <svg
              width="9"
              height="9"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.4"
            >
              <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
              <polyline points="14 3 14 8 19 8" />
            </svg>
          </span>
        </span>
        {#if smartCreatePending}
          <span class="smart-create-waiting" data-testid="smart-create-waiting"></span>
        {:else if smartCreateUnread}
          <span class="smart-create-badge" data-testid="smart-create-badge">1</span>
        {/if}
      </button>
    {/if}

    {#if isAuthenticated && onNoteCreate}
      <button
        type="button"
        class="create-btn"
        onclick={() => onNoteCreate()}
        title={t("controls.createTitle")}
        data-testid="create-note-button"
        aria-label={t("controls.createAria")}
      >
        <svg
          width="20"
          height="20"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
        >
          <line x1="12" y1="5" x2="12" y2="19" />
          <line x1="5" y1="12" x2="19" y2="12" />
        </svg>
      </button>
    {:else if !isAuthenticated}
      {#if onSignIn}
        <button
          type="button"
          class="top-bar-btn top-bar-btn--ghost"
          onclick={onSignIn}
          data-testid="top-bar-sign-in"
        >
          {t("auth.signInButton")}
        </button>
      {/if}
      {#if onRegister}
        <button
          type="button"
          class="top-bar-btn top-bar-btn--primary"
          onclick={onRegister}
          data-testid="top-bar-register"
        >
          {t("auth.registerButton")}
        </button>
      {/if}
    {/if}

    {#if isAuthenticated}
      <div
        class="notifications-space"
        data-testid="notifications-layout-space"
        aria-hidden="true"
      ></div>
    {/if}
  </div>
</div>

<style>
  .notifications-space {
    flex: 0 0 48px;
    width: 48px;
    height: 1px;
  }

  .graph-top-bar {
    display: flex;
    flex-wrap: nowrap;
    gap: clamp(6px, 0.7vw, 10px);
    align-items: center;
    padding: clamp(6px, 0.8vw, 8px) clamp(10px, 1.2vw, 14px);
    background:
      linear-gradient(135deg, var(--carbon-graphene) 0%, rgba(18, 18, 26, 0.92) 100%),
      radial-gradient(circle at 80% 20%, var(--carbon-hex-fill) 0%, transparent 60%);
    border: 1px solid var(--carbon-border);
    border-radius: 14px;
    color: var(--carbon-text);
    font-size: clamp(12px, 0.9vw, 14px);
    z-index: 60;
    width: fit-content;
    max-width: calc(100% - 32px);
    box-shadow:
      var(--carbon-shadow),
      0 0 24px rgba(139, 92, 246, 0.08);
    backdrop-filter: blur(10px);
    box-sizing: border-box;
  }

  .graph-top-bar--floating {
    position: relative;
    background:
      linear-gradient(135deg, var(--carbon-graphene) 0%, rgba(18, 18, 26, 0.92) 100%),
      radial-gradient(circle at 80% 20%, var(--carbon-hex-fill) 0%, transparent 60%);
    border: 1px solid var(--carbon-border);
    border-radius: 14px;
    box-shadow:
      var(--carbon-shadow),
      0 0 24px rgba(139, 92, 246, 0.08);
    backdrop-filter: blur(10px);
  }

  .graph-top-bar--docked {
    background: transparent;
    border: none;
    border-radius: 0;
    box-shadow: none;
    backdrop-filter: none;
    padding: 8px 16px;
    width: 100%;
    max-width: none;
    z-index: auto;
  }

  /* Floating (public) variant: keep the bar within the viewport and allow
   * clusters to wrap instead of overflowing off-screen. */
  .graph-top-bar--floating {
    width: 100%;
    flex-wrap: wrap;
    justify-content: center;
  }

  .graph-top-bar--floating .left-cluster,
  .graph-top-bar--floating .right-cluster {
    flex: 0 0 auto;
    flex-wrap: wrap;
    justify-content: center;
  }

  .graph-top-bar--floating .right-cluster {
    margin-left: 0;
  }

  .left-cluster,
  .right-cluster {
    display: flex;
    flex-wrap: nowrap;
    gap: clamp(6px, 0.7vw, 10px);
    align-items: center;
  }

  .left-cluster {
    min-width: 0;
    flex: 1 1 auto;
  }

  .right-cluster {
    margin-left: auto;
    flex-shrink: 0;
    flex: 0 0 auto;
    padding-left: clamp(6px, 0.8vw, 12px);
  }

  .logo {
    display: flex;
    align-items: center;
    gap: 6px;
    text-decoration: none;
    color: #2dd4bf;
    font-weight: 700;
    letter-spacing: 0.05em;
    font-size: 15px;
    flex-shrink: 0;
  }

  .logo-icon {
    font-size: 20px;
  }

  .view-toggle,
  .layout-toggle,
  .canvas-controls {
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    gap: 4px;
  }

  .canvas-controls {
    margin-right: clamp(4px, 0.5vw, 8px);
  }

  .top-bar-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: clamp(4px, 0.4vw, 6px);
    padding: clamp(5px, 0.6vw, 7px) clamp(8px, 1vw, 12px);
    background: var(--carbon-hex-fill);
    border: 1px solid var(--carbon-border);
    border-radius: 10px;
    color: var(--carbon-text);
    font-size: clamp(11px, 0.85vw, 13px);
    cursor: pointer;
    white-space: nowrap;
    transition: all 0.2s ease;
    flex-shrink: 0;
  }

  .top-bar-btn:hover {
    background: rgba(139, 92, 246, 0.08);
    border-color: var(--carbon-border-active);
  }

  .top-bar-btn.active,
  .top-bar-btn[aria-pressed="true"] {
    background: rgba(245, 158, 11, 0.12);
    border-color: var(--carbon-glow-amber);
    color: var(--carbon-glow-amber);
    box-shadow: var(--carbon-glow-amber);
  }

  .top-bar-btn--icon {
    padding: 7px;
    width: 34px;
    height: 34px;
    box-sizing: border-box;
    overflow: hidden;
  }

  .top-bar-btn--icon :global(svg) {
    display: block;
    width: 100%;
    height: 100%;
    flex-shrink: 0;
  }

  .top-bar-btn--primary {
    background: linear-gradient(135deg, rgba(34, 211, 238, 0.18) 0%, rgba(139, 92, 246, 0.18) 100%);
    border-color: rgba(34, 211, 238, 0.4);
    color: var(--carbon-glow-cyan);
  }

  .top-bar-btn--primary:hover {
    background: linear-gradient(135deg, rgba(34, 211, 238, 0.28) 0%, rgba(139, 92, 246, 0.28) 100%);
    border-color: rgba(34, 211, 238, 0.6);
  }

  .top-bar-btn--ghost {
    background: transparent;
    border-color: transparent;
    color: var(--carbon-text-muted);
  }

  .top-bar-btn--ghost:hover {
    background: var(--carbon-hex-fill);
    border-color: var(--carbon-border);
    color: var(--carbon-text);
  }

  .create-btn {
    width: 34px;
    height: 34px;
    border: none;
    border-radius: 50%;
    background: rgba(45, 212, 191, 0.15);
    color: #2dd4bf;
    cursor: pointer;
    display: flex;
    align-items: center;
    justify-content: center;
    transition: background 0.2s ease;
  }

  .create-btn:hover {
    background: rgba(45, 212, 191, 0.25);
  }

  /* SMART-CREATE-1: pill left of «＋» — plus in the create teal, three
   * source tiles in a violet outline (mockup variant A). */
  .smart-create-btn {
    position: relative;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 34px;
    padding: 0 9px;
    border: 1px solid rgba(139, 92, 246, 0.45);
    border-radius: 999px;
    background: rgba(139, 92, 246, 0.08);
    cursor: pointer;
    transition: all 0.2s ease;
  }

  .smart-create-btn:hover {
    background: rgba(139, 92, 246, 0.16);
    border-color: rgba(139, 92, 246, 0.65);
  }

  .smart-create-plus {
    display: inline-flex;
    color: #2dd4bf;
  }

  .smart-create-tiles {
    display: inline-flex;
    gap: 3px;
  }

  .smart-tile {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 14px;
    height: 14px;
    border: 1px solid rgba(139, 92, 246, 0.6);
    border-radius: 3px;
    color: rgba(167, 139, 250, 0.95);
  }

  .smart-create-btn--disabled {
    border-color: var(--carbon-border);
    background: var(--carbon-hex-fill);
    cursor: default;
  }

  .smart-create-btn--disabled .smart-create-plus,
  .smart-create-btn--disabled .smart-tile {
    color: var(--carbon-text-dim);
    border-color: var(--carbon-border);
  }

  .smart-create-waiting {
    position: absolute;
    top: -3px;
    right: -3px;
    width: 10px;
    height: 10px;
    border: 2px solid var(--carbon-graphite);
    border-top-color: #2dd4bf;
    border-radius: 50%;
    animation: smart-spin 0.9s linear infinite;
  }

  .smart-create-badge {
    position: absolute;
    top: -5px;
    right: -5px;
    min-width: 15px;
    height: 15px;
    padding: 0 3px;
    border-radius: 999px;
    background: #2dd4bf;
    color: #08110f;
    font-size: 10px;
    font-weight: 700;
    line-height: 15px;
    text-align: center;
    box-sizing: border-box;
  }

  @keyframes smart-spin {
    to {
      transform: rotate(360deg);
    }
  }

  .top-bar-input {
    width: clamp(110px, 12vw, 180px);
    min-width: 0;
    padding: 7px 10px;
    background: var(--carbon-black);
    border: 1px solid var(--carbon-border);
    border-radius: 10px;
    color: var(--carbon-text);
    font-size: 13px;
    outline: none;
    transition: all 0.2s ease;
  }

  .top-bar-input::placeholder {
    color: var(--carbon-text-dim);
  }

  .top-bar-input:focus {
    border-color: var(--carbon-glow-cyan);
    box-shadow: 0 0 0 3px rgba(34, 211, 238, 0.1);
    background: var(--carbon-graphite);
  }

  .top-bar-range {
    width: 100%;
    accent-color: var(--carbon-glow-amber);
  }

  .search-box {
    position: relative;
  }

  .dropdown {
    position: relative;
  }

  .chevron {
    margin-left: 4px;
    opacity: 0.7;
    font-size: 10px;
  }

  .dropdown-panel {
    position: absolute;
    top: calc(100% + 6px);
    left: 0;
    min-width: 200px;
    max-height: 320px;
    overflow-y: auto;
    background: var(--carbon-c70);
    border: 1px solid var(--carbon-border);
    border-radius: 12px;
    padding: 8px;
    display: flex;
    flex-direction: column;
    gap: 4px;
    box-shadow:
      var(--carbon-shadow),
      0 0 30px rgba(139, 92, 246, 0.1);
    z-index: 70;
  }

  .dropdown-panel--right {
    left: auto;
    right: 0;
    min-width: 240px;
  }

  .dropdown-item {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 8px 10px;
    background: transparent;
    border: none;
    border-radius: 8px;
    color: var(--carbon-text);
    font-size: 13px;
    text-align: left;
    cursor: pointer;
    transition: all 0.15s ease;
  }

  .dropdown-item:hover {
    background: rgba(139, 92, 246, 0.08);
  }

  .dropdown-item.active {
    background: rgba(245, 158, 11, 0.12);
    border-color: var(--carbon-glow-amber);
    color: var(--carbon-glow-amber);
  }

  .dropdown-item-icon {
    width: 18px;
    text-align: center;
  }

  .dropdown-item-label {
    flex: 1;
    text-align: left;
  }

  .dropdown-count {
    padding: 2px 8px;
    background: var(--carbon-hex-fill);
    border: 1px solid var(--carbon-border);
    border-radius: 10px;
    font-size: 11px;
    color: var(--carbon-text-muted);
  }

  .dropdown-line {
    width: 20px;
    height: 3px;
    border-radius: 2px;
    flex-shrink: 0;
  }

  .dropdown-actions {
    display: flex;
    gap: 8px;
  }

  .dropdown-action {
    flex: 1;
    padding: 6px 8px;
    background: var(--carbon-hex-fill);
    border: 1px solid var(--carbon-border);
    border-radius: 8px;
    color: var(--carbon-text-muted);
    font-size: 12px;
    cursor: pointer;
    transition: all 0.15s ease;
  }

  .dropdown-action:hover:not(:disabled) {
    background: rgba(139, 92, 246, 0.1);
    border-color: var(--carbon-border-active);
    color: var(--carbon-text);
  }

  .dropdown-action:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }

  .dropdown-section {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 4px;
    border-bottom: 1px solid var(--carbon-border);
    border-top: 1px solid var(--carbon-border);
  }

  .dropdown-label {
    font-size: 11px;
    color: var(--carbon-text-muted);
  }

  .dropdown-list {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  /* Responsive label hiding */
  .view-label,
  .layout-label,
  .type-label,
  .link-label {
    display: inline;
  }

  /* Large tablets / small laptops */
  @media (max-width: 1320px) {
    .graph-top-bar {
      gap: 6px;
      padding: 6px 10px;
    }

    .view-label,
    .layout-label {
      display: none;
    }

    .top-bar-btn {
      padding: 6px 10px;
      font-size: 12px;
    }

    .top-bar-input {
      width: clamp(90px, 10vw, 120px);
    }

    /* Keep long auth action buttons from pushing the whole bar off-screen */
    .right-cluster .top-bar-btn {
      max-width: 120px;
      overflow: hidden;
      text-overflow: ellipsis;
    }
  }

  /* Tablets */
  @media (max-width: 860px) {
    .graph-top-bar {
      flex-wrap: wrap;
      justify-content: center;
      gap: 5px;
      padding: 6px 8px;
    }

    .left-cluster,
    .right-cluster {
      flex-wrap: wrap;
      justify-content: center;
    }

    .right-cluster {
      margin-left: 0;
      flex-basis: auto;
    }

    .top-bar-input {
      width: 120px;
    }

    .link-label {
      display: none;
    }
  }

  /* Mobile */
  @media (max-width: 640px) {
    .graph-top-bar {
      padding: 6px 8px;
      gap: 5px;
      max-width: calc(100% - 16px);
      border-radius: 12px;
    }

    .left-cluster,
    .right-cluster {
      gap: 5px;
    }

    .top-bar-input {
      width: 100px;
    }

    .top-bar-btn {
      padding: 5px 8px;
      font-size: 11px;
    }

    .top-bar-btn--icon {
      padding: 5px;
      width: 28px;
      height: 28px;
    }

    .type-label {
      display: none;
    }

    .dropdown-panel {
      left: 0;
      right: auto;
      min-width: 180px;
    }

    .dropdown-panel--right {
      left: auto;
      right: 0;
    }
  }

  /* Small mobile */
  @media (max-width: 420px) {
    .graph-top-bar {
      border-radius: 10px;
    }

    .top-bar-btn {
      padding: 5px 6px;
      font-size: 10px;
    }

    .top-bar-input {
      width: 85px;
      padding: 5px 6px;
    }
  }
</style>

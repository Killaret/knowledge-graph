import type { GraphData } from "$shared/api/graph";
import { isGraph3DEnabled } from "$shared/config/config";

/**
 * Cross-view graph UI state shared between 2D canvas, 3D viewer and list view.
 *
 * This store intentionally holds only primitives / DTOs from the shared layer
 * so it can be imported by any FSD layer without pulling in entities or features.
 */
export interface GraphUIState {
  selectedNodeId: string | null;
  searchQuery: string;
  selectedType: string;
  currentView: "graph" | "list" | "3d";
  graphData: GraphData;
  hoveredNodeId: string | null;
  /** Link types that are currently hidden from the graph. Empty = all visible. */
  hiddenLinkTypes: string[];
  minLinkWeight: number;
  /** Model-suggested (source_type "gamma") links visible. UI-GRAPH-1: one-button toggle. */
  showAutoLinks: boolean;
  /** P11-4: legend filter "only this cluster" — null shows every cluster.
   * A view concern only: the filter never removes data anywhere. */
  clusterFilterId: string | null;
  /** P11-4: the cluster layer toggle hides clouds and names, never the data. */
  clusterLayerVisible: boolean;
}

function createGraphStore(initial: Partial<GraphUIState> = {}) {
  let selectedNodeId = $state<string | null>(initial.selectedNodeId ?? null);
  let searchQuery = $state(initial.searchQuery ?? "");
  let selectedType = $state(initial.selectedType ?? "all");
  let currentView = $state<"graph" | "list" | "3d">(initial.currentView ?? "graph");
  let graphData = $state<GraphData>(initial.graphData ?? { nodes: [], links: [] });
  let hoveredNodeId = $state<string | null>(initial.hoveredNodeId ?? null);
  let hiddenLinkTypes = $state<string[]>(initial.hiddenLinkTypes ?? []);
  let minLinkWeight = $state(initial.minLinkWeight ?? 0);
  let showAutoLinks = $state(initial.showAutoLinks ?? true);
  let clusterFilterId = $state<string | null>(initial.clusterFilterId ?? null);
  let clusterLayerVisible = $state(initial.clusterLayerVisible ?? true);

  return {
    get selectedNodeId() {
      return selectedNodeId;
    },
    set selectedNodeId(value: string | null) {
      selectedNodeId = value;
    },

    get searchQuery() {
      return searchQuery;
    },
    set searchQuery(value: string) {
      searchQuery = value;
    },

    get selectedType() {
      return selectedType;
    },
    set selectedType(value: string) {
      selectedType = value;
    },

    get currentView() {
      // FREEZE-3D-1: a remembered "3d" view opens as "graph" while 3D is frozen.
      // Normalization lives only in the getter: writes keep the raw value,
      // reads always answer the view that is actually allowed.
      return currentView === "3d" && !isGraph3DEnabled() ? "graph" : currentView;
    },
    set currentView(value: "graph" | "list" | "3d") {
      currentView = value;
    },

    get graphData() {
      return graphData;
    },
    set graphData(value: GraphData) {
      graphData = value;
    },

    get hoveredNodeId() {
      return hoveredNodeId;
    },
    set hoveredNodeId(value: string | null) {
      hoveredNodeId = value;
    },

    get hiddenLinkTypes() {
      return hiddenLinkTypes;
    },
    set hiddenLinkTypes(value: string[]) {
      hiddenLinkTypes = value;
    },

    get minLinkWeight() {
      return minLinkWeight;
    },
    set minLinkWeight(value: number) {
      minLinkWeight = value;
    },

    get showAutoLinks() {
      return showAutoLinks;
    },
    set showAutoLinks(value: boolean) {
      showAutoLinks = value;
    },

    toggleAutoLinks() {
      showAutoLinks = !showAutoLinks;
    },

    get clusterFilterId() {
      return clusterFilterId;
    },
    set clusterFilterId(value: string | null) {
      clusterFilterId = value;
    },

    /** P11-4: click a cluster in the legend to isolate it, click again to
     * release the filter. Never deletes data — the canvas hides the rest. */
    toggleClusterFilter(id: string) {
      clusterFilterId = clusterFilterId === id ? null : id;
    },

    clearClusterFilter() {
      clusterFilterId = null;
    },

    get clusterLayerVisible() {
      return clusterLayerVisible;
    },
    set clusterLayerVisible(value: boolean) {
      clusterLayerVisible = value;
    },

    toggleClusterLayer() {
      clusterLayerVisible = !clusterLayerVisible;
    },

    /** Toggle whether a link type is hidden from the graph. */
    toggleLinkType(type: string) {
      if (hiddenLinkTypes.includes(type)) {
        hiddenLinkTypes = hiddenLinkTypes.filter((t) => t !== type);
      } else {
        hiddenLinkTypes = [...hiddenLinkTypes, type];
      }
    },

    selectNode(id: string | null) {
      selectedNodeId = id;
    },

    clearSearch() {
      searchQuery = "";
    },

    reset() {
      selectedNodeId = null;
      searchQuery = "";
      selectedType = "all";
      currentView = "graph";
      graphData = { nodes: [], links: [] };
      hoveredNodeId = null;
      hiddenLinkTypes = [];
      minLinkWeight = 0;
      showAutoLinks = true;
      clusterFilterId = null;
    },
  };
}

export const graphStore = createGraphStore();

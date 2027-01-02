// PreloadService - фоновая предзагрузка данных для ускорения первого взаимодействия после входа
import { browser } from "$app/env";
import { isAuthenticated } from "$shared/stores/auth-session.svelte";
import { graphView } from "$shared/stores/graph-view.svelte";
import {
  getFullGraphData,
  getGraphDelta,
  normalizeNode,
  normalizeLink,
  type GraphData,
  type GraphDeltaData,
} from "$shared/api/graph";

// Типы для кэшированных данных
interface PreloadedGraphData {
  data: GraphData;
  timestamp: number;
  ttl: number; // Time to live в миллисекундах
  lastHash?: string; // Layout hash from graph-service for delta updates
  delta?: GraphDeltaData; // Delta for incremental updates
  // True when the data was fetched via the public endpoint while anonymous.
  // Such a cache must never be served to an authenticated session: it would
  // silently downgrade the scene to the public subset after login.
  isPublic?: boolean;
  scopeKey: string;
}

interface PreloadedAchievementsData {
  achievements: Array<{
    id: string;
    code: string;
    title: string;
    description: string;
    icon: string;
    points: number;
    earned: boolean;
    is_hidden: boolean;
  }>;
  timestamp: number;
  ttl: number;
}

// Класс для управления предзагрузкой
class PreloadServiceClass {
  private static instance: PreloadServiceClass;
  private preloadedGraph: PreloadedGraphData | null = null;
  private preloadedAchievements: PreloadedAchievementsData | null = null;
  private isPreloading: boolean = false;
  private preloadPromise: Promise<void> | null = null;
  private graphGeneration = 0;

  // TTL для кэша (5 минут для графа)
  private readonly GRAPH_TTL = 5 * 60 * 1000;

  private constructor() {}

  public static getInstance(): PreloadServiceClass {
    if (!PreloadServiceClass.instance) {
      PreloadServiceClass.instance = new PreloadServiceClass();
    }
    return PreloadServiceClass.instance;
  }

  /**
   * Запускает фоновую предзагрузку данных, если пользователь не аутентифицирован
   */
  public async startPreload(): Promise<void> {
    if (this.preloadPromise) {
      return this.preloadPromise;
    }

    if (!browser || this.isPreloading || isAuthenticated()) {
      return;
    }

    this.isPreloading = true;
    this.preloadPromise = this.performPreload();

    try {
      await this.preloadPromise;
    } finally {
      this.isPreloading = false;
      this.preloadPromise = null;
    }
  }

  public async preloadAuthenticatedGraph(): Promise<void> {
    if (this.preloadPromise) {
      // An in-flight guest preload resolves with public data; it must not
      // satisfy the authenticated cache. Wait for it, then run our own fetch
      // unless that in-flight call already produced authenticated data.
      await this.preloadPromise;
      if (
        this.preloadedGraph &&
        !this.preloadedGraph.isPublic &&
        this.preloadedGraph.scopeKey === graphView.scopeKey
      ) {
        return;
      }
    }

    if (!browser || this.isPreloading || !isAuthenticated()) {
      return;
    }

    this.isPreloading = true;
    this.preloadPromise = this.performAuthenticatedPreload();

    try {
      await this.preloadPromise;
    } finally {
      this.isPreloading = false;
      this.preloadPromise = null;
    }
  }

  /**
   * Выполняет фактическую предзагрузку данных для гостя
   */
  private async performPreload(): Promise<void> {
    if (import.meta.env.DEV) {
      console.log("[PreloadService] Starting background preload...");
    }

    try {
      await this.preloadGraph();

      if (import.meta.env.DEV) {
        console.log("[PreloadService] Graph preloaded successfully");
      }
    } catch (error) {
      if (import.meta.env.DEV) {
        console.warn("[PreloadService] Preload completed with errors:", error);
      }
    }
  }

  /**
   * Выполняет предзагрузку данных графа для аутентифицированного пользователя
   */
  private async performAuthenticatedPreload(): Promise<void> {
    if (import.meta.env.DEV) {
      console.log("[PreloadService] Starting authenticated graph preload...");
    }

    const scopeKey = graphView.scopeKey;
    const mode = graphView.mode;
    const generation = this.graphGeneration;

    try {
      const graphData = await getFullGraphData(undefined, undefined, undefined, mode);

      if (graphView.scopeKey !== scopeKey || this.graphGeneration !== generation) {
        return;
      }

      this.preloadedGraph = {
        data: graphData,
        timestamp: Date.now(),
        ttl: this.GRAPH_TTL,
        lastHash: graphData.hash,
        isPublic: false,
        scopeKey,
      };
    } catch (error) {
      if (import.meta.env.DEV) {
        console.error("[PreloadService] Error during authenticated graph preload:", error);
      }
      throw error;
    }
  }

  /**
   * Предзагружает данные графа
   */
  private async preloadGraph(): Promise<void> {
    const scopeKey = graphView.scopeKey;
    const mode = graphView.mode;
    const generation = this.graphGeneration;

    try {
      const graphData = await getFullGraphData(undefined, undefined, undefined, mode);

      if (graphView.scopeKey !== scopeKey || this.graphGeneration !== generation) {
        return;
      }

      this.preloadedGraph = {
        data: graphData,
        timestamp: Date.now(),
        ttl: this.GRAPH_TTL,
        lastHash: graphData.hash,
        isPublic: true,
        scopeKey,
      };
      if (import.meta.env.DEV) {
        console.log("[PreloadService] Public graph preloaded successfully");
      }
    } catch (error) {
      if (import.meta.env.DEV) {
        console.error("[PreloadService] Error preloading public graph:", error);
      }
      throw error;
    }
  }

  /**
   * Сохраняет данные графа, полученные извне (например, из +page.svelte), в кэш.
   * Сохраняет timestamp, TTL и lastHash из graphData.hash для дальнейших дельта-обновлений.
   */
  public seedGraph(
    graphData: GraphData,
    scopeKey = graphView.scopeKey,
    generation = this.graphGeneration
  ): void {
    if (graphView.scopeKey !== scopeKey || this.graphGeneration !== generation) {
      return;
    }
    this.preloadedGraph = {
      data: graphData,
      timestamp: Date.now(),
      ttl: this.GRAPH_TTL,
      lastHash: graphData.hash,
      isPublic: !isAuthenticated(),
      scopeKey,
    };
  }

  /**
   * Запрашивает дельта-обновление графа от graph-service и применяет его
   * к сохранённым предзагруженным данным.
   */
  public async updateWithDelta(): Promise<GraphDeltaData | null> {
    const cached = this.getPreloadedGraphData();
    const scopeKey = graphView.scopeKey;
    if (graphView.mode !== "personal" || !isAuthenticated() || !cached?.lastHash) {
      return null;
    }

    try {
      const delta = await getGraphDelta(cached.lastHash);

      if (this.preloadedGraph !== cached || graphView.scopeKey !== scopeKey) {
        return null;
      }

      if (delta.resync) {
        // The server no longer remembers our version — replace the cached
        // graph wholesale instead of merging a partial delta.
        const fresh = await getFullGraphData(undefined, undefined, undefined, graphView.mode);
        if (this.preloadedGraph !== cached || graphView.scopeKey !== scopeKey) {
          return null;
        }
        this.preloadedGraph = {
          data: fresh,
          timestamp: Date.now(),
          ttl: this.GRAPH_TTL,
          lastHash: fresh.hash,
          isPublic: false,
          scopeKey,
        };
        return delta;
      }

      this.applyDelta(delta);
      this.preloadedGraph.delta = delta;
      if (delta.current_hash) {
        this.preloadedGraph.lastHash = delta.current_hash;
        this.preloadedGraph.data.hash = delta.current_hash;
      }
      this.preloadedGraph.timestamp = Date.now();
      return delta;
    } catch (error) {
      if (import.meta.env.DEV) {
        console.warn("[PreloadService] Failed to update graph with delta:", error);
      }
      return null;
    }
  }

  /**
   * Применяет дельта-обновление к сохранённому графу.
   */
  private applyDelta(delta: GraphDeltaData): void {
    if (!this.preloadedGraph) return;

    const data = this.preloadedGraph.data;

    const nodeMap = new Map(data.nodes.map((n) => [n.id, n]));
    for (const node of delta.added_nodes || []) {
      nodeMap.set(node.id, normalizeNode(node));
    }
    for (const node of delta.updated_nodes || []) {
      const existing = nodeMap.get(node.id);
      nodeMap.set(node.id, { ...existing, ...normalizeNode(node) });
    }
    for (const id of delta.removed_nodes || []) {
      nodeMap.delete(id);
    }
    data.nodes = Array.from(nodeMap.values());

    const linkKey = (link: { source: string; target: string; link_type?: string }) =>
      `${link.source}:${link.target}:${link.link_type ?? "related"}`;
    const linkMap = new Map(data.links.map((l) => [linkKey(l), l]));
    for (const link of delta.added_links || []) {
      linkMap.set(linkKey(link), normalizeLink(link));
    }
    for (const link of delta.removed_links || []) {
      linkMap.delete(linkKey(link));
    }
    data.links = Array.from(linkMap.values());

    // P11-4: cluster metadata travels in its own lists — membership is on the
    // nodes, identity/name/color/size is here. Renames arrive as
    // updated_clusters and must land without a full reload.
    const mergeClusters = <T extends { id: string }>(
      current: T[] | undefined,
      added: T[] | undefined,
      updated: T[] | undefined,
      removed: string[] | undefined
    ): T[] | undefined => {
      if (!added?.length && !updated?.length && !removed?.length) return current;
      const map = new Map((current ?? []).map((c) => [c.id, c]));
      for (const id of removed ?? []) map.delete(id);
      for (const c of added ?? []) map.set(c.id, c);
      for (const c of updated ?? []) {
        const existing = map.get(c.id);
        map.set(c.id, { ...existing, ...c });
      }
      return Array.from(map.values());
    };
    data.clusters = mergeClusters(
      data.clusters,
      delta.added_clusters,
      delta.updated_clusters,
      delta.removed_clusters
    );
    data.subclusters = mergeClusters(
      data.subclusters,
      delta.added_subclusters,
      delta.updated_subclusters,
      delta.removed_subclusters
    );
  }

  /**
   * Получает предзагруженные данные графа, если они актуальны
   */
  public getPreloadedGraphData(): PreloadedGraphData | null {
    if (!this.preloadedGraph) {
      return null;
    }

    if (this.preloadedGraph.scopeKey !== graphView.scopeKey) {
      this.preloadedGraph = null;
      return null;
    }

    // A public graph must not be served to an authenticated caller: it is a
    // subset of the user's data and would render the anonymous scene.
    if (this.preloadedGraph.isPublic && isAuthenticated()) {
      return null;
    }

    const now = Date.now();
    if (now - this.preloadedGraph.timestamp > this.preloadedGraph.ttl) {
      this.preloadedGraph = null;
      return null;
    }

    return this.preloadedGraph;
  }

  public getPreloadedGraph(): GraphData | null {
    const data = this.getPreloadedGraphData()?.data;
    if (!data) return null;
    // Delta application mutates the cache in place. Consumers store this value
    // in Svelte state, so hand them a fresh top-level object/array identity;
    // otherwise only the first delta is visible to the reactive graph props.
    return {
      ...data,
      nodes: [...data.nodes],
      links: [...data.links],
      clusters: data.clusters ? [...data.clusters] : undefined,
      subclusters: data.subclusters ? [...data.subclusters] : undefined,
    };
  }

  public getPreloadedGraphDelta(): GraphDeltaData | null {
    return this.getPreloadedGraphData()?.delta ?? null;
  }

  /**
   * Получает предзагруженные данные достижений, если они актуальны
   */
  public getPreloadedAchievements(): Array<{
    id: string;
    code: string;
    title: string;
    description: string;
    icon: string;
    points: number;
    earned: boolean;
    is_hidden: boolean;
  }> | null {
    if (!this.preloadedAchievements) {
      return null;
    }

    const now = Date.now();
    if (now - this.preloadedAchievements.timestamp > this.preloadedAchievements.ttl) {
      // Кэш устарел
      this.preloadedAchievements = null;
      return null;
    }

    return this.preloadedAchievements.achievements;
  }

  /**
   * Проверяет,正在进行 ли предзагрузка
   */
  public isPreloadingData(): boolean {
    return this.isPreloading;
  }

  /**
   * Проверяет, есть ли предзагруженные данные
   */
  public hasPreloadedData(): boolean {
    return !!(this.getPreloadedGraphData() || this.preloadedAchievements);
  }

  /**
   * Очищает весь кэш (вызывается при выходе)
   */
  public clearCache(): void {
    if (import.meta.env.DEV) {
      console.log("[PreloadService] Clearing preload cache...");
    }
    this.graphGeneration += 1;
    this.preloadedGraph = null;
    this.preloadedAchievements = null;
  }

  /**
   * Инвалидирует только кэш графа
   */
  public invalidateGraphCache(): void {
    this.graphGeneration += 1;
    this.preloadedGraph = null;
  }

  /**
   * Инвалидирует только кэш достижений
   */
  public invalidateAchievementsCache(): void {
    this.preloadedAchievements = null;
  }

  public getGraphGeneration(): number {
    return this.graphGeneration;
  }

  /**
   * Получает статистику предзагрузки (для отладки)
   */
  public getStats(): {
    hasGraph: boolean;
    hasAchievements: boolean;
    graphAge: number | null;
    achievementsAge: number | null;
    isPreloading: boolean;
  } {
    const now = Date.now();
    const graphData = this.getPreloadedGraphData();

    return {
      hasGraph: !!graphData,
      hasAchievements: !!this.preloadedAchievements,
      graphAge: graphData ? now - graphData.timestamp : null,
      achievementsAge: this.preloadedAchievements
        ? now - this.preloadedAchievements.timestamp
        : null,
      isPreloading: this.isPreloading,
    };
  }
}

// Экспортируем синглтон
export const PreloadService = PreloadServiceClass.getInstance();

// Экспортием удобные функции для использования в компонентах
export function startPreload(): Promise<void> {
  return PreloadService.startPreload();
}

export function preloadAuthenticatedGraph(): Promise<void> {
  return PreloadService.preloadAuthenticatedGraph();
}

export function getPreloadedGraph(): GraphData | null {
  return PreloadService.getPreloadedGraph();
}

export function getPreloadedGraphData(): PreloadedGraphData | null {
  return PreloadService.getPreloadedGraphData();
}

export function getPreloadedGraphDelta(): GraphDeltaData | null {
  return PreloadService.getPreloadedGraphDelta();
}

export function updateGraphWithDelta(): Promise<GraphDeltaData | null> {
  return PreloadService.updateWithDelta();
}

export function seedGraph(graphData: GraphData, scopeKey?: string, generation?: number): void {
  PreloadService.seedGraph(graphData, scopeKey, generation);
}

export function getPreloadedAchievements(): Array<{
  id: string;
  code: string;
  title: string;
  description: string;
  icon: string;
  points: number;
  earned: boolean;
  is_hidden: boolean;
}> | null {
  return PreloadService.getPreloadedAchievements();
}

export function clearPreloadCache(): void {
  PreloadService.clearCache();
}

export function hasPreloadedData(): boolean {
  return PreloadService.hasPreloadedData();
}

export function isPreloadingData(): boolean {
  return PreloadService.isPreloadingData();
}

export function getStats(): {
  hasGraph: boolean;
  hasAchievements: boolean;
  graphAge: number | null;
  achievementsAge: number | null;
  isPreloading: boolean;
} {
  return PreloadService.getStats();
}

export function getGraphGeneration(): number {
  return PreloadService.getGraphGeneration();
}

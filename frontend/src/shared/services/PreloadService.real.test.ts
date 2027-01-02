import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mockGraphData } from "./__mocks__/PreloadService.mocks";

const mockEnv = vi.hoisted(() => ({ browser: true }));
vi.mock("$app/env", () => mockEnv);

const mockAuth = vi.hoisted(() => ({
  isAuthenticated: vi.fn(() => false),
  currentUser: vi.fn<() => { id: string } | null>(() => null),
  accessToken: vi.fn(() => null),
  getApiKey: vi.fn(() => null),
  apiKey: vi.fn(() => null),
}));
vi.mock("$shared/stores/auth-session.svelte", () => mockAuth);

const mockGraphApi = vi.hoisted(() => ({
  getFullGraphData: vi.fn(),
  getGraphDelta: vi.fn(),
  normalizeNode: vi.fn((n) => n),
  normalizeLink: vi.fn((l) => l),
}));
vi.mock("$shared/api/graph", () => mockGraphApi);

describe("PreloadService (real)", () => {
  let PreloadService: any;
  let graphView: typeof import("$shared/stores/graph-view.svelte").graphView;

  beforeEach(async () => {
    vi.resetModules();
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(new Date("2026-01-01T00:00:00Z"));

    mockEnv.browser = true;
    mockAuth.isAuthenticated.mockReturnValue(false);
    mockAuth.currentUser.mockReturnValue(null);
    mockAuth.accessToken.mockReturnValue(null);
    mockAuth.getApiKey.mockReturnValue(null);
    localStorage.removeItem("graph-view-mode");

    const view = await import("$shared/stores/graph-view.svelte");
    graphView = view.graphView;
    graphView.clear();

    mockGraphApi.getFullGraphData.mockResolvedValue({ ...mockGraphData, hash: "hash-1" });
    mockGraphApi.getGraphDelta.mockResolvedValue({ current_hash: "hash-2" });

    vi.spyOn(console, "log").mockImplementation(() => {});
    vi.spyOn(console, "warn").mockImplementation(() => {});
    vi.spyOn(console, "error").mockImplementation(() => {});

    const mod = await import("./PreloadService");
    PreloadService = mod.PreloadService;
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("preloads public graph when not authenticated", async () => {
    await PreloadService.startPreload();

    expect(mockGraphApi.getFullGraphData).toHaveBeenCalledTimes(1);
    expect(PreloadService.getPreloadedGraph()).toEqual({ ...mockGraphData, hash: "hash-1" });
    expect(PreloadService.hasPreloadedData()).toBe(true);
  });

  it("seeds graph data from an external source", () => {
    const data = { ...mockGraphData, hash: "seeded-hash" };
    PreloadService.seedGraph(data);

    expect(PreloadService.getPreloadedGraph()).toEqual(data);
    expect(PreloadService.getPreloadedGraphData()?.lastHash).toBe("seeded-hash");
    expect(PreloadService.hasPreloadedData()).toBe(true);
  });

  it("returns a fresh top-level graph object for reactive consumers", () => {
    PreloadService.seedGraph({ ...mockGraphData, hash: "seeded-hash" });

    const first = PreloadService.getPreloadedGraph();
    const second = PreloadService.getPreloadedGraph();

    expect(first).toEqual(second);
    expect(first).not.toBe(second);
    expect(first.nodes).not.toBe(second.nodes);
    expect(first.links).not.toBe(second.links);
  });

  it("expires seeded graph after TTL", () => {
    const data = { ...mockGraphData, hash: "seeded-hash" };
    PreloadService.seedGraph(data);
    expect(PreloadService.getPreloadedGraphData()).not.toBeNull();

    vi.advanceTimersByTime(6 * 60 * 1000);

    expect(PreloadService.getPreloadedGraphData()).toBeNull();
    expect(PreloadService.getPreloadedGraph()).toBeNull();
  });

  it("does not preload in non-browser environment", async () => {
    mockEnv.browser = false;

    await PreloadService.startPreload();

    expect(mockGraphApi.getFullGraphData).not.toHaveBeenCalled();
    expect(PreloadService.getPreloadedGraph()).toBeNull();
  });

  it("does not preload when authenticated", async () => {
    mockAuth.isAuthenticated.mockReturnValue(true);

    await PreloadService.startPreload();

    expect(mockGraphApi.getFullGraphData).not.toHaveBeenCalled();
    expect(PreloadService.getPreloadedGraph()).toBeNull();
  });

  it("preloads authenticated graph when user is logged in", async () => {
    mockAuth.isAuthenticated.mockReturnValue(true);

    await PreloadService.preloadAuthenticatedGraph();

    expect(mockGraphApi.getFullGraphData).toHaveBeenCalledTimes(1);
    expect(PreloadService.getPreloadedGraph()).toEqual({ ...mockGraphData, hash: "hash-1" });
    expect(PreloadService.getPreloadedGraphData()?.lastHash).toBe("hash-1");
  });

  it("deduplicates concurrent preload calls", async () => {
    let resolve: (value: any) => void = () => {};
    mockGraphApi.getFullGraphData.mockImplementation(() => new Promise((r) => (resolve = r)));

    const p1 = PreloadService.startPreload();
    const p2 = PreloadService.startPreload();

    resolve(mockGraphData);
    await Promise.all([p1, p2]);

    expect(mockGraphApi.getFullGraphData).toHaveBeenCalledTimes(1);
    expect(PreloadService.getPreloadedGraph()).toEqual(mockGraphData);
  });

  it("returns null for expired preloaded graph", async () => {
    await PreloadService.startPreload();
    expect(PreloadService.getPreloadedGraphData()).not.toBeNull();

    vi.advanceTimersByTime(6 * 60 * 1000);

    expect(PreloadService.getPreloadedGraphData()).toBeNull();
    expect(PreloadService.getPreloadedGraph()).toBeNull();
  });

  it("updates preloaded graph with delta", async () => {
    const delta = {
      added_nodes: [{ id: "n4", title: "New", type: "star" }],
      removed_nodes: [],
      updated_nodes: [],
      added_links: [],
      removed_links: [],
      current_hash: "hash-2",
    };
    mockGraphApi.getGraphDelta.mockResolvedValue(delta);
    mockAuth.isAuthenticated.mockReturnValue(true);

    await PreloadService.preloadAuthenticatedGraph();
    expect(PreloadService.getPreloadedGraphData()?.lastHash).toBe("hash-1");

    const result = await PreloadService.updateWithDelta();

    expect(mockGraphApi.getGraphDelta).toHaveBeenCalledWith("hash-1");
    expect(result).toEqual(delta);
    expect(PreloadService.getPreloadedGraphDelta()).toEqual(delta);
    expect(PreloadService.getPreloadedGraphData()?.lastHash).toBe("hash-2");
    expect(PreloadService.getPreloadedGraph()?.nodes).toContainEqual(
      expect.objectContaining({ id: "n4", title: "New", type: "star" })
    );
  });

  it("applies delta add/remove/update without a full reload", async () => {
    mockAuth.isAuthenticated.mockReturnValue(true);
    const seeded = {
      ...mockGraphData,
      nodes: [
        { id: "n1", title: "Alpha", type: "star" },
        { id: "n2", title: "Beta", type: "planet" },
      ],
      links: [{ source: "n1", target: "n2", link_type: "related" }],
      hash: "seed-hash",
    };
    PreloadService.seedGraph(seeded);

    const delta = {
      added_nodes: [{ id: "n3", title: "Gamma", type: "comet" }],
      updated_nodes: [{ id: "n1", title: "Alpha Updated", type: "star" }],
      removed_nodes: ["n2"],
      added_links: [{ source: "n1", target: "n3", link_type: "reference" }],
      removed_links: [{ source: "n1", target: "n2", link_type: "related" }],
      current_hash: "seed-hash-2",
    };
    mockGraphApi.getGraphDelta.mockResolvedValue(delta);

    const result = await PreloadService.updateWithDelta();

    expect(result).toEqual(delta);
    const graph = PreloadService.getPreloadedGraph();
    expect(graph?.nodes.map((n: any) => n.id).sort()).toEqual(["n1", "n3"]);
    expect(graph?.nodes.find((n: any) => n.id === "n1")?.title).toBe("Alpha Updated");
    expect(graph?.links).toHaveLength(1);
    expect(graph?.links[0]).toEqual(
      expect.objectContaining({ source: "n1", target: "n3", link_type: "reference" })
    );
    expect(PreloadService.getPreloadedGraphData()?.lastHash).toBe("seed-hash-2");
  });

  it("applies cluster and subcluster metadata add/update/remove deltas", async () => {
    mockAuth.isAuthenticated.mockReturnValue(true);
    PreloadService.seedGraph({
      nodes: [{ id: "n1", title: "Alpha", type: "star", cluster_id: "c1" }],
      links: [],
      clusters: [
        { id: "c1", name: "Old cluster", color: "#111111", size: 1 },
        { id: "c2", name: "Doomed cluster", color: "#222222", size: 1 },
      ],
      subclusters: [
        { id: "s1", parent_id: "c1", name: "Old sub", color: "#333333", size: 1 },
        { id: "s2", parent_id: "c1", name: "Doomed sub", color: "#444444", size: 1 },
      ],
      hash: "seed-hash",
    });

    const delta = {
      added_clusters: [{ id: "c3", name: "New cluster", color: "#555555", size: 2 }],
      updated_clusters: [{ id: "c1", name: "Renamed cluster" }],
      removed_clusters: ["c2"],
      added_subclusters: [
        { id: "s3", parent_id: "c3", name: "New sub", color: "#666666", size: 2 },
      ],
      updated_subclusters: [{ id: "s1", parent_id: "c1", name: "Renamed sub" }],
      removed_subclusters: ["s2"],
      current_hash: "seed-hash-2",
    } as any;
    mockGraphApi.getGraphDelta.mockResolvedValue(delta);

    await PreloadService.updateWithDelta();

    const graph = PreloadService.getPreloadedGraph();
    expect(graph?.clusters?.map((c: any) => c.id).sort()).toEqual(["c1", "c3"]);
    expect(graph?.clusters?.find((c: any) => c.id === "c1")).toEqual(
      expect.objectContaining({ name: "Renamed cluster", color: "#111111", size: 1 })
    );
    expect(graph?.subclusters?.map((c: any) => c.id).sort()).toEqual(["s1", "s3"]);
    expect(graph?.subclusters?.find((c: any) => c.id === "s1")).toEqual(
      expect.objectContaining({ parent_id: "c1", name: "Renamed sub", color: "#333333" })
    );
  });

  // LINK-ID-DELTA-1: the cache keys links by the logical key, so a
  // re-created gamma link must replace the object wholesale — one link with
  // the fresh UUID, no duplicate and no stale id left behind.
  it("keeps exactly one link with the fresh id after regeneration delta", async () => {
    mockAuth.isAuthenticated.mockReturnValue(true);
    const seeded = {
      nodes: [
        { id: "n1", title: "Alpha", type: "star" },
        { id: "n2", title: "Beta", type: "planet" },
      ],
      links: [{ id: "old-id", source: "n1", target: "n2", link_type: "related", weight: 0.9 }],
      hash: "seed-hash",
    };
    PreloadService.seedGraph(seeded);

    const delta = {
      added_links: [
        { id: "new-id", source: "n1", target: "n2", link_type: "related", weight: 0.9 },
      ],
      current_hash: "seed-hash-2",
    };
    mockGraphApi.getGraphDelta.mockResolvedValue(delta);

    await PreloadService.updateWithDelta();

    const graph = PreloadService.getPreloadedGraph();
    expect(graph?.links).toHaveLength(1);
    expect(graph?.links[0].id).toBe("new-id");
    expect(JSON.stringify(graph?.links)).not.toContain("old-id");
  });

  // SYNC-1: when the server no longer knows our version it answers resync —
  // the cached graph must be replaced wholesale, not merged.
  it("replaces the graph wholesale when the delta answers resync", async () => {
    mockAuth.isAuthenticated.mockReturnValue(true);
    const seeded = {
      nodes: [{ id: "old-1", title: "Stale", type: "star" }],
      links: [{ source: "old-1", target: "old-2", link_type: "related" }],
      hash: "stale-hash",
    };
    PreloadService.seedGraph(seeded);

    mockGraphApi.getGraphDelta.mockResolvedValue({ resync: true });
    mockGraphApi.getFullGraphData.mockResolvedValue({
      nodes: [{ id: "fresh-1", title: "Fresh", type: "planet" }],
      links: [],
      hash: "fresh-hash",
    });

    const result = await PreloadService.updateWithDelta();

    expect(result).toEqual({ resync: true });
    expect(mockGraphApi.getFullGraphData).toHaveBeenCalled();
    const graph = PreloadService.getPreloadedGraph();
    expect(graph?.nodes.map((n: any) => n.id)).toEqual(["fresh-1"]);
    expect(graph?.links).toHaveLength(0);
    expect(PreloadService.getPreloadedGraphData()?.lastHash).toBe("fresh-hash");
  });

  it("handles public preload errors gracefully", async () => {
    mockGraphApi.getFullGraphData.mockRejectedValue(new Error("network"));

    await expect(PreloadService.startPreload()).resolves.toBeUndefined();
    expect(PreloadService.getPreloadedGraph()).toBeNull();
    expect(PreloadService.hasPreloadedData()).toBe(false);
  });

  it("exposes correct preload status and stats", async () => {
    expect(PreloadService.isPreloadingData()).toBe(false);
    expect(PreloadService.hasPreloadedData()).toBe(false);

    mockGraphApi.getFullGraphData.mockImplementation(
      () => new Promise((resolve) => setTimeout(() => resolve(mockGraphData), 100))
    );

    const promise = PreloadService.startPreload();
    expect(PreloadService.isPreloadingData()).toBe(true);

    await promise;

    const stats = PreloadService.getStats();
    expect(stats.hasGraph).toBe(true);
    expect(stats.hasAchievements).toBe(false);
    expect(stats.isPreloading).toBe(false);
    expect(stats.graphAge).toBe(0);
  });

  it("does not serve a public cached graph to an authenticated session", async () => {
    await PreloadService.startPreload();
    expect(PreloadService.getPreloadedGraph()).not.toBeNull();

    mockAuth.isAuthenticated.mockReturnValue(true);

    expect(PreloadService.getPreloadedGraph()).toBeNull();
    expect(PreloadService.getPreloadedGraphData()).toBeNull();
  });

  it("does not let an in-flight guest preload satisfy an authenticated preload", async () => {
    let resolveGuest: (value: any) => void = () => {};
    mockGraphApi.getFullGraphData.mockImplementationOnce(
      () => new Promise((r) => (resolveGuest = r))
    );

    const guest = PreloadService.startPreload();

    mockAuth.isAuthenticated.mockReturnValue(true);
    const auth = PreloadService.preloadAuthenticatedGraph();

    resolveGuest({ ...mockGraphData, hash: "public-hash" });
    await Promise.all([guest, auth]);

    expect(mockGraphApi.getFullGraphData).toHaveBeenCalledTimes(2);
    expect(PreloadService.getPreloadedGraph()).toEqual({ ...mockGraphData, hash: "hash-1" });
  });

  it("clears and invalidates caches", async () => {
    await PreloadService.startPreload();
    expect(PreloadService.hasPreloadedData()).toBe(true);

    PreloadService.clearCache();
    expect(PreloadService.hasPreloadedData()).toBe(false);
    expect(PreloadService.getPreloadedGraph()).toBeNull();

    await PreloadService.startPreload();
    expect(PreloadService.hasPreloadedData()).toBe(true);

    PreloadService.invalidateGraphCache();
    expect(PreloadService.getPreloadedGraph()).toBeNull();
    expect(PreloadService.hasPreloadedData()).toBe(false);
  });

  it("returns preloaded achievements when fresh and null when expired", () => {
    (PreloadService as any).preloadedAchievements = {
      achievements: [
        {
          id: "a1",
          code: "first",
          title: "First",
          description: "",
          icon: "⭐",
          points: 1,
          earned: false,
          is_hidden: false,
        },
      ],
      timestamp: Date.now(),
      ttl: 5 * 60 * 1000,
    };

    expect(PreloadService.getPreloadedAchievements()).toHaveLength(1);

    vi.advanceTimersByTime(6 * 60 * 1000);
    expect(PreloadService.getPreloadedAchievements()).toBeNull();
  });

  it("returns stats with achievements", () => {
    PreloadService.seedGraph({ ...mockGraphData, hash: "h" });
    (PreloadService as any).preloadedAchievements = {
      achievements: [
        {
          id: "a1",
          code: "first",
          title: "First",
          description: "",
          icon: "⭐",
          points: 1,
          earned: false,
          is_hidden: false,
        },
      ],
      timestamp: Date.now(),
      ttl: 5 * 60 * 1000,
    };

    const stats = PreloadService.getStats();
    expect(stats.hasGraph).toBe(true);
    expect(stats.hasAchievements).toBe(true);
    expect(stats.achievementsAge).toBe(0);
  });

  it("returns null from updateWithDelta when there is no last hash", async () => {
    PreloadService.seedGraph({ ...mockGraphData, hash: undefined });
    const result = await PreloadService.updateWithDelta();
    expect(result).toBeNull();
  });

  it("returns null from updateWithDelta when delta request fails", async () => {
    mockAuth.isAuthenticated.mockReturnValue(true);
    graphView.mode = "personal";
    PreloadService.seedGraph({ ...mockGraphData, hash: "hash-1" });
    mockGraphApi.getGraphDelta.mockRejectedValue(new Error("delta fail"));

    const result = await PreloadService.updateWithDelta();
    expect(mockGraphApi.getGraphDelta).toHaveBeenCalled();
    expect(result).toBeNull();
  });

  it("seeds public or private graph based on authentication", () => {
    mockAuth.isAuthenticated.mockReturnValue(false);
    PreloadService.seedGraph({ ...mockGraphData, hash: "seed" });
    expect(PreloadService.getPreloadedGraphData()?.isPublic).toBe(true);

    PreloadService.clearCache();
    mockAuth.isAuthenticated.mockReturnValue(true);
    PreloadService.seedGraph({ ...mockGraphData, hash: "seed" });
    expect(PreloadService.getPreloadedGraphData()?.isPublic).toBe(false);
  });

  it("skips authenticated preload when an in-flight auth preload is already non-public", async () => {
    let resolveAuth: (value: any) => void = () => {};
    mockAuth.isAuthenticated.mockReturnValue(true);
    mockGraphApi.getFullGraphData.mockImplementationOnce(
      () => new Promise((r) => (resolveAuth = r))
    );

    const auth1 = PreloadService.preloadAuthenticatedGraph();
    const auth2 = PreloadService.preloadAuthenticatedGraph();

    resolveAuth({ ...mockGraphData, hash: "auth-hash" });
    await Promise.all([auth1, auth2]);

    expect(mockGraphApi.getFullGraphData).toHaveBeenCalledTimes(1);
    expect(PreloadService.getPreloadedGraphData()?.isPublic).toBe(false);
  });

  it("PUB-2 scopes cached IDs and hashes across mode switches", () => {
    mockAuth.isAuthenticated.mockReturnValue(true);
    PreloadService.seedGraph({
      nodes: [{ id: "private", title: "Private" }],
      links: [],
      hash: "private-hash",
    });
    graphView.mode = "community";
    expect(PreloadService.getPreloadedGraph()).toBeNull();
    expect(PreloadService.hasPreloadedData()).toBe(false);
    PreloadService.seedGraph({
      nodes: [{ id: "public", title: "Public" }],
      links: [],
      hash: "public-hash",
    });
    expect(PreloadService.getPreloadedGraph()?.hash).toBe("public-hash");
    graphView.mode = "personal";
    expect(PreloadService.getPreloadedGraphData()).toBeNull();
  });

  it.each(["switch", "clear", "invalidate"] as const)(
    "PUB-2 discards pending private preload after %s",
    async (action) => {
      mockAuth.isAuthenticated.mockReturnValue(true);
      let resolve!: (data: typeof mockGraphData) => void;
      mockGraphApi.getFullGraphData.mockImplementationOnce(
        () =>
          new Promise((r) => {
            resolve = r;
          })
      );
      const pending = PreloadService.preloadAuthenticatedGraph();
      if (action === "switch") graphView.mode = "community";
      else if (action === "clear") PreloadService.clearCache();
      else PreloadService.invalidateGraphCache();
      const next = { nodes: [{ id: "new", title: "New" }], links: [], hash: "new-hash" };
      PreloadService.seedGraph(next);
      resolve({ ...mockGraphData, hash: "old-hash" });
      await pending;
      expect(PreloadService.getPreloadedGraph()).toEqual(next);
    }
  );

  it("PUB-2 discards a private delta after public cache replaces its source", async () => {
    mockAuth.isAuthenticated.mockReturnValue(true);
    PreloadService.seedGraph({
      nodes: [{ id: "private", title: "Private" }],
      links: [],
      hash: "private-hash",
    });
    let resolve!: (data: any) => void;
    mockGraphApi.getGraphDelta.mockImplementationOnce(
      () =>
        new Promise((r) => {
          resolve = r;
        })
    );
    const pending = PreloadService.updateWithDelta();
    graphView.mode = "community";
    const pub = { nodes: [{ id: "public", title: "Public" }], links: [], hash: "public-hash" };
    PreloadService.seedGraph(pub);
    resolve({
      added_nodes: [{ id: "private2", title: "Private2" }],
      current_hash: "stale-private",
    });
    expect(await pending).toBeNull();
    expect(PreloadService.getPreloadedGraph()).toEqual(pub);
  });

  it.each([false, true])(
    "PUB-2 never requests private delta in community (auth=%s)",
    async (auth) => {
      mockAuth.isAuthenticated.mockReturnValue(auth);
      if (auth) graphView.mode = "community";
      PreloadService.seedGraph({ ...mockGraphData, hash: "public-hash" });
      mockGraphApi.getGraphDelta.mockClear();
      expect(await PreloadService.updateWithDelta()).toBeNull();
      expect(mockGraphApi.getGraphDelta).not.toHaveBeenCalled();
    }
  );

  it("PUB-2 cache misses when user id changes", () => {
    mockAuth.isAuthenticated.mockReturnValue(true);
    mockAuth.currentUser.mockReturnValue({ id: "u1" });
    PreloadService.seedGraph({ ...mockGraphData, hash: "u1-hash" });
    expect(PreloadService.getPreloadedGraphData()).not.toBeNull();

    mockAuth.currentUser.mockReturnValue({ id: "u2" });
    expect(PreloadService.getPreloadedGraphData()).toBeNull();
  });

  it("PUB-2 cache misses after logout", () => {
    mockAuth.isAuthenticated.mockReturnValue(true);
    mockAuth.currentUser.mockReturnValue({ id: "u1" });
    PreloadService.seedGraph({ ...mockGraphData, hash: "u1-hash" });
    expect(PreloadService.getPreloadedGraphData()).not.toBeNull();

    mockAuth.isAuthenticated.mockReturnValue(false);
    mockAuth.currentUser.mockReturnValue(null);
    expect(PreloadService.getPreloadedGraphData()).toBeNull();
  });
});

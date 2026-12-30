import { describe, it, expect, vi, beforeEach } from "vitest";
import { api } from "./client";
import { listComets } from "./notes";

vi.mock("./client", () => ({
  api: {
    get: vi.fn(),
  },
}));

describe("notes API comets", () => {
  beforeEach(() => {
    vi.mocked(api.get).mockReset();
  });

  it("requests the comet list with no-store cache mode", async () => {
    vi.mocked(api.get).mockReturnValue({
      json: vi.fn().mockResolvedValue({ data: { overdue: [], upcoming: [], undated: [] } }),
    } as never);

    await listComets();

    expect(api.get).toHaveBeenCalledWith("v1/notes/comets", { cache: "no-store" });
  });
});

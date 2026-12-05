import { test } from "@playwright/test";

test.skip("P-01: direct skip", async () => {});

test.fixme("P-05: direct fixme", async () => {});

test("P-02: runtime skip", async () => {
  test.skip(true, "flaky");
});

test.describe.skip("parked promises", () => {
  test("P-03: describe skip", async () => {});
});

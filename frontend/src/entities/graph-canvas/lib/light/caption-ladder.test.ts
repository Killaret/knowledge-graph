/**
 * P11-4 criterion 7 (таблица «Показ на графе»): the semantic-zoom caption
 * ladder — the far plane carries no note captions at rest, the middle plane
 * admits the main bodies and then tier-1 bodies, the near plane captions
 * everything. The mockup graph-p11-4.html is the authority for the tier
 * boundaries; the configured thresholds mirror it.
 */
import { describe, expect, it } from "vitest";
import { lightCaptionZoomEligible, type CaptionZoomTiers } from "./labels";

const TIERS: CaptionZoomTiers = { starAboveZ: 0.8, tier1AboveZ: 1.55, allAboveZ: 2.0 };

describe("lightCaptionZoomEligible (mockup ladder)", () => {
  it("keeps even galaxies silent on the far plane — notes are points there", () => {
    expect(lightCaptionZoomEligible("galaxy", 0.5, TIERS)).toBe(false);
    expect(lightCaptionZoomEligible("galaxy", 0.72, TIERS)).toBe(false);
    expect(lightCaptionZoomEligible("galaxy", 0.79, TIERS)).toBe(false);
    expect(lightCaptionZoomEligible("galaxy", 0.8, TIERS)).toBe(true);
    expect(lightCaptionZoomEligible("galaxy", 3.5, TIERS)).toBe(true);
  });

  it("keeps stars silent on the far plane and admits them with the middle one", () => {
    expect(lightCaptionZoomEligible("star", 0.5, TIERS)).toBe(false);
    expect(lightCaptionZoomEligible("star", 0.79, TIERS)).toBe(false);
    expect(lightCaptionZoomEligible("star", 0.8, TIERS)).toBe(true);
    expect(lightCaptionZoomEligible("star", 1.37, TIERS)).toBe(true);
  });

  it.each(["planet", "comet", "blackhole", "nebula", "satellite"])(
    "admits tier-1 body %s only inside the middle plane",
    (type) => {
      expect(lightCaptionZoomEligible(type, 0.8, TIERS)).toBe(false);
      expect(lightCaptionZoomEligible(type, 1.54, TIERS)).toBe(false);
      expect(lightCaptionZoomEligible(type, 1.55, TIERS)).toBe(true);
    }
  );

  it.each(["asteroid", "dust", "moon"])("holds %s captions back until the near plane", (type) => {
    expect(lightCaptionZoomEligible(type, 1.55, TIERS)).toBe(false);
    expect(lightCaptionZoomEligible(type, 1.99, TIERS)).toBe(false);
    expect(lightCaptionZoomEligible(type, 2.0, TIERS)).toBe(true);
  });

  it("treats unknown types as mass notes — near plane only, never a star", () => {
    // The fallback must not inherit the star tier: a note whose type failed
    // to load is precisely the noise the far and middle planes keep silent.
    expect(lightCaptionZoomEligible(undefined, 0.9, TIERS)).toBe(false);
    expect(lightCaptionZoomEligible("garbage", 1.6, TIERS)).toBe(false);
    expect(lightCaptionZoomEligible(undefined, 2.0, TIERS)).toBe(true);
  });
});

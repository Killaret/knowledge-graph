import { describe, it, expect } from "vitest";
import { createZoneFadeStepper } from "./black-hole-fade";

// DEFECT-FIX-1 FB-11: the funnel fade must measure wall-clock time from the
// armed/disarmed transition. The regression — progression by time since the
// last *drawn* frame — made the first armed frame after 10 fps idle carry up
// to ~100 ms and the funnel appeared in a jump.
describe("black hole zone fade — FB-11", () => {
  it("does not jump to full visibility on the first armed frame after long idle", () => {
    const step = createZoneFadeStepper();
    const zone = { armed: false, visibility: 0 };

    // Idle graph at 10 fps: the zone sits invisible, nothing is fading, so the
    // stepper is not called. The user presses mousedown at t=1085; the next
    // drawn frame happens at t=1086 — 86 ms after the previous drawn frame.
    zone.armed = true;
    step(zone, 1086, false);
    expect(zone.visibility).toBe(0);

    // The fade then progresses per wall-clock time and completes in ~70 ms.
    step(zone, 1102, false);
    expect(zone.visibility).toBeCloseTo(16 / 70, 5);
    step(zone, 1156, false);
    expect(zone.visibility).toBe(1);
  });

  it("progresses linearly from zero to one in 70 ms regardless of frame cadence", () => {
    const step = createZoneFadeStepper();
    const zone = { armed: true, visibility: 0 };

    step(zone, 2000, false);
    expect(zone.visibility).toBe(0);
    step(zone, 2035, false);
    expect(zone.visibility).toBeCloseTo(0.5, 5);
    // A skipped frame (throttled draw) does not lose progression time.
    step(zone, 2070, false);
    expect(zone.visibility).toBe(1);
    step(zone, 3000, false);
    expect(zone.visibility).toBe(1);
  });

  it("fades out in 200 ms from the disarm transition", () => {
    const step = createZoneFadeStepper();
    const zone = { armed: true, visibility: 0 };
    step(zone, 1000, false);
    step(zone, 1070, false);
    expect(zone.visibility).toBe(1);

    zone.armed = false;
    step(zone, 1200, false);
    expect(zone.visibility).toBe(1);
    step(zone, 1300, false);
    expect(zone.visibility).toBeCloseTo(0.5, 5);
    step(zone, 1400, false);
    expect(zone.visibility).toBe(0);
  });

  it("continues from the current visibility when armed flips mid-fade", () => {
    const step = createZoneFadeStepper();
    const zone = { armed: true, visibility: 0 };
    step(zone, 1000, false);
    step(zone, 1035, false);
    expect(zone.visibility).toBeCloseTo(0.5, 5);

    zone.armed = false;
    step(zone, 1040, false);
    expect(zone.visibility).toBeCloseTo(0.5, 5);
    step(zone, 1140, false);
    expect(zone.visibility).toBeCloseTo(0, 5);
  });

  it("snaps instantly when the instant branch is active", () => {
    const step = createZoneFadeStepper();
    const zone = { armed: true, visibility: 0 };
    step(zone, 1000, true);
    expect(zone.visibility).toBe(1);
    zone.armed = false;
    step(zone, 1010, true);
    expect(zone.visibility).toBe(0);
  });
});

/**
 * DEFECT-FIX-1 FB-11: wall-clock fade progression for the deletion funnel.
 *
 * The regression this replaces: visibility progressed by `elapsed` — the time
 * since the last *drawn* frame. On a stable light graph idle frames run at
 * idle_fps (10 fps), so the first frame after the user arms the funnel carried
 * up to ~100 ms of time that had passed *before* the drag even started, and the
 * funnel appeared in a single jump exactly in the ambient branch where the
 * smooth fade exists.
 *
 * Instead the stepper remembers the timestamp of the armed/disarmed transition
 * and computes visibility from wall-clock time since that transition, so skipped
 * or throttled frames cannot distort the progression.
 */

export interface ZoneVisibilityTarget {
  armed: boolean;
  visibility: number;
}

export const BLACK_HOLE_FADE_IN_MS = 70;
export const BLACK_HOLE_FADE_OUT_MS = 200;

export function createZoneFadeStepper() {
  let prevArmed: boolean | null = null;
  let transitionTimestamp = 0;
  let startVisibility = 0;

  return function stepZoneVisibility(
    zone: ZoneVisibilityTarget,
    timestamp: number,
    instant: boolean
  ): void {
    const target = zone.armed ? 1 : 0;
    if (instant) {
      zone.visibility = target;
      prevArmed = zone.armed;
      transitionTimestamp = timestamp;
      startVisibility = target;
      return;
    }
    if (prevArmed !== zone.armed) {
      prevArmed = zone.armed;
      transitionTimestamp = timestamp;
      startVisibility = zone.visibility;
    }
    const since = Math.max(0, timestamp - transitionTimestamp);
    zone.visibility = zone.armed
      ? Math.min(1, startVisibility + since / BLACK_HOLE_FADE_IN_MS)
      : Math.max(0, startVisibility - since / BLACK_HOLE_FADE_OUT_MS);
  };
}

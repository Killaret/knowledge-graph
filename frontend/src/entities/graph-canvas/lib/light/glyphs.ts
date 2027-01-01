/**
 * GRAPH-LIGHT-1: notes drawn as sources of light (decision 83).
 *
 * Each note is a core and a halo; halos add up (`lighter`), so dense places
 * glow. The kind of note reads from the shape of its light: a comet has a
 * tail, a nebula is a soft cloud, a black hole is a dark core in a ring, a
 * satellite has an orbit, dust is a scatter of specks, debris is a dim shard.
 * Colour comes from the type family (palette.ts), never from random
 * per-note variation. Anomalies share a colour, not a silhouette.
 */
import { CelestialBody, type CelestialBodyDrawContext } from "$entities";
import { seededRand, stringHash } from "../renderer-utils";
import { lightFrame } from "./style";
import { lightCoreRadius, lightTypeColor, mixRgb, rgba, WHITE, type Rgb } from "./palette";
import { haloSprite, paintHalo, sphereSprite } from "./sprites";
import { cometUrgency, isCometSettled } from "$shared/utils/comet";

const TAU = Math.PI * 2;
const DARK_CORE: Rgb = [3, 4, 9];
/** Comet tails share one direction, like a solar wind: up and to the left. */
const COMET_TAIL_DIRECTION: readonly [number, number] = [-0.72, -0.69];
/** Tail length for comets without a due date. */
const COMET_DEFAULT_URGENCY = 0.55;

type LightGlyph = (
  ctx: CanvasRenderingContext2D,
  c: CelestialBodyDrawContext,
  color: Rgb,
  core: number
) => void;

/** Soft glow stamped from a sprite of its colour (see sprites.ts). */
export function halo(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  radius: number,
  color: Rgb,
  alpha: number
): void {
  if (alpha <= 0.003 || radius <= 0.2) return;
  const sprite = haloSprite(color);
  if (sprite) stamp(ctx, sprite, x, y, radius, alpha);
  else paintHalo(ctx, x, y, radius, color, alpha);
}

function stamp(
  ctx: CanvasRenderingContext2D,
  sprite: CanvasImageSource,
  x: number,
  y: number,
  radius: number,
  alpha: number
): void {
  const previous = ctx.globalAlpha;
  ctx.globalAlpha = previous * Math.min(1, alpha);
  ctx.drawImage(sprite, x - radius, y - radius, radius * 2, radius * 2);
  ctx.globalAlpha = previous;
}

export function disc(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  radius: number,
  color: Rgb,
  alpha: number
): void {
  if (alpha <= 0.003 || radius <= 0) return;
  ctx.fillStyle = rgba(color, alpha);
  ctx.beginPath();
  ctx.arc(x, y, radius, 0, TAU);
  ctx.fill();
}

function withLighter(ctx: CanvasRenderingContext2D, draw: () => void): void {
  const previous = ctx.globalCompositeOperation;
  ctx.globalCompositeOperation = "lighter";
  try {
    draw();
  } finally {
    ctx.globalCompositeOperation = previous;
  }
}

/** Slow breathing of the halo; off without background motion and in focus mode. */
function breath(c: CelestialBodyDrawContext): number {
  if (!lightFrame.ambient || lightFrame.stable || c.disableVariation || c.focusMode) return 1;
  const phase = seededRand(c.nodeId, 7) * TAU;
  return 1 + 0.08 * Math.sin((lightFrame.time / 1000) * 0.9 + phase);
}

/**
 * Lights keep a readable size at any zoom: the world-space core grows when
 * the view zooms out and shrinks when it zooms in, so on screen it changes
 * with the square root of the zoom instead of linearly.
 */
export function zoomCompensation(): number {
  return Math.min(1.8, Math.max(0.7, 1 / Math.sqrt(lightFrame.k)));
}

/** Hairline width that stays about one screen pixel at any zoom. */
function hairline(width: number): number {
  return width / lightFrame.k;
}

const galaxy: LightGlyph = (ctx, c, color, core) => {
  const b = breath(c);
  withLighter(ctx, () => {
    halo(ctx, c.x, c.y, core * 8, color, 0.2 * b);
    ctx.save();
    ctx.translate(c.x, c.y);
    ctx.rotate(seededRand(c.nodeId, 1) * TAU);
    ctx.scale(1, 0.34);
    halo(ctx, 0, 0, core * 5.2, mixRgb(color, WHITE, 0.25), 0.34);
    ctx.restore();
    halo(ctx, c.x, c.y, core * 2.4, mixRgb(color, WHITE, 0.45), 0.75);
    disc(ctx, c.x, c.y, core * 0.7, mixRgb(color, WHITE, 0.85), 1);
  });
};

const star: LightGlyph = (ctx, c, color, core) => {
  const b = breath(c);
  withLighter(ctx, () => {
    halo(ctx, c.x, c.y, core * 5.5, color, 0.26 * b);
    const spike = core * 4 * b;
    ctx.lineWidth = hairline(0.8);
    ctx.strokeStyle = rgba(mixRgb(color, WHITE, 0.55), 0.32);
    ctx.beginPath();
    ctx.moveTo(c.x - spike, c.y);
    ctx.lineTo(c.x + spike, c.y);
    ctx.moveTo(c.x, c.y - spike);
    ctx.lineTo(c.x, c.y + spike);
    ctx.stroke();
    halo(ctx, c.x, c.y, core * 1.9, mixRgb(color, WHITE, 0.5), 0.8);
    disc(ctx, c.x, c.y, core * 0.62, mixRgb(color, WHITE, 0.9), 1);
  });
};

const planet: LightGlyph = (ctx, c, color, core) => {
  withLighter(ctx, () => halo(ctx, c.x, c.y, core * 2.8, color, 0.22));
  const sphere = sphereSprite(color);
  if (sphere) stamp(ctx, sphere, c.x, c.y, core, 1);
};

const moon: LightGlyph = (ctx, c, color, core) => {
  withLighter(ctx, () => halo(ctx, c.x, c.y, core * 2.2, color, 0.14));
  disc(ctx, c.x, c.y, core * 0.85, mixRgb(color, [206, 214, 230], 0.6), 0.85);
};

/**
 * Asteroids are small but clearly visible: imported bookmarks become
 * asteroids by default (import/service.go), so on real data they are often
 * the most common kind of note.
 */
const asteroid: LightGlyph = (ctx, c, color, core) => {
  const turn = seededRand(c.nodeId, 1) * TAU;
  withLighter(ctx, () => halo(ctx, c.x, c.y, core * 2.6, color, 0.2));
  ctx.fillStyle = rgba(mixRgb(color, WHITE, 0.3), 0.95);
  ctx.beginPath();
  for (let i = 0; i < 6; i++) {
    const angle = turn + (i / 6) * TAU;
    const reach = core * (0.75 + seededRand(c.nodeId, 10 + i) * 0.45);
    const px = c.x + Math.cos(angle) * reach;
    const py = c.y + Math.sin(angle) * reach;
    if (i === 0) ctx.moveTo(px, py);
    else ctx.lineTo(px, py);
  }
  ctx.closePath();
  ctx.fill();
};

const nebula: LightGlyph = (ctx, c, color, core) => {
  const b = breath(c);
  withLighter(ctx, () => {
    for (let i = 0; i < 3; i++) {
      const ox = (seededRand(c.nodeId, 20 + i) - 0.5) * 1.8 * core * 2;
      const oy = (seededRand(c.nodeId, 30 + i) - 0.5) * 1.2 * core * 2;
      const size = 0.7 + seededRand(c.nodeId, 40 + i) * 0.6;
      halo(ctx, c.x + ox, c.y + oy, core * 6 * size, color, 0.22 * b);
    }
    disc(ctx, c.x, c.y, core * 0.7, mixRgb(color, WHITE, 0.8), 0.9);
  });
};

const comet: LightGlyph = (ctx, c, color, core) => {
  // COMET-1 stage E: real urgency from due/done dates — approaching comets
  // flare up, settled ones fade to a faint core without a tail.
  const settled = isCometSettled(c.dueAt, c.doneAt);
  const u = settled ? 0 : (cometUrgency(c.dueAt, c.doneAt) ?? COMET_DEFAULT_URGENCY);
  const b = breath(c) * (settled ? 0.4 : 1);
  const [dx, dy] = COMET_TAIL_DIRECTION;
  withLighter(ctx, () => {
    if (!settled) {
      const length = core * (3 + 12 * u);
      const width = core * 0.95;
      const tx = c.x + dx * length;
      const ty = c.y + dy * length;
      const g = ctx.createLinearGradient(c.x, c.y, tx, ty);
      g.addColorStop(0, rgba(mixRgb(color, WHITE, 0.4), 0.25 + 0.5 * u));
      g.addColorStop(1, rgba(color, 0));
      ctx.fillStyle = g;
      ctx.beginPath();
      ctx.moveTo(c.x - dy * width, c.y + dx * width);
      ctx.lineTo(tx, ty);
      ctx.lineTo(c.x + dy * width, c.y - dx * width);
      ctx.closePath();
      ctx.fill();
    }
    halo(ctx, c.x, c.y, core * (2.2 + 2 * u), color, (0.2 + 0.35 * u) * b);
    disc(ctx, c.x, c.y, core * 0.6, mixRgb(color, WHITE, settled ? 0.4 : 0.85), settled ? 0.45 : 1);
  });
};

const satellite: LightGlyph = (ctx, c, color, core) => {
  withLighter(ctx, () => {
    halo(ctx, c.x, c.y, core * 2.2, color, 0.25);
    disc(ctx, c.x, c.y, core * 0.6, mixRgb(color, WHITE, 0.75), 1);
  });
  ctx.strokeStyle = rgba(mixRgb(color, WHITE, 0.3), 0.45);
  ctx.lineWidth = hairline(0.8);
  ctx.beginPath();
  ctx.ellipse(c.x, c.y, core * 2.6, core * 1.1, seededRand(c.nodeId, 1) * TAU, 0, TAU);
  ctx.stroke();
};

const blackhole: LightGlyph = (ctx, c, color, core) => {
  withLighter(ctx, () => {
    halo(ctx, c.x, c.y, core * 3.6, color, 0.12);
    ctx.strokeStyle = rgba(mixRgb(color, WHITE, 0.35), 0.85);
    ctx.lineWidth = hairline(1.3);
    ctx.beginPath();
    ctx.arc(c.x, c.y, core * 1.45, 0, TAU);
    ctx.stroke();
  });
  disc(ctx, c.x, c.y, core * 1.15, DARK_CORE, 0.95);
  ctx.strokeStyle = rgba(color, 0.35);
  ctx.lineWidth = hairline(0.6);
  ctx.beginPath();
  ctx.arc(c.x, c.y, core * 0.8, 0, TAU);
  ctx.stroke();
};

const dust: LightGlyph = (ctx, c, color, core) => {
  withLighter(ctx, () => {
    for (let i = 0; i < 4; i++) {
      const ox = (seededRand(c.nodeId, 50 + i) - 0.5) * 3.4 * core;
      const oy = (seededRand(c.nodeId, 60 + i) - 0.5) * 3.4 * core;
      const size = 0.6 + seededRand(c.nodeId, 70 + i) * 0.8;
      disc(ctx, c.x + ox, c.y + oy, core * 0.4 * size, mixRgb(color, WHITE, 0.45), 0.8);
    }
  });
};

const debris: LightGlyph = (ctx, c, color, core) => {
  const turn = seededRand(c.nodeId, 1) * TAU;
  ctx.fillStyle = rgba(color, 0.5);
  ctx.beginPath();
  ctx.moveTo(c.x + Math.cos(turn) * core * 1.2, c.y + Math.sin(turn) * core * 1.2);
  ctx.lineTo(c.x + Math.cos(turn + 2.3) * core, c.y + Math.sin(turn + 2.3) * core);
  ctx.lineTo(c.x + Math.cos(turn + 4.1) * core * 0.9, c.y + Math.sin(turn + 4.1) * core * 0.9);
  ctx.closePath();
  ctx.fill();
};

function seconds(c: CelestialBodyDrawContext): number {
  return lightFrame.ambient && !lightFrame.stable && !c.disableVariation && !c.focusMode
    ? lightFrame.time / 1000
    : 0;
}

const technical: LightGlyph = (ctx, c, color, core) => {
  const angle = seededRand(c.nodeId, 1) * TAU + seconds(c) * 0.45;
  withLighter(ctx, () => {
    for (const sign of [-1, 1]) {
      const dx = Math.cos(angle) * core * sign,
        dy = Math.sin(angle) * core * sign;
      const x = c.x + dx * 8,
        y = c.y + dy * 8;
      const g = ctx.createLinearGradient(c.x, c.y, x, y);
      g.addColorStop(0, rgba(color, 0.42));
      g.addColorStop(1, rgba(color, 0));
      ctx.fillStyle = g;
      ctx.beginPath();
      ctx.moveTo(c.x - dy * 0.175, c.y + dx * 0.175);
      ctx.lineTo(x - dy * 0.7, y + dx * 0.7);
      ctx.lineTo(x + dy * 0.7, y - dx * 0.7);
      ctx.lineTo(c.x + dy * 0.175, c.y - dx * 0.175);
      ctx.closePath();
      ctx.fill();
    }
    halo(ctx, c.x, c.y, core * 3, color, 0.22);
    disc(ctx, c.x, c.y, core * 0.55, mixRgb(color, WHITE, 0.8), 0.95);
  });
  ctx.strokeStyle = rgba(color, 0.5);
  ctx.lineWidth = hairline(0.8);
  ctx.beginPath();
  ctx.arc(c.x, c.y, core * 1.25, 0, TAU);
  ctx.stroke();
};

function flicker(c: CelestialBodyDrawContext): number {
  const t = seconds(c),
    phase = seededRand(c.nodeId, 7) * TAU;
  return 0.82 + 0.1 * Math.sin(t * 5.3 + phase) + 0.08 * Math.sin(t * 13.1 + phase);
}

const rift: LightGlyph = (ctx, c, color, r) => {
  const ang = seededRand(c.nodeId, 1) * TAU,
    f = flicker(c);
  for (const [width, alpha] of [
    [4, 0.28],
    [1.2, 0.95],
  ]) {
    ctx.strokeStyle = rgba(width === 4 ? color : mixRgb(color, WHITE, 0.7), alpha * f);
    ctx.lineWidth = hairline(width);
    ctx.beginPath();
    for (let i = 0; i < 7; i++) {
      const u = (i / 6 - 0.5) * 5.2,
        v = seededRand(c.nodeId, i + 10) - 0.5;
      const x = c.x + r * (u * Math.cos(ang) - v * Math.sin(ang));
      const y = c.y + r * (u * Math.sin(ang) + v * Math.cos(ang));
      if (i) ctx.lineTo(x, y);
      else ctx.moveTo(x, y);
    }
    ctx.stroke();
  }
  disc(ctx, c.x, c.y, r * 0.42, mixRgb(color, WHITE, 0.85), 0.95);
};

const maw: LightGlyph = (ctx, c, color, r) => {
  const turn = seededRand(c.nodeId, 1) * TAU - seconds(c) * 0.7;
  for (let arm = 0; arm < 3; arm++) {
    let x = c.x,
      y = c.y;
    for (let i = 0; i <= 14; i++) {
      const u = i / 14,
        angle = turn + (arm * TAU) / 3 + u * 2.6;
      const reach = r * (3.4 - 2.95 * u);
      const nx = c.x + reach * Math.cos(angle),
        ny = c.y + reach * Math.sin(angle);
      if (i) {
        ctx.strokeStyle = rgba(mixRgb(color, WHITE, 0.3 + 0.5 * u), 0.08 + 0.7 * u);
        ctx.lineWidth = hairline(0.6 + 1.1 * u);
        ctx.beginPath();
        ctx.moveTo(x, y);
        ctx.lineTo(nx, ny);
        ctx.stroke();
      }
      x = nx;
      y = ny;
    }
  }
  disc(ctx, c.x, c.y, r * 0.5, mixRgb(color, WHITE, 0.9), 1);
};

const whisper: LightGlyph = (ctx, c, color, r) => {
  const cold = mixRgb(color, [170, 210, 255], 0.55);
  const points = Array.from({ length: 7 }, (_, i) => {
    const speed = (i % 2 ? -1 : 1) * (0.12 + seededRand(c.nodeId, 40 + i) * 0.18);
    const angle = seededRand(c.nodeId, 20 + i) * TAU + seconds(c) * speed;
    const reach = r * (1.5 + i / 3);
    return [c.x + reach * Math.cos(angle), c.y + reach * Math.sin(angle)] as const;
  });
  ctx.strokeStyle = rgba(cold, 0.16);
  ctx.lineWidth = hairline(0.6);
  ctx.beginPath();
  points.forEach(([x, y], i) => (i ? ctx.lineTo(x, y) : ctx.moveTo(x, y)));
  ctx.stroke();
  points.forEach(([x, y], i) =>
    disc(ctx, x, y, r * (0.16 + (i % 3) * 0.06), mixRgb(cold, WHITE, 0.5), 0.8)
  );
  disc(ctx, c.x, c.y, r * 0.38, cold, 0.6);
};

const abomination: LightGlyph = (ctx, c, color, r) => {
  halo(ctx, c.x, c.y, r * 5, color, 0.14 * flicker(c));
  for (const glyph of [rift, maw, whisper]) glyph(ctx, c, color, r * 1.2);
};

const anomalies = [rift, maw, whisper, abomination];
const unknown: LightGlyph = (ctx, c, color, r) =>
  anomalies[stringHash(c.nodeId) % 4](ctx, c, color, r);

const LIGHT_GLYPHS: ReadonlyArray<[CelestialBody, LightGlyph]> = [
  [CelestialBody.GALAXY, galaxy],
  [CelestialBody.STAR, star],
  [CelestialBody.PLANET, planet],
  [CelestialBody.MOON, moon],
  [CelestialBody.ASTEROID, asteroid],
  [CelestialBody.NEBULA, nebula],
  [CelestialBody.COMET, comet],
  [CelestialBody.SATELLITE, satellite],
  [CelestialBody.BLACKHOLE, blackhole],
  [CelestialBody.DUST, dust],
  [CelestialBody.DEBRIS, debris],
  [CelestialBody.TECHNICAL, technical],
  [CelestialBody.UNKNOWN, unknown],
  [CelestialBody.REALITY_RIFT, rift],
  [CelestialBody.CHROMATIC_MAW, maw],
  [CelestialBody.VOID_WHISPER, whisper],
  [CelestialBody.COSMIC_ABOMINATION, abomination],
];

/** Point every body at its light glyph. */
export function registerLightDrawers(): void {
  for (const [body, glyph] of LIGHT_GLYPHS) {
    const typeColor = lightTypeColor(body.isAnomaly ? "unknown" : body.type);
    body.drawFunction = (ctx, c) => {
      // P11-4: the cluster color resolved per node wins over the type family
      // color; the type still reads through the shape of the light.
      const color = (c.clusterRgb as Rgb | undefined) ?? typeColor;
      glyph(ctx, c, color, lightCoreRadius(body.type, c.r) * zoomCompensation());
    };
  }
}

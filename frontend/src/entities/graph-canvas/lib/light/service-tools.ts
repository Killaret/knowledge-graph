import type { BlackHoleState } from "../black-hole";
import type { GhostNodeState } from "../ghost-node";
import { disc, halo } from "./glyphs";
import { rgba, WHITE, type Rgb } from "./palette";
import { lightFrame } from "./style";

const TOOL: Rgb = [220, 228, 255];
const WARN: Rgb = [255, 143, 128];
const toolTime = () => (lightFrame.ambient && !lightFrame.stable ? lightFrame.time / 1000 : 0);

export function drawFunnel(ctx: CanvasRenderingContext2D, zone: BlackHoleState): void {
  if (zone.visibility <= 0) return;
  const { x, y, radius, armed, hovered } = zone;
  const color = hovered && armed ? WARN : TOOL;
  ctx.save();
  ctx.globalAlpha *= zone.visibility;
  ctx.globalCompositeOperation = "lighter";
  for (let i = 0; i < 4; i++) {
    const u = (0.125 + i / 4 + toolTime() * (armed ? 0.5 : 0.22)) % 1;
    ctx.strokeStyle = rgba(color, (armed ? 0.55 : 0.28) * Math.sin(Math.PI * u));
    ctx.lineWidth = 0.9 + u * 0.5;
    ctx.beginPath();
    ctx.arc(x, y, radius * (armed ? 1.25 : 1) * (1.25 - u * 1.05), 0, Math.PI * 2);
    ctx.stroke();
  }
  disc(ctx, x, y, 1.6, color, 0.9);
  if (armed) {
    ctx.font = "12px sans-serif";
    ctx.fillStyle = rgba(color, hovered ? 0.95 : 0.75);
    ctx.textAlign = "center";
    ctx.fillText((hovered ? zone.dropLabel : zone.dragLabel) ?? "", x, y - radius * 1.6);
  }
  ctx.restore();
}

export function drawGhostStar(ctx: CanvasRenderingContext2D, ghost: GhostNodeState): void {
  const { x, y, radius, hovered } = ghost;
  const b = 0.925 + 0.075 * Math.sin(toolTime() * 1.6);
  const reach = radius * (hovered ? 1.15 : 0.85);
  ctx.save();
  ctx.globalCompositeOperation = "lighter";
  halo(ctx, x, y, radius * (hovered ? 1.9 : 1.5), TOOL, (hovered ? 0.22 : 0.1) * b);
  for (const [dx, dy] of [
    [1, 0],
    [-1, 0],
    [0, 1],
    [0, -1],
  ]) {
    const tx = x + dx * reach,
      ty = y + dy * reach;
    const grad = ctx.createLinearGradient(x, y, tx, ty);
    grad.addColorStop(0, rgba(WHITE, hovered ? 0.95 : 0.55 * b));
    grad.addColorStop(1, rgba(TOOL, 0));
    ctx.strokeStyle = grad;
    ctx.lineWidth = hovered ? 1.6 : 1.2;
    ctx.beginPath();
    ctx.moveTo(x, y);
    ctx.lineTo(tx, ty);
    ctx.stroke();
  }
  disc(ctx, x, y, hovered ? 2.2 : 1.6, WHITE, b);
  ctx.restore();
}

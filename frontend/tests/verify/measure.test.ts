/**
 * Тесты чистой геометрии measure.ts — без браузера, node:test.
 * Прогон: cd frontend && npx tsx --test tests/verify/measure.test.ts
 *
 * Каждая мутация здесь проверена красной вручную при написании: порог перекрытия,
 * знак overflow, формула контраста — малейшее искажение ломает тест.
 */
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  assessLabelOverlap,
  assessViewportFit,
  contrastRatio,
  hitTargetOk,
  labelFontSize,
  labelRectScreen,
  parseCssColor,
  rectsOverlapArea,
  relativeLuminance,
  truncTitle,
} from "./measure";

test("truncTitle повторяет рендерер: 14 символов без усечения, 15+ → 12+…", () => {
  assert.equal(truncTitle("12345678901234"), "12345678901234");
  assert.equal(truncTitle("123456789012345"), "123456789012…");
  assert.equal(truncTitle(""), "Untitled");
  assert.equal(truncTitle(null), "Untitled");
});

test("labelFontSize: min(14, r·0.65) — cap на 14 при больших радиусах", () => {
  assert.equal(labelFontSize(16), Math.min(14, 16 * 0.65));
  assert.equal(labelFontSize(100), 14);
  assert.equal(labelFontSize(0), 0);
});

test("labelRectScreen: центрирование по x, верх на y+r+6, масштаб k", () => {
  const r = labelRectScreen(100, 50, 16, 80, { x: 10, y: 20, k: 2 });
  // экранный центр узла x: 100·2+10 = 210; ширина 80·2=160 → x0 = 210-80 = 130
  assert.equal(r.x, 130);
  // верх: (50+16+6)·2+20 = 164
  assert.equal(r.y, 164);
  assert.equal(r.w, 160);
  // высота: min(14,10.4)=10.4 ·2·1.2 = 24.96
  assert.ok(Math.abs(r.h - 24.96) < 0.01);
});

test("rectsOverlapArea: нет пересечения — 0, частичное — площадь, вложение — площадь меньшего", () => {
  const a = { x: 0, y: 0, w: 10, h: 10 };
  assert.equal(rectsOverlapArea(a, { x: 20, y: 20, w: 5, h: 5 }), 0);
  assert.equal(rectsOverlapArea(a, { x: 5, y: 5, w: 10, h: 10 }), 25);
  assert.equal(rectsOverlapArea(a, { x: 2, y: 2, w: 4, h: 4 }), 16);
  // касание гранью — не перекрытие
  assert.equal(rectsOverlapArea(a, { x: 10, y: 0, w: 5, h: 5 }), 0);
});

test("assessLabelOverlap: порог 0.25 — касание мимо, массовое наложение ловится", () => {
  const boxes = [
    { id: "a", rect: { x: 0, y: 0, w: 100, h: 20 } },
    { id: "b", rect: { x: 10, y: 5, w: 100, h: 20 } }, // пересечение 90×15=1350 от 2000 = 0.675
    { id: "c", rect: { x: 500, y: 500, w: 100, h: 20 } }, // далеко
  ];
  const res = assessLabelOverlap(boxes);
  assert.equal(res.pairs.length, 1);
  assert.equal(res.pairs[0].a, "a");
  assert.equal(res.pairs[0].b, "b");
  assert.ok(res.worst > 0.6);

  // слабое касание: пересечение 10×20=200/2000=0.1 < 0.25 — не дефект
  const light = assessLabelOverlap([
    { id: "a", rect: { x: 0, y: 0, w: 100, h: 20 } },
    { id: "b", rect: { x: 90, y: 0, w: 100, h: 20 } },
  ]);
  assert.equal(light.pairs.length, 0);
  assert.ok(light.worst > 0.05, "worst фиксируется и для подпороговых — видно в журнале");
});

test("assessViewportFit: внутри — fits, вылезание — честный overflow по сторонам", () => {
  const inside = assessViewportFit([{ x: 100, y: 100, r: 16 }], 800, 600);
  assert.equal(inside.fits, true);
  const out = assessViewportFit([{ x: -5, y: 100, r: 16 }], 800, 600);
  assert.equal(out.fits, false);
  assert.ok(out.overflowPx.left > 0, "узел вылез влево — left overflow положительный");
  assert.equal(out.overflowPx.right, 0);
  const margin = assessViewportFit([{ x: 20, y: 100, r: 16 }], 800, 600, 10);
  assert.equal(margin.fits, false, "x-r=4 < margin 10 — не вписался с полем");
});

test("contrastRatio: белый/чёрный = 21, одинаковые = 1, реальный серый на тёмном", () => {
  const white: [number, number, number] = [255, 255, 255];
  const black: [number, number, number] = [0, 0, 0];
  assert.ok(Math.abs(contrastRatio(white, black) - 21) < 0.1);
  assert.ok(Math.abs(contrastRatio(white, white) - 1) < 0.001);
  // симметричность
  assert.equal(contrastRatio(white, black), contrastRatio(black, white));
  // типичный дефект: серый #777 на тёмном #121218 — контраст низкий но не 1
  const ratio = contrastRatio([119, 119, 119], [18, 18, 24]);
  assert.ok(ratio > 1 && ratio < 4.5, `слабый контраст ловится порогом 4.5: ${ratio}`);
});

test("relativeLuminance: чёрный 0, белый 1, монотонность канала", () => {
  assert.equal(relativeLuminance(0, 0, 0), 0);
  assert.ok(Math.abs(relativeLuminance(255, 255, 255) - 1) < 0.001);
  assert.ok(relativeLuminance(128, 0, 0) < relativeLuminance(200, 0, 0));
});

test("parseCssColor: rgb, rgba, прозрачность, мусор — null", () => {
  assert.deepEqual(parseCssColor("rgb(255, 0, 128)"), [255, 0, 128, 1]);
  assert.deepEqual(parseCssColor("rgba(10, 20, 30, 0.5)"), [10, 20, 30, 0.5]);
  assert.equal(parseCssColor("transparent"), null);
  assert.equal(parseCssColor("not-a-color"), null);
});

test("hitTargetOk: WCAG 24px — граница включительно, любая меньшая сторона красная", () => {
  assert.equal(hitTargetOk(24, 24), true);
  assert.equal(hitTargetOk(100, 24), true);
  assert.equal(hitTargetOk(24, 100), true);
  assert.equal(hitTargetOk(23.999, 100), false);
  assert.equal(hitTargetOk(100, 23.999), false);
  assert.equal(hitTargetOk(0, 100), false);
});

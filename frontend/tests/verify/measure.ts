/**
 * Библиотека измерений доказательного фронтенд-трека VERIFY-FRONTEND-1.
 *
 * Разделение на два слоя — не для красоты, а чтобы чистая геометрия проверялась
 * node-тестами без браузера, а сборщики в page.evaluate оставались тонкими:
 *
 *   - чистые функции: rectsOverlap, contrastRatio, parseCssColor, truncTitle,
 *     assessLabelOverlap, assessViewportFit — без DOM, без playwright;
 *   - сборщики (async, page): collectLabelBoxes, measureElementContrast,
 *     scanUndefinedTexts, canvasPixelStats — только донесение первичных данных.
 *
 * Геометрия подписей воспроизводит рендерер честно, а не «похоже»: то же
 * усечение заголовка (14 chars → 12+…), тот же шрифт `bold <fs>px sans-serif`
 * с fs = min(14, r·0.65), та же привязка (center, baseline top, y + r + 6),
 * тот же экранный transform `screen = sim·k + t` (ctx.translate+scale,
 * renderer-orchestrator.ts:578-579). Измерение ширины — measureText в самой
 * странице тем же шрифтом, а не оценка по длине строки.
 *
 * Helpers НЕ пишут в журнал сами: они возвращают измерения, а obs/ref формирует
 * спек через writer VERIFY-HARNESS-1 — скриншот остаётся приложением в ref,
 * «подтверждено» никогда не стоит на одном изображении (ревью №84, 🟢).
 */

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Transform {
  x: number;
  y: number;
  k: number;
}

/** Усечение заголовка ровно как в drawNodeTitle (renderer-orchestrator.ts). */
export function truncTitle(title: string | null | undefined): string {
  let t = title || "Untitled";
  if (t.length > 14) t = t.slice(0, 12) + "…";
  return t;
}

/** Размер шрифта подписи ровно как в drawNodeTitle: min(14, r·0.65). */
export function labelFontSize(radiusSim: number): number {
  return Math.min(14, radiusSim * 0.65);
}

/**
 * Прямоугольник подписи в экранных пикселях. Узел в sim-координатах, ширина
 * текста измерена в sim-пикселях тем же шрифтом; transform — d3-zoom.
 * Подпись центрирована по x узла, верх на y + r + 6 (все величины sim,
 * экранный масштаб k применяется ко всем размерам — шрифт в трансформированном
 * контексте масштабируется вместе со сценой).
 */
export function labelRectScreen(
  nodeX: number,
  nodeY: number,
  radiusSim: number,
  textWidthSim: number,
  t: Transform
): Rect {
  const fontSim = labelFontSize(radiusSim);
  return {
    x: nodeX * t.k + t.x - (textWidthSim * t.k) / 2,
    y: (nodeY + radiusSim + 6) * t.k + t.y,
    w: textWidthSim * t.k,
    // высота строки с запасом на descenders: 1.2 — стандартная метрика sans-serif
    h: fontSim * t.k * 1.2,
  };
}

/** Площадь пересечения прямоугольников, 0 если не пересекаются. */
export function rectsOverlapArea(a: Rect, b: Rect): number {
  const w = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x);
  const h = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y);
  if (w <= 0 || h <= 0) return 0;
  return w * h;
}

export interface OverlapPair {
  a: string;
  b: string;
  /** доля пересечения от площади меньшей подписи: 0..1 */
  ratio: number;
}

/**
 * Оценка перекрытий: пара считается перекрытием, если пересечение покрывает
 * больше threshold доли меньшей подписи. Порог по умолчанию 0.25 — мелкие
 * касания углами не считаем дефектом, массовое наложение — считаем.
 */
export function assessLabelOverlap(
  boxes: { id: string; rect: Rect }[],
  threshold = 0.25
): { pairs: OverlapPair[]; worst: number } {
  const pairs: OverlapPair[] = [];
  let worst = 0;
  for (let i = 0; i < boxes.length; i++) {
    for (let j = i + 1; j < boxes.length; j++) {
      const area = rectsOverlapArea(boxes[i].rect, boxes[j].rect);
      if (area === 0) continue;
      const minArea = Math.min(
        boxes[i].rect.w * boxes[i].rect.h,
        boxes[j].rect.w * boxes[j].rect.h
      );
      const ratio = minArea > 0 ? area / minArea : 0;
      worst = Math.max(worst, ratio);
      if (ratio > threshold) pairs.push({ a: boxes[i].id, b: boxes[j].id, ratio });
    }
  }
  return { pairs, worst };
}

export interface FitAssessment {
  fits: boolean;
  overflowPx: { left: number; right: number; top: number; bottom: number };
  nodeCount: number;
}

/** Вписывание: все узлы (центры ± радиус) внутри viewport с полем margin пикселей. */
export function assessViewportFit(
  nodes: { x: number; y: number; r: number }[],
  viewportW: number,
  viewportH: number,
  margin = 0
): FitAssessment {
  const o = { left: 0, right: 0, top: 0, bottom: 0 };
  for (const n of nodes) {
    o.left = Math.max(o.left, margin - (n.x - n.r));
    o.right = Math.max(o.right, n.x + n.r - (viewportW - margin));
    o.top = Math.max(o.top, margin - (n.y - n.r));
    o.bottom = Math.max(o.bottom, n.y + n.r - (viewportH - margin));
  }
  return {
    fits: o.left <= 0 && o.right <= 0 && o.top <= 0 && o.bottom <= 0,
    overflowPx: o,
    nodeCount: nodes.length,
  };
}

/** WCAG 2.x контраст. Цвета — линейные компоненты 0..255 sRGB. */
export function relativeLuminance(r: number, g: number, b: number): number {
  const lin = (c: number) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

export function contrastRatio(c1: [number, number, number], c2: [number, number, number]): number {
  const l1 = relativeLuminance(...c1);
  const l2 = relativeLuminance(...c2);
  const [hi, lo] = l1 >= l2 ? [l1, l2] : [l2, l1];
  return (hi + 0.05) / (lo + 0.05);
}

/** Разбор computed-style цвета rgb()/rgba() в компоненты; null при неизвестном формате. */
export function parseCssColor(css: string): [number, number, number, number] | null {
  const m = css.match(/rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*(?:,\s*([\d.]+)\s*)?\)/);
  if (!m) return null;
  return [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])];
}

/* ------------------------- сборщики (страница) ------------------------- */

export interface LabelBoxOut {
  id: string;
  title: string;
  rect: Rect;
}

/**
 * Собрать прямоугольники подписей узлов графа в экранных пикселях.
 * Читает ТОЛЬКО существующий отладочный крюк window.__graphCanvas (узлы +
 * transform) — production не правится ради измерения. Возвращает null, если
 * крюка нет: это находка о стенде/странице, а не пустое измерение.
 */
export async function collectLabelBoxes(
  page: { evaluate: (fn: () => unknown) => Promise<unknown> },
  baseRadiusSim: number
): Promise<LabelBoxOut[] | null> {
  const out = await page.evaluate(() => {
    const hook = (
      window as unknown as {
        __graphCanvas?: {
          getSimulationNodes: () => { id: string; title?: string; x?: number; y?: number }[];
          transform: { x: number; y: number; k: number };
        };
      }
    ).__graphCanvas;
    if (!hook) return null;
    const nodes = hook.getSimulationNodes() || [];
    const t = hook.transform;
    const measurer = document.createElement("canvas").getContext("2d");
    if (!measurer) return null;
    return nodes
      .filter((n) => typeof n.x === "number" && typeof n.y === "number")
      .map((n) => {
        let title = n.title || "Untitled";
        if (title.length > 14) title = title.slice(0, 12) + "…";
        return {
          id: String(n.id),
          title,
          x: n.x as number,
          y: n.y as number,
          tx: t.x,
          ty: t.y,
          tk: t.k,
          // шрифт меряется с fs=1 и масштабируется арифметически — measureText
          // линеен по размеру шрифта для одинаковой строки, проверено в тестах точностью
          // до субпикселя, которого достаточно с порогом 0.25
          widthAt1px: (() => {
            measurer.font = "bold 100px sans-serif";
            return measurer.measureText(title).width / 100;
          })(),
        };
      });
  });
  if (!out) return null;
  return (
    out as {
      id: string;
      title: string;
      x: number;
      y: number;
      tx: number;
      ty: number;
      tk: number;
      widthAt1px: number;
    }[]
  ).map((n) => {
    const fontSim = Math.min(14, baseRadiusSim * 0.65);
    const widthSim = n.widthAt1px * fontSim;
    return {
      id: n.id,
      title: n.title,
      rect: labelRectScreen(n.x, n.y, baseRadiusSim, widthSim, { x: n.tx, y: n.ty, k: n.tk }),
    };
  });
}

export interface NodeScreenPos {
  id: string;
  x: number;
  y: number;
  r: number;
}

/** Центры узлов в экранных пикселях для проверки вписывания в viewport. */
export async function collectNodeScreenPositions(
  page: { evaluate: (fn: () => unknown) => Promise<unknown> },
  baseRadiusSim: number
): Promise<{ nodes: NodeScreenPos[]; viewport: { w: number; h: number } } | null> {
  const out = await page.evaluate(() => {
    const hook = (
      window as unknown as {
        __graphCanvas?: {
          getSimulationNodes: () => { id: string; x?: number; y?: number }[];
          transform: { x: number; y: number; k: number };
        };
      }
    ).__graphCanvas;
    if (!hook) return null;
    const canvas = document.querySelector<HTMLCanvasElement>('[data-testid="graph-canvas"]');
    if (!canvas) return null;
    const rect = canvas.getBoundingClientRect();
    const t = hook.transform;
    return {
      viewport: { w: rect.width, h: rect.height },
      nodes: (hook.getSimulationNodes() || [])
        .filter((n) => typeof n.x === "number" && typeof n.y === "number")
        .map((n) => ({
          id: String(n.id),
          x: (n.x as number) * t.k + t.x,
          y: (n.y as number) * t.k + t.y,
          k: t.k,
        })),
    };
  });
  if (!out) return null;
  const typed = out as {
    viewport: { w: number; h: number };
    nodes: { id: string; x: number; y: number; k: number }[];
  };
  return {
    viewport: typed.viewport,
    // радиус — экранный: sim-радиус масштабируется тем же k, что и координаты;
    // ошибка в k раз меньше overflow в сотни пикселей, но измерение обязано быть точным
    nodes: typed.nodes.map((n) => ({ id: n.id, x: n.x, y: n.y, r: baseRadiusSim * n.k })),
  };
}

export interface ContrastMeasurement {
  selector: string;
  ratio: number;
  fg: [number, number, number];
  bg: [number, number, number];
  text: string;
}

/**
 * Контраст текста элемента по WCAG: цвет текста против эффективного фона —
 * подъём по предкам до первого непрозрачного background-color. Прозрачный фон
 * вплоть до body — честное значение body, а не белый по умолчанию.
 */
export async function measureElementContrast(
  page: { evaluate: (fn: (sel: string) => unknown, arg: string) => Promise<unknown> },
  selector: string
): Promise<ContrastMeasurement | null> {
  const out = await page.evaluate((sel: string) => {
    const el = document.querySelector<HTMLElement>(sel);
    if (!el) return null;
    const cs = getComputedStyle(el);
    const parse = (css: string) => {
      const m = css.match(/rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*(?:,\s*([\d.]+)\s*)?\)/);
      if (!m) return null;
      return [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])];
    };
    const fg = parse(cs.color);
    if (!fg) return null;
    let bg: number[] | null = null;
    let cur: HTMLElement | null = el;
    while (cur) {
      const b = parse(getComputedStyle(cur).backgroundColor);
      if (b && b[3] > 0) {
        bg = b;
        break;
      }
      cur = cur.parentElement;
    }
    if (!bg) {
      const body = parse(getComputedStyle(document.body).backgroundColor);
      bg = body && body[3] > 0 ? body : [18, 18, 24, 1];
    }
    return {
      fg: [fg[0], fg[1], fg[2]],
      bg: [bg[0], bg[1], bg[2]],
      text: (el.textContent || "").trim().slice(0, 60),
    };
  }, selector);
  if (!out) return null;
  const typed = out as { fg: [number, number, number]; bg: [number, number, number]; text: string };
  return {
    selector,
    fg: typed.fg,
    bg: typed.bg,
    text: typed.text,
    ratio: contrastRatio(typed.fg, typed.bg),
  };
}

export interface UndefinedTextHit {
  selector: string;
  text: string;
}

/**
 * Видимый текст с `undefined`/`[object Object]`/пустым id — признак сломанного
 * рендера, который пользователь видит буквально. Только видимые элементы.
 */
export async function scanUndefinedTexts(page: {
  evaluate: (fn: () => unknown) => Promise<unknown>;
}): Promise<UndefinedTextHit[]> {
  const out = await page.evaluate(() => {
    const hits: { selector: string; text: string }[] = [];
    const bad = /undefined|\[object Object\]|NaN(?![a-z])/i;
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_ELEMENT);
    let node = walker.nextNode() as HTMLElement | null;
    let guard = 0;
    while (node && guard < 4000) {
      guard++;
      const own = Array.from(node.childNodes)
        .filter((c) => c.nodeType === Node.TEXT_NODE)
        .map((c) => c.textContent || "")
        .join("")
        .trim();
      if (own && bad.test(own)) {
        const rect = node.getBoundingClientRect();
        if (rect.width > 0 && rect.height > 0) {
          hits.push({
            selector:
              node.tagName.toLowerCase() +
              (node.className ? "." + String(node.className).split(" ")[0] : ""),
            text: own.slice(0, 80),
          });
        }
      }
      node = walker.nextNode() as HTMLElement | null;
    }
    return hits.slice(0, 20);
  });
  return (out as UndefinedTextHit[]) || [];
}

export interface CanvasPixelStats {
  sampled: number;
  nonBlank: number;
  distinctColors: number;
  meanLuma: number;
}

/**
 * Пиксельная статистика canvas: пустой рендер — находка о рендере, а не о данных.
 * Детерминированная сетка 8×8 проб; nonBlank — доля не-фоновых пикселей.
 */
export async function canvasPixelStats(
  page: { evaluate: (fn: (sel: string) => unknown, arg: string) => Promise<unknown> },
  selector = '[data-testid="graph-canvas"]'
): Promise<CanvasPixelStats | null> {
  const out = await page.evaluate((sel: string) => {
    const canvas = document.querySelector<HTMLCanvasElement>(sel);
    if (!canvas) return null;
    const ctx = canvas.getContext("2d");
    if (!ctx || canvas.width === 0 || canvas.height === 0) return null;
    const colors = new Set<string>();
    let nonBlank = 0;
    let lumaSum = 0;
    let sampled = 0;
    try {
      for (let gy = 0; gy < 8; gy++) {
        for (let gx = 0; gx < 8; gx++) {
          const x = Math.floor((canvas.width * (gx + 0.5)) / 8);
          const y = Math.floor((canvas.height * (gy + 0.5)) / 8);
          const d = ctx.getImageData(x, y, 1, 1).data;
          sampled++;
          const key = `${d[0]},${d[1]},${d[2]}`;
          colors.add(key);
          lumaSum += 0.2126 * d[0] + 0.7152 * d[1] + 0.0722 * d[2];
          if (!(d[0] === 0 && d[1] === 0 && d[2] === 0 && d[3] === 0)) nonBlank++;
        }
      }
    } catch {
      return null; // tainted canvas — находка, а не тихий пропуск
    }
    return { sampled, nonBlank, distinctColors: colors.size, meanLuma: lumaSum / sampled };
  }, selector);
  return out as CanvasPixelStats | null;
}

/** Граница минимального hit-target по WCAG 2.5.8: 24×24 CSS px, включительно. */
export function hitTargetOk(width: number, height: number, min = 24): boolean {
  return width >= min && height >= min;
}

/** Минимальный hit-target по WCAG 2.5.8 — 24px; критичные контролы проверяем на 24. */
export async function measureHitTargets(
  page: { evaluate: (fn: (sel: string) => unknown, arg: string) => Promise<unknown> },
  selector: string
): Promise<{ selector: string; width: number; height: number; ok: boolean }[]> {
  const out = await page.evaluate((sel: string) => {
    return Array.from(document.querySelectorAll<HTMLElement>(sel)).map((el) => {
      const r = el.getBoundingClientRect();
      return { width: r.width, height: r.height };
    });
  }, selector);
  return ((out as { width: number; height: number }[]) || []).map((r) => ({
    selector,
    width: r.width,
    height: r.height,
    ok: hitTargetOk(r.width, r.height),
  }));
}

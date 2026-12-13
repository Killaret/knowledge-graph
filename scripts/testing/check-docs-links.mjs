// Documentation hygiene: local markdown links must resolve, and `npm run`
// targets quoted as instructions must exist.
//
// Why this exists: COMMANDS.md spent months pointing at three scripts that had
// been deleted and one npm target that never existed, and nobody noticed
// because nothing checked. A one-time cleanup rots; this does not.
//
// Historical documents are exempt. They quote the state of the world on the day
// they were written — a journal entry naming a since-renamed file is correct,
// not broken — so rewriting them would erase history. The exempt set is listed
// below and deliberately narrow: everything else is expected to be true today.

import { readFileSync, readdirSync, statSync, existsSync } from "node:fs";
import { join, dirname, resolve, relative, sep } from "node:path";
import { inflateRawSync } from "node:zlib";

const repoRoot = resolve(process.argv[2] ?? ".");

const SKIP_DIRS = new Set(["node_modules", ".git", ".svelte-kit", "dist", "build", "coverage", "huggingface_cache"]);

const EXTRA_FILES = new Set([".windsurfrules"]);

// Documents that record the past rather than describe the present.
const HISTORICAL = [
    "docs/archive",
    "docs/tasks",
    "docs/AI_LOG.md",
    "docs/AI_HANDOFF.md",
    "docs/agents/AI_PROCESS_AUDIT.md",
    "docs/agents/MANUAL_TEST_FEEDBACK.md",
    "CHANGELOG.md",
];

const isHistorical = (rel) =>
    HISTORICAL.some((h) => rel === h || rel.startsWith(h + "/"));

function walk(dir, out = []) {
    for (const entry of readdirSync(dir)) {
        if (SKIP_DIRS.has(entry)) continue;
        const full = join(dir, entry);
        if (statSync(full).isDirectory()) walk(full, out);
        // .windsurfrules is the normative source and carries markdown links, but
        // has no extension — it was the one file this check could not see, and a
        // dead ROADMAP.ru.md reference had been sitting in it.
        else if (entry.endsWith(".md") || EXTRA_FILES.has(entry)) out.push(full);
    }
    return out;
}

// Links and commands need opposite treatment, which is why there are two passes.
//
// Links: code spans hold examples, not links — a `[title](url)` describing a
// return value is text. Blanking them avoids false positives, and a check that
// cries wolf gets ignored.
//
// Commands: documented commands live *inside* fenced blocks, so scanning the
// stripped text would leave this half of the check dead on arrival. Found by
// mutation — an npm target inside a bash fence went unnoticed.
function stripCodeForLinks(text) {
    return text
        .replace(/```[\s\S]*?```/g, "")
        .replace(/`[^`\n]*`/g, "");
}

const npmScripts = new Set();
for (const pkg of ["package.json", "frontend/package.json", "tests/package.json"]) {
    const full = join(repoRoot, pkg);
    if (!existsSync(full)) continue;
    const parsed = JSON.parse(readFileSync(full, "utf8"));
    for (const name of Object.keys(parsed.scripts ?? {})) npmScripts.add(name);
}

const linkPattern = /\[[^\]]*\]\(([^)\s]+?)(?:#[^)]*)?\)/g;
const npmPattern = /npm run ([a-zA-Z0-9:_-]+)/g;

function hexLuminance(hex) {
    const channels = [1, 3, 5].map((start) => parseInt(hex.slice(start, start + 2), 16) / 255);
    const linear = channels.map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
    return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2];
}

function contrastRatio(a, b) {
    const first = hexLuminance(a);
    const second = hexLuminance(b);
    return (Math.max(first, second) + 0.05) / (Math.min(first, second) + 0.05);
}

function styleColor(style, key) {
    const value = style.match(new RegExp(`(?:^|;)${key}=([^;]+)`))?.[1];
    return value && /^#[0-9a-f]{6}$/i.test(value) ? value : null;
}

function decodeXmlEntities(text) {
    return text
        .replace(/&lt;/g, "<")
        .replace(/&gt;/g, ">")
        .replace(/&quot;/g, '"')
        .replace(/&#39;/g, "'")
        .replace(/&amp;/g, "&");
}

function drawioPages(text) {
    return [...text.matchAll(/<diagram\b([^>]*)>([\s\S]*?)<\/diagram>/g)].map((match, index) => {
        const attrs = match[1];
        const body = match[2].trim();
        const id = attrs.match(/\bid="([^"]+)"/)?.[1] ?? `page-${index}`;
        if (body.startsWith("<mxGraphModel")) {
            return { id, xml: match[0], error: null };
        }
        try {
            const inflated = inflateRawSync(Buffer.from(body, "base64")).toString("utf8");
            return { id, xml: decodeURIComponent(inflated), error: null };
        } catch (error) {
            return { id, xml: "", error };
        }
    });
}

// The architecture overview is user-facing documentation too. draw.io export
// drops the mxGraphModel page colour, so the dark canvas exists as a locked
// layer; black default labels or the old light palette are a regression, not a
// style choice.
function validateArchitectureDrawio(text) {
    const problems = [];
    const pages = drawioPages(text);
    if (pages.length < 3) {
        problems.push(`expected at least 3 diagram pages, found ${pages.length}`);
    }

    const forbiddenTokens = [
        "fillcolor=#dae8fc",
        "fillcolor=#d5e8d4",
        "fillcolor=#fff2cc",
        "fillcolor=#f8cecc",
        "fillcolor=#f5f5f5",
        "fillcolor=#ffffff",
        "swimlanefillcolor=#ffffff",
        "fontcolor=#666666",
    ];

    for (const pageInfo of pages) {
        const page = pageInfo.xml;
        const id = pageInfo.id;
        const prefix = `knowledge-graph-overview.drawio/${id}`;
        if (pageInfo.error) {
            problems.push(`${prefix}: compressed page cannot be decoded`);
            continue;
        }
        const model = page.match(/<mxGraphModel\b[^>]*>/)?.[0] ?? "";
        const modelLower = model.toLowerCase();
        if (!modelLower.includes('background="#0f172a"')) {
            problems.push(`${prefix}: mxGraphModel lacks background="#0F172A"`);
        }
        if (!modelLower.includes('adaptivecolors="none"')) {
            problems.push(`${prefix}: mxGraphModel lacks adaptiveColors="none"`);
        }

        const layerTag = page.match(/<mxCell\b[^>]*\bid="layerBackground"[^>]*>/)?.[0] ?? "";
        const defaultLayerIndex = page.indexOf('<mxCell id="1" parent="0"');
        const layerIndex = page.indexOf('<mxCell id="layerBackground"');
        if (!layerTag) {
            problems.push(`${prefix}: missing locked layerBackground layer`);
        } else {
            if (!layerTag.includes('parent="0"') || !layerTag.includes("locked=1")) {
                problems.push(`${prefix}: layerBackground must be a locked root layer`);
            }
            if (defaultLayerIndex < 0 || layerIndex < 0 || layerIndex > defaultLayerIndex) {
                problems.push(`${prefix}: layerBackground must render below the default layer`);
            }
        }

        const backgroundTag = page.match(/<mxCell\b[^>]*\bid="backgroundCanvas"[^>]*>/)?.[0] ?? "";
        const backgroundStyle = (backgroundTag.match(/style="([^"]*)"/)?.[1] ?? "").toLowerCase();
        if (!backgroundTag) {
            problems.push(`${prefix}: missing backgroundCanvas export rectangle`);
        } else {
            if (!backgroundTag.includes('parent="layerBackground"') || !backgroundTag.includes('vertex="1"')) {
                problems.push(`${prefix}: backgroundCanvas must be a vertex in layerBackground`);
            }
            if (!backgroundStyle.includes("fillcolor=#0f172a") || !backgroundStyle.includes("strokecolor=none")) {
                problems.push(`${prefix}: backgroundCanvas must be dark and strokeless`);
            }
        }

        const lowerPage = page.toLowerCase();
        for (const token of forbiddenTokens) {
            if (lowerPage.includes(token)) {
                problems.push(`${prefix}: legacy light-theme token ${token}`);
            }
        }

        for (const cellMatch of page.matchAll(/<mxCell\b[^>]*>/g)) {
            const tag = cellMatch[0];
            const cellId = tag.match(/\bid="([^"]+)"/)?.[1] ?? "unknown";
            const style = tag.match(/style="([^"]*)"/)?.[1] ?? "";
            if (tag.includes('vertex="1"') && cellId !== "backgroundCanvas") {
                const fontColor = styleColor(style, "fontColor");
                const fillColor = styleColor(style, "fillColor") ?? "#0F172A";
                if (!fontColor) {
                    problems.push(`${prefix}/${cellId}: vertex lacks an explicit hex fontColor`);
                } else {
                    const ratio = contrastRatio(fontColor, fillColor);
                    if (ratio < 4.5) {
                        problems.push(`${prefix}/${cellId}: vertex text contrast ${ratio.toFixed(2)}:1 is below 4.5:1`);
                    }
                }

                const rawValue = tag.match(/\bvalue="([^"]*)"/)?.[1] ?? "";
                const decodedValue = decodeXmlEntities(rawValue);
                for (const fontMatch of decodedValue.matchAll(/<font\b[^>]*\bcolor=["']?(#[0-9a-f]{6})\b/gi)) {
                    const embeddedRatio = contrastRatio(fontMatch[1], fillColor);
                    if (embeddedRatio < 4.5) {
                        problems.push(`${prefix}/${cellId}: embedded label contrast ${embeddedRatio.toFixed(2)}:1 is below 4.5:1`);
                    }
                }
            }
            if (tag.includes('edge="1"')) {
                const fontColor = styleColor(style, "fontColor");
                const strokeColor = styleColor(style, "strokeColor");
                const labelBackground = styleColor(style, "labelBackgroundColor");
                if (!fontColor) problems.push(`${prefix}/${cellId}: edge lacks an explicit hex fontColor`);
                if (!strokeColor) problems.push(`${prefix}/${cellId}: edge lacks an explicit hex strokeColor`);
                if (!labelBackground) problems.push(`${prefix}/${cellId}: edge lacks an explicit hex labelBackgroundColor`);
                if (fontColor && labelBackground) {
                    const labelRatio = contrastRatio(fontColor, labelBackground);
                    if (labelRatio < 4.5) {
                        problems.push(`${prefix}/${cellId}: edge label contrast ${labelRatio.toFixed(2)}:1 is below 4.5:1`);
                    }
                }
                if (strokeColor) {
                    const strokeRatio = contrastRatio(strokeColor, "#0F172A");
                    if (strokeRatio < 3) {
                        problems.push(`${prefix}/${cellId}: edge stroke contrast ${strokeRatio.toFixed(2)}:1 is below 3:1`);
                    }
                }
            }
        }
    }
    return problems;
}

// Aggressive normalisation for the drawio ↔ markdown sync check: letters and
// digits only, so HTML tags, markdown emphasis, line-break positions and
// punctuation cannot produce false mismatches. Word order and wording still can.
function normalizeDiagramText(text) {
    return decodeXmlEntities(text)
        .replace(/&nbsp;/g, " ")
        .replace(/<[^>]*>/g, " ")
        .replace(/&[a-z]+;/g, " ")
        .toLowerCase()
        .replace(/[^\p{L}\p{N}]+/gu, "");
}

// knowledge-graph-overview.md is a reading derivative of the drawio file: every
// human-readable string in the diagram must appear in the markdown, otherwise
// the two have drifted. Phrases that only make sense inside the draw.io editor
// are stripped before comparing.
const editorOnlyPhrases = ["Зоны можно сворачивать и разворачивать."];

function validateOverviewMarkdownSync(drawioText, markdownText) {
    const problems = [];
    const mdNormalized = normalizeDiagramText(markdownText);
    for (const pageInfo of drawioPages(drawioText)) {
        if (pageInfo.error) continue; // decoding failure is already reported by validateArchitectureDrawio
        const prefix = `knowledge-graph-overview.drawio/${pageInfo.id}`;
        for (const cellMatch of pageInfo.xml.matchAll(/<mxCell\b[^>]*>/g)) {
            const tag = cellMatch[0];
            const cellId = tag.match(/\bid="([^"]+)"/)?.[1] ?? "unknown";
            if (cellId === "layerBackground" || cellId === "backgroundCanvas") continue;
            let rawValue = tag.match(/\bvalue="([^"]*)"/)?.[1] ?? "";
            for (const phrase of editorOnlyPhrases) rawValue = rawValue.split(phrase).join("");
            const normalized = normalizeDiagramText(rawValue);
            if (!normalized) continue;
            if (!mdNormalized.includes(normalized)) {
                const readable = decodeXmlEntities(rawValue).replace(/<[^>]*>/g, " ").replace(/\s+/g, " ").trim();
                problems.push(`${prefix}/${cellId}: markdown overview is missing "${readable.slice(0, 90)}"`);
            }
        }
    }
    return problems;
}

const brokenLinks = [];
const missingScripts = [];

for (const file of walk(repoRoot)) {
    const rel = relative(repoRoot, file).split(sep).join("/");
    // Фикстуры тестов — заведомо битые ссылки по замыслу, это данные, а не документация.
    if (
        rel.startsWith("scripts/ai/tests/fixtures/") ||
        rel.startsWith("scripts/testing/fixtures/") ||
        rel.startsWith("scripts/testing/seed-markdown/")
    ) continue;
    const raw = readFileSync(file, "utf8");
    const body = stripCodeForLinks(raw);

    for (const match of body.matchAll(linkPattern)) {
        const target = match[1].trim();
        if (/^(https?:|mailto:|tel:|javascript:|data:|#)/.test(target)) continue;
        if (!existsSync(resolve(dirname(file), decodeURIComponent(target)))) {
            brokenLinks.push(`${rel} -> ${target}`);
        }
    }

    if (isHistorical(rel)) continue;

    for (const match of raw.matchAll(npmPattern)) {
        // `npm run test:*` names a family of scripts, not one of them.
        const next = raw[match.index + match[0].length];
        if (next === "*" || match[1].endsWith(":")) continue;
        if (!npmScripts.has(match[1])) {
            missingScripts.push(`${rel} -> npm run ${match[1]}`);
        }
    }
}

const drawioPath = join(repoRoot, "docs", "architecture", "knowledge-graph-overview.drawio");
const overviewMdPath = join(repoRoot, "docs", "architecture", "knowledge-graph-overview.md");
const drawioProblems = [];
if (!existsSync(drawioPath)) {
    drawioProblems.push("docs/architecture/knowledge-graph-overview.drawio is missing");
} else if (!existsSync(overviewMdPath)) {
    drawioProblems.push("docs/architecture/knowledge-graph-overview.md is missing");
} else {
    const drawioText = readFileSync(drawioPath, "utf8");
    drawioProblems.push(...validateOverviewMarkdownSync(drawioText, readFileSync(overviewMdPath, "utf8")));
    drawioProblems.push(...validateArchitectureDrawio(readFileSync(drawioPath, "utf8")));
}

if (brokenLinks.length || missingScripts.length || drawioProblems.length) {
    console.error("Documentation drift detected.");
    if (brokenLinks.length) {
        console.error(`Broken local links (${brokenLinks.length}):`);
        for (const item of brokenLinks) console.error(`  ${item}`);
    }
    if (missingScripts.length) {
        console.error(`npm targets that do not exist (${missingScripts.length}):`);
        for (const item of missingScripts) console.error(`  ${item}`);
    }
    if (drawioProblems.length) {
        console.error(`Architecture drawio readability regressions (${drawioProblems.length}):`);
        for (const item of drawioProblems) console.error(`  ${item}`);
    }
    process.exit(1);
}

console.log("Docs OK: links, npm targets, and architecture drawio dark theme are intact.");

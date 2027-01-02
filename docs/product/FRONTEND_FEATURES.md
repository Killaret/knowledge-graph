# Frontend Features

## Double-Tap Zoom on Graph Canvas

### Overview

The graph canvas supports double-tap zoom functionality for mobile and touch devices, providing intuitive zoom interactions similar to map applications.

### How It Works

1. **First Double-Tap**: Zoom in 2x at the touch point
   - Scale factor: `transform.k *= 2`
   - Centers zoom at touch coordinates
   - Maintains relative positioning

2. **Second Double-Tap**: Reset to default view
   - Calls `resetView()` function
   - Returns to optimal zoom level for all nodes
   - Resets transform to default state

### Technical Implementation

**Location:** `frontend/src/features/graph-interaction/zoom-pan.ts` (wired into the canvas through `event-bridge.ts`; the canvas component is `frontend/src/widgets/graph-canvas/GraphCanvas.svelte`).

**State Variables:**

```typescript
let lastTouchTime = 0;
let lastTouchPos = { x: 0, y: 0 };
let tapCount = 0;
```

**Touch Detection Logic:**

```typescript
function handleTouchStart(e: TouchEvent) {
  if (!browser) return; // Skip in SSR

  if (e.touches.length === 1) {
    const now = Date.now();
    const touch = e.touches[0];
    const dx = Math.abs(touch.clientX - lastTouchPos.x);
    const dy = Math.abs(touch.clientY - lastTouchPos.y);

    // Double-tap detection: <300ms interval, <30px distance
    if (now - lastTouchTime < 300 && dx < 30 && dy < 30) {
      tapCount++;
      handleDoubleTap(touch.clientX, touch.clientY);
      e.preventDefault();
    } else {
      tapCount = 0;
    }

    lastTouchTime = now;
    lastTouchPos = { x: touch.clientX, y: touch.clientY };
  }
}
```

**Zoom Logic:**

```typescript
function handleDoubleTap(clientX: number, clientY: number) {
  const rect = canvas.getBoundingClientRect();
  const x = (clientX - rect.left - transform.x) / transform.k;
  const y = (clientY - rect.top - transform.y) / transform.k;

  if (tapCount === 1) {
    // Zoom in 2x
    const newScale = transform.k * 2;
    const centerX = x * newScale;
    const centerY = y * newScale;

    transform.x = clientX - rect.left - centerX;
    transform.y = clientY - rect.top - centerY;
    transform.k = newScale;
  } else if (tapCount === 2) {
    // Reset zoom
    const simNodes = getSimulationNodes(simState);
    if (ctx && simNodes.length > 0) {
      resetView(ctx, width, height, simNodes, transform);
      tapCount = 0;
    }
  }
}
```

### Canvas Integration

```html
<canvas
  bind:this="{canvas}"
  onmousedown="{onPanStart}"
  onmousemove="{onPanMove}"
  onmouseup="{onPanEnd}"
  onclick="{onClick}"
  ontouchstart="{handleTouchStart}"
  onwheel="{onZoom}"
/>
```

### Testing

**Unit Tests:** `frontend/src/widgets/graph-canvas/GraphCanvas.interactions.spec.ts` and `frontend/src/features/graph-interaction/zoom-pan.test.ts`

- Verifies touch handler is attached to canvas
- Confirms canvas element is rendered correctly

**Manual Testing:**

1. Open graph page on mobile device or browser DevTools touch emulation
2. Tap twice quickly (<300ms) on the same area (<30px apart)
3. Verify zoom in 2x at touch point
4. Tap twice again quickly
5. Verify zoom resets to default view

### Responsive Design Improvements

### Global CSS Changes

**Location:** `frontend/src/shared/styles/global.css`

Added global box-sizing for better responsive behavior:

```css
*,
*::before,
*::after {
  box-sizing: border-box;
}
```

### Graph Page Layout

**Location:** `frontend/src/routes/graph/+page.svelte`

**Note:** the `.graph-page` / `.graph-container` layout described here earlier was superseded by the cosmic-cockpit redesign — the page now renders `GraphPageShell` (`$widgets/graph-page`) with `graph-cockpit-content` / `graph-view-wrapper` blocks, and the old media queries no longer exist.

**Search, type filter and view handoff (UX-4, 2026-12-31):** the `/graph` top-bar search input and type filter drive the same `FilterState` (`$entities/graph/model/filter-state`) as the home page: the canvas, the node/link counters and the details-link list all render the filtered graph, while the cockpit note tree keeps the unfiltered note list — mirroring `/`. Filtering is client-side substring matching over note titles and content; clearing the query restores the full graph. Clicking the List view toggle on `/graph` writes `graphStore.currentView = "list"` before navigating to `/`, so the home page opens in list mode instead of reloading into the graph. The empty graph state (no notes yet) follows the project empty-state norm — an illustration, what happened, and a "Create your first note" CTA that opens the create-note modal; the CTA is shown only when the user can actually create notes (authenticated personal scope), because a private note does not fill the empty community graph.

**Graph chrome, gestures and overlays (UI-I18N-2, 2026-12-31):** the suggested-links toggle uses the user-facing labels "Suggested links" / «Подсказанные связи» and keeps `aria-pressed` plus the show/hide tooltip as its state exposure. The fixed notifications bell has reserved layout space: it does not cover the graph canvas, graph controls, or the pin/close controls of cockpit panels touching the top-right corner. Canvas gestures are separated by hit zone — empty space and the wider hover ring pan the canvas, the node core starts the explicit node gesture, and pressing a link never becomes panning; selecting a node or opening the link form does not open the right details panel by itself, while explicit details requests — picking a note in the left tree or choosing "View details" in the node context menu — do. When a link target overlaps the black-hole deletion zone, the explicit target wins and the singularity is not highlighted as the pending outcome; deletion remains available on the empty part of that zone. Graph search, the node context menu, link-type controls, model suggestions, notifications and the global search overlay participate in one exclusive-overlay model: opening another overlay of the same level closes the previous one, except for modal confirmations and pinned cockpit panels.

### Note Side Panel

**Location:** `frontend/src/widgets/cosmic-cockpit/CockpitNoteDetails.svelte` (renamed from `NoteSidePanel.svelte` — the cockpit redesign moved it)

**Changes:**

- Panel content uses `height: 100%` with `overflow: hidden` on `.note-details` (current code, 2026-09-30; the earlier `max-height: 100vh` rule no longer exists)
- Prevents overflow issues on smaller screens

**Links list, panel persistence and parallel edges (UX-6, 2026-12-31):** every row of the note's links list leads with a direction arrow (`→` outgoing, `←` incoming) and the clickable counterparty title — clicking it selects the linked note — before the type chip, weight bar and the gamma "recommended" badge; the row is anonymous no longer. A cockpit panel hosting open note details is exempt from the dwell-timer auto-close (`disableAutoClose` on the right `CockpitPanel`, driven by `selectedNodeId`): reading with a still cursor no longer folds the note away, while explicit close, Escape-driven deselect and ordinary panels keep the previous auto-collapse. On the 2D canvas, parallel links between one unordered pair of nodes render as a single edge — the strongest one — with a counter badge at its midpoint; reverse-direction links merge into that same visual edge instead of separate curves. The DOM link tooltip lists the merged types and, for mixed directions, every direction explicitly (for example `A → B` as parent and `B → A` as related); same-direction groups keep the compact type list and common direction. Only links participating in the current filtered render enter the counter and tooltip, and every link stays individually visible and editable in the note panel.

### Benefits

1. **Better Mobile Experience**
   - Touch-friendly zoom interaction
   - Responsive layout adaptation
   - Improved readability on small screens

2. **Consistent Sizing**
   - Box-sizing prevents layout shifts
   - Minimum heights ensure usability
   - Flexible container behavior

3. **Cross-Device Compatibility**
   - Works on touch devices
   - Maintains desktop functionality
   - Graceful degradation

### Browser Compatibility

- **Touch Events:** Supported in modern browsers (Chrome, Firefox, Safari, Edge)
- **Fallback:** Standard mouse wheel zoom continues to work
- **SSR Safe:** Touch handler skips during server-side rendering

### Performance Considerations

- Touch detection uses simple time/distance thresholds
- No expensive calculations during detection
- Zoom transformation uses existing canvas transform system
- Minimal performance impact on rendering

### Future Enhancements

- Pinch-to-zoom gesture support
- Zoom limits (min/max scale)
- Zoom animation smoothing
- Haptic feedback on zoom
- Customizable zoom sensitivity

---

## Carbon (Allotropic) Theme

### Overview

The application uses a dark "allotropic carbon" visual language: deep carbon surfaces, subtle graphite gradients, and neon glows that map to specific UI semantics. The theme is implemented with CSS custom properties in `frontend/src/shared/styles/global.css` and applied to shared components.

### Design Tokens

**Location:** `frontend/src/shared/styles/global.css`

Key token groups:

- `--carbon-*` color tokens (backgrounds, surfaces, text, borders)
- `--carbon-gradient-*` for primary (cyan → violet), amber, danger, success, surface, and card gradients
- `--carbon-glow-*` for neon glows: cyan, amber, red, green, purple

### Restyled Components

- `Button` (`frontend/src/components/atoms/Button.svelte`) — primary, secondary, danger, ghost variants with glow.
- `Modal` (`frontend/src/components/atoms/Modal.svelte`) — carbon surface with gradient border and blur.
- `NoteForm` + `TypeSelector` (`frontend/src/components/molecules/NoteForm.svelte`, `TypeSelector.svelte`) — carbon inputs, cyan focus glow, amber validation glow.
- `NoteCard` (`frontend/src/widgets/notes/NoteCard.svelte`) — nebula gradient, type-colored left stripe, hover lift and glow, new/updated indicators.
- `BackButton`, `SearchBar`, `AuthCard`, `EditNoteModal`, `CreateNoteModal` — aligned with carbon surfaces and gradients.

### Color Semantics

- **Primary:** cyan → violet gradient for main CTAs.
- **Warning / quick capture:** amber glow.
- **Danger:** red glow for destructive actions.
- **Success:** green for positive states.
- **Type colors:** star, planet, comet, galaxy, asteroid, blackhole, etc. remain unique and are used for type chips, NoteCard stripes, and graph nodes.

---

## Notes Index and Global Search

### Notes index

`/notes` is the notes index rather than an empty shell. It loads the signed-in user's notes through `getNotes()` and renders each row with the title, celestial-body type, creation/update dates and a short plain-text fragment produced from Markdown content. Rows navigate to `/notes/{id}`; the header and the empty state both provide a create-note route to `/notes/new`. Loading, error-with-retry, and empty states are explicit UI states.

### Live comet panel

The cockpit "Upcoming tasks" panel is backed by the shared `cometsStore` (`frontend/src/shared/stores/comets.svelte.ts`). Successful note creation, update, deletion, batch deletion and restoration notify the store through `note-events`; the store serializes refreshes so a mutation during an in-flight `listComets()` request is not lost. The panel also refreshes when window focus returns. `listComets()` uses `cache: "no-store"`; SSE is intentionally not part of this mechanism.

### Global search

Outside editable fields, `Ctrl+F` and `Ctrl+K` open the global search overlay with the input focused. Submitting the query navigates to `/search?q=...`; `Escape` closes the overlay and returns focus to the element that opened it. On `/search`, the same shortcut focuses the existing search input instead of opening a duplicate overlay. Inside `input`, `textarea`, `select`, or active `contenteditable` content the application does not intercept the browser/native shortcut. The same editable-target guard is shared by graph hotkeys, quick capture, global search and Escape-driven panels/dialogs: typing letters or chorded shortcuts in editable content must not trigger application actions, while a search field owned by the active dialog keeps its documented Enter/Escape behavior.

### User-facing API errors

`ApiErrorDisplay` never uses a machine code such as `AUTH_ERROR` as the headline. Known codes are mapped to localized English/Russian user messages; unknown codes fall back to a localized generic message rather than raw server diagnostics. The server message and technical code remain available only inside collapsed technical details. Forms that already know the user's action pass their localized action-specific message explicitly, so it is not overwritten by the generic catalog.

Search input synchronization is one-way-safe: URL navigations initiated by the search input itself do not overwrite newer text typed while those navigations complete. Search responses are versioned, so a slow response for an older query cannot replace the results of a newer query.

## Note Detail Page

### Overview

The note detail page (`frontend/src/routes/notes/[id]/+page.svelte`) was rebuilt to show richer metadata, related note links, and graph navigation in the carbon theme.

### Features

- **Hero section:** title, type emoji, type label, description, visibility chip (public/private).
- **Metadata chips:** creation and update datetimes, public/private badge.
- **Tags and keywords:** rendered from `note.metadata.tags` and `note.metadata.keywords` as links to `/search?q=...`.
- **Connected notes:** list of related notes derived from `getGraphData` for the current note, showing:
  - Link type icon and label
  - Link direction (incoming / outgoing)
  - Celestial body type emoji
  - Link weight visual bar
- **Similar notes:** powered by `getSuggestions` with similarity score.
- **Actions:** Edit, Delete and Create child note are authenticated-only; Open 2D graph and Open 3D constellation remain available to anonymous readers of public notes.
- **Anonymous access:** public note detail pages are readable without login. A private, foreign, deleted, or nonexistent note stays behind the backend-concealed 404 state: it does not auto-redirect, and an anonymous reader gets explicit **Log in** (with return to the same URL) and **Go home** actions.
- **Transitions:** page and section fly/fade animations using Svelte transitions.
- **i18n:** all labels use `frontend/src/shared/utils/i18n.ts` keys in Russian and English.

### Manual Testing Notes

1. Open any note at `/notes/{id}`.
2. Verify the type chip, visibility chip, and datetime chips render.
3. If the note has `metadata.tags` or `metadata.keywords`, they appear as clickable search links.
4. If the note has graph links, the related notes section renders with direction arrows and weight bars.
5. Edit, delete, and child-note actions open the corresponding modals.
6. Graph/constellation buttons navigate to `/graph/{id}` and `/graph/3d/{id}`.
7. No console errors and no layout shifts on load.

## Markdown Reading Mode

### Overview

Note content is stored as plain text with Markdown structure markers (URL
imports carry headings, lists, tables, and fenced code from the Stage-A
extractor). Since 2026-12-13 the reading surfaces render that structure as
article markup instead of showing raw `##`/`**` characters. Storage is
unchanged: the editor still works with the raw Markdown source.

### Surfaces

- **Note detail page** (`/notes/{id}`) and the **cockpit note panel**
  (`CockpitNoteDetails`) render content through
  `frontend/src/components/molecules/MarkdownView.svelte`: headings, bold /
  italic / inline code, fenced code blocks, lists, pipe tables, blockquotes,
  links.
- **NoteCard preview and tooltip** show a plain-text projection
  (`markdownToPlainText`): structure markers are dropped, content words
  survive, links contribute only their label.

### Rendering rules

- The parser (`frontend/src/shared/utils/markdown.ts`) covers the extractor
  subset plus common user markup. Anything unrecognized degrades to the
  original plain text — never worse than the pre-Markdown rendering.
- Single line breaks inside a paragraph stay visible line breaks, because
  most existing notes are plain text where newlines are meaningful
  (deviation from CommonMark, deliberate).
- Copying a rendered fragment copies the visible text, not the Markdown
  source.

### Security posture

- No `{@html}` anywhere in the reading path: the block tree renders through
  ordinary Svelte interpolation, so note content can never execute markup.
  Embedded `<script>`/`<img>` in a note displays as literal text.
- Link destinations are scheme-checked: only `http(s)`, `mailto`, rooted
  relative and fragment links become anchors; `javascript:`, `data:` and
  protocol-relative destinations degrade to their visible label.
- The NoteCard search-highlight path HTML-escapes text before adding `<mark>`
  wrappers; the tooltip escapes title and content. (Before this change both
  were raw injection points for stored note text.)

### Manual Testing Notes

1. Open an imported URL note: headings render as headings, the first line
   `## [title](url)` becomes a linked heading.
2. Copy a fragment of the rendered article: the clipboard holds visible
   text without `#`/`*` markers.
3. Open the editor: the raw Markdown source is still there, unchanged.
4. A plain-text note without any markup renders exactly as before.

## Imported Content Review

### Overview

URL/document imports keep explicit provenance (`is_imported`). A substantial
capture behaves like any other note; a short imported capture enters
`needs_review` and stays outside embeddings and automatic gamma links until the
owner makes an explicit decision. This is a protective triage state, not an
error banner: the note itself is already created and editable.

### Surfaces

- **Single bookmarklet result** (`/import`): when the created capture needs
  review, the success state offers «review now» and «later». «Review now»
  opens the same one-row review list as mass import; the row also has an
  «open» link to inspect the note editor in a new tab.
- **Mass bookmark import** (`/import/bookmarks`): the completion state shows
  the number of captures awaiting review. The user can open the review list,
  inspect a capture in a new tab, explicitly tick «reviewed», then verify or
  reject individual captures — or leave the list for later.
- **Smart create completion**: the same count and review list are available in
  the dialog instead of hiding triage inside raw task JSON.
- **Note editing** (`EditNoteModal`, standalone edit route): a note carrying
  `needs_review` asks whether the imported content has been reviewed. Saving
  without a decision preserves the status; choosing «reviewed» clears it;
  choosing «not usable» marks the capture unavailable. Ordinary notes never see
  this question.

### Behavior Rules

- Verification is explicit. Editing text alone does not silently clear the
  state, because the user may only be fixing formatting.
- The editor sends the server-owned decision as `reviewed`; it never writes
  `content_status` directly.
- After verification the backend schedules the normal asynchronous embedding
  and link-weight pipeline, so graph effects are not immediate frame-by-frame.

### Manual Testing Notes

1. Import a URL with only a few characters of selected text; the completion UI
   reports one note for review.
2. Open the review list and use «verify»: the row disappears and the note edit
   response has `content_status: null`.
3. Import another thin capture, open edit, change formatting but do not answer
   the review question: the note remains in review.
4. Choose «not usable»: the note is shown as unavailable in the API response.

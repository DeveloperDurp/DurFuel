# Fueltracker Design System

Original visual identity for the private, multi-user fuel tracker. Every color, font,
spacing, radius, shadow, and motion value used in code MUST trace to a token in this
file. If a value is not here, it may not ship.

## 0. Research Log

One line per lane; a lane with no line did not run.

- Embedded refs: shortlisted `linear.app.md` (crisp panels), `stripe.md` (restrained
  elevation), `notion.md` (quiet utility) → loaded Layer A `taste-skill.md` +
  `layout-skill.md` in full; Layer B brand pick intentionally replaced by the plan's
  fixed direction (warm off-white light-first dashboard, white layered panels, thin
  slate borders, fuel-green/amber/red ramps) because the plan pins the palette,
  type, and material decisions explicitly. Also loaded `design-system-architecture.md`,
  `clone-from-url.md` (workflow-extraction discipline), `perfection/README.md`,
  `designpowers/README.md`, `designpowers/lane-c-review.md`.
- Workflow lane: reviewed the sign-up, vehicle, entry, statistics, and export loop;
  this system is an original design.
- Lazyweb lane: NOT APPLICABLE — curl-based lazyweb recipe targets marketing landing pages;
  this deliverable is an app-shell primitive showcase with a plan-fixed direction,
  so landing-page grammar research has no extraction target.
- Imagen lane: NOT APPLICABLE — plan fixes the exact visual direction (no open concept
  space) and the brief is operational, not expressive; concept drafts would not
  change a pinned token.
- ui-ux-db sanity check: NOT APPLICABLE — palette/type pairing is pinned by plan;
  contrast is verified mechanically by `web/tests/check-design-system.mjs` instead.

## 1. Atmosphere & Identity

A calm workshop ledger. Warm paper canvas with crisp white panels in light mode, and
deep slate-charcoal sheets in dark mode (`prefers-color-scheme: dark` with a manual
System / Light / Dark switcher): thin slate rules, restrained shadows, high-contrast
ink type. Numbers are the protagonists — every measurement sets in tabular IBM Plex
Mono so columns of odometers and litres align like a well-kept logbook. The signature
is the **coordinated chart-point/table-row focus**: touching a point on a chart lights
the matching row in its paired table (and back), making the data table and the chart
one instrument. Color is scarce and always means something: fuel green for go/positive,
amber for an incomplete fill chain, red only for destructive or error states. No
decorative gradients, no glass, no glow.

### Principles

- **Record before decoration:** hierarchy comes from readable labels, aligned measurements,
  and deliberate whitespace before accent color or motion.
- **Semantic color is scarce:** green means action or positive status, amber means an
  incomplete chain, and red means error or destruction.
- **One instrument:** the chart and its equivalent table share a focus signature so a
  user can move between visual trend and exact value without losing context.
- **Quiet confidence:** white layered panels, thin slate rules, and restrained shadows
  create depth without gradients, glass, blur, or glow.

## 2. Color

### Token Contract

The palette below is the complete color token set for the showcase. CSS consumes these
custom properties only; adding a semantic role requires adding its token here first.

### Palette (light theme — default)

| Role | Token | Value | Usage |
| --- | --- | --- | --- |
| Canvas | `--canvas` | `#F8F6F2` | Warm off-white app background |
| Panel | `--panel` | `#FFFFFF` | Crisp white layered panels |
| Panel raised | `--panel-raised` | `#FFFFFF` | Dialogs/toasts (distinguished by shadow-3) |
| Ink primary | `--ink` | `#1A2420` | Headings, body, values |
| Ink secondary | `--ink-2` | `#40514A` | Labels, secondary text |
| Ink muted | `--ink-3` | `#5F6E67` | Captions, hints (never below text-sm) |
| Border | `--border` | `#D3DBD6` | Thin slate panel borders, dividers |
| Border strong | `--border-strong` | `#79867E` | Control outlines (>=3:1 vs panel) |
| Focus ring | `--focus-ring` | `#167A3C` | Visible focus indicator |
| On-action label | `--on-action` | `#FFFFFF` | Label on filled action buttons |

Fuel-green ramp (primary + positive):

| Token | Value | Usage |
| --- | --- | --- |
| `--green-50` | `#F0F7F1` | Positive tint backgrounds |
| `--green-100` | `#DCEDDE` | Selected/hover tints, badge bg |
| `--green-600` | `#1E9E50` | Chart series accent (>=3:1) |
| `--green-700` | `#167A3C` | Focus ring, hover-on-tint text |
| `--green-800` | `#136332` | Primary action bg, links |
| `--green-900` | `#0E4A26` | Primary action hover/active |

Amber ramp (incomplete-chain warning):

| Token | Value | Usage |
| --- | --- | --- |
| `--amber-50` | `#FCF6E9` | Warning tint background |
| `--amber-100` | `#F7EAC8` | Warning badge bg |
| `--amber-600` | `#C07F10` | Warning chart/icon accent (>=3:1) |
| `--amber-800` | `#7A5310` | Warning text (>=4.5:1) |

Red ramp (destructive/error):

| Token | Value | Usage |
| --- | --- | --- |
| `--red-50` | `#FBEFEE` | Error tint background |
| `--red-100` | `#F6DEDD` | Invalid field tint |
| `--red-600` | `#C93A32` | Error chart/icon accent |
| `--red-700` | `#A62B24` | Error text, destructive action bg (>=4.5:1) |
| `--red-800` | `#8A231D` | Destructive hover/active |

Slate neutrals (structure):

| Token | Value | Usage |
| --- | --- | --- |
| `--slate-50` | `#F4F6F5` | Table header/zebra, skeleton bg |
| `--slate-200` | `#DFE4E1` | Skeleton shimmer base, track |
| `--slate-500` | `#64716A` | Disabled text on tint (paired check) |
| `--slate-700` | `#3B4640` | Secondary chart series, strong mute |

Chart series (must stay distinguishable without color — dash + marker shape):

| Series | Token | Value | Line | Marker |
| --- | --- | --- | --- | --- |
| Economy | `--chart-1` | `#136332` | solid | circle |
| Distance | `--chart-2` | `#3B4640` | dashed `6 4` | square |
| Spend | `--chart-3` | `#C07F10` | dotted `2 4` | triangle |
| Price | `--chart-4` | `#C93A32` | dash-dot `8 3 2 3` | diamond |

### Palette (dark theme — `data-theme="dark"` and `prefers-color-scheme: dark`)

Dark mode preserves the same semantic token contract by inverting surface luminance and
using dark `--on-action` ink (`#0B120E`) on brighter interactive fills so every text and
action pair meets WCAG 2.2 AA (>= 4.5:1 text, >= 3:1 non-text UI) without duplicating
component styles. `color-scheme: dark` is applied so native controls and scrollbars
follow the active theme; print media uses the default light tokens for ink-friendly reports.

| Role | Token | Value | Usage |
| --- | --- | --- | --- |
| Canvas | `--canvas` | `#111714` | Deep warm-charcoal app background |
| Panel | `--panel` | `#18201C` | Layered dark record sheets |
| Panel raised | `--panel-raised` | `#202A25` | Dialogs, toasts, chart tooltips |
| Ink primary | `--ink` | `#E8EEEB` | Headings, body, values |
| Ink secondary | `--ink-2` | `#B8C5BE` | Labels, secondary text |
| Ink muted | `--ink-3` | `#92A39A` | Captions, hints, chart ticks |
| Border | `--border` | `#2F3D36` | Thin slate panel borders, dividers |
| Border strong | `--border-strong` | `#6E7F76` | Control outlines (>=3:1 vs panel) |
| Focus ring | `--focus-ring` | `#43C677` | Visible focus indicator |
| On-action label | `--on-action` | `#0B120E` | Deep-ink label on filled action buttons |

Fuel-green ramp (dark):

| Token | Value | Usage |
| --- | --- | --- |
| `--green-50` | `#13291C` | Positive tint backgrounds |
| `--green-100` | `#1B3B27` | Selected/hover tints, badge bg |
| `--green-600` | `#3BB86C` | Chart/border positive accent (>=3:1) |
| `--green-700` | `#43C677` | Focus ring, alert/toast ok icon |
| `--green-800` | `#4FD180` | Primary action bg, links |
| `--green-900` | `#6EE09A` | Primary action hover/active, ok badge text |

Amber ramp (dark):

| Token | Value | Usage |
| --- | --- | --- |
| `--amber-50` | `#2B2110` | Warning tint background |
| `--amber-100` | `#3D2E14` | Warning badge bg |
| `--amber-600` | `#E5A229` | Warning chart/icon/border accent (>=3:1) |
| `--amber-800` | `#F2BE5C` | Warning text (>=4.5:1) |

Red ramp (dark):

| Token | Value | Usage |
| --- | --- | --- |
| `--red-50` | `#2C1615` | Error tint background |
| `--red-100` | `#3D1C1A` | Invalid field/badge tint |
| `--red-600` | `#EB675F` | Error chart/border accent |
| `--red-700` | `#F4847D` | Error text, destructive action bg (>=4.5:1) |
| `--red-800` | `#F8A39D` | Destructive hover/active |

Slate neutrals (dark):

| Token | Value | Usage |
| --- | --- | --- |
| `--slate-50` | `#1F2924` | Table header/zebra, skeleton/empty bg |
| `--slate-200` | `#2C3832` | Skeleton shimmer base, neutral badge bg |
| `--slate-500` | `#9AA8A0` | Disabled text on tint (paired check) |
| `--slate-700` | `#CFD9D3` | Secondary chart series, neutral badge text |

Chart series (dark — same dash + marker shape contract):

| Series | Token | Value | Line | Marker |
| --- | --- | --- | --- | --- |
| Economy | `--chart-1` | `#4FD180` | solid | circle |
| Distance | `--chart-2` | `#CFD9D3` | dashed `6 4` | square |
| Spend | `--chart-3` | `#E5A229` | dotted `2 4` | triangle |
| Price | `--chart-4` | `#F4847D` | dash-dot `8 3 2 3` | diamond |

### Rules

- Accent green is for interactive/positive semantics only, never decoration.
- Amber is reserved for incomplete fuel-chain/missed-fill warnings; red is reserved
  for errors and destructive actions. Never reuse them decoratively.
- Status is NEVER color-only: badges and alerts pair color with an icon shape and
  text; chart series pair color with dash pattern and marker shape.
- Never introduce a color not in this table. Extend the table first.
- Tinted shadows use the ink hue (Section 7); no pure-black shadows, no pure
  `#000000`/`#FFFFFF` text (panel white `#FFFFFF` is a surface, not a text color).

## 3. Typography

### Families (self-hosted, license-aware)

| Role | Token | Stack | License |
| --- | --- | --- | --- |
| UI text | `--font-ui` | `"Atkinson Hyperlegible"`, system fallback chain | SIL Open Font License 1.1 (Braille Institute) |
| Measurements/numbers | `--font-mono` | `"IBM Plex Mono"`, monospace fallback | SIL Open Font License 1.1 (IBM) |

Woff2 files are vendored under `web/showcase/fonts/` (latin subset, `font-display:
swap`). OFL permits self-hosting and subsetting; font name retention and license
text travel with the files. Exactly two families — the maximum.

### Scale

| Level | Token | Size | Weight | Line height | Usage |
| --- | --- | --- | --- | --- | --- |
| Caption | `--text-xs` | 12px | 500 | 1.4 | Metadata, axis ticks (never body) |
| Small | `--text-sm` | 14px | 400 | 1.5 | Secondary info, badges, table meta |
| Body | `--text-md` | 16px | 400 | 1.6 | Default text, inputs |
| Large | `--text-lg` | 18px | 400 | 1.55 | Lead text, stat labels |
| H3 | `--text-xl` | 22px | 700 | 1.35 | Card/panel titles |
| H2 | `--text-2xl` | 28px | 700 | 1.25 | Section headers |
| H1 | `--text-3xl` | 36px | 700 | 1.2 | Page titles (clamp down under 768px) |

### Rules

- Measurements, odometer values, volumes, prices, economy figures: `--font-mono`
  with `font-variant-numeric: tabular-nums` so columns align.
- Body text never below 14px; `--text-xs` only for non-essential metadata.
- Fallback chain: `system-ui, "Segoe UI", sans-serif` for UI; `ui-monospace,
  "SFMono-Regular", Consolas, monospace` for mono. Layout must not break when the
  webfont is absent (metric-compatible sizes, reserved space not required — swap).

## 4. Spacing & Layout

### Base unit: 4px

| Token | Value | Usage |
| --- | --- | --- |
| `--space-1` | 4px | Icon-to-label |
| `--space-2` | 8px | Inline groups, list items |
| `--space-3` | 12px | Field padding, control inner |
| `--space-4` | 16px | Default gaps, card inner |
| `--space-6` | 24px | Card padding default, section inner |
| `--space-8` | 32px | Between card groups |
| `--space-12` | 48px | Major section breaks |
| `--space-16` | 64px | Page-level rhythm |

Structure tokens: `--target-min: 44px` (minimum interactive target), `--stroke-thin:
1px` (all rules/borders), `--focus-ring-w: 3px`, `--content-max: 1120px`,
`--press-shift: -1px` (active-state nudge), `--chart-block: 288px` (report canvas height).

### Grid

- Max content width `var(--content-max)`, centered, `var(--space-4)` gutter at 375px,
  `var(--space-6)` at 768px, `var(--space-8)` at 1280px.
- Breakpoints (layout states, not devices): base = 375px; `@media (min-width:
  768px)`; `@media (min-width: 1280px)`. Media queries are mechanics and may use raw
  px (CSS custom properties are invalid in media conditions).
- Primitive showcase and app shells use named layout primitives: `stack`, `cluster`,
  `grid` (`repeat(auto-fit, minmax(min(16rem, 100%), 1fr))`), `scroll-body-shell`.

### Rules

- Spacing intent is always a token; intrinsic mechanics (`auto`, `%`, `min-content`,
  `clamp()`, `minmax(min(...),100%)`) stay raw.
- All interactive targets are at least `--target-min` (44px) in both dimensions,
  including pagination items, tabs, dialog close, and checkbox hit areas.

## 5. Components

Every primitive lists: structure, variants, spacing tokens, states, accessibility,
motion, layout. State classes (`.is-hover`, `.is-focus`, `.is-active`,
`.is-disabled`, `.is-invalid`, `.is-loading`) mirror the real pseudo/attribute
states so the showcase can render every state statically while CSS keeps the live
pseudo-state rules (`:hover`, `:focus-visible`, `:active`, `[disabled]`,
`[aria-invalid="true"]`, `[aria-busy="true"]`). The showcase exercises both.

### Button

- Structure: `<button class="btn btn--primary|secondary|ghost|destructive">` with
  optional leading SVG icon.
- Variants: primary (green-800 fill, on-action label), secondary (panel fill,
  border-strong, ink label), ghost (transparent, green-800 label), destructive
  (red-700 fill).
- Spacing: `padding: var(--space-2) var(--space-4)`; `min-block-size: var(
  --target-min)`; `gap: var(--space-2)`; radius `--radius-md`.
- States: default; hover (bg darkens one ramp step); focus-visible (`--focus-ring-w`
  ring in `--focus-ring` + 2px offset); active (`translateY(var(--press-shift))`);
  disabled (`[disabled]`, slate-500 label on slate-200 fill for filled variants,
  no hover); loading (`aria-busy="true"`, spinner replaces icon, label stays put —
  no width shift).
- Accessibility: real `<button>`; label text always visible (no icon-only buttons
  without `aria-label`); contrast verified by checker (on-action vs green-800 >=
  4.5:1).
- Motion: background-color + transform, `--dur-micro` `--ease-standard`.
- Layout: cluster; single-line labels (no wrapping CTAs).

### Link

- Structure: `<a class="link">` inline, `.link--standalone` for navigation weight.
- States: default green-800 with underline offset; hover green-900 + full underline;
  focus-visible ring; active ink; visited stays green-800 (private app — no visited
  styling leak); disabled pattern uses `aria-disabled="true"` + no href.
- Accessibility: distinguishable without color (underline present in default state).

### Input

- Structure: `<label>` above, `<input class="field">`, optional `.field-hint` above
  error, `.field-error` below input (`aria-describedby` chain), never
  placeholder-as-label.
- States: default (border-strong, panel bg); hover (border ink-3); focus (ring);
  disabled (slate-50 bg, slate-500 text); invalid (`aria-invalid="true"`, red-700
  border, red-50 bg, red-700 error text with icon).
- Spacing: `padding: var(--space-2) var(--space-3)`; `min-block-size: var(
  --target-min)`; radius `--radius-md`; label-to-field gap `--space-1`; field-to-
  error gap `--space-1`.
- Measurements use `.num` (mono + tabular-nums) and `inputmode="decimal"`.

### Select

- Same field contract as Input; native `<select class="field select">` with custom
  chevron SVG background, identical states, 44px target, visible focus ring.

### Checkbox

- Structure: `<label class="check">` wrapping native `<input type="checkbox">` +
  custom box span; label text always present.
- States: unchecked/checked (green-800 fill + white check SVG), hover, focus ring on
  box, disabled, invalid (red border + group error text via `aria-describedby`).
- Hit area: the label carries `min-block-size: var(--target-min)`; the visual box
  stays `--space-5`-equivalent (20px, tokenized as part of the component recipe).

### Badge

- Structure: `<span class="badge badge--ok|warn|err|neutral">` with leading SVG icon
  shape + text — never color-only.
- Variants: ok (green-100 bg, green-900 text, filled-circle icon), warn (amber-100
  bg, amber-800 text, triangle icon), err (red-100 bg, red-700 text, octagon icon),
  neutral (slate-200 bg, slate-700 text, square icon).
- Radius `--radius-sm`; `padding: 0 var(--space-2)`; text `--text-sm`.
- Labels wrap with `overflow-wrap: anywhere` under stress (long/CJK content) —
  a badge must never force horizontal page scroll.

### Alert

- Structure: `<div class="alert alert--success|warning|error|info" role="status">`
  (or `role="alert"` for error) with icon, title, body, optional action.
- Uses the same ramp pairs as Badge at panel scale: tinted bg (`--*-50`), 1px tinted
  border, icon + text, radius `--radius-md`, `padding: var(--space-4)`.

### Card / Panel

- Structure: `<section class="panel">` with optional `.panel__head`, `.panel__body`,
  `.panel__foot`. `.panel--raised` adds `--shadow-2` (dialogs/toasts use
  `--shadow-3`).
- Variants: default (border `--border`, `--shadow-1`), stat card (large mono value
  + caption label), selected (`--green-100` 1px inner line via border color).
- Spacing: `padding: var(--space-6)`; radius `--radius-lg`.

### Table

- Structure: semantic `<table class="table">` with `<caption>`, `<th scope="col">`,
  numeric cells `.num` right-aligned, status via Badge.
- States: row hover (slate-50), row focus (`:focus-within` ring inset), selected row
  (`--green-100`), row-level warning (amber-50 + left rule amber-600).
- Layout: horizontal scroll owner is the `.table-wrap` region only when needed;
  columns use `minmax` widths; unbroken strings `overflow-wrap: anywhere`.
- Accessibility: caption always present; no layout tables.

### Dialog

- Structure: native `<dialog class="dialog">` + panel--raised; header, body, footer
  actions (secondary left, primary right).
- Behavior: `showModal()`, Esc closes, click on backdrop closes, focus trapped by
  the platform, focus returns to the invoker on close.
- Motion: opacity + `translateY(4px)` entry, `--dur-standard`; disabled under
  reduced motion.

### Tabs

- Structure: `role="tablist"` + `<button role="tab" aria-selected aria-controls>` +
  `role="tabpanel"`; roving `tabindex`.
- Keys: Left/Right move, Home/End jump, focus follows selection (manual activation
  off for this dataset scale).
- States: default (ink-2), hover (ink), selected (green-800 text + 2px green-800
  indicator), focus-visible ring, disabled tab excluded from roving order.

### Pagination

- Structure: `<nav class="pagination" aria-label="...">` of links; current page
  `aria-current="page"`; Prev/Next as links; disabled Prev uses `aria-disabled`.
- Every item at least `--target-min` square; focus ring; ellipsis rendered as text.

### Chart shell

- Structure: `<figure class="chart">` wrapping an inline SVG (`role="img"`,
  `aria-labelledby` title+desc), a `<figcaption>`, and the equivalent data table.
- Series follow the chart token table: color AND dash pattern AND marker shape —
  readable in grayscale and forced-colors (lines/markers map to CanvasText).
- Points are keyboard-focusable (`tabindex="0"`, per-point `aria-label`).
- Signature interaction: coordinated chart-point/table-row focus — focusing or
  hovering a point highlights its table row (`.is-linked`), and focusing/hovering
  the row highlights the point; link is announced via `aria-describedby` on the
  point and `aria-live` summary text. State change is instant under reduced motion.

### Toast

- Structure: `<div class="toasts" aria-live="polite">` region; toast =
  panel--raised + icon + message + close button.
- Motion: translateY + opacity entry `--dur-standard`; exit fades; auto-dismiss
  pauses on hover/focus; entire region is static under reduced motion.

### Theme Switcher

- Structure: `<div class="theme-switcher" role="group" aria-label="Theme">` in the
  shared application footer with three buttons (`System`, `Light`, `Dark`), each
  pairing a small SVG icon and visible label (`aria-pressed`, >= `--target-min`
  44px hit target).
- Behavior: persists preference client-side in `localStorage` (`fueltracker-theme`),
  applies `data-theme="light|dark"` on `<html>` (or removes it for `system` so
  `prefers-color-scheme: dark` drives the palette), and dispatches
  `fueltracker:theme-change` so active Chart.js canvases repaint immediately.
- Strict CSP & FOWT prevention: loaded via a tiny external `<script src="/theme.js">`
  in `<head>` (no inline scripts); when JavaScript is disabled, CSS
  `prefers-color-scheme: dark` still applies automatically and the interactive
  switcher stays hidden.

### Empty / Error / Loading states

- Empty: `.state-empty` — slate-50 panel, icon, one-line title, one-line guidance,
  single primary action.
- Error: `.state-error` — red-50 panel, octagon icon, what happened + what to do,
  retry secondary action.
- Loading: `.skeleton` blocks (slate-200 on slate-50, `--dur-emphasis` shimmer via
  opacity pulse, disabled under reduced motion) + `aria-busy="true"` on the region
  and a visually-hidden "Loading" status text.

## 6. Motion & Interaction

### Timing

| Type | Token | Duration | Easing | Usage |
| --- | --- | --- | --- | --- |
| Micro | `--dur-micro` | 120ms | `--ease-standard` (ease-out) | Button press, hover tint |
| Standard | `--dur-standard` | 240ms | `--ease-standard` | Dialog, tabs, toast |
| Emphasis | `--dur-emphasis` | 480ms | `--ease-emphasis` (`cubic-bezier(0.16,1,0.3,1)`) | Skeleton pulse, chart link sweep |

### Rules

- Animate `transform` and `opacity` only. Never layout properties.
- Every interactive element ships hover + active + focus-visible states; a hover
  that changes nothing is slop and forbidden.
- `prefers-reduced-motion: reduce` collapses ALL animation to instant state changes
  (implemented as a global media block in `primitives.css`); the coordinated
  chart-point/table-row highlight still works — it just does not animate.
- One signature interaction only: coordinated chart-point/table-row focus (Section
  5, Chart shell). No other decorative motion.
- Forced colors: focus ring, borders, and chart marks stay visible via
  `forced-color-adjust` rules mapping ring to `Highlight` and lines to
  `CanvasText`.

## 7. Depth & Surface

### Elevation

Strategy: **mixed** — thin slate borders carry structure; restrained ink-tinted
shadows carry elevation.

| Level | Token | Light Value | Dark Value | Usage |
| --- | --- | --- | --- | --- |
| Rest | `--shadow-1` | `0 1px 2px rgb(26 36 32 / 0.06)` | `0 1px 2px rgb(5 10 8 / 0.45)` | Panels at rest |
| Raised | `--shadow-2` | `0 2px 8px rgb(26 36 32 / 0.08)` | `0 2px 10px rgb(5 10 8 / 0.55)` | Raised panels, popovers |
| Overlay | `--shadow-3` | `0 8px 24px rgb(26 36 32 / 0.12)` | `0 8px 24px rgb(5 10 8 / 0.65)` | Dialogs, toasts |
| Backdrop | `--backdrop` | `rgb(26 36 32 / 0.4)` | `rgb(5 10 8 / 0.7)` | Native dialog backdrop |

Borders: `1px solid var(--border)` on panels; `1px solid var(--border-strong)` on
form controls. No glass, no blur, no decorative gradients anywhere.

## 8. Accessibility Constraints & Accepted Debt

### Constraints

- WCAG 2.2 AA: body text >= 4.5:1, large text and non-text UI (control borders,
  focus ring, chart marks) >= 3:1. Verified mechanically by
  `web/tests/check-design-system.mjs` on the token pairs, and by axe in the browser
  QA run.
- Visible `:focus-visible` ring on every interactive element: `var(--focus-ring-w)
  solid var(--focus-ring)` with 2px offset; never `outline: none` without a
  replacement.
- Full keyboard reachability: tabs roving tabindex, native dialog focus trap,
  skip-link, no keyboard traps anywhere; all targets >= 44px.
- `prefers-reduced-motion` and `forced-colors` handled globally (Section 6).
- Status is never color-only (icon shape + text; chart dash + marker shape).
- Tables carry captions; charts carry `role="img"` + equivalent table; toasts use a
  polite live region; errors use `role="alert"` and input-level `aria-describedby`.
- CJK and long/unbroken content must reflow without clipping or horizontal page
  scroll at 375px.

### Accepted Debt

| Item | Location | Why accepted | Owner / Exit |
| --- | --- | --- | --- |
| Icons are a small hand-authored inline SVG set (check, warning, error, info, close, chevron, fuel) | `web/showcase/index.html` | Task 6 forbids touching shared manifests, so an icon package (Phosphor/Lucide) cannot be pinned yet; set is documented here as the system icon vocabulary | Task 11 replaces with a pinned icon package |
| Fonts are latin-subset woff2 only | `web/showcase/fonts/` | Showcase content is English + CJK probes that intentionally render in system CJK fonts; full subsets ship with Task 11's asset pipeline | Task 11 |
| `/dev/components` route is represented by this standalone static showcase (`web/showcase/index.html`) until the Go server exists | `web/showcase/` | Task 2 owns server paths; Task 6 must not touch them; the dev-only route is wired in Task 11/19 against these exact files | Task 11 |
| `@media` breakpoints use raw px | `primitives.css` | CSS custom properties are invalid in media conditions; breakpoints are mechanics, documented in Section 4 | none — permanent platform constraint |

## 9. Responsive Behavior

| Primitive | 375px (base) | 768px | 1280px |
| --- | --- | --- | --- |
| Page grid | 1 column, `--space-4` gutter | 1-2 col grid, `--space-6` gutter | up to `--content-max`, `--space-8` gutter |
| Buttons | full-width groups stack; single buttons keep min 44px | inline clusters | inline clusters |
| Inputs/selects | 100% width, labels above | max 32rem measure | max 32rem measure |
| Cards | stack, 1 per row | auto-fit grid | auto-fit grid |
| Table | `.table-wrap` scrolls horizontally inside its region (page never scrolls sideways); sticky first column off | same | full width, no wrap scroll |
| Dialog | full-bleed sheet with `--space-4` margins | centered, max 32rem | centered, max 32rem |
| Tabs | horizontal scroll reel of tabs (keyboard access preserved) | inline | inline |
| Pagination | Prev/Next + current collapse to compact cluster | full page list | full page list |
| Chart | SVG scales to container width; paired table below | same | side-by-side allowed via grid |
| Toast | pinned bottom, full width minus gutters | bottom-right, max 24rem | bottom-right, max 24rem |
| Type | H1 clamps to 28px under 768px | full scale | full scale |

Reflow contract: at 375px the page reflows to one readable column with NO
horizontal scrollbar on the page root; only `.table-wrap` and the tab reel may own
horizontal scroll inside their regions.

## 10. Handoff

- Task 11 (frontend bundle) imports `tokens.css` verbatim, lifts the primitive
  class contract (`.btn`, `.field`, `.badge`, `.alert`, `.panel`, `.table`,
  `.dialog`, `.tabs`, `.pagination`, `.chart`, `.toasts`, `.state-*`, `.skeleton`)
  into the built CSS, vendors the same four woff2 files through the asset pipeline,
  and replaces the hand-authored SVG icon set with a pinned icon package (debt
  above).
- The dev-only `/dev/components` route renders `web/showcase/index.html` against
  the built assets; it must never be registered outside development mode.
- Verification contract: `node web/tests/check-design-system.mjs` (structural,
  token discipline, contrast) and `bun run e2e --project=showcase` (Playwright:
  375/768/1280 screenshots, keyboard dialog/tabs, forced-colors, reduced-motion,
  axe, no external requests, no horizontal page overflow) must both pass before any
  product screen is composed.
- New reusable patterns (used 2+ times) must be added to Section 5 before use;
  new colors/spacing/type must be added to Sections 2-4 before use.

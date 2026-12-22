# Solar Network console UI guidelines

The single reference for UI work across the Solar Network web surfaces in
LightHouse, LightBeam and FloatLand. It consolidates the Stargate console
design system (the fleet's system of record for principles and component
semantics) with FloatLand's console practice (the most complete implementation
of the Solian ramp, radius scale, field and surface classes) into one
package, [`@solsynth/ui`](../README.md), and one set of rules.

Where this document and a per-app design note disagree on a number, this
document and the library's CSS win. The per-app documents remain useful for
route maps, shells and feature-level rationale:

- `LightHouse/internal/stargate/docs/design-system.md` (principles, flows, shells)
- `LightHouse/internal/filesystem/web/docs/design-system.md` (SnFS console)
- `LightBeam/internal/express/docs/DESIGN_SYSTEM.md` (Express console)
- `LightHouse/internal/filesystem/web/docs/design-system.md` also mirrors the module copy.

The live catalog (`bun run catalog:dev` in `shared/ui/`) shows every token and
component in both themes; use it as the visual reference when adding screens.

## 1. Principles

1. **A calm instrument, not a dashboard.** The interface reports state and
   gets out of the way. No hero metrics, no decorative gradients, no chrome
   that does not carry information.
2. **One signal color.** Indigo (`primary`) marks the action or the current
   location. Semantic colors appear only when state needs them; `accent`
   marks privilege and secondary emphasis.
3. **Machine data and human explanation are typeset differently.** Nunito is
   the interface and the voice — labels, guidance, titles, buttons. IBM Plex
   Mono is reserved for strings a person checks character by character:
   secrets, slugs, hashes, versions, one-time codes.
4. **Blocks, not rules.** Content areas are separated by surface tone,
   spacing and corners. Hairlines survive only where they encode structure:
   ledger rows, table headers, modal section bands, field outlines and the
   focused control.
5. **Boldness in one place.** The surface hierarchy, the shared neutral ramp
   and the Nunito typography carry the identity; everything else stays quiet.
   Spend one bold move per screen, not one per section.
6. **Shared geometry with Solian.** Corner radii come from Solian's
   `SolRadius` scale: mark 8, chip 12, field/control 16, card 20, sheet 28.
   Roundness is a family, not a per-page choice.
7. **A field is a filled well with a floating caption.** One component and one
   class family cover every control. There is no underline, no accent bar and
   no second input style.

## 2. Web surfaces in scope

Six Vite SPAs in LightHouse and LightBeam, plus FloatLand (Nuxt). All use Vue
3.5, Tailwind CSS 4, daisyUI 5, self-hosted Nunito and IBM Plex Mono (or
Fontsource equivalents) and Carbon 16 icons (FloatLand additionally uses
Lucide for its public app chrome).

| Project | Stack notes | Theme names before | Shared CSS before | Local copies of shared components |
| --- | --- | --- | --- | --- |
| `LightHouse/internal/stargate/web` | Vue 3 + Vite SPA, vue-i18n, Pinia | `stargate`, `stargate-light` | 1214 lines | TextField, ConsolePanel, PageHeader, TabBox, StatusNotice, EmptyState, IconButton, CopyButton, ConfirmAction, AppMark, AccountAvatar, LoadingSkeleton |
| `LightHouse/internal/stargate/portal` | Vite SPA, vue-i18n, Pinia, Cloudflare Pages | `stargate`, `stargate-light` | 1160 lines | Same copies as Stargate web, plus its own charts, data table and admin rail components |
| `LightHouse/internal/filesystem/web` | Vite SPA, vue-i18n, Pinia | `snfs`, `snfs-light` | 1503 lines | TextField, ConsolePanel, EmptyState, IconButton, CopyButton, AccountAvatar |
| `LightBeam/internal/express/web` | Vite SPA, vue-i18n, Pinia | `express`, `express-light` | 1898 lines | TextField, ConsolePanel, PageHeader, TabBox, StatusNotice, IconButton, CopyButton, ConfirmAction, AppMark, LoadingSkeleton |
| `LightBeam/internal/valve/web` | Vite SPA, Pinia | `valve`, `valve-light` | 1222 lines | TextField, ConsolePanel, PageHeader, TabBox, StatusNotice, EmptyState, IconButton, CopyButton, ConfirmAction, AccountAvatar |
| `LightBeam/internal/elecpostal/web` | Vite SPA, vue-i18n, Pinia | `elecpostal`, `elecpostal-light` | 1585 lines | LoadingSkeleton; NoticeToast plays the StatusNotice role |
| `FloatLand` | Nuxt 4 app, Pinia, `@nuxtjs/i18n`, Lucide, `vue-sonner` | `console`, `console-light` | 1762 lines | `app/components/console/`: TextField, ConsolePanel, PageHeader, TabBox, ConfirmAction, IconButton, LoadingSkeleton, UserAvatar; also `shared/` file picker pieces |

Every console had copied the same ramp and much of the same component markup;
several copies had already diverged in API (`CopyButton` localization,
`StatusNotice` marker vs icon, `AccountAvatar` vs `UserAvatar`, `AppMark`'s
`flat` vs `shape`). The shared package ends that drift.

## 3. What the shared system owns

`shared/ui` publishes `@solsynth/ui`:

- `src/styles/index.css` — Tailwind CSS 4, daisyUI 5 (without `indicator` and
  `status`), both themes, tokens, base chrome and component classes.
- `src/styles/theme.css` — the same tokens, layers and `@source` directive for
  apps that already set up Tailwind themselves.
- Twelve Vue components (see §6) with prop-driven localization and no router,
  store or i18n dependency.
- `catalog/` — the live visual reference and interaction check.

The apps keep: shell composition (app bar, sidebars, page cards, footers),
route tables and width tiers, Pinia stores, API clients and URL resolvers,
i18n catalogs, theme/locale persistence, feature CSS (SnFS explorer, Express
ledger stacking, Elecpostal mail panes, FloatLand feed/reading styles), and
fonts. Rails and app-specific components stay app-level until a second app
needs the same one.

## 4. Canonical decisions

These resolve the places where the six consoles and the docs had diverged.

| Topic | Divergence found | Canonical rule |
| --- | --- | --- |
| Theme names | Six consoles used app-prefixed themes; FloatLand used `console` / `console-light` | `console-light` (light, default) and `console` (dark, `prefersdark`). `THEME_NAMES` exports the mapping. Apps keep their own storage keys. |
| Neutral ramp | SnFS shipped its own slightly darker ramp (`#0f0e12` ground, `#f2edf2` light ground) | The shared ramp on every console: `#171618` / `#faf7f9`. SnFS gets this visual change when it migrates. |
| Field shape | Stargate's doc described a 10 px input / 6 px control outline with 52/48/36 px heights; shipped CSS in Stargate, SnFS and Express already used 16 px radii, and FloatLand's notch field used 44/40/32 px heights matching daisyUI's button tiers | FloatLand's filled well with floating caption and notched outline, 16 px radius, heights md 44 / sm 40 / xs 32. The doc's 10/6 px paragraph is superseded. |
| Button and control shape | Stargate doc said 6 px rounded rectangle; FloatLand practice changed controls to 16 px rectangles with no outline at rest | 16 px rounded rectangles for buttons, tabs and icon tiles; never capsules for square controls.|
| Panel caption | Stargate: 13 px semibold sentence case with optional icon tile; FloatLand: 11 px uppercase tracked label | `ConsolePanel` follows FloatLand's caption treatment but accepts the union of props (title, description, note, icon, tone, flush). |
| Tabs | Stargate doc says "boxed tab strip, active filled `base-300`"; FloatLand practice fills the active tab with raised stock (`bg-raised`) and a faint shadow | FloatLand's rail. `TabBox` takes route tabs (`to`) and local switches; it resolves the host's global `RouterLink` and accepts a `linkComponent` override. |
| Status toast | Stargate: uppercase `OK` / `ERROR` marker in text; Express: check/warning icons; FloatLand: vue-sonner in the public app | Stargate's `OK` / `ERROR` text marker, presentational `StatusNotice` fed by the app's notice store. |
| Copy button | Stargate/portal used vue-i18n keys internally; others passed raw text | `CopyButton` takes `label` and `copiedLabel` from the call site; emits `copied`. |
| App / user marks | `AppMark` took a Drive file ref and `flat`; `AccountAvatar` took an account type; FloatLand `UserAvatar` took `pictureId` and used `useFileUrls` | Both take a resolved `src` and `name`. `AppMark` takes pixel `size` and `shape` (`chip` / `mark` / `round`); `UserAvatar` takes `xs`–`lg` and `square`. Failure latches key on the URL. |
| Loading placeholder | Stargate used `skullet/vue`; FloatLand used a CSS `.skeleton` sweep with a feed variant | Shared `.skeleton` CSS and `LoadingSkeleton` with `columns` / `rows` / `feed`. No `skullet` dependency. |
| Localization | Components imported `useI18n()` and looked up `common.*` keys | Library components take labels as props (English defaults); catalogs stay app-owned. |
| Icons | All consoles used Carbon 16; FloatLand used Lucide | Library-internal glyphs are Carbon 16. Consumer slots (`#action`, `suffixIcon`, `LoadingSkeleton`, `IconButton`) accept any icon component. |

## 5. Foundations

### 5.1 Color

Both themes live in `src/styles/theme.css` as daisyUI themes. Views use
semantic tokens, never raw hex values.

| Role | Token | Dark (`console`) | Light (`console-light`) |
| --- | --- | --- | --- |
| Page ground | `base-100` | `#171618` | `#faf7f9` |
| Panel | `base-200` | `#1d1d20` | `#f6f2f6` |
| Raised step | `base-300` | `#2e2e31` | `#e4e1e5` |
| Card sheet | `raised` | `#232326` | `#efebf0` |
| Tinted sheet | `tint` | `#262833` | `#e8e9f5` |
| Text | `base-content` | `#edeaee` | `#1f1f22` |
| Secondary text | `dim` | `#c8c5ca` | `#4b4b4f` |
| Faint text | `faint` | `#97959b` | `#636367` |
| Hairline | `line` | `#4b4b4f` | `#d3d1d5` |
| Soft hairline | `line-soft` | `#2a2a2d` | `#e9e6ea` |
| Field well | `field-fill` | `#232326` | `#efeaf0` |

| Signal / state | Token | Dark | Light | Use |
| --- | --- | --- | --- | --- |
| Signal | `primary` | `#bac3ff` | `#515b92` | Primary action, selection, focus, current location |
| Privilege | `accent` | `#d9bfcf` | `#6d5966` | Elevated sessions, trusted state |
| Success | `success` | `#a8d1a8` | `#315936` | OK, healthy, verified |
| Warning | `warning` | `#fdba55` | `#6f4800` | Pending, expiring, quota pressure |
| Error | `error` | `#ffb4ab` | `#9f352d` | Failure, destruction |
| Info | `info` | `#a1cce8` | `#2d5f79` | Neutral live state |

Field tones (`--field-fill`, `--field-fill-hover`, `--field-fill-focus`,
`--field-line`) are declared per theme, as are the card tones
(`--surface-raised`, `--surface-raised-hover`, `--surface-tint`).

Rules:

- Semantic colors are used as tints (`bg-error/12`) or as text on a tint of
  their own hue — never as a second decorative palette.
- In light mode a card is a step down in stock from the sheet; in dark mode it
  is a step up. Do not invert one theme to make the other.
- The renderer falls back to `console-light` when no `data-theme` is set;
  `console` applies automatically under `prefers-color-scheme: dark`. A stored
  choice pins the attribute; removing it hands the decision back to the OS.
- Declare `theme-color` for both schemes in the app's `index.html` so browser
  chrome follows the chosen theme.

### 5.2 Typography

Faces: **Nunito** 400 / 600 / 700 (+ 800 for catalog display), with Noto Sans
SC as the CJK fallback; **IBM Plex Mono** 400 / 500 for machine strings.
Fonts stay app-owned (self-hosted files or `@fontsource/*`).

| Role | Spec | Implementation |
| --- | --- | --- |
| Page title | 24 px, 20 px on mobile, 700, -0.01em | `PageHeader`, `h1.title` |
| Panel label | 11 px, 600, 0.16em tracking, uppercase | `ConsolePanel` title |
| Body | 13.5 px, 400, 1.55 leading | `body` default |
| Voice | 14 px, 400, 1.6 leading | `.voice` |
| Label | 11 px, 600, 0.14em tracking, uppercase | `.eyebrow`, `.field-label` |
| Metadata | 11 px | `text-2xs`, `text-faint` |
| Machine string | 11.5 px mono, -0.01em | `font-mono`, `.mono-id`, `.cat-inline-code` equivalents |
| Figures in columns | tabular numerals | `.numeric`; ledger cells opt in by default |

Rules: cap prose at roughly 80 characters (`.voice` blocks use
`max-w-2xl` / `max-w-prose` at most); do not mix faces inside a phrase; labels
do not use title case or full sentences; never use mono as the body default.

### 5.3 Geometry and spacing

| Radius token | Value | Tailwind | Use |
| --- | --- | --- | --- |
| `--radius-mark` | 8 px | `rounded-mark` | Inline art, small tiles |
| `--radius-chip` | 12 px | `rounded-chip` | Chips, notes, ledger cells, rows |
| `--radius-input` | 16 px | `rounded-input` | Inputs, selects, textareas |
| `--radius-control` | 16 px | `rounded-control` | Buttons, tabs, icon tiles |
| `--radius-card` | 20 px | `rounded-card` | Panels, plates, tab rails |
| `--radius-sheet` | 28 px | `rounded-sheet` | Dialogs, page sheets |

Spacing uses one 4 px unit plus named steps: `--spacing-page` 20 px,
`--spacing-page-wide` 32 px, `--spacing-section` 24 px, `--spacing-card`
20 px, `--spacing-field` 12 px (`px-page`, `gap-section`, …). Prefer gaps over
nested borders. Never write a raw `rounded-[Npx]` in a view.

Layout tiers and shells stay app-level; the library provides the blocks. The
fleet's recurring tiers are flow 460 px (sign-in, recovery, device), consent
and account 880 px, wide 1120 px (sessions, devices, developers, activity) and
full-bleed for admin. Stargate uses a centered opaque page card on a 20/32 px
gutter; SnFS and FloatLand use a sheet on a desk (ground outside, one rounded
working sheet); Express uses a top bar with a 256 px sidebar for console
routes only, capped at 1440 px.

- The page card is opaque. Backdrops belong to the gutter, never behind text.
- Never nest a bordered card inside the page card; group with tone and space.
- Admin/console shells may use full-bleed; content pages keep the card.

### 5.4 Motion

| Token | Value | Use |
| --- | --- | --- |
| `--ease-out` | `cubic-bezier(0.33, 1, 0.68, 1)` | Default settling, hover tones |
| `--ease-in` | `cubic-bezier(0.32, 0, 0.67, 0)` | Leaving elements |
| `--ease-in-out` | `cubic-bezier(0.65, 0, 0.35, 1)` | Position swaps |
| `--ease-back` | `cubic-bezier(0.34, 1.56, 0.64, 1)` | Arrivals that overshoot home |

Durations: `--duration-fast` 120 ms for tonal feedback, `--duration-base`
180 ms (default), `--duration-slow` 260 ms for larger surfaces. Entrances use
160 ms with a 4–6 px rise; one orchestrated entrance per navigation, not a
fade-up on every section. Buttons sink 1 px on press. Nothing loops for
decoration (the skeleton sweep is the only ambient animation and stops under
reduced motion). All transitions and animations collapse under
`prefers-reduced-motion: reduce` (already handled in the shared CSS).

## 6. Components

All twelve components are exported by name from `@solsynth/ui`. The default
export is an optional plugin that registers them as `Ui*`.

### Actions

**Buttons** — use daisyUI classes over the shared `.btn` base:

| Class | Use |
| --- | --- |
| `btn btn-primary` | The single committing action on a surface |
| `btn btn-outline` | Alternative flows; the only control that keeps a line |
| `btn btn-ghost` / `btn btn-quiet` | Secondary and cancel actions |
| `btn btn-error` | Destructive confirmation |
| Sizes `btn-xs` … `btn-lg` | Match the adjacent field tier (`btn-sm` with a `sm` field) |

One primary action per view. Buttons are tonal rectangles, never capsules.

**`IconButton`** — compact row/list/settings action: `label` is both the
accessible name and the native tooltip; `tone="danger"` turns the hover to the
error tone; `size` `xs` (default) or `sm`. Text actions are reserved for forms
and first-class choices.

**`CopyButton`** — compact chip with copy → checkmark feedback: `value`,
`label` ("Copy API key"), `copiedLabel` ("Copied API key"), `resetAfter`
(default 2000 ms); emits `copied`. On clipboard refusal it stays at rest
without emitting.

### Fields

**`TextField`** is the only form control. Props: `label`, `as`
(`input` | `textarea` | `select`), `size` (`md` 44 / `sm` 40 default / `xs`
32), `type`, `bare`, `invalid`, `hint`, `hintTone="warning"`, `placeholder`,
`disabled`, `rows`, `controlClass`, `rootClass`, `suffixIcon`, plus
`v-model` (with `.number` supported on selects) and `modelModifiers`. Slots:
default (options for a select), `suffix`, `action`. Exposes `focus()` and
`el`.

- Attributes fall through to the control, not the wrapper (`id`,
  `aria-label`, `inputmode`, `autocomplete`, `@keydown`, …). A caller `id`
  is preserved for existing `<label for>` elements.
- A caption exists only when `label` is set and `bare` is not. With a caption
  the well reserves the floating line; `md`/`sm`/`xs` heights match buttons.
- Focus is an inset 2 px ring in `primary`; invalid keeps a 1.5 px / 2 px
  `error` ring and tints the caption and hint; disabled dims the fill and text.
- Placeholders are examples (`name@example.com`, "Search objects"), never a
  repeat of the label.
- In a row with a button wrap both in `flex items-start gap-2` and give the
  field `root-class="min-w-0 flex-1"`.
- Do not hand-write `<input class="input">`, `<select class="select">` or a
  field label in a form. Raw `.input`, `.select`, `.textarea` are aligned to
  the same well and ring for chrome-level cases; they still need a visible
  caption or `aria-label`.

### Data

- **Ledger**: `table.ledger` is the only table style — tinted row bars with
  2 px spacing, no zebra stripes, uppercase 10.5 px headers, tabular figures,
  right-aligned last column. Wrap in `.table-bleed` inside a `ConsolePanel`
  so rows meet the card edge while cell text keeps the panel rhythm. Table
  headers use `scope="col"`; an action column carries a visually hidden name.
  Wide ledgers scroll horizontally on small viewports rather than crushing
  columns.
- **Chips**: `.chip`, `.chip-active` (light it with the signal tint),
  `.chip-count` (mono count inside a chip). Use for tags, filters, status.
  Replacement for a chip toggle should keep `aria-pressed` on buttons.
- **Notes**: one tinted block per message — `.note` plus `note-error`,
  `note-success`, `note-warning` or `note-quiet`. No left-rule paragraphs.
  Inline notes are for content that failed to load and field validation;
  action results go to `StatusNotice`.

### Surfaces

**`ConsolePanel`** — the only grouped-region shell. Props: `title`,
`description`, `note`, `icon` (a component rendered in an `.icon-tile`),
`tone` (`default` | `danger`), `flush`. Slots: default, `header`, `footer`.
The default body uses `px-6 py-5`; `flush` drops the inset for full-bleed
lists. The danger tone tints the whole panel with `error/8`.

**`PageHeader`** — one per route. Props: `title`, `description`. Slots:
`meta` (under the description) and `actions` (right-aligned, wraps under the
title on narrow cards). No bottom rule.

**`TabBox`** — `tabs: ConsoleTab[]` (`key`, `label`, optional `to`), `active`,
`label` (accessible name), `flush`, `linkComponent`. Emits `select(key)`.
Tabs with `to` render a link (`aria-current="page"`); the rest are toggle
buttons (`aria-pressed`). The strip scrolls horizontally instead of wrapping
and reveals the active tab on mount, selection change and resize. Route
tabs resolve the host app's globally registered `RouterLink`; pass
`linkComponent` for NuxtLink or another router link. Do not use underlined
tabs or a second tab style in local views.

**`EmptyState`** — `icon`, `title`, `body`, default slot for the action. With
a body, the title is a small caption and the explanation carries the weight;
without one, the title is the whole message. Always offer a next step.

### Feedback

**`StatusNotice`** — presentational floating stack: `items: NoticeItem[]`
(`id`, `tone: 'success' | 'error'`, `message`), `dismissLabel`; emits
`dismiss(id)`. Each item shows the uppercase `OK` (success) or `ERROR` marker,
the message and a dismiss control; errors use `role="alert"`, confirmations
`role="status"`. Apps keep the store and deadlines (recommended: errors 12 s,
confirmations 5 s). The stack sits at `z-[1100]`, above dialogs.

**`LoadingSkeleton`** — `variant` (`columns` | `rows` | `feed`), `rows`,
`columns` (width ratios), `header`, `rules` (tonal row bars), `height`,
`compact`. Bars are `aria-hidden`, carry no text and use the shared
`.skeleton` sweep. While a surface is loading, gate its count/pager copy
instead of printing `0 total`.

### Overlays

**`ConfirmAction`** — native `<dialog>` for destructive or irreversible steps.
Props: `title`, `body`, `action` (repeat the verb), `tone` (`error` |
`neutral`), `busy`, `cancelLabel`, `workingLabel`. Emits `confirm` and
`cancel`. Mount to open, unmount to close; the browser provides the top
layer, focus containment and Escape handling. While `busy`, both buttons are
disabled and the confirming button shows `workingLabel`. Creation/editing
forms use the app's dialog sheet with the shared `.sheet` corner; `ConfirmAction`
is the one confirmation surface.

### Identity

**`UserAvatar`** — round mark for people and publishers. Props: `src`
(resolved URL), `name`, `size` (`xs` 20 / `sm` 28 / `md` 36 / `lg` 48),
`square` (uses the mark radius). Falls back to initials, then a neutral glyph;
the failure latch keys on the URL, so a replaced picture retries.

**`AppMark`** — mark for apps, services, realms and workspaces. Props: `src`,
`name`, `size` (px, default 44), `shape` (`chip` default / `mark` / `round`).
Falls back to a monogram, then a neutral glyph. Resolve Drive file ids to
URLs in the caller (keep the resolver beside the API client).

## 7. CSS class contract

Everything in `theme.css` is shared; the table names what views should reach
for instead of re-implementing.

| Area | Classes |
| --- | --- |
| Text roles | `.eyebrow`, `.field-label`, `.voice`, `.title`, `.hairline`, `.numeric`, `.mono-id` |
| Surfaces | `.plate`, `.well`, `.card`, `.card-raised`, `.card-tint`, `.modal-box`, `.sheet`, `.dropdown-content`, `.menu`, `.divider` |
| Tiles | `.icon-tile`, `.icon-tile-primary`, `.icon-tile-error`, `.monogram` |
| Tables | `.ledger`, `.table-bleed`, `.scrollbar-none` |
| Fields | `.field`, `.field-box`, `.field-outline`, `.field-legend`, `.field-control`, `.field-md`/`.field-sm`/`.field-xs`, `.field-bare`, `.is-floated`, `.is-invalid`, `.is-disabled`, `.field-label-float`, `.field-hint` (+ `-error`, `-warning`), `.field-suffix`, `.field-action`, `.has-suffix` |
| Raw controls | `.input`, `.select`, `.textarea`, `.checkbox`, `.radio`, `.toggle` |
| Buttons | `.btn`, `.btn-outline`, `.btn-ghost`, `.btn-quiet`, `.btn-square`, `.btn-circle`, `.link-quiet` (plus daisyUI color/size classes) |
| Chips & badges | `.chip`, `.chip-active`, `.chip-count`, `.badge`, `.dot` |
| Notes & alerts | `.note`, `.note-error`, `.note-success`, `.note-warning`, `.note-quiet`, `.alert` |
| Loading & motion | `.skeleton`, `.page-region`, `.step-*`, `.row-*`, `.notice-*`, `.note-in` |

Surface tone is the separator: the page sits on `base-100`; regions on the
sheet are `base-200`/`base-200/50` panels or `raised` sheets; rows, tiles and
selected fills take `base-300` tints or the brand tint. Do not introduce a
new hue.

## 8. Writing and voice

Write from the reader's side of the screen. Name what a control does, keep
the same verb through the flow, and state outcomes plainly.

- Sentence case in English; full-width punctuation in Chinese sentences. No
  trailing punctuation on labels, buttons or tabs.
- Errors say what happened and what to do next; they do not apologize.
- Empty states invite the next action.
- Do not expose implementation details: "signed out", not "cookies cleared";
  "verification code", not "token"; "this browser", not "this session's JWT".
- The label and the resulting toast share one verb: "Publish" →
  "Published". Never "Submit" → "Success!".
- Keep both locale catalogs in identical key shapes; switching language
  returns the reader to the same screen and state.

| Write | Instead of |
| --- | --- |
| Sign in to publish | No AuthToken cookie |
| Publish it, then confirm "Published" | Submit, then "Success!" |
| No releases yet. Publish a version to make it available. | Oops! Nothing to show. |
| Verification code | OTP token |
| This browser | This session's JWT |

Terminology (en / zh-CN): account 账号, sign in 登录, sign out 退出登录,
session 会话, passkey 通行密钥, verification code 验证码, elevated 已提权.

## 9. Accessibility floor

- Focus is always visible: a 2 px `primary` outline with 2 px offset; fields
  use an inset ring so the layout never moves.
- Every icon-only control carries `aria-label` and `title`; decorative glyphs
  are `aria-hidden`.
- Route tabs use `aria-current="page"`, local tab switches `aria-pressed`;
  dialogs use native `<dialog>` / `aria-modal` and a labelled title.
- Tables use `scope="col"` and a hidden name for the action column; wide
  ledgers scroll horizontally before columns squeeze.
- `faint` text is the 11 px floor and meets 4.5:1 on `base-300` in both
  themes. Semantic text sits on a tint of its own hue.
- `prefers-reduced-motion: reduce` collapses all animation and transitions.
- Row actions are at least 24 px tall and spaced inside a 26 px control.
- Every layout works from 360 px wide without horizontal page scroll.

## 10. Adoption and migration

### 10.1 Distribution constraint

Each service's Dockerfile builds the SPA from a module-scoped context
(`internal/stargate`, `internal/filesystem`, `internal/express`,
`internal/elecpostal`; Valve builds from its repo root). A `file:` dependency
that points outside that context works locally but fails image builds and
frozen-lockfile installs in CI. Choose one of:

1. **Registry (preferred):** publish `@solsynth/ui` to npm from
   `shared/ui` (`bun run check && npm publish`) and pin a semver in each
   `web/package.json`, matching how `@solsynth/sunkenland` is consumed today.
2. **Vendored tarball (bridge):** `npm pack` in `shared/ui`, commit the
   tarball under the consuming app's `web/vendor/` directory and depend on
   `file:./vendor/solsynth-ui-x.y.z.tgz`. It stays inside the Docker context
   and works with `bun install --frozen-lockfile`.

Do not commit sibling-repo paths (`file:../../../LightHouse/shared/ui`). For
local iteration, `bun link` / a temporarily linked path is fine as long as it
is never committed.

### 10.2 Migration steps (any console)

1. Add the package dependency (registry version or vendored tarball) and
   update the lockfile (`bun install`).
2. In `src/assets/main.css`, replace the shared prefix — daisyUI theme
   plugins, `@theme`, base layer, and the shared component classes — with
   `@import "@solsynth/ui/styles.css";`. Keep font imports in `main.ts` and
   app-specific CSS below the import. Remove the old per-app theme plugin
   blocks and duplicate `.field*`, `.ledger`, `.btn*`, `.chip`, `.note*`,
   `.skeleton` rules.
3. In `src/lib/prefs.ts` (and `index.html` theme boot code), map stored
   light/dark values to `THEME_NAMES` from `@solsynth/ui`; keep the app's
   storage key. Delete app-prefixed theme names.
4. Switch imports of duplicated components to `@solsynth/ui`, adapt props and
   delete the local files. Do this one component family at a time:
   - `TextField` — same API as the Stargate/portal copy; FloatLand's copy is
     the canonical markup. `@/components/TextField.vue` → `TextField`.
   - `ConsolePanel` — keep `title`, `note`, `flush`; `description`, `icon`,
     `tone` also exist. Panel captions become 11 px uppercase tracked labels.
   - `PageHeader`, `EmptyState`, `IconButton`, `TabBox` — drop-in except the
     `Tab` type becomes `ConsoleTab` and the tabs/tab-rails CSS moves out.
   - `ConfirmAction` — replace `t('common.cancel')` usage with `cancelLabel`
     / `workingLabel` props if the app localizes them.
   - `StatusNotice` — now presentational. In `App.vue` pass
     `:items="notice.items"` and `@dismiss="notice.dismiss"` (adapt to the
     store's method names), plus `dismiss-label`.
   - `CopyButton` — pass localized `label` / `copiedLabel` instead of relying
     on internal keys.
   - `LoadingSkeleton` — replace the `skullet`-backed or local copy; the CSS
     `.skeleton` lives in the shared stylesheet.
   - `AppMark` / `AccountAvatar` / `UserAvatar` — compute `src` with the
     app's existing media helper and pass `src`, `name`, and the new
     `shape`/`size` props; delete the local copies.
5. Keep app-owned CSS and components: shells, navigation, charts (`StatTile`,
   `ActivityBars`, `StatSparkline`, portal `DataTable`/`DataValue`), ticket
   components, Express `ledger-stack`/`ledger-cards`/`.row-list`, SnFS
   explorer (`.seg`, `.row-tile`, `.menu-trigger`, `.menu-choice`, column
   and volume views, picker embed), Elecpostal mail panes, FloatLand reading,
   feed, markdown, shell and file-picker styles.
6. Run the app's type-check, unit tests and production build; inspect both
   themes and a 360–390 px viewport. Update any component tests that imported
   the deleted local files (move behavioural assertions to the shared
   package's tests or test the app wrapper instead).

### 10.3 Project map

| Project | Theme change | Replace (delete local files) | Keep app-owned |
| --- | --- | --- | --- |
| `LightHouse/internal/stargate/web` | `stargate*` → `THEME_NAMES` | TextField, ConsolePanel, PageHeader, TabBox + `tab.ts`, StatusNotice, EmptyState, IconButton, CopyButton, ConfirmAction, AppMark, AccountAvatar, LoadingSkeleton | Shell/nav/footer, elevation sheet, captcha/QR/provider marks, admin charts, tickets, wallet, shell CSS; notice store deadlines |
| `LightHouse/internal/stargate/portal` | `stargate*` → `THEME_NAMES` | Same set as Stargate web (identical copies) | AdminRail, charts (`ActivityBars`, `StatSparkline`, `StatTile`), data (`DataTable`, `DataValue`, `DataBlock`), tickets, admin CSS |
| `LightHouse/internal/filesystem/web` | `snfs*` → `THEME_NAMES` (ramp shifts to the shared one) | TextField, ConsolePanel, EmptyState, IconButton, CopyButton, AccountAvatar | App shell/sidebar, file views (table/grid/column/waterfall), preview components, picker embed/SDK, volume instrument, `.seg`/menu classes, `.brand-mark` asset |
| `LightBeam/internal/express/web` | `express*` → `THEME_NAMES` | TextField, ConsolePanel, PageHeader, TabBox, StatusNotice, IconButton, CopyButton, ConfirmAction, AppMark, LoadingSkeleton | Top bar/sidebar shell, `ledger-stack`/`ledger-cards`/`.row-list`, release/artifact panels, MediaThumb/ArtworkPanel, view transitions, portal views, marketplace CSS |
| `LightBeam/internal/valve/web` | `valve*` → `THEME_NAMES` | TextField, ConsolePanel, PageHeader, TabBox, StatusNotice, EmptyState, IconButton, CopyButton, ConfirmAction, AccountAvatar | Workspace shell/views, workspace mark (switch to `AppMark`), billing CSS, i18n-free copy updates |
| `LightBeam/internal/elecpostal/web` | `elecpostal*` → `THEME_NAMES` | LoadingSkeleton; move `NoticeToast` to `StatusNotice`; replace dialog/confirm primitives where they duplicate `ConfirmAction` | Mail shell/rail/pane/list/message/compose CSS, `transitions.css`, compose/settings/shortcut sheets, DOMPurify body rendering |
| `FloatLand` | Already `console*`; switch `useTheme` to `THEME_NAMES` and keep the boot script | `app/components/console/*` (TextField, ConsolePanel, PageHeader, TabBox, ConfirmAction, IconButton, LoadingSkeleton, UserAvatar) | Reading surface, feed, markdown, shell CSS, file picker pieces, `useTheme`, OG image, app-specific `shared/` components |

Route tabs in `FloatLand` must pass `:link-component="NuxtLink"` to `TabBox`
(or rely on the global `RouterLink` registration if the app has it); the
other consumers use vue-router and need no change.

### 10.4 Suggested rollout

1. Publish `0.1.0` to npm (or vendor the tarball into the first app).
2. **Stargate web + portal** first: they are identical copies and the source
   of the design doc; verify both themes, admin pages and the sign-in flows.
3. **Express**, the largest divergence (release console + developer portal),
   then **Elecpostal**, **Valve** and **SnFS**. SnFS intentionally gets the
   shared ramp and field sizes; review its file explorer at both viewports.
4. **FloatLand** last: its theme already matches; migrate the eight
   `components/console` files and pass `NuxtLink` to `TabBox`.
5. After each app is green, delete its local duplicate files in the same
   commit as the import switch; do not leave re-export shims.

## 11. Governance

- **Tokens and classes** live only in `src/styles/theme.css` (and
  `index.css` for the Tailwind/daisyUI wiring). A new color, radius, easing or
  semantic role is proposed there first, with its values in both themes.
- **Components** live in `src/components/`, are presentational, take
  localized strings as props, and must be shown in `catalog/` with their
  states. Interaction, focus, Escape handling, loading and error states all
  belong in the catalog specimen.
- **Tests**: new behaviour in a component adds a case under
  `src/__tests__/`; run `bun run check` before opening a PR.
- **Docs**: a changed prop, class contract or design rule updates this file
  and the component table in `README.md`.
- **Versioning**: additive components/props are minor; visual or API changes
  that require app edits are minor or major per semver and are noted in the
  adopting app's lockfile bump.
- **Reviews**: check the `catalog/` before and after; a screen that breaks a
  rule in §15 of the catalog (the "Before a pull request" checklist) is a
  proposal for a shared change, not a local exception.

## 12. Reference map

| Concern | Where |
| --- | --- |
| Themes, tokens, base chrome, component classes | `shared/ui/src/styles/theme.css` |
| Complete stylesheet entry for apps | `shared/ui/src/styles/index.css` |
| Components and package entry | `shared/ui/src/components/`, `shared/ui/src/index.ts` |
| Shared prop types and theme contract | `shared/ui/src/types.ts` |
| Package docs and component table | `shared/ui/README.md` |
| Live catalog and interaction proof | `shared/ui/catalog/` |
| Stargate principles, flows and shells | `LightHouse/internal/stargate/docs/design-system.md` |
| SnFS explorer and picker rules | `LightHouse/internal/filesystem/web/docs/design-system.md` |
| Express release console rules | `LightBeam/internal/express/docs/DESIGN_SYSTEM.md` |
| FloatLand console practice (ramp and classes) | `FloatLand/app/assets/css/main.css`, `FloatLand/app/components/console/` |

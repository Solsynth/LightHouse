# SnFS console design system

The console in `web/` is the web client for the Solar Network File System:
file explorer, storage inspector, file previewer, command palette, and the
embeddable file picker.

This is the working reference for anyone adding or styling screens in SnFS. It
documents the design decisions encoded in `web/src/assets/main.css`,
`web/src/locales/`, and the shared components. It follows the Solar Network
console (`internal/stargate/web`) so the two surfaces read as one product, and
borrows the information architecture of Google Drive: a location rail, a
search line, a browsable object list, and a details column.

## 1. Principles

1. **A sheet on a desk.** The app bar and rail sit on the dark
   `base-100` ground; the working area is one lighter `base-200` sheet
   with a card corner. Separation comes from that edge and the tone of a
   block — never from a border, divider, or rule.
2. **Blocks, not lines.** Lists are bars with their own corner and a 2 px
   gutter. Groups are wells. A selected row is a tinted block. No horizontal
   or vertical hairlines are used to separate content.
3. **One brand signal.** Periwinkle-indigo (`primary`) is the only decorative
   colour. It marks the active location, the selected object, focus, and the
   primary action. Surface variants (`base-100`, `base-200`, `base-300`,
   `tint`) carry all structure. Semantic tones appear only where
   state demands them: an error, a completed transfer, a warning.
4. **A calm, precise workspace.** The interface reports file systems, storage
   metrics, and transfers with instrument-level clarity. The volume's own
   reading is the one large number in the product; every other figure stays in
   the body scale. No decorative chrome that does not convey data.
5. **People read names, machines print data.** Nunito is the interface and
   voice. IBM Plex Mono is reserved for machine-printed strings: paths, hashes,
   MIME types, storage keys, share links, and source text. Figures are set with
   tabular numerals where they are compared in a column.
6. **Shared geometry with the fleet.** Corner radii follow the Solar Network
   scale:
   - Mark: 8 px
   - Chip / status / well: 12 px
   - Button / segmented control / field: 16 px
   - Card / panel: 20 px
   - Sheet / dialog / picker frame: 28 px

## 2. Layout

The app bar and rail share one shell; only the working area is a panel:

```
┌─────────────────────────────────────────────────────────────────┐
│  shell: app bar (lockup · search · actions · account)           │
├───────────────────┬─────────────────────────────────────────────┤
│  shell: rail      │  content sheet (rounded, base-200)         │
│  locations        │  path · location title · object count       │
│  pools            │  sort · kind · view · actions               │
│  volume gauge     │  object bars / contact tiles / columns      │
│                   │                                             │
└───────────────────┴─────────────────────────────────────────────┘
```

- The ground is `base-100`; the content is a `base-200` sheet with a
  card corner, inset by the page gutter. Objects sit directly on that sheet
  as tonal bars or contact tiles, not as a grid of identical cards.
- The location masthead leads with the folder name in Nunito display weight;
  the path sits above it and the object count and actions below it.
- Rows and panels inside the sheet step to `base-300` tints; the rail's volume
  card is one tonal well at the bottom of the rail.
- Content is left-aligned. The rail and toolbar share one horizontal rhythm;
  object names lead, metadata trails.
- Below `md` the rail becomes a rounded drawer over a dimmed ground, and the
  header collapses to controls only.

## 3. Color

daisyUI themes are declared in `web/src/assets/main.css`. The ramp is the
Solar Network neutral ramp — a near-neutral lavender-gray, not blue-gray and
not warm — with indigo as the single brand signal.

| Theme | Selector | Scheme | Ground |
| --- | --- | --- | --- |
| `snfs` (default) | `data-theme="snfs"` | dark | `#0f0e12` |
| `snfs-light` | `data-theme="snfs-light"` | light | `#f2edf2` |

### Surfaces and text

| Role | Token | Dark | Light |
| --- | --- | --- | --- |
| Page ground (shell) | `--color-base-100` | `#0f0e12` | `#f2edf2` |
| Content sheet | `--color-base-200` | `#1b1a21` | `#fffdfe` |
| Row / panel step | `--color-base-300` | `#2b2934` | `#e8e2ea` |
| Raised sheet | `--surface-raised` (`bg-raised`) | `#25232c` | `#f4eff5` |
| Brand-tinted block | `--surface-tint` (`bg-tint`) | `#24273d` | `#e9eaf7` |
| Text content | `--color-base-content` | `#f1eef4` | `#1d1a22` |
| Scrollbar / soft line | `--console-line` | `#413f49` | `#d5cfd8` |
| Secondary text | `--console-dim` | `#d0ccd6` | `#46424f` |
| Faint text | `--console-faint` | `#9c98a5` | `#64606c` |

### Signal and state

| Role | Dark | Light | Use |
| --- | --- | --- | --- |
| `primary` | `#bcc6ff` | `#4f5997` | Active location, selection, focus, primary action |
| `success` | `#a8d1a8` | `#315936` | Upload complete, healthy node |
| `warning` | `#fdba55` | `#6f4800` | Quota pressure, expiring token |
| `error` | `#ffb4ab` | `#9f352d` | Transfer failure, offline node, destructive action |
| `info` | `#a1cce8` | `#2d5f79` | Informational status |

Semantic colours are used as tints (`bg-error/12`, `bg-success/12`) or as text
inside a tinted chip — never as a second decorative palette. No hue outside
this list is spent on files, folders, or regions.

## 4. Typography

| Face | Weights | Role |
| --- | --- | --- |
| Nunito | 400, 600, 700 | Interface, object names, headings, guidance |
| IBM Plex Mono | 400, 500, 600 | Paths, hashes, MIME, storage keys, share links, source |

- Body is Nunito at 13.5 px with 1.55 leading.
- Guidance, dialog descriptions, and empty state notes use `.voice`.
- Location titles and volume figures use `.display-title` (Nunito bold,
  −0.02em tracking). There is no second display face.
- Section labels use `.eyebrow` (sentence case, 11 px, dim); no tracked-out
  uppercase labels.
- Machine strings opt in with `font-mono`; they are never the body default.

## 5. Surfaces and utility classes

| Class | Meaning |
| --- | --- |
| `.ledger` | Row-bar table: 2 px border spacing, tinted cells, no rules |
| `.plate` / `.card-raised` | A grouped region one step above the ground |
| `.row-tile` | One object per row: leading tile, identity, trailing actions |
| `.icon-tile` / `.monogram` | Tinted glyph tile; the tinted initial tile for an object without artwork |
| `.seg` / `.seg-item` | Segmented control; the pressed item takes `base-300` |
| `.menu-trigger` / `.menu-choice` | Toolbar dropdown trigger and its menu rows |
| `.chip` | Inline token for tags, filters, counts |

Rules of thumb:

- The content sheet is `base-200` on a `base-100` ground. Rows, panels,
  and the masthead's controls use `base-300` tints, never outlines.
- Hover steps one tone up; selection mixes `primary` at 12–18 % into the
  surface, so selection never introduces a second hue.
- Sticky table headers use the sheet fill (`bg-base-200/95`) so rows scroll
  underneath without a shadow or rule.

## 6. Forms and controls

All text fields share the `TextField` component (`src/components/TextField.vue`)
and the raw `.input` skin for one-off chrome:

- **Tonal well, not an outline.** The fill defines the field at rest; hover
  steps it up; focus is an inset 2 px ring in the signal colour so the layout
  never moves.
- **Inset floating label.** At rest the caption sits on the value line. On
  focus or with a value it rises inside the top of the box.
- **Generous height.** 52 px (`md`), 48 px (`sm`, default), 36 px (`xs`).
- **Suffix icons and actions** sit on the trailing edge without adding a border.
- **Validation** tints the inset ring and caption in the error tone; helper
  text sits below the well.

Buttons are tonal rectangles with no border at rest. A press sinks 1 px and
shrinks a hair. `btn-outline` is the soft variant: a tonal fill that steps up
under the pointer, not a hairline rectangle. Destructive actions use a tinted
error fill, not a red outline.

Checkboxes and switches are tonal controls: unchecked is `--field-fill`,
checked is the brand colour. Toggles are capsules (`rounded-full`), never
squared.

## 7. Object views

Four browsing surfaces share the same rules: bars or cards with their own
corner, no dividers, tonal selection.

| View | Composition |
| --- | --- |
| List | `.ledger`; tonal row bars with a 3 px gutter; sticky header on the sheet fill |
| Grid | Contact tiles with no card shell at rest: a rounded media well, caption below, a tonal hover and a lift under the pointer |
| Column | Miller columns as tonal drawers; each lists both subfolders and files for the folder to its left |
| Waterfall | Masonry of the same contact tiles, media ratio clamped between 0.35:1 and 4:1 |

The Unindexed listing has no column view; its three remaining views share the
same row and card rules. Selection is a dedicated mode, entered from the check
control in the toolbar: while it is off no checkbox exists in the DOM at all.
While it is on every row and card carries a checkbox, the selection bar offers
select-all; leaving the mode clears the ticks. The account menu (avatar in the
app bar) holds the language switch; there is no footer.

Folders are set in the same face as files; kind and size are the only metadata
that appear by default. Folder tiles use a larger type glyph and the count on
the caption. A public-by-link object gets a small brand glyph, not a badge
block.

Right-clicking a row opens the shared file menu: a 264 px `menu-plate` with a
header glyph, name, kind, and size, then grouped actions. It acts on that row,
or on the whole ticked selection when the row is part of it. Inspect shows the
index record; Permissions stages the link toggle and account grants and saves
them in one request. The menu is keyboard-driven (↑ ↓, ↵, Esc) and flips
before it leaves the viewport.

### Dialog sheets

A dialog is a sheet on the page, never a second page: a 28 px sheet on a
dimmed, blurred ground. Its header and footer are tinted bands
(`bg-base-100/22`), and the body between them keeps the full measure — a dialog
does not inset its content twice to make room for a floating close button. The
close control sits in the header flow. Width follows the job: a name form is
480 px, the index record 580 px, the access sheet 720 px. Below `sm` the sheet
becomes a bottom sheet with a top-only corner, and its body scrolls while the
header and the actions stay put.

The index record is a full-width fact list: each fact is a tonal bar with the
label on the leading edge and the value on the trailing edge. Machine strings
(ID, MIME type, hash, storage key) take the mono face; a value with a copy
control keeps its copy action inline rather than growing the row.

The account portrait in the app bar follows the identity. A profile picture
that carries only a drive file id is read through the file endpoint; the
generated thumbnail is not guaranteed to exist yet. A missing or
broken picture falls back to the account's monogram.

## 8. Embeddable picker

The SnFS file picker (`/picker`) uses the same island vocabulary in a compact
frame:

- Header with brand mark, title, guidance, and a quiet close control.
- Breadcrumb and search as separate rounded tonal bands.
- Rows as tonal bars with a circular selection control on the leading edge.
- Source tabs as a compact segmented control: Drive (indexed tree) and
  Unindexed (the account's unfiled uploads).
- Footer as an island holding the selection summary and the two actions.
- Drop-to-upload is a tinted veil over the whole frame, not a dashed outline.
- The SDK overlay (`src/lib/picker/embed.ts`) draws a 28 px sheet on a dimmed,
  blurred ground, with the frame inset 6 px and a 20 px document corner. It
  handles `auto`, `dark`, and `light` theme options over the `snfs-picker`
  message protocol.

## 9. Motion

- One physical language: `--ease-sheet` `cubic-bezier(0.22, 1, 0.36, 1)` for
  a thing settling, `--ease-lift` for a thing following the pointer. Default is
  220 ms; tonal hover 140 ms; entrances 420–620 ms.
- Each navigation has one orchestrated entrance: the location title reveals,
  the object contact sheet develops in a short stagger, and the volume gauge
  sweeps once. Storage figures count to their current reading once.
- View changes cross-fade through a named transition; the segmented control's
  thumb slides. Menus, dialogs, the command palette, the upload dock, and the
  preview shelf keep their own short entrances. Nothing loops for decoration.
- All animation collapses under `prefers-reduced-motion: reduce`; the storage
  count-up checks the same preference before running.

## 10. Accessibility

- Visible keyboard focus is a 2 px brand outline with a 2 px offset, or an
  inset ring inside fields.
- Selection is conveyed by `aria-selected` as well as tint; the tint is never
  the only signal.
- Text contrast follows the surface tables above; semantic text is placed on a
  tint of its own hue.
- Scroll regions keep the scrollbar gutter stable so rows do not shift.
- The preview routes put their action shelf at the bottom, under the content;
  the file itself owns the first paint.

# @solsynth/ui

The shared console design system for the Solar Network fleet: theme tokens,
base chrome, component classes and Vue 3 components in one package. It is the
implementation of [`docs/ui-guidelines.md`](docs/ui-guidelines.md), drawn from
FloatLand's console practice and the Stargate console design system.

```
shared/ui/
  src/styles/index.css     complete stylesheet: Tailwind 4 + daisyUI 5 + theme
  src/styles/theme.css     themes, tokens, base and component classes
  src/components/          12 Vue 3 components
  src/index.ts             package entry (components, THEME_NAMES, plugin)
  src/types.ts             ConsoleTab, NoticeItem, ThemeName
  catalog/                 live catalog: every token and component, both themes
  docs/ui-guidelines.md    the design rules, component usage and migration map
```

## Install

```sh
bun add @solsynth/ui
```

Peer requirements: `vue ^3.5`, `tailwindcss ^4`, `daisyui ^5`. Fonts stay
app-owned (import `@fontsource/nunito` 400/600/700 and
`@fontsource/ibm-plex-mono` 400/500, or self-host the same files).

## Use

Replace the duplicated shared half of the app's `main.css` with one import and
keep app-specific sections below it:

```css
@import "@solsynth/ui/styles.css";
```

`styles.css` loads Tailwind CSS, daisyUI (without its optional `indicator` and
`status` plugins), both console themes, base chrome and every component class,
and tells Tailwind to scan the package's components for utility classes.

If the app already imports Tailwind and daisyUI itself, import the tokens and
layers instead:

```css
@import "tailwindcss";
@plugin "daisyui" { themes: false; exclude: indicator, status; };
@import "@solsynth/ui/theme.css";
```

Components are imported by name; unused ones are tree-shaken:

```vue
<script setup lang="ts">
import { ref } from 'vue'
import { ConsolePanel, TextField } from '@solsynth/ui'

const name = ref('')
</script>

<template>
  <ConsolePanel title="Storage pools" note="3 pools">
    <TextField v-model="name" label="Pool name" />
  </ConsolePanel>
</template>
```

`app.use(SolarUi)` from the default export registers all components under
`Ui*` names (`UiTextField`, `UiTabBox`, …) for prototypes and the catalog.

## Themes

The stylesheet declares two daisyUI themes:

| Choice | `data-theme` | Notes |
| --- | --- | --- |
| light | `console-light` | default when no attribute is set |
| dark | `console` | follows `prefers-color-scheme: dark` when not pinned |

Use the exported map instead of writing theme names in app code:

```ts
import { THEME_NAMES } from '@solsynth/ui'

document.documentElement.dataset.theme = THEME_NAMES.dark
// hand the choice back to the OS:
document.documentElement.removeAttribute('data-theme')
```

Apps keep their own storage keys and preference stores. `src/styles/index.css`
documents the palette; `catalog/` shows both readings side by side.

## Exports

| Export | Kind | Notes |
| --- | --- | --- |
| `TextField` | component | `input`, `select` or `textarea` with a floating caption; `v-model`; attrs fall through to the control |
| `ConsolePanel` | component | grouped region: `title`, `description`, `note`, `icon`, `tone`, `flush`; `header` / `footer` slots |
| `PageHeader` | component | route title, description, `meta` and `actions` slots |
| `TabBox` | component | route tabs (`to`) and local tabs; `active`, `label`, `flush`, `linkComponent`; `@select` |
| `ConfirmAction` | component | native `<dialog>` confirmation; `title`, `body`, `action`, `tone`, `busy`, `cancelLabel`, `workingLabel`; `@confirm` / `@cancel` |
| `StatusNotice` | component | presentational toast stack; `items`, `dismissLabel`; `@dismiss` |
| `EmptyState` | component | `icon`, `title`, `body`, default slot for the next action |
| `IconButton` | component | `label` (accessible name and tooltip), `tone`, `size`, `disabled`; default slot for the icon |
| `CopyButton` | component | `value`, `label`, `copiedLabel`, `resetAfter`; `@copied` |
| `LoadingSkeleton` | component | `variant` (`columns` / `rows` / `feed`), `rows`, `columns`, `header`, `rules`, `height`, `compact` |
| `UserAvatar` | component | `src`, `name`, `size` (`xs`–`lg`), `square`; initials or glyph fallback |
| `AppMark` | component | `src`, `name`, `size` (px), `shape` (`chip` / `mark` / `round`); monogram or glyph fallback |
| `THEME_NAMES` | const | `{ light: 'console-light', dark: 'console' }` |
| `components` | const | map of `Ui*` global names to components |
| `ConsoleTab`, `NoticeItem`, `ThemeName` | types | shared prop types |

`TabBox` resolves the host app's globally registered `RouterLink` and carries
no router dependency. Pass `linkComponent` when the app uses its own link
(e.g. `NuxtLink`).

## Scripts

```sh
bun run check         # type-check, unit tests, library build, catalog build
bun run test:unit     # vitest (jsdom)
bun run build         # dist/index.js + dist/index.d.ts
bun run catalog:dev   # live catalog on the Vite dev server
bun run catalog:build # static catalog into catalog/dist
bun run type-check    # vue-tsc --noEmit
```

## Publishing and isolated builds

Each service's Docker build copies only its own module directory (for example
`internal/stargate` or `internal/express`, see the web stage in each
Dockerfile). A `file:` dependency that points at this package from another
repository will therefore break image builds even though it works on a
developer's machine.

Publish from this package and pin a semver in the apps, as the fleet already
does for `@solsynth/sunkenland`:

```sh
cd shared/ui
bun run check
npm publish            # prepack runs the library build
```

Until a registry publish is available, pack the package and vendor the tarball
inside the web directory that consumes it (`npm pack` → `vendor/solsynth-ui-x.y.z.tgz`,
dependency `file:./vendor/…`). Do not rely on a sibling-repo path.

## Migrating an existing console

`docs/ui-guidelines.md` §10 maps the duplicated local components to their
shared replacements and lists the rollout order per web project. The short
version:

1. Publish or vendor `@solsynth/ui`; add the dependency.
2. Replace the shared prefix of `main.css` with
   `@import "@solsynth/ui/styles.css";`.
3. Switch theme names to `THEME_NAMES` (`console` / `console-light`).
4. Replace local duplicate component imports with `@solsynth/ui`, adapt the
   props that changed (`AppMark`/`UserAvatar` take `src`; `StatusNotice` takes
   `items`; `CopyButton`, `ConfirmAction` take localized labels), then delete
   the old files.
5. Run the app's type-check, unit tests and production build; inspect both
   themes and a narrow viewport.

## Catalog

`catalog/` is a Vite app that exercises the library directly from `src/`:
tokens, type roles, geometry, motion curves, every component in its states,
the copy and accessibility rules, and the adoption snippet. It is the visual
proof for a change to the stylesheet or any component:

```sh
bun run catalog:dev
```

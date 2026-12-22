<script setup lang="ts">
import SpecEntry from '../components/SpecEntry.vue'
import { componentExports, copyPairs } from '../data'

const snippets = {
  install: `bun add @solsynth/ui`,
  css: `@import "@solsynth/ui/styles.css";`,
  usage: `<script setup lang="ts">
import { ref } from 'vue'
import { ConsolePanel, TextField } from '@solsynth/ui'

const name = ref('')
<\/script>

<template>
  <ConsolePanel title="Storage pools" note="3 pools">
    <TextField v-model="name" label="Pool name" />
  </ConsolePanel>
</template>`,
  theme: `import { THEME_NAMES } from '@solsynth/ui'

// light / dark -> the stylesheet's theme names
document.documentElement.dataset.theme = THEME_NAMES.dark`,
}

const voiceRules = [
  'Write from the reader’s side of the screen. Name what a control does and keep the same verb through the flow.',
  'Sentence case in English; full-width punctuation in Chinese sentences. No trailing punctuation on labels, buttons or tabs.',
  'Errors say what happened and what to do next. They do not apologize and they never go vague.',
  'Empty states invite the next action. A dead end with no working button is a bug.',
  'Do not expose implementation details. Say “signed out”, not “cookies cleared”; “verification code”, not “token”.',
]

const a11y = [
  ['Focus', 'Always visible: a 2 px signal outline with 2 px offset. Fields use an inset ring so the layout never moves.'],
  ['Names', 'Every icon-only control carries aria-label and title. Decorative glyphs are aria-hidden.'],
  ['Tabs and dialogs', 'Route tabs set aria-current="page"; local switches set aria-pressed. Dialogs carry aria-modal and a labelled title.'],
  ['Tables', 'Headers use scope="col" and the action column has a visually hidden name. Ledgers scroll horizontally before columns squeeze.'],
  ['Contrast', 'Faint text is the floor for 11 px labels and meets 4.5:1 on base-300 in both themes. Semantic text sits on a tint of its own hue.'],
  ['Motion', 'prefers-reduced-motion collapses every animation and transition. Nothing loops to decorate.'],
  ['Targets', 'At least 24 px; row actions are spaced inside a 26 px control.'],
  ['Width', 'Every layout works from 360 px wide without a horizontal page scroll.'],
] as const

const checklist = [
  ['Tokens only', 'No raw rounded-[Npx], no hardcoded theme colors in a view.'],
  ['One field', 'Every form control is TextField; search and filter chrome sets bare.'],
  ['One panel', 'Every grouped region is ConsolePanel; no nested bordered cards.'],
  ['Ledger', 'Tables use the ledger with .table-bleed inside panels.'],
  ['One primary', 'One primary action per view; destructive steps go through ConfirmAction.'],
  ['Machine strings', 'Mono only for secrets, slugs, hashes and versions. Figures use tabular numerals.'],
  ['Two locales', 'Copy in English and Simplified Chinese, sentence case in English, full-width punctuation in Chinese.'],
  ['Both themes', 'Light and dark checked; keyboard focus, Escape on dialogs and reduced motion checked.'],
  ['Result toasts', 'Action results use StatusNotice. Inline notes are for load failures and field validation.'],
] as const
</script>

<template>
  <!-- 13 Voice -->
  <section id="voice" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">13</span>
      <div>
        <h2>Voice</h2>
        <p class="cat-section-lede">
          Words are design content. Name things the way the reader understands them, not the way the
          system is built, and let each written element do one job.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="13.1"
      title="Plain words, same verb"
      note="A label and the toast it produces share one verb. The reader should never have to translate between the two."
    >
      <div class="cat-table-scroll">
        <table class="ledger cat-ledger-start">
          <thead>
            <tr>
              <th scope="col">Write</th>
              <th scope="col">Instead of</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="pair in copyPairs" :key="pair.use">
              <td>
                <span class="cat-verdict is-use">Use</span>
                <span class="font-semibold text-base-content">{{ pair.use }}</span>
              </td>
              <td>
                <span class="cat-verdict is-avoid">Avoid</span>
                <span class="text-dim">{{ pair.avoid }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="13.2"
      title="Rules"
      note="Localized catalogs keep identical key shapes across locales; a page returns to the same state when the language changes."
    >
      <ul class="cat-checklist">
        <li v-for="rule in voiceRules" :key="rule">{{ rule }}</li>
      </ul>
    </SpecEntry>
  </section>

  <!-- 14 Accessibility -->
  <section id="accessibility" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">14</span>
      <div>
        <h2>Accessibility</h2>
        <p class="cat-section-lede">
          A quality floor, not a feature. Selection, focus and state are never carried by color alone.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="14.1"
      title="What every screen owes the reader"
      note="Check these against the real surface in both themes before opening a pull request."
    >
      <ul class="cat-checklist">
        <li v-for="[head, text] in a11y" :key="head">
          <strong>{{ head }}.</strong> {{ text }}
        </li>
      </ul>
    </SpecEntry>
  </section>

  <!-- 15 Checklist -->
  <section id="checklist" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">15</span>
      <div>
        <h2>Checklist</h2>
        <p class="cat-section-lede">
          The rules a console screen is reviewed against. When a screen needs something the system
          lacks, add a token or a shared component instead of a one-off class.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="15.1"
      title="Before a pull request"
      note="A screen that breaks one of these is a design-system change waiting to be proposed, not a local exception."
    >
      <ul class="cat-checklist">
        <li v-for="[head, text] in checklist" :key="head">
          <strong>{{ head }}.</strong> {{ text }}
        </li>
      </ul>
    </SpecEntry>
  </section>

  <!-- 16 Adopt -->
  <section id="adopt" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">16</span>
      <div>
        <h2>Adopt</h2>
        <p class="cat-section-lede">
          One package carries the theme, the base chrome and the shared components. An app keeps its
          own router, stores, locales, API client and page-level CSS.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="16.1"
      title="Install and import"
      note="Replace the duplicated token, base and component block in main.css with one import. Keep font imports and app-specific sections below it."
    >
      <div class="cat-code-stack">
        <pre class="cat-code"><code>{{ snippets.install }}</code></pre>
        <pre class="cat-code"><code>{{ snippets.css }}</code></pre>
        <pre class="cat-code"><code>{{ snippets.theme }}</code></pre>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="16.2"
      title="Use the components"
      note="Import named components directly; only the components you reference are bundled. app.use(SolarUi) is optional for prototypes."
    >
      <pre class="cat-code"><code>{{ snippets.usage }}</code></pre>
    </SpecEntry>

    <SpecEntry
      mark="16.3"
      title="What ships"
      note="Twelve components cover the surfaces every console repeated: fields, panels, tabs, dialogs, toasts, empty and loading states, marks."
    >
      <div class="cat-table-scroll">
        <table class="ledger cat-ledger-start">
          <thead>
            <tr>
              <th scope="col">Export</th>
              <th scope="col">Role</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="[name, role] in componentExports" :key="name">
              <td><code class="font-mono text-[11.5px] text-base-content">{{ name }}</code></td>
              <td class="text-dim">{{ role }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="16.4"
      title="Migrating an existing console"
      note="Move one surface at a time and run type-check, component tests and the production build after each. Isolated Docker builds need the package published or vendored; a bare file: link outside the build context will fail in CI."
    >
      <ul class="cat-checklist">
        <li>
          <strong>Swap the stylesheet.</strong> Replace the shared prefix of main.css with
          <code class="cat-inline-code">@import "@solsynth/ui/styles.css";</code> and delete the
          per-app theme plugins, tokens and shared component classes.
        </li>
        <li>
          <strong>Point theme names at the contract.</strong> Use <code>console</code> and
          <code>console-light</code> through <code>THEME_NAMES</code>; keep each app's storage key.
        </li>
        <li>
          <strong>Replace local duplicate components.</strong> Switch imports from
          <code>@/components/…</code> to <code>@solsynth/ui</code> and delete the old files. Keep
          per-app wrappers only where a store or API client is involved.
        </li>
        <li>
          <strong>Give StatusNotice items.</strong> The shared toast stack is presentational: pass
          <code>items</code> from the notice store and handle <code>dismiss</code>.
        </li>
        <li>
          <strong>Resolve pictures before AppMark and UserAvatar.</strong> Pass a URL as
          <code>src</code>; keep the file-id resolver beside the API client.
        </li>
        <li>
          <strong>Keep the page-level CSS.</strong> Shells, mail layouts, the file explorer and feed
          styles stay app-owned and build on the same tokens.
        </li>
      </ul>
    </SpecEntry>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Folder16, Renew16, Search16 } from '@carbon/icons-vue'

import {
  AppMark,
  ConsolePanel,
  CopyButton,
  IconButton,
  TabBox,
  TextField,
  THEME_NAMES,
} from '../src'
import type { ConsoleTab } from '../src'
import SignalMark from './components/SignalMark.vue'
import ComponentsSection from './sections/ComponentsSection.vue'
import FoundationsSection from './sections/FoundationsSection.vue'
import RulesSection from './sections/RulesSection.vue'

type ThemeChoice = 'system' | 'light' | 'dark'

const themeOptions: { value: ThemeChoice; label: string }[] = [
  { value: 'system', label: 'System' },
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
]

const STORAGE_KEY = 'solarui.catalog.theme'
const theme = ref<ThemeChoice>('system')

function readTheme(): ThemeChoice {
  try {
    const stored = localStorage.getItem(STORAGE_KEY)
    return stored === 'light' || stored === 'dark' ? stored : 'system'
  } catch {
    return 'system'
  }
}

function applyTheme(next: ThemeChoice) {
  const root = document.documentElement
  if (next === 'system') root.removeAttribute('data-theme')
  else root.dataset.theme = THEME_NAMES[next]
}

function setTheme(next: ThemeChoice) {
  theme.value = next
  try {
    if (next === 'system') localStorage.removeItem(STORAGE_KEY)
    else localStorage.setItem(STORAGE_KEY, next)
  } catch {
    // Private mode: the choice still applies for this visit.
  }
}

watch(theme, applyTheme)

const navGroups = [
  {
    label: 'Foundations',
    links: [
      { id: 'color', num: '01', label: 'Color' },
      { id: 'type', num: '02', label: 'Type' },
      { id: 'geometry', num: '03', label: 'Geometry' },
      { id: 'motion', num: '04', label: 'Motion' },
      { id: 'themes', num: '05', label: 'Themes' },
    ],
  },
  {
    label: 'Components',
    links: [
      { id: 'actions', num: '06', label: 'Actions' },
      { id: 'fields', num: '07', label: 'Fields' },
      { id: 'data', num: '08', label: 'Data' },
      { id: 'surfaces', num: '09', label: 'Surfaces' },
      { id: 'feedback', num: '10', label: 'Feedback' },
      { id: 'overlays', num: '11', label: 'Overlays' },
      { id: 'identity', num: '12', label: 'Identity' },
    ],
  },
  {
    label: 'Rules',
    links: [
      { id: 'voice', num: '13', label: 'Voice' },
      { id: 'accessibility', num: '14', label: 'Accessibility' },
      { id: 'checklist', num: '15', label: 'Checklist' },
      { id: 'adopt', num: '16', label: 'Adopt' },
    ],
  },
]

const activeId = ref('color')
let observer: IntersectionObserver | undefined

onMounted(() => {
  theme.value = readTheme()
  applyTheme(theme.value)

  const hash = window.location.hash.slice(1)
  if (hash) activeId.value = hash

  if (typeof IntersectionObserver === 'undefined') return
  const targets = Array.from(document.querySelectorAll<HTMLElement>('[data-nav]'))
  observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (entry.isIntersecting) activeId.value = entry.target.id
      }
    },
    { rootMargin: '-12% 0px -76% 0px', threshold: 0 },
  )
  targets.forEach((target) => observer!.observe(target))
})

onBeforeUnmount(() => observer?.disconnect())

// Calibration bench: a real console panel using the shared components.
const benchTabs: ConsoleTab[] = [
  { key: 'overview', label: 'Overview' },
  { key: 'activity', label: 'Activity' },
  { key: 'keys', label: 'Keys' },
]
const benchTab = ref('overview')
const filter = ref('')

const objects = [
  { id: 'aurora', name: 'aurora-drive', kind: 'Folder', size: '2.4 GB', state: 'healthy' },
  { id: 'nightly', name: 'nightly-backup.tar.zst', kind: 'Archive', size: '812 MB', state: 'healthy' },
  { id: 'signing', name: 'release-signing.pub', kind: 'Key', size: '1.2 KB', state: 'syncing' },
]

const visibleObjects = computed(() => {
  const query = filter.value.trim().toLowerCase()
  if (!query) return objects
  return objects.filter(
    (object) =>
      object.name.toLowerCase().includes(query) || object.kind.toLowerCase().includes(query),
  )
})
</script>

<template>
  <header class="cat-top">
    <a class="cat-brand" href="#top" aria-label="Solar UI, home">
      <SignalMark class="cat-brand-glyph" />
      <span class="cat-brand-name">Solar UI</span>
      <span class="cat-version">v0.1.0</span>
    </a>
    <div class="cat-top-tools">
      <a class="cat-top-link" href="#checklist">Checklist</a>
      <a class="cat-top-link" href="#adopt">Adopt</a>
      <div class="cat-seg" role="group" aria-label="Theme">
        <button
          v-for="option in themeOptions"
          :key="option.value"
          type="button"
          class="cat-seg-item"
          :class="{ 'is-active': theme === option.value }"
          :aria-pressed="theme === option.value"
          @click="setTheme(option.value)"
        >
          {{ option.label }}
        </button>
      </div>
    </div>
  </header>

  <div id="top" class="cat-body">
    <aside class="cat-rail">
      <nav class="cat-index" aria-label="Catalog sections">
        <div v-for="group in navGroups" :key="group.label" class="cat-index-group">
          <p class="cat-index-label">{{ group.label }}</p>
          <ul class="cat-index-list">
            <li v-for="link in group.links" :key="link.id">
              <a
                class="cat-nav-link"
                :class="{ 'is-active': activeId === link.id }"
                :href="`#${link.id}`"
                :aria-current="activeId === link.id ? 'location' : undefined"
              >
                <span class="cat-nav-num">{{ link.num }}</span>
                <span>{{ link.label }}</span>
              </a>
            </li>
          </ul>
        </div>
      </nav>
    </aside>

    <main class="cat-sheet">
      <section class="cat-hero" aria-labelledby="catalog-title">
        <div>
          <h1 id="catalog-title">The console is an instrument.</h1>
          <p class="cat-hero-lede">
            Solar UI is the shared console language for the Solar Network fleet: one ramp, one signal
            color, one family of controls. Drawn from FloatLand's console practice and the Stargate
            design system, it ships as tokens, CSS and twelve Vue components.
          </p>
          <div class="cat-hero-actions">
            <a class="btn btn-primary btn-sm" href="#actions">Browse components</a>
            <a class="btn btn-ghost btn-sm" href="#checklist">Read the rules</a>
          </div>
        </div>

        <div class="cat-bench">
          <ConsolePanel title="Calibration bench" description="The shared controls, live" note="v0.1.0">
            <div class="cat-stack">
              <TabBox
                :tabs="benchTabs"
                :active="benchTab"
                label="Bench views"
                flush
                @select="benchTab = $event"
              />

              <template v-if="benchTab === 'overview'">
                <div class="cat-field-row">
                  <TextField
                    v-model="filter"
                    bare
                    aria-label="Filter objects"
                    placeholder="Filter objects"
                    :suffix-icon="Search16"
                    root-class="min-w-0 flex-1"
                  />
                  <IconButton label="Refresh objects" size="sm">
                    <Renew16 aria-hidden="true" />
                  </IconButton>
                </div>
                <div class="cat-table-scroll">
                  <table class="ledger">
                    <thead>
                      <tr>
                        <th scope="col">Object</th>
                        <th scope="col">Size</th>
                        <th scope="col">State</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr v-for="object in visibleObjects" :key="object.id">
                        <td>
                          <div class="flex items-center gap-2.5">
                            <AppMark :name="object.name" :size="24" />
                            <span class="font-semibold text-base-content">{{ object.name }}</span>
                          </div>
                        </td>
                        <td class="numeric">{{ object.size }}</td>
                        <td>
                          <span class="chip" :class="{ 'chip-active': object.state === 'syncing' }">
                            {{ object.state }}
                          </span>
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
                <p v-if="!visibleObjects.length" class="note note-quiet" style="margin: 0">
                  No objects match “{{ filter }}”.
                </p>
              </template>

              <template v-else-if="benchTab === 'activity'">
                <p class="note note-warning" style="margin: 0">
                  Nightly backup is still syncing: 812 MB of 1.1 GB.
                </p>
                <p class="voice" style="margin: 0">
                  One pool moved to the remote node at 14:20. The next sweep runs at 03:00.
                </p>
              </template>

              <template v-else>
                <div class="cat-key-row">
                  <code class="cat-inline-code">snp_live_9f2c41d7</code>
                  <CopyButton
                    :value="'snp_live_9f2c41d7'"
                    label="Copy API key"
                    copied-label="Copied API key"
                  />
                </div>
                <p class="voice" style="margin: 0">
                  API keys and machine strings always take IBM Plex Mono. Everything a person reads
                  aloud is set in Nunito.
                </p>
              </template>
            </div>
            <template #footer>
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="flex items-center gap-1.5 text-2xs text-faint">
                  <Folder16 class="size-3.5" aria-hidden="true" />
                  3 pools on this account
                </span>
                <span class="text-2xs text-faint">Switch the theme above to repaint it</span>
              </div>
            </template>
          </ConsolePanel>

          <div class="cat-bench-bar">
            <p class="cat-bench-cap">
              Every control on this page is the shared stylesheet answering to the theme switch.
            </p>
          </div>
        </div>
      </section>

      <FoundationsSection />
      <ComponentsSection />
      <RulesSection />

      <footer class="cat-foot">
        <span>Solar UI v0.1.0 · @solsynth/ui</span>
        <span>
          Guidelines live in <code class="font-mono">shared/ui/docs/ui-guidelines.md</code>
        </span>
      </footer>
    </main>
  </div>
</template>

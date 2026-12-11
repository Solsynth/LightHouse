<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowUp16,
  Catalog16,
  Checkmark16,
  ChevronDown16,
  ChevronRight16,
  Close16,
  FolderAdd16,
  Grid16,
  List16,
  Move16,
  Renew16,
  TableSplit16,
  TrashCan16,
  Undo16,
} from '@carbon/icons-vue'
import type { Component } from 'vue'

import type { FileOrder, KindFilter, ViewMode } from '@/lib/api/types'
import { formatBytes, formatCount } from '@/lib/format'
import IconButton from './IconButton.vue'
import { useUiStore } from '@/stores/ui'
import { useVaultStore } from '@/stores/vault'

const vault = useVaultStore()
const ui = useUiStore()
const route = useRoute()
const router = useRouter()
const { t } = useI18n()

const mode = computed(() => route.meta.mode ?? 'drive')
const onDrive = computed(() => mode.value === 'drive')

/** The four browsing surfaces: rows, tiles, Miller columns, and a waterfall. */
const views: { key: ViewMode; icon: Component }[] = [
  { key: 'list', icon: List16 },
  { key: 'grid', icon: Grid16 },
  { key: 'column', icon: TableSplit16 },
  { key: 'waterfall', icon: Catalog16 },
]

const availableViews = computed(() =>
  mode.value === 'unindexed' ? views.filter((entry) => entry.key !== 'column') : views,
)

/** Kind and sort chips carry catalog keys; view chips are titled separately. */
const kinds: { key: KindFilter; label: string }[] = [
  { key: 'all', label: 'drive.kindAll' },
  { key: 'folders', label: 'drive.kindFolders' },
  { key: 'files', label: 'drive.kindFiles' },
]

const sorts: { key: FileOrder; label: string }[] = [
  { key: 'date', label: 'drive.sortDate' },
  { key: 'name', label: 'drive.sortName' },
  { key: 'size', label: 'drive.sortSize' },
]

const currentSort = computed(() => sorts.find((entry) => entry.key === vault.order) ?? sorts[0]!)
const currentKind = computed(() => kinds.find((entry) => entry.key === vault.kind) ?? kinds[0]!)
const sortArrow = computed(() => (vault.orderDesc ? '↓' : '↑'))

function closeMenu(event: Event) {
  const trigger = event.currentTarget as HTMLElement | null
  trigger?.closest('details')?.removeAttribute('open')
}

function openMenu(event: Event) {
  const current = (event.currentTarget as HTMLElement).closest('details')
  if (!(current instanceof HTMLDetailsElement)) return
  document.querySelectorAll<HTMLDetailsElement>('details[data-toolbar-menu]').forEach((entry) => {
    if (entry !== current) entry.open = false
  })
}

function chooseSort(key: FileOrder, event: Event) {
  sortBy(key)
  closeMenu(event)
}

function chooseKind(key: KindFilter, event: Event) {
  vault.setKind(key)
  closeMenu(event)
}

/** The view buttons name the mode they switch to; the union keeps the key real. */
function viewLabel(key: ViewMode): string {
  return t(`view.${key}`)
}

const selectionCount = computed(() => vault.selectedItems.length)

const pageTitle = computed(() => {
  if (mode.value === 'recycle') return t('nav.recycle')
  if (mode.value === 'unindexed') return t('nav.unindexed')
  if (mode.value === 'shared') return t('nav.shared')
  const last = vault.crumbs[vault.crumbs.length - 1]
  return last && last.id !== null ? last.name : t('nav.drive')
})

function crumbLabel(crumb: { id: string | null; name: string }): string {
  if (crumb.id !== null) return crumb.name
  if (mode.value === 'recycle') return t('nav.recycle')
  if (mode.value === 'unindexed') return t('nav.unindexed')
  return t('nav.drive')
}

function up() {
  if (!onDrive.value) return
  const parent = vault.folder?.parent_id ?? null
  if (parent) void router.push({ name: 'folder', params: { id: parent } })
  else void router.push({ name: 'drive' })
}

function goCrumb(id: string | null) {
  if (id) void router.push({ name: 'folder', params: { id } })
  else void router.push({ name: 'drive' })
}

function sortBy(key: FileOrder) {
  vault.setOrder(key)
}

function newFolder() {
  ui.openDialog({ kind: 'new-folder' })
}

function refresh() {
  void vault.refreshAll()
}

function moveSelection() {
  ui.openDialog({ kind: 'move', files: [...vault.selectedItems] })
}

function recycleSelection() {
  ui.openDialog({ kind: 'recycle', files: [...vault.selectedItems] })
}

function purgeSelection() {
  ui.openDialog({ kind: 'purge', files: [...vault.selectedItems] })
}

function restoreSelection() {
  void vault.restore([...vault.selectedItems]).catch(() => undefined)
}
</script>

<template>
  <div class="masthead masthead-in">
    <!-- Path first, then the place itself. At the root there is no path to
         draw, so the title starts the page on its own. -->
    <div
      v-if="vault.crumbs.length > 1"
      class="flex min-h-[26px] items-center gap-1 overflow-hidden"
    >
      <IconButton v-if="onDrive && vault.folder" :label="t('drive.up')" @click="up">
        <ArrowUp16 />
      </IconButton>

      <nav
        class="flex min-w-0 items-center gap-0.5 overflow-hidden text-[12px]"
        :aria-label="t('drive.breadcrumb')"
      >
        <template v-for="(crumb, index) in vault.crumbs.slice(0, -1)" :key="crumb.id ?? 'root'">
          <ChevronRight16
            v-if="index > 0"
            class="size-3 shrink-0 text-faint/45"
            aria-hidden="true"
          />
          <button type="button" class="crumb" @click="goCrumb(crumb.id)">
            {{ crumbLabel(crumb) }}
          </button>
        </template>
      </nav>
    </div>

    <div class="mt-2 flex flex-wrap items-end justify-between gap-x-4 gap-y-3">
      <div class="min-w-0">
        <h1
          :key="pageTitle"
          class="masthead-title display-title text-[27px] leading-[1.03] text-base-content sm:text-[34px]"
        >
          {{ pageTitle }}
        </h1>

        <div
          class="masthead-meta mt-2 flex flex-wrap items-center gap-x-2 gap-y-1.5 text-[11.5px] text-faint"
        >
          <span class="tabular-nums">{{ vault.showingLabel }}</span>

          <template v-if="vault.activePool">
            <button type="button" class="chip pl-2 pr-1" @click="vault.setPoolFilter(null)">
              {{ vault.activePool.name }}
              <Close16 class="size-3" aria-hidden="true" />
            </button>
          </template>

          <template v-if="vault.query.trim()">
            <button type="button" class="chip max-w-[220px] pl-2 pr-1" @click="vault.setQuery('')">
              <span class="truncate">{{ vault.query.trim() }}</span>
              <Close16 class="size-3 shrink-0" aria-hidden="true" />
            </button>
          </template>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <button v-if="onDrive" class="btn btn-outline btn-sm" type="button" @click="newFolder">
          <FolderAdd16 />
          <span class="hidden sm:inline">{{ t('drive.newFolder') }}</span>
        </button>
        <IconButton
          :label="vault.selectMode ? t('drive.exitSelect') : t('drive.select')"
          :active="vault.selectMode"
          @click="vault.toggleSelectMode()"
        >
          <Checkmark16 />
        </IconButton>
        <IconButton
          :label="vault.loading ? t('drive.refreshing') : t('drive.refresh')"
          :disabled="vault.loading"
          @click="refresh"
        >
          <Renew16 :class="vault.loading ? 'animate-spin' : ''" />
        </IconButton>
      </div>
    </div>

    <div class="mt-3 flex flex-wrap items-center gap-1.5">
      <details data-toolbar-menu class="dropdown dropdown-end">
        <summary
          class="menu-trigger"
          :title="`${t('drive.sort')}: ${t(currentSort.label)} ${sortArrow}`"
          @click="openMenu"
        >
          <span class="hidden lg:inline">{{ t('drive.sort') }}</span>
          <span>{{ t(currentSort.label) }}</span>
          <span class="font-mono text-[10px] text-primary" aria-hidden="true">{{ sortArrow }}</span>
          <ChevronDown16 class="size-3 text-faint" aria-hidden="true" />
        </summary>
        <div
          class="menu-plate dropdown-content z-50 mt-2 w-[180px] p-1.5"
          role="menu"
          :aria-label="t('drive.sortOrder')"
        >
          <button
            v-for="entry in sorts"
            :key="entry.key"
            type="button"
            role="menuitemradio"
            class="menu-choice"
            :aria-checked="vault.order === entry.key"
            @click="chooseSort(entry.key, $event)"
          >
            <span class="flex-1">{{ t(entry.label) }}</span>
            <span v-if="vault.order === entry.key" class="text-2xs text-faint">
              {{ sortArrow }}
            </span>
            <Checkmark16 v-if="vault.order === entry.key" class="size-3.5 shrink-0 text-primary" />
          </button>
        </div>
      </details>

      <details data-toolbar-menu class="dropdown dropdown-end">
        <summary class="menu-trigger" :title="t(currentKind.label)" @click="openMenu">
          <span>{{ t(currentKind.label) }}</span>
          <ChevronDown16 class="size-3 text-faint" aria-hidden="true" />
        </summary>
        <div
          class="menu-plate dropdown-content z-50 mt-2 w-[170px] p-1.5"
          role="menu"
          :aria-label="t('drive.filterKind')"
        >
          <button
            v-for="entry in kinds"
            :key="entry.key"
            type="button"
            role="menuitemradio"
            class="menu-choice"
            :aria-checked="vault.kind === entry.key"
            @click="chooseKind(entry.key, $event)"
          >
            <span class="flex-1">{{ t(entry.label) }}</span>
            <Checkmark16 v-if="vault.kind === entry.key" class="size-3.5 shrink-0 text-primary" />
          </button>
        </div>
      </details>

      <div class="seg ml-auto" role="group" :aria-label="t('view.label')">
        <button
          v-for="entry in availableViews"
          :key="entry.key"
          type="button"
          class="seg-item size-7 p-0"
          :aria-pressed="vault.viewMode === entry.key"
          :aria-label="t('view.name', { view: viewLabel(entry.key) })"
          :title="t('view.name', { view: viewLabel(entry.key) })"
          @click="vault.storeView(entry.key)"
        >
          <component :is="entry.icon" aria-hidden="true" />
        </button>
      </div>
    </div>

    <Transition name="tab">
      <div
        v-if="vault.selectMode"
        key="selection"
        class="mt-3 flex min-h-[44px] flex-wrap items-center gap-2 rounded-[16px] bg-tint px-2.5 py-1.5"
      >
        <span class="flex items-center gap-2 pl-1 text-[12px] text-base-content">
          <Checkmark16 class="text-primary" aria-hidden="true" />
          <template v-if="selectionCount > 0">
            {{ t('status.selectedCount', { n: formatCount(selectionCount) }) }}
            <span class="text-faint">· {{ formatBytes(vault.selectedBytes) }}</span>
          </template>
          <template v-else>{{ t('drive.selectPrompt') }}</template>
        </span>

        <button
          v-if="vault.items.length > 0"
          class="btn btn-ghost btn-sm"
          type="button"
          @click="vault.selectAll()"
        >
          {{ t('drive.selectAll') }}
        </button>

        <div class="ml-auto flex flex-wrap items-center gap-1">
          <template v-if="selectionCount > 0">
            <template v-if="mode === 'recycle'">
              <button class="btn btn-outline btn-sm" type="button" @click="restoreSelection">
                <Undo16 />
                {{ t('preview.restore') }}
              </button>
              <button class="btn btn-error btn-sm" type="button" @click="purgeSelection">
                <TrashCan16 />
                {{ t('preview.deleteForever') }}
              </button>
            </template>
            <template v-else>
              <button class="btn btn-outline btn-sm" type="button" @click="moveSelection">
                <Move16 />
                {{ t('preview.move') }}
              </button>
              <button class="btn btn-outline btn-sm" type="button" @click="recycleSelection">
                <TrashCan16 />
                {{ t('preview.recycle') }}
              </button>
            </template>
          </template>
          <IconButton :label="t('drive.exitSelect')" @click="vault.setSelectMode(false)">
            <Close16 />
          </IconButton>
        </div>
      </div>
    </Transition>
  </div>
</template>

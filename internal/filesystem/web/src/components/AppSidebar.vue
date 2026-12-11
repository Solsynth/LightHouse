<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { Component } from 'vue'
import {
  ArrowRight16,
  CircleDash16,
  Folder16,
  Share16,
  TrashCan16,
  WarningAlt16,
} from '@carbon/icons-vue'

import { formatBytes, formatCount } from '@/lib/format'
import { useUiStore } from '@/stores/ui'
import { useVaultStore } from '@/stores/vault'

const ui = useUiStore()
const { t } = useI18n()
const vault = useVaultStore()
const route = useRoute()
const router = useRouter()

interface NavItem {
  label: string
  to: string
  icon: Component
  match: string
  badge?: string
}

const nav = computed<NavItem[]>(() => [
  {
    label: t('nav.drive'),
    to: '/drive',
    icon: Folder16,
    match: '/drive',
    badge: vault.fileCount > 0 ? formatCount(vault.fileCount) : undefined,
  },
  { label: t('nav.unindexed'), to: '/unindexed', icon: WarningAlt16, match: '/unindexed' },
  { label: t('nav.shared'), to: '/shared', icon: Share16, match: '/shared' },
  { label: t('nav.recycle'), to: '/recycle', icon: TrashCan16, match: '/recycle' },
])

function isCurrent(item: NavItem): boolean {
  return route.path === item.to || (item.match === '/drive' && route.path.startsWith('/drive'))
}

const storageCurrent = computed(() => route.path === '/storage')
const usedPercent = computed(() => Math.round(vault.usedFraction * 100))
const usedWidth = computed(() => `${Math.min(100, Math.max(0, usedPercent.value))}%`)
const tight = computed(() => vault.usedFraction > 0.86)

// The rail's gauge is a real instrument: one sweep on arrival, then it only
// moves when the volume does.
const RADIUS = 15
const CIRCUMFERENCE = 2 * Math.PI * RADIUS
const gaugeReady = ref(false)
const gaugeArc = computed(() => {
  if (!gaugeReady.value) return `0 ${CIRCUMFERENCE}`
  return `${Math.min(1, Math.max(0, vault.usedFraction)) * CIRCUMFERENCE} ${CIRCUMFERENCE}`
})

onMounted(() => {
  requestAnimationFrame(() => {
    gaugeReady.value = true
  })
})

function navigate() {
  ui.sidebarOpen = false
}

function selectPool(poolId: string | null) {
  if (route.meta.mode !== 'drive') {
    void router.push('/drive')
  }
  vault.setPoolFilter(poolId)
  navigate()
}
</script>

<template>
  <button
    v-if="ui.sidebarOpen"
    type="button"
    class="fixed inset-0 z-40 bg-black/60 backdrop-blur-[2px] lg:hidden"
    :aria-label="t('nav.closeNavigation')"
    @click="ui.sidebarOpen = false"
  />

  <aside
    id="app-sidebar"
    class="fixed inset-y-2 left-2 z-50 flex w-[256px] shrink-0 flex-col overflow-hidden rounded-[24px] bg-base-200 shadow-[0_40px_90px_-50px_rgb(0_0_0/0.9)] transition-transform duration-[260ms] ease-[var(--ease-sheet)] lg:static lg:inset-auto lg:z-auto lg:h-full lg:w-[248px] lg:translate-x-0 lg:overflow-visible lg:rounded-none lg:bg-transparent lg:shadow-none"
    :class="[
      ui.sidebarOpen ? 'translate-x-0' : '-translate-x-[calc(100%+16px)]',
      ui.sidebarCollapsed ? 'lg:hidden' : '',
    ]"
    :aria-label="t('app.console')"
  >
    <nav class="flex-1 overflow-y-auto px-1.5 py-2 scroll-region" :aria-label="t('nav.locations')">
      <p class="px-3 pb-2 pt-1 text-[11px] font-semibold text-faint">{{ t('nav.locations') }}</p>

      <div class="flex flex-col gap-0.5">
        <RouterLink
          v-for="item in nav"
          :key="item.to"
          :to="item.to"
          class="nav-row h-9"
          :class="isCurrent(item) ? 'nav-row-active' : ''"
          :aria-current="isCurrent(item) ? 'page' : undefined"
          @click="navigate"
        >
          <span class="nav-glyph-tile">
            <component
              :is="item.icon"
              class="nav-glyph shrink-0"
              :class="isCurrent(item) ? 'text-primary' : 'text-faint'"
              aria-hidden="true"
            />
          </span>
          <span class="truncate">{{ item.label }}</span>
          <span v-if="item.badge" class="ml-auto text-2xs tabular-nums text-faint">
            {{ item.badge }}
          </span>
        </RouterLink>
      </div>

      <div class="mt-7">
        <div class="flex items-center justify-between px-3 pb-2">
          <span class="text-[11px] font-semibold text-faint">{{ t('nav.pools') }}</span>
          <span class="text-2xs tabular-nums text-faint">{{ vault.pools.length }}</span>
        </div>

        <div class="flex flex-col gap-0.5">
          <button
            type="button"
            class="nav-row h-8 text-left text-[11.5px]"
            :class="vault.poolFilter === null ? 'nav-row-active' : ''"
            @click="selectPool(null)"
          >
            <span class="ml-1.5 grid size-5 shrink-0 place-items-center">
              <CircleDash16
                class="shrink-0"
                :class="vault.poolFilter === null ? 'text-primary' : 'text-faint'"
                aria-hidden="true"
              />
            </span>
            <span>{{ t('nav.allPools') }}</span>
            <span class="ml-auto text-2xs text-faint">{{ t('meta.poolDefault') }}</span>
          </button>

          <button
            v-for="row in vault.poolRows"
            :key="row.pool.id"
            type="button"
            class="nav-row h-8 text-left text-[11.5px]"
            :class="vault.poolFilter === row.pool.id ? 'nav-row-active' : ''"
            :title="t('drive.showPoolObjects', { pool: row.pool.name })"
            @click="selectPool(row.pool.id)"
          >
            <span class="min-w-0 flex-1 truncate pl-1">{{ row.pool.name }}</span>
            <span class="shrink-0 text-2xs tabular-nums text-faint">
              {{ formatBytes(row.bytes) }}
            </span>
          </button>
        </div>

        <p
          v-if="vault.poolRows.length === 0 && !vault.volumeLoading"
          class="px-3 py-1 text-2xs text-faint"
        >
          {{ t('storage.noPools') }}
        </p>
      </div>
    </nav>

    <!-- The volume sits in the rail's own instrument well. It is the one place
         the drive speaks about capacity while you are working. -->
    <div class="shrink-0 p-2 pt-0">
      <RouterLink
        to="/storage"
        class="volume-card group block p-3"
        :class="storageCurrent ? 'bg-tint' : ''"
        :aria-current="storageCurrent ? 'page' : undefined"
        @click="navigate"
      >
        <div class="flex items-center gap-3">
          <span class="relative grid size-12 shrink-0 place-items-center">
            <svg viewBox="0 0 40 40" class="size-12 -rotate-90" aria-hidden="true">
              <circle
                cx="20"
                cy="20"
                :r="RADIUS"
                fill="none"
                stroke="var(--color-line-soft)"
                stroke-width="3"
              />
              <circle
                cx="20"
                cy="20"
                :r="RADIUS"
                fill="none"
                :stroke="tight ? 'var(--color-warning)' : 'var(--color-primary)'"
                stroke-width="3"
                stroke-linecap="round"
                :stroke-dasharray="gaugeArc"
                class="gauge-arc"
              />
            </svg>
            <span
              class="absolute text-[10px] font-semibold tabular-nums"
              :class="tight ? 'text-warning' : 'text-base-content'"
            >
              {{ usedPercent }}
            </span>
          </span>

          <span class="min-w-0 flex-1">
            <span class="flex items-center gap-1 text-[11px] font-semibold text-dim">
              {{ t('nav.storage') }}
              <ArrowRight16
                class="size-3 text-faint transition-transform duration-200 group-hover:translate-x-0.5"
                aria-hidden="true"
              />
            </span>
            <span class="mt-0.5 block truncate text-[12px] tabular-nums text-base-content">
              {{ formatBytes(vault.usedBytes) }}
              <span class="text-faint">/ {{ formatBytes(vault.quotaBytes) }}</span>
            </span>
            <span class="mt-0.5 block text-2xs text-faint">
              {{ formatBytes(vault.remainingBytes) }} {{ t('storage.free') }}
            </span>
          </span>
        </div>

        <span class="meter mt-3 flex h-1 w-full">
          <span
            class="meter-fill"
            :class="tight ? 'is-warning' : ''"
            :style="{ '--fill': usedWidth }"
          />
        </span>
      </RouterLink>
    </div>
  </aside>
</template>

<style scoped>
.gauge-arc {
  transition: stroke-dasharray 900ms cubic-bezier(0.22, 1, 0.36, 1);
}
</style>

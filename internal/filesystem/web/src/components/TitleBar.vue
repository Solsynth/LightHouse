<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import {
  Checkmark16,
  Menu16,
  Moon16,
  Search16,
  SidePanelClose16,
  SidePanelOpen16,
  Sun16,
  Upload16,
} from '@carbon/icons-vue'

import AccountAvatar from './AccountAvatar.vue'
import BrandMark from './BrandMark.vue'
import type { Locale } from '@/lib/prefs'
import { useSessionStore } from '@/stores/session'
import { useUiStore } from '@/stores/ui'
import { useUploadStore } from '@/stores/upload'
import { useVaultStore } from '@/stores/vault'

const session = useSessionStore()
const ui = useUiStore()
const uploads = useUploadStore()
const vault = useVaultStore()
const route = useRoute()
const { t } = useI18n()

const input = ref<HTMLInputElement | null>(null)

const onDrive = computed(() => route.meta.mode === 'drive')
const canUpload = computed(() => onDrive.value)
const identityName = computed(
  () => session.identity?.nick || session.identity?.name || t('session.account'),
)
const identityHandle = computed(() =>
  session.identity?.name ? `@${session.identity.name}` : t('app.network'),
)

/** Language lives in the account menu; the footer that used to hold it is gone. */
const locales: { key: Locale; label: string }[] = [
  { key: 'en', label: 'app.languageEnglish' },
  { key: 'zh-CN', label: 'app.languageChinese' },
]

function chooseLocale(next: Locale, event: Event) {
  ui.setLocale(next)
  ;(event.currentTarget as HTMLElement | null)?.closest('details')?.removeAttribute('open')
}

function openPicker() {
  if (!canUpload.value) return
  input.value?.click()
}

function onPicked(event: Event) {
  const target = event.target as HTMLInputElement
  const list = Array.from(target.files ?? [])
  target.value = ''
  if (list.length === 0) return
  uploads.enqueue(list, vault.folderId)
}

function onUploadRequest() {
  openPicker()
}

onMounted(() => {
  window.addEventListener('snfs:upload', onUploadRequest)
})
onBeforeUnmount(() => {
  window.removeEventListener('snfs:upload', onUploadRequest)
})
</script>

<template>
  <header class="app-bar flex h-14 shrink-0 items-center gap-2 px-2.5 md:px-4">
    <button
      class="btn btn-ghost btn-xs grid size-8 place-items-center px-0 lg:hidden"
      type="button"
      :aria-label="t('nav.openNavigation')"
      :title="t('nav.openNavigation')"
      @click="ui.toggleSidebar()"
    >
      <Menu16 aria-hidden="true" />
    </button>

    <button
      class="btn btn-ghost btn-xs hidden size-8 place-items-center px-0 lg:grid"
      type="button"
      :aria-label="ui.sidebarCollapsed ? t('nav.expandNavigation') : t('nav.collapseNavigation')"
      :title="ui.sidebarCollapsed ? t('nav.expandNavigation') : t('nav.collapseNavigation')"
      :aria-expanded="!ui.sidebarCollapsed"
      aria-controls="app-sidebar"
      @click="ui.toggleSidebarCollapsed()"
    >
      <SidePanelOpen16 v-if="ui.sidebarCollapsed" aria-hidden="true" />
      <SidePanelClose16 v-else aria-hidden="true" />
    </button>

    <!-- The lockup carries the same identity as the Solar Network console,
         so the two surfaces read as one product. -->
    <RouterLink
      to="/drive"
      class="group flex shrink-0 items-center gap-2.5 rounded-control py-1 pl-1 pr-2 transition-colors hover:bg-base-200/60"
      :aria-label="t('app.home')"
      :title="`${t('app.product')} — ${t('app.fullName')}`"
    >
      <span class="grid size-8 place-items-center rounded-[11px] bg-base-200/70">
        <BrandMark :size="21" class="brand-mark-live text-primary" />
      </span>
      <span class="text-[14px] font-semibold tracking-[0.01em] text-base-content">{{
        t('app.product')
      }}</span>
      <span class="hidden text-2xs tracking-[0.015em] text-faint sm:inline">{{
        t('app.network')
      }}</span>
    </RouterLink>

    <div class="ml-2 hidden flex-1 justify-center md:flex">
      <button
        class="group flex h-10 w-full max-w-[520px] items-center gap-2.5 rounded-[14px] bg-base-200/70 pl-3.5 pr-2 text-left transition-[background-color,transform] duration-[var(--duration-base)] ease-[var(--ease-sheet)] hover:-translate-y-px hover:bg-base-200"
        type="button"
        :aria-label="t('app.searchFilesOrCommand')"
        @click="ui.paletteOpen = true"
      >
        <Search16
          class="shrink-0 text-faint transition-colors group-hover:text-dim"
          aria-hidden="true"
        />
        <span class="truncate text-[12.5px] text-faint transition-colors group-hover:text-dim">
          {{ t('app.searchFilesOrCommand') }}
        </span>
        <span class="ml-auto flex shrink-0 items-center gap-1">
          <span class="kbd">⌘</span>
          <span class="kbd">K</span>
        </span>
      </button>
    </div>

    <div class="ml-auto flex shrink-0 items-center gap-1">
      <button
        class="btn btn-ghost btn-xs grid size-8 place-items-center px-0 md:hidden"
        type="button"
        :aria-label="t('app.searchFiles')"
        :title="t('app.searchFiles')"
        @click="ui.paletteOpen = true"
      >
        <Search16 aria-hidden="true" />
      </button>

      <button
        class="btn btn-ghost btn-xs grid size-8 place-items-center px-0"
        type="button"
        :aria-label="ui.isDark ? t('app.switchToLight') : t('app.switchToDark')"
        :title="ui.isDark ? t('app.switchToLight') : t('app.switchToDark')"
        @click="ui.toggleTheme()"
      >
        <Sun16 v-if="ui.isDark" aria-hidden="true" />
        <Moon16 v-else aria-hidden="true" />
      </button>

      <button
        class="btn btn-primary btn-sm ml-1.5 h-9"
        type="button"
        :disabled="!canUpload"
        :title="canUpload ? t('app.uploadFiles') : t('app.uploadDisabled')"
        @click="openPicker"
      >
        <Upload16 aria-hidden="true" />
        <span class="hidden sm:inline">{{ t('app.upload') }}</span>
        <span v-if="uploads.activeCount > 0" class="text-2xs tabular-nums opacity-80">
          {{ uploads.activeCount }}
        </span>
      </button>

      <details class="dropdown dropdown-end">
        <summary
          class="account-trigger ml-1.5 grid size-8 shrink-0 cursor-pointer place-items-center rounded-full transition-opacity duration-200 hover:opacity-80"
          :title="`${identityName} · ${identityHandle}`"
          :aria-label="t('app.signedInAs', { name: identityName })"
        >
          <AccountAvatar :identity="session.identity" />
        </summary>
        <div
          class="menu-plate dropdown-content z-50 mt-2 w-[236px] p-1.5"
          role="menu"
          :aria-label="t('app.account')"
        >
          <div class="mb-1 flex items-center gap-2.5 rounded-chip bg-base-300/40 px-2.5 py-2">
            <AccountAvatar :identity="session.identity" />
            <div class="min-w-0">
              <div class="truncate text-[12.5px] font-semibold text-base-content">
                {{ identityName }}
              </div>
              <div class="mt-0.5 truncate text-2xs text-faint">{{ identityHandle }}</div>
            </div>
          </div>

          <div class="px-2.5 pb-1 pt-2 text-2xs font-semibold text-faint">
            {{ t('app.language') }}
          </div>
          <button
            v-for="entry in locales"
            :key="entry.key"
            type="button"
            role="menuitemradio"
            class="menu-choice"
            :aria-checked="ui.locale === entry.key"
            @click="chooseLocale(entry.key, $event)"
          >
            <span class="flex-1">{{ t(entry.label) }}</span>
            <Checkmark16 v-if="ui.locale === entry.key" class="h-3.5 w-3.5 shrink-0 text-primary" />
          </button>
        </div>
      </details>

      <input
        ref="input"
        type="file"
        multiple
        class="sr-only"
        tabindex="-1"
        aria-hidden="true"
        @change="onPicked"
      />
    </div>
  </header>
</template>

<style scoped>
/* The avatar is a details summary, not a chip with a disclosure triangle. */
.account-trigger {
  list-style: none;
}

.account-trigger::-webkit-details-marker {
  display: none;
}

.account-trigger::marker {
  content: '';
}
</style>

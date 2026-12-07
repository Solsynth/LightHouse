<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { computed, onBeforeUnmount, onMounted, watch, watchEffect } from 'vue'
import { useRoute } from 'vue-router'

import AppSidebar from './AppSidebar.vue'
import CommandPalette from './CommandPalette.vue'
import DialogHost from './DialogHost.vue'
import FileContextMenu from './FileContextMenu.vue'
import NoticeToast from './NoticeToast.vue'
import TitleBar from './TitleBar.vue'
import UploadDock from './UploadDock.vue'
import { useUiStore } from '@/stores/ui'
import { useUploadStore } from '@/stores/upload'
import { useVaultStore } from '@/stores/vault'

const ui = useUiStore()
const vault = useVaultStore()
const uploads = useUploadStore()
const route = useRoute()
const { t } = useI18n()

/**
 * The document title follows the route and the language: a folder names
 * itself once its record arrives, and switching language rewrites the same
 * page's title rather than waiting for the next navigation.
 */
const pageName = computed(() => {
  if (route.name === 'folder' && vault.folder?.name) return vault.folder.name
  if (route.name === 'preview' && vault.previewFile?.name) return vault.previewFile.name
  const key = typeof route.meta.titleKey === 'string' ? route.meta.titleKey : 'app.titles.drive'
  return t(key)
})

watchEffect(() => {
  document.title = `${pageName.value} · ${t('app.product')}`
})

function typing(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  if (target.isContentEditable) return true
  return ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)
}

function onKeydown(event: KeyboardEvent) {
  const mod = event.metaKey || event.ctrlKey

  if (mod && event.key.toLowerCase() === 'k') {
    event.preventDefault()
    ui.paletteOpen = !ui.paletteOpen
    return
  }

  if (event.key === 'Escape') {
    if (ui.paletteOpen) {
      ui.paletteOpen = false
      return
    }
    if (ui.dialog) {
      ui.closeDialog()
      return
    }
    if (ui.sidebarOpen) ui.sidebarOpen = false
    return
  }

  if (typing(event.target) || ui.paletteOpen || ui.dialog) return

  const onDrive = route.meta.mode === 'drive'
  const inRecycle = route.meta.mode === 'recycle'

  if (event.key === '?' || (event.shiftKey && event.key === '/')) {
    event.preventDefault()
    ui.openDialog({ kind: 'shortcuts' })
    return
  }

  if ((event.key === 'n' || event.key === 'N') && onDrive) {
    event.preventDefault()
    ui.openDialog({ kind: 'new-folder' })
    return
  }

  if ((event.key === 'u' || event.key === 'U') && onDrive) {
    event.preventDefault()
    window.dispatchEvent(new Event('snfs:upload'))
    return
  }

  if (mod && event.key.toLowerCase() === 'a') {
    event.preventDefault()
    vault.selectAll()
    return
  }

  if (event.key === 'Delete' && vault.selectedItems.length > 0) {
    event.preventDefault()
    if (inRecycle) ui.openDialog({ kind: 'purge', files: [...vault.selectedItems] })
    else ui.openDialog({ kind: 'recycle', files: [...vault.selectedItems] })
  }
}

watch(
  () => route.fullPath,
  () => {
    ui.sidebarOpen = false
  },
)

onMounted(() => {
  void vault.loadVolume()
  window.addEventListener('keydown', onKeydown)
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  uploads.reset()
})
</script>

<template>
  <div class="flex h-dvh flex-col overflow-hidden bg-base-200">
    <a
      href="#main"
      class="sr-only focus:not-sr-only focus:absolute focus:left-3 focus:top-3 focus:z-[90] focus:rounded-control focus:bg-base-300 focus:px-3 focus:py-2 focus:text-xs"
    >
      {{ t('app.skipToContent') }}
    </a>

    <!-- The app bar and rail share one shell surface; only the working area
         is a separate panel. -->
    <TitleBar />

    <div class="flex min-h-0 flex-1 gap-2 p-2 pt-1 md:gap-2.5 md:p-2.5 md:pt-1.5">
      <AppSidebar />
      <main
        id="main"
        class="relative flex min-w-0 flex-1 flex-col overflow-hidden rounded-card bg-base-100"
      >
        <RouterView v-slot="{ Component }">
          <Transition
            mode="out-in"
            enter-active-class="transition duration-[220ms] ease-[cubic-bezier(0.33,1,0.68,1)]"
            enter-from-class="opacity-0 translate-y-[6px]"
            leave-active-class="transition duration-[120ms] ease-in"
            leave-to-class="opacity-0"
          >
            <component :is="Component" />
          </Transition>
        </RouterView>
      </main>
    </div>

    <NoticeToast />

    <CommandPalette />
    <FileContextMenu />
    <DialogHost />
    <UploadDock />
  </div>
</template>

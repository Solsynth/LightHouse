<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CopyLink16 } from '@carbon/icons-vue'

import FileGlyph from './FileGlyph.vue'
import type { CloudFile } from '@/lib/api/types'
import { contentUrl, thumbnailUrl } from '@/lib/api/drive'
import { displayName, formatBytes, formatCount, kindLabel } from '@/lib/format'
import { openFileMenu } from '@/lib/fileMenu'
import { fileKind, hasPreview } from '@/lib/fileKinds'
import { useFileOpener } from '@/lib/opening'
import { useVaultStore } from '@/stores/vault'

const vault = useVaultStore()
const opener = useFileOpener()
const { t } = useI18n()

const failed = ref<string[]>([])

function open(file: CloudFile) {
  if (vault.selectMode) {
    vault.toggle(file)
    return
  }
  opener.open(file)
}

function onKeydown(event: KeyboardEvent, file: CloudFile) {
  if (event.key === 'Enter') {
    event.preventDefault()
    open(file)
    return
  }
  if (event.key === ' ' && vault.selectMode) {
    event.preventDefault()
    vault.toggle(file)
    return
  }
  if (event.key === 'ArrowRight' || event.key === 'ArrowLeft') {
    event.preventDefault()
    const card = event.currentTarget as HTMLElement
    const sibling =
      event.key === 'ArrowRight' ? card.nextElementSibling : card.previousElementSibling
    if (sibling instanceof HTMLElement) sibling.focus()
  }
}

function showPreview(file: CloudFile): boolean {
  return hasPreview(file) && !failed.value.includes(file.id)
}

/** Pictures use their own bytes; other previews need the generated thumbnail. */
function previewSrc(file: CloudFile): string {
  return fileKind(file).group === 'image' ? contentUrl(file.id) : thumbnailUrl(file.id)
}

function markFailed(id: string) {
  if (!failed.value.includes(id)) failed.value = [...failed.value, id]
}

function isPublic(file: CloudFile): boolean {
  return file.permission_status?.visibility === 'public'
}

function subline(file: CloudFile): string {
  if (file.is_folder) {
    const count = file.children_count ?? 0
    return count === 1 ? t('drive.oneItem') : t('drive.manyItems', { n: formatCount(count) })
  }
  return `${kindLabel(file)} · ${formatBytes(file.object?.size)}`
}
</script>

<template>
  <div class="min-h-0 flex-1 overflow-auto scroll-region px-2 py-2 md:px-3 md:py-3">
    <div
      class="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 2xl:grid-cols-6 md:gap-3"
      role="list"
      :aria-label="t('drive.objects')"
    >
      <article
        v-for="(file, index) in vault.items"
        :key="file.id"
        tabindex="0"
        role="listitem"
        class="object-tile row-in group flex cursor-pointer flex-col"
        :class="vault.selection.includes(file.id) ? 'is-selected' : ''"
        :style="{ '--delay': `${Math.min(index, 14) * 22}ms` }"
        :aria-selected="vault.selection.includes(file.id)"
        @click="open(file)"
        @contextmenu="openFileMenu($event, file, vault.selectedItems)"
        @keydown="onKeydown($event, file)"
      >
        <div class="object-thumb aspect-[4/3]" :class="file.is_folder ? 'bg-base-300/55' : ''">
          <img
            v-if="showPreview(file)"
            :src="previewSrc(file)"
            :alt="''"
            loading="lazy"
            decoding="async"
            class="h-full w-full object-cover opacity-90 group-hover:opacity-100"
            @error="markFailed(file.id)"
          />
          <div v-else class="grid h-full place-items-center">
            <FileGlyph
              :file="file"
              size="xl"
              class="opacity-55 transition-opacity duration-300 group-hover:opacity-80"
            />
          </div>

          <input
            v-if="vault.selectMode"
            type="checkbox"
            class="object-select checkbox checkbox-xs"
            :checked="vault.selection.includes(file.id)"
            :aria-label="t('drive.selectObject', { name: displayName(file) })"
            @change="vault.toggle(file, ($event as MouseEvent).shiftKey)"
            @click.stop
          />

          <span
            v-if="isPublic(file)"
            class="object-badge"
            :title="t('drive.publishedByLink')"
            :aria-label="t('drive.publishedByLink')"
          >
            <CopyLink16 class="size-3" aria-hidden="true" />
          </span>
        </div>

        <div class="object-caption flex min-w-0 flex-col gap-0.5 px-2 pb-1 pt-2.5">
          <span
            class="truncate text-[12.5px] font-semibold text-base-content"
            :title="displayName(file)"
          >
            {{ displayName(file) }}
          </span>
          <span class="truncate text-[11px] text-faint">
            {{ subline(file) }}
          </span>
        </div>
      </article>
    </div>
  </div>
</template>

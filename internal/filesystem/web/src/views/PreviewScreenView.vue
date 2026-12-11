<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { Download16, FolderOpen16 } from '@carbon/icons-vue'

import BrandMark from '@/components/BrandMark.vue'
import DocumentPreview from '@/components/preview/DocumentPreview.vue'
import FileGlyph from '@/components/FileGlyph.vue'
import { contentUrl, driveApi, fetchTextPreview, openUrl } from '@/lib/api/drive'
import type { CloudFile } from '@/lib/api/types'
import { previewMode } from '@/lib/fileKinds'
import { displayName, formatBytes, kindLabel } from '@/lib/format'

const { t } = useI18n()
const route = useRoute()

const file = ref<CloudFile | null>(null)
const loading = ref(true)
const error = ref('')
const mediaFailed = ref(false)
const source = shallowRef('')
const sourceState = ref<'idle' | 'loading' | 'ready' | 'failed'>('idle')
const sourceError = ref('')

function first(value: unknown): string {
  if (Array.isArray(value)) return String(value[0] ?? '')
  return value === null || value === undefined ? '' : String(value)
}

const fileId = computed(
  () => first(route.params.id) || first(route.query.id) || first(route.query.file),
)
const mode = computed(() => (file.value ? previewMode(file.value) : 'none'))
const title = computed(() => (file.value ? displayName(file.value) : t('preview.title')))
const previewRoute = computed(() =>
  file.value ? { name: 'preview', params: { id: file.value.id } } : { name: 'drive' },
)

async function loadFile() {
  const id = fileId.value
  if (!id) {
    error.value = t('preview.noTabFile')
    loading.value = false
    return
  }
  loading.value = true
  error.value = ''
  mediaFailed.value = false
  source.value = ''
  sourceState.value = 'idle'
  try {
    file.value = await driveApi.file(id)
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : t('preview.readFailed')
    file.value = null
  } finally {
    loading.value = false
  }
}

async function loadSource() {
  if (mode.value !== 'text' || !file.value) return
  if (sourceState.value === 'loading') return
  sourceState.value = 'loading'
  sourceError.value = ''
  try {
    source.value = await fetchTextPreview(file.value.id)
    sourceState.value = 'ready'
  } catch (caught) {
    sourceState.value = 'failed'
    sourceError.value = caught instanceof Error ? caught.message : t('preview.readFailed')
  }
}

watch(
  fileId,
  () => {
    void loadFile()
  },
  { immediate: true },
)

watch(mode, (next) => {
  if (next === 'text') void loadSource()
})

watch(title, (value) => {
  document.title = `${value} · ${t('app.product')}`
})

onBeforeUnmount(() => {
  document.title = `${t('preview.title')} · ${t('app.product')}`
})
</script>

<template>
  <div class="relative flex h-dvh w-full flex-col overflow-hidden bg-base-100">
    <main class="preview-stage preview-screen-main flex min-h-0 flex-1 flex-col overflow-hidden">
      <div v-if="loading" class="grid flex-1 place-items-center">
        <div class="w-full max-w-[300px] px-5 text-center">
          <BrandMark :size="34" class="mx-auto animate-[spin_7s_linear_infinite] text-primary/80" />
          <div class="loading-scan mt-6 h-px w-full bg-base-300/60" />
          <p class="voice mt-3">{{ t('preview.reading') }}</p>
        </div>
      </div>

      <div v-else-if="error" class="grid flex-1 place-items-center px-6 text-center">
        <div class="max-w-[420px]">
          <FileGlyph v-if="file" :file="file" size="lg" class="mx-auto opacity-60" />
          <p class="voice mt-3">{{ error }}</p>
        </div>
      </div>

      <template v-else-if="file && mode === 'image'">
        <div class="grid min-h-0 flex-1 place-items-center overflow-auto p-3 sm:p-6">
          <img
            v-if="!mediaFailed"
            :src="contentUrl(file.id)"
            :alt="displayName(file)"
            class="max-h-full max-w-full rounded-[10px] object-contain"
            @error="mediaFailed = true"
          />
          <p v-else class="voice">{{ t('preview.imageFailed') }}</p>
        </div>
      </template>

      <template v-else-if="file && mode === 'video'">
        <div class="grid min-h-0 flex-1 place-items-center overflow-auto p-3 sm:p-6">
          <video :src="openUrl(file.id)" controls class="max-h-full max-w-full rounded-[10px]" />
        </div>
      </template>

      <template v-else-if="file && mode === 'audio'">
        <div class="grid flex-1 place-items-center px-6">
          <div class="w-full max-w-[420px] text-center">
            <span class="mx-auto grid size-20 place-items-center rounded-[26px] bg-base-300/30">
              <FileGlyph :file="file" size="lg" />
            </span>
            <p class="display-title mt-5 truncate text-[17px] text-base-content">
              {{ displayName(file) }}
            </p>
            <audio :src="openUrl(file.id)" controls class="mt-5 w-full" />
          </div>
        </div>
      </template>

      <template v-else-if="file && (mode === 'pdf' || mode === 'office')">
        <DocumentPreview :file="file" />
      </template>

      <template v-else-if="file && mode === 'text'">
        <div class="min-h-0 flex-1 overflow-auto scroll-region p-3 sm:p-5">
          <div class="min-h-full overflow-hidden rounded-[18px] bg-base-100/55">
            <p v-if="sourceState === 'loading'" class="voice px-4 py-4">
              {{ t('preview.reading') }}
            </p>
            <p v-else-if="sourceState !== 'ready'" class="voice px-4 py-4 text-center">
              {{ sourceError || t('preview.nothingToRead') }}
            </p>
            <pre
              v-else
              class="min-h-full px-4 py-3 font-mono text-2xs leading-[1.7] text-base-content"
            ><code>{{ source }}</code></pre>
          </div>
        </div>
      </template>

      <div v-else-if="file" class="grid flex-1 place-items-center px-6">
        <div class="max-w-[380px] text-center">
          <FileGlyph :file="file" size="lg" class="mx-auto opacity-60" />
          <h1 class="display-title mt-4 text-[17px] text-base-content">{{ kindLabel(file) }}</h1>
          <p class="voice mt-2">{{ t('preview.noReader') }}</p>
          <a
            class="btn btn-primary btn-sm mt-5"
            :href="openUrl(file.id, true)"
            :download="file.name"
          >
            <Download16 />
            {{ t('preview.download') }}
          </a>
        </div>
      </div>
    </main>

    <!-- The viewer's controls live on a bottom shelf: the file itself owns the
         window, and the chrome stays under the thumb. -->
    <footer
      v-if="file"
      class="pointer-events-none absolute inset-x-0 bottom-0 z-20 flex justify-center px-3 pb-[max(12px,env(safe-area-inset-bottom))]"
    >
      <div
        class="dock-in pointer-events-auto flex w-full max-w-[720px] items-center gap-2.5 rounded-[22px] bg-base-200/95 px-2.5 py-2 shadow-[0_30px_80px_-40px_rgb(0_0_0/0.95)] backdrop-blur-xl"
      >
        <span class="grid size-9 shrink-0 place-items-center rounded-[12px] bg-base-300/35">
          <FileGlyph :file="file" />
        </span>

        <div class="min-w-0 flex-1">
          <div class="truncate text-[12.5px] font-semibold text-base-content" :title="title">
            {{ title }}
          </div>
          <div class="mt-0.5 hidden truncate text-[10.5px] text-faint sm:block">
            {{ kindLabel(file) }} · {{ formatBytes(file.object?.size) }}
          </div>
        </div>

        <RouterLink
          class="btn btn-ghost btn-sm"
          :to="previewRoute"
          :aria-label="t('preview.openInDrive')"
        >
          <FolderOpen16 />
          <span class="hidden sm:inline">{{ t('preview.openInDrive') }}</span>
        </RouterLink>
        <a
          class="btn btn-primary btn-sm px-3.5"
          :href="openUrl(file.id, true)"
          :download="file.name"
          :aria-label="t('preview.download')"
        >
          <Download16 />
          <span class="hidden sm:inline">{{ t('preview.download') }}</span>
        </a>
      </div>
    </footer>
  </div>
</template>

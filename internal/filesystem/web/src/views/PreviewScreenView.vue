<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { Download16, FolderOpen16 } from '@carbon/icons-vue'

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
  <div class="flex h-dvh w-full flex-col overflow-hidden bg-base-200">
    <header
      v-if="file"
      class="flex h-11 shrink-0 items-center gap-2 px-3"
    >
      <FileGlyph :file="file" />
      <span class="min-w-0 truncate text-xs text-base-content" :title="title">{{ title }}</span>
      <span class="hidden text-2xs text-faint sm:inline">
        {{ kindLabel(file) }} · {{ formatBytes(file.object?.size) }}
      </span>

      <div class="ml-auto flex items-center gap-1">
        <RouterLink class="btn btn-ghost btn-xs" :to="previewRoute" :aria-label="t('preview.openInDrive')">
          <FolderOpen16 />
          <span class="hidden sm:inline">{{ t('preview.openInDrive') }}</span>
        </RouterLink>
        <a
          class="btn btn-primary btn-xs"
          :href="openUrl(file.id, true)"
          :download="file.name"
          :aria-label="t('preview.download')"
        >
          <Download16 />
          <span class="hidden sm:inline">{{ t('preview.download') }}</span>
        </a>
      </div>
    </header>

    <main class="flex min-h-0 flex-1 flex-col overflow-hidden">
      <div v-if="loading" class="grid flex-1 place-items-center">
        <p class="voice">{{ t('preview.reading') }}</p>
      </div>

      <div v-else-if="error" class="grid flex-1 place-items-center px-6 text-center">
        <div class="max-w-[420px]">
          <FileGlyph v-if="file" :file="file" size="lg" class="mx-auto opacity-60" />
          <p class="voice mt-3">{{ error }}</p>
        </div>
      </div>

      <template v-else-if="file && mode === 'image'">
        <div class="grid min-h-0 flex-1 place-items-center overflow-auto p-3">
          <img
            v-if="!mediaFailed"
            :src="contentUrl(file.id)"
            :alt="displayName(file)"
            class="max-h-full max-w-full object-contain"
            @error="mediaFailed = true"
          />
          <p v-else class="voice">{{ t('preview.imageFailed') }}</p>
        </div>
      </template>

      <template v-else-if="file && mode === 'video'">
        <div class="grid min-h-0 flex-1 place-items-center overflow-auto bg-base-300/40 p-3">
          <video :src="openUrl(file.id)" controls class="max-h-full max-w-full" />
        </div>
      </template>

      <template v-else-if="file && mode === 'audio'">
        <div class="grid flex-1 place-items-center px-6">
          <div class="w-full max-w-[420px] text-center">
            <FileGlyph :file="file" size="lg" class="mx-auto opacity-60" />
            <p class="mt-3 text-xs text-dim">{{ displayName(file) }}</p>
            <audio :src="openUrl(file.id)" controls class="mt-4 w-full" />
          </div>
        </div>
      </template>

      <template v-else-if="file && (mode === 'pdf' || mode === 'office')">
        <DocumentPreview :file="file" />
      </template>

      <template v-else-if="file && mode === 'text'">
        <div class="min-h-0 flex-1 overflow-auto scroll-region bg-base-300/25">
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
      </template>

      <div v-else-if="file" class="grid flex-1 place-items-center px-6">
        <div class="max-w-[380px] text-center">
          <FileGlyph :file="file" size="lg" class="mx-auto opacity-60" />
          <h1 class="title mt-3 text-sm text-base-content">{{ kindLabel(file) }}</h1>
          <p class="voice mt-2">{{ t('preview.noReader') }}</p>
          <a class="btn btn-primary btn-xs mt-5" :href="openUrl(file.id, true)" :download="file.name">
            <Download16 />
            {{ t('preview.download') }}
          </a>
        </div>
      </div>
    </main>
  </div>
</template>

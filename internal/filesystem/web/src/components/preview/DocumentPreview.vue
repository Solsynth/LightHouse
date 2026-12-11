<script setup lang="ts">
import { computed, defineAsyncComponent, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download16 } from '@carbon/icons-vue'

import type { CloudFile } from '@/lib/api/types'
import { fetchFileBytes, openUrl } from '@/lib/api/drive'
import { officeFamily, previewMode } from '@/lib/fileKinds'

// A PDF or an Office package pays for its renderer; every other preview must
// not download either library.
const OfficePreview = defineAsyncComponent(() => import('./OfficePreview.vue'))
const PdfPreview = defineAsyncComponent(() => import('./PdfPreview.vue'))

const props = defineProps<{ file: CloudFile }>()
const { t } = useI18n()

const bytes = shallowRef<ArrayBuffer | null>(null)
const loading = ref(true)
const error = ref('')
const mode = computed(() => previewMode(props.file))
const family = computed(() => officeFamily(props.file))

let controller: AbortController | null = null

function message(caught: unknown): string {
  return caught instanceof Error ? caught.message : t('preview.readFailed')
}

async function load() {
  controller?.abort()
  controller = new AbortController()
  bytes.value = null
  error.value = ''
  loading.value = true
  try {
    bytes.value = await fetchFileBytes(props.file.id, controller.signal)
  } catch (caught) {
    if (caught instanceof DOMException && caught.name === 'AbortError') return
    error.value = message(caught)
  } finally {
    loading.value = false
  }
}

watch(
  () => props.file.id,
  () => {
    void load()
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  controller?.abort()
})
</script>

<template>
  <div class="relative flex min-h-0 flex-1 flex-col">
    <div v-if="loading" class="grid flex-1 place-items-center">
      <p class="voice">{{ t('preview.reading') }}</p>
    </div>

    <div v-else-if="error" class="grid flex-1 place-items-center px-6 text-center">
      <div class="max-w-[380px]">
        <p class="voice">{{ error }}</p>
        <a class="btn btn-primary btn-xs mt-5" :href="openUrl(file.id, true)">
          <Download16 />
          {{ t('preview.download') }}
        </a>
      </div>
    </div>

    <template v-else-if="bytes">
      <PdfPreview v-if="mode === 'pdf'" :data="bytes" />
      <OfficePreview
        v-else-if="mode === 'office' && family"
        :data="bytes"
        :family="family"
        :file-id="file.id"
      />
    </template>
  </div>
</template>

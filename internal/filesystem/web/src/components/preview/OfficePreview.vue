<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download16 } from '@carbon/icons-vue'

import { openUrl } from '@/lib/api/drive'
import type { OfficeFamily } from '@/lib/fileKinds'

const props = defineProps<{
  data: ArrayBuffer
  family: OfficeFamily
  fileId: string
}>()

const { t } = useI18n()
const host = ref<HTMLElement | null>(null)
const loading = ref(true)
const error = ref('')

interface MountedViewer {
  destroy(): void
}

let viewer: MountedViewer | null = null
let disposed = false

function message(caught: unknown): string {
  return caught instanceof Error ? caught.message : t('preview.officeFailed')
}

async function mount() {
  await nextTick()
  const element = host.value
  if (!element) return
  try {
    if (props.family === 'docx') {
      const { DocxScrollViewer } = await import('@silurus/ooxml/docx')
      const instance = new DocxScrollViewer(element, {
        background: 'transparent',
        gap: 16,
        paddingTop: 16,
        paddingBottom: 16,
      })
      viewer = instance
      await instance.load(props.data)
    } else if (props.family === 'pptx') {
      const { PptxScrollViewer } = await import('@silurus/ooxml/pptx')
      const instance = new PptxScrollViewer(element, {
        background: 'transparent',
        gap: 16,
        paddingTop: 16,
        paddingBottom: 16,
      })
      viewer = instance
      await instance.load(props.data)
    } else {
      const { XlsxViewer } = await import('@silurus/ooxml/xlsx')
      const instance = new XlsxViewer(element)
      viewer = instance
      await instance.load(props.data)
    }
  } catch (caught) {
    if (!disposed) error.value = message(caught)
  } finally {
    if (!disposed) loading.value = false
  }
}

onMounted(() => {
  void mount()
})

onBeforeUnmount(() => {
  disposed = true
  try {
    viewer?.destroy()
  } catch {
    // A viewer that failed before it finished loading has nothing to release.
  }
  viewer = null
})
</script>

<template>
  <div class="relative flex min-h-0 flex-1 flex-col">
    <div
      ref="host"
      class="min-h-0 flex-1 overflow-hidden bg-base-300/25"
      :class="{ invisible: loading || error }"
    />

    <div v-if="loading" class="absolute inset-0 grid place-items-center">
      <p class="voice">{{ t('preview.reading') }}</p>
    </div>

    <div v-else-if="error" class="absolute inset-0 grid place-items-center px-6 text-center">
      <div class="max-w-[380px]">
        <p class="voice">{{ error }}</p>
        <a class="btn btn-primary btn-xs mt-5" :href="openUrl(fileId, true)">
          <Download16 />
          {{ t('preview.download') }}
        </a>
      </div>
    </div>
  </div>
</template>

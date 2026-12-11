<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowLeft16, ArrowRight16 } from '@carbon/icons-vue'
import { getDocument, GlobalWorkerOptions } from 'pdfjs-dist'
import type { PDFDocumentProxy } from 'pdfjs-dist'
import pdfWorkerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url'

GlobalWorkerOptions.workerSrc = pdfWorkerUrl

const props = defineProps<{ data: ArrayBuffer }>()
const { t } = useI18n()

const host = ref<HTMLElement | null>(null)
const canvas = ref<HTMLCanvasElement | null>(null)
const pdf = shallowRef<PDFDocumentProxy | null>(null)
const pageNumber = ref(1)
const zoom = ref(1)
const loading = ref(true)
const rendering = ref(false)
const error = ref('')

let loadingTask: ReturnType<typeof getDocument> | null = null
let renderTask: { cancel(): void; promise: Promise<void> } | null = null
let resizeObserver: ResizeObserver | null = null
let renderGeneration = 0
let resizeTimer: number | undefined

const pageCount = computed(() => pdf.value?.numPages ?? 0)
const canGoBack = computed(() => pageNumber.value > 1)
const canGoForward = computed(() => pageNumber.value < pageCount.value)
const canZoomOut = computed(() => zoom.value > 0.5)
const canZoomIn = computed(() => zoom.value < 3)

function message(caught: unknown): string {
  return caught instanceof Error ? caught.message : t('preview.readFailed')
}

async function open() {
  loading.value = true
  error.value = ''
  try {
    loadingTask = getDocument({ data: props.data })
    pdf.value = await loadingTask.promise
    pageNumber.value = 1
    await nextTick()
    await renderPage()
  } catch (caught) {
    error.value = message(caught)
  } finally {
    loading.value = false
  }
}

async function renderPage() {
  const document = pdf.value
  const element = canvas.value
  if (!document || !element) return
  const generation = ++renderGeneration
  renderTask?.cancel()
  rendering.value = true
  try {
    const page = await document.getPage(pageNumber.value)
    if (generation !== renderGeneration) return

    const available = Math.max(240, (host.value?.clientWidth ?? 640) - 32)
    const natural = page.getViewport({ scale: 1 })
    const viewport = page.getViewport({ scale: (available / natural.width) * zoom.value })
    const dpr = Math.min(window.devicePixelRatio || 1, 2)

    element.width = Math.floor(viewport.width * dpr)
    element.height = Math.floor(viewport.height * dpr)
    element.style.width = `${Math.floor(viewport.width)}px`
    element.style.height = `${Math.floor(viewport.height)}px`

    renderTask = page.render({
      canvas: element,
      viewport,
      transform: dpr === 1 ? undefined : [dpr, 0, 0, dpr, 0, 0],
    })
    await renderTask.promise
  } catch (caught) {
    if (caught instanceof Error && caught.name === 'RenderingCancelledException') return
    if (generation === renderGeneration) error.value = message(caught)
  } finally {
    if (generation === renderGeneration) rendering.value = false
  }
}

async function goToPage(next: number) {
  if (next < 1 || next > pageCount.value || next === pageNumber.value) return
  pageNumber.value = next
  await renderPage()
}

async function stepPage(delta: number) {
  await goToPage(pageNumber.value + delta)
}

async function setZoom(next: number) {
  zoom.value = Math.min(3, Math.max(0.5, next))
  await renderPage()
}

onMounted(() => {
  void open()
  if (typeof ResizeObserver !== 'undefined' && host.value) {
    resizeObserver = new ResizeObserver(() => {
      window.clearTimeout(resizeTimer)
      resizeTimer = window.setTimeout(() => void renderPage(), 120)
    })
    resizeObserver.observe(host.value)
  }
})

onBeforeUnmount(() => {
  renderGeneration += 1
  window.clearTimeout(resizeTimer)
  resizeObserver?.disconnect()
  renderTask?.cancel()
  void loadingTask?.destroy()
})
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div class="flex shrink-0 flex-wrap items-center gap-1.5 px-3 py-1.5">
      <button
        class="btn btn-ghost btn-xs"
        type="button"
        :disabled="!canGoBack"
        :aria-label="t('preview.previousPage')"
        @click="stepPage(-1)"
      >
        <ArrowLeft16 />
      </button>
      <span class="min-w-[64px] text-center text-2xs tabular-nums text-dim">
        {{ pageNumber }} / {{ pageCount || '—' }}
      </span>
      <button
        class="btn btn-ghost btn-xs"
        type="button"
        :disabled="!canGoForward"
        :aria-label="t('preview.nextPage')"
        @click="stepPage(1)"
      >
        <ArrowRight16 />
      </button>

      <div class="ml-auto flex items-center gap-1">
        <button
          class="btn btn-ghost btn-xs"
          type="button"
          :disabled="!canZoomOut"
          :aria-label="t('preview.zoomOut')"
          @click="setZoom(zoom / 1.2)"
        >
          −
        </button>
        <span class="min-w-[42px] text-center text-2xs tabular-nums text-dim">
          {{ Math.round(zoom * 100) }}%
        </span>
        <button
          class="btn btn-ghost btn-xs"
          type="button"
          :disabled="!canZoomIn"
          :aria-label="t('preview.zoomIn')"
          @click="setZoom(zoom * 1.2)"
        >
          +
        </button>
      </div>
    </div>

    <div
      ref="host"
      class="relative min-h-0 flex-1 overflow-auto scroll-region bg-base-300/25 p-4"
    >
      <div v-if="loading" class="absolute inset-0 grid place-items-center">
        <p class="voice">{{ t('preview.reading') }}</p>
      </div>
      <div v-else-if="error" class="grid h-full place-items-center px-6 text-center">
        <p class="voice max-w-[360px]">{{ error }}</p>
      </div>
      <canvas
        v-show="!loading && !error"
        ref="canvas"
        class="mx-auto block bg-white shadow-sm"
        :aria-label="t('preview.pdfPages', { page: pageNumber, pages: pageCount })"
      />
      <span v-if="rendering && !loading" class="sr-only" role="status">
        {{ t('preview.reading') }}
      </span>
    </div>
  </div>
</template>

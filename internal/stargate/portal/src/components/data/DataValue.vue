<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import { bytes, relative, shortId, utcStamp } from '@/lib/format'
import { humanizeKey } from './humanize'

const props = defineProps<{
  value: unknown
  /** API field name, used to choose number/date/id formatting. */
  field?: string
}>()

const { t } = useI18n()

const ISO_DATE = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/
const ABSOLUTE_URL = /^https?:\/\//i
const ID_LIKE = /(^|_)(id|key|hash|token)$|(^|_)id$/i

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isPrimitive(value: unknown): boolean {
  return (
    value === null ||
    value === undefined ||
    typeof value === 'string' ||
    typeof value === 'number' ||
    typeof value === 'boolean'
  )
}

function primitiveText(value: unknown): string {
  if (value === null || value === undefined || value === '') return '—'
  if (typeof value === 'boolean') return value ? t('common.yes') : t('common.no')
  if (typeof value === 'number') return new Intl.NumberFormat().format(value)
  const text = String(value)
  return text.length > 24 ? `${text.slice(0, 24)}…` : text
}

const field = computed(() => props.field ?? '')
const text = computed(() => (typeof props.value === 'string' ? props.value : ''))
const date = computed(() => ISO_DATE.test(text.value))
const url = computed(() => ABSOLUTE_URL.test(text.value))
const mono = computed(() => ID_LIKE.test(field.value))
const numberText = computed(() => {
  if (typeof props.value !== 'number') return ''
  const key = field.value.toLowerCase()
  if (key.includes('rate')) {
    const percent = props.value * 100
    return `${percent.toFixed(percent % 1 ? 1 : 0)}%`
  }
  if (key.includes('bytes') || key.includes('size')) return bytes(props.value)
  return new Intl.NumberFormat().format(props.value)
})

const array = computed(() => (Array.isArray(props.value) ? props.value : []))
const primitiveList = computed(() => array.value.length > 0 && array.value.every(isPrimitive))
const shownArray = computed(() =>
  array.value.slice(0, 6).map((item) => (item === null || item === undefined ? '—' : String(item))),
)
const moreArray = computed(() => Math.max(0, array.value.length - shownArray.value.length))

const object = computed(() => (isRecord(props.value) ? props.value : {}))
const objectKeys = computed(() => Object.keys(object.value).length)
const objectChips = computed(() =>
  Object.entries(object.value)
    .filter(([, value]) => isPrimitive(value))
    .slice(0, 3)
    .map(([key, value]) => `${humanizeKey(key)}: ${primitiveText(value)}`),
)

const idText = computed(() => (mono.value && text.value ? shortId(text.value) : text.value))

const statusTone = computed(() => {
  const key = field.value.toLowerCase()
  if (typeof props.value !== 'string' || !/(status|health|state|result)$/.test(key)) return ''
  const value = props.value.toLowerCase()
  if (['pass', 'healthy', 'online', 'active', 'ok', 'enabled'].includes(value)) {
    return 'bg-success/15 text-success'
  }
  if (['warn', 'degraded', 'pending', 'held', 'skipped'].includes(value)) {
    return 'bg-warning/15 text-warning'
  }
  if (['fail', 'unhealthy', 'offline', 'error', 'failed', 'invalid'].includes(value)) {
    return 'bg-error/15 text-error'
  }
  return ''
})
</script>

<template>
  <span v-if="value === null || value === undefined || value === ''" class="text-faint">—</span>

  <span
    v-else-if="typeof value === 'boolean'"
    class="chip"
    :class="value ? 'bg-success/15 text-success' : ''"
  >
    {{ value ? t('common.yes') : t('common.no') }}
  </span>

  <span v-else-if="typeof value === 'number'" class="numeric" :title="String(value)">
    {{ numberText }}
  </span>

  <template v-else-if="typeof value === 'string'">
    <span v-if="statusTone" class="chip" :class="statusTone">{{ value }}</span>
    <a
      v-else-if="url"
      :href="value"
      target="_blank"
      rel="noreferrer"
      class="link-quiet break-all font-mono text-2xs"
      :title="value"
    >
      {{ value }}
    </a>
    <time v-else-if="date" :datetime="value" :title="utcStamp(value)" class="text-dim">
      {{ relative(value) }}
    </time>
    <span
      v-else
      :class="mono ? 'break-all font-mono text-2xs text-dim' : 'break-words text-base-content'"
      :title="value"
    >
      {{ idText }}
    </span>
  </template>

  <span v-else-if="Array.isArray(value)" class="inline-flex flex-wrap gap-1">
    <template v-if="primitiveList">
      <span v-for="item in shownArray" :key="item" class="chip">{{ item }}</span>
      <span v-if="moreArray" class="chip text-faint">+{{ moreArray }}</span>
    </template>
    <span v-else class="chip">{{ t('network.items', { n: value.length }) }}</span>
  </span>

  <span v-else-if="isRecord(value)" class="inline-flex flex-wrap gap-1">
    <span v-for="chip in objectChips" :key="chip" class="chip">{{ chip }}</span>
    <span v-if="!objectChips.length" class="chip">
      {{ t('network.fields', { n: objectKeys }) }}
    </span>
  </span>
</template>

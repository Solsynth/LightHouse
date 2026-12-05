<script setup lang="ts">
import { computed } from 'vue'

/**
 * A one-line shape for a KPI tile. It carries no axes: the exact figure sits
 * beside it, so this only shows direction and volatility. The stroke inherits
 * `currentColor` and the geometry is normalized, so the same numbers work at
 * any tile width without re-measuring.
 */
const props = withDefaults(
  defineProps<{
    values: number[]
    height?: number
    tone?: 'primary' | 'info' | 'success' | 'warning'
  }>(),
  { height: 30, tone: 'primary' },
)

const width = 120

const toneClass = computed(
  () =>
    ({
      primary: 'text-primary',
      info: 'text-info',
      success: 'text-success',
      warning: 'text-warning',
    })[props.tone],
)

const points = computed(() => {
  const values = props.values
  if (values.length === 0) return ''
  const max = Math.max(...values, 1)
  const span = Math.max(max, 1)
  const step = values.length > 1 ? width / (values.length - 1) : width
  return values
    .map((value, index) => {
      const x = index * step
      const y = props.height - 2 - (value / span) * (props.height - 4)
      return `${x.toFixed(2)},${y.toFixed(2)}`
    })
    .join(' ')
})

const last = computed(() => {
  const values = props.values
  if (values.length === 0) return null
  const max = Math.max(...values, 1)
  const span = Math.max(max, 1)
  const step = values.length > 1 ? width / (values.length - 1) : width
  const index = values.length - 1
  return {
    x: index * step,
    y: props.height - 2 - ((values[index] ?? 0) / span) * (props.height - 4),
  }
})
</script>

<template>
  <svg
    :viewBox="`0 0 ${width} ${height}`"
    preserveAspectRatio="none"
    :class="['h-8 w-full overflow-visible', toneClass]"
    aria-hidden="true"
  >
    <polyline
      :points="points"
      fill="none"
      stroke="currentColor"
      stroke-width="1.5"
      stroke-linecap="round"
      stroke-linejoin="round"
      vector-effect="non-scaling-stroke"
    />
    <circle v-if="last" :cx="last.x" :cy="last.y" r="2" fill="currentColor" />
  </svg>
</template>

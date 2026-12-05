<script setup lang="ts">
import { computed } from 'vue'

import StatSparkline from './StatSparkline.vue'

/**
 * One instrument reading: a caption, a figure, a note, and an optional shape
 * of the recent trend. `trend` is a signed percentage; `null` means the
 * comparison is not meaningful (no previous window), and the tile says
 * nothing rather than printing a fake zero.
 */
const props = withDefaults(
  defineProps<{
    label: string
    value: string
    note?: string
    trend?: number | null
    trendLabel?: string
    spark?: number[]
    tone?: 'primary' | 'info' | 'success' | 'warning'
  }>(),
  { note: '', trend: null, trendLabel: '', tone: 'primary' },
)

const formattedTrend = computed(() => {
  if (props.trend === null || !Number.isFinite(props.trend)) return ''
  const rounded = Math.round(props.trend * 10) / 10
  return `${rounded > 0 ? '+' : rounded < 0 ? '\u2212' : ''}${Math.abs(rounded)}%`
})

const trendTone = computed(() => {
  if (props.trend === null) return ''
  if (props.trend > 0) return 'text-success'
  if (props.trend < 0) return 'text-warning'
  return 'text-faint'
})
</script>

<template>
  <article class="flex min-w-0 flex-col rounded-card bg-base-200/50 px-5 py-4">
    <div class="flex items-start justify-between gap-3">
      <p class="text-2xs uppercase tracking-[0.14em] text-faint">{{ label }}</p>
      <span
        v-if="formattedTrend"
        class="shrink-0 text-2xs tabular-nums"
        :class="trendTone"
        :title="trendLabel || undefined"
      >
        {{ formattedTrend }}
      </span>
    </div>
    <p class="mt-2 text-[1.7rem] font-semibold leading-none numeric text-base-content">
      {{ value }}
    </p>
    <p v-if="note" class="mt-2 text-2xs leading-relaxed text-faint">{{ note }}</p>
    <div v-if="spark && spark.length" class="mt-auto pt-4">
      <StatSparkline :values="spark" :tone="tone" />
    </div>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import { currentLocale } from '@/lib/i18n'

/**
 * A small-multiple bar strip sharing one time axis. Each row is normalized to
 * its own peak, so a quiet metric still shows its shape; the total beside the
 * label carries the absolute scale. A day's exact value is in the bar title,
 * and the same data is available as a table for screen readers and anyone who
 * prefers numbers.
 */
type Tone = 'primary' | 'info' | 'success' | 'warning'

const props = withDefaults(
  defineProps<{
    labels: string[]
    groups: { key: string; label: string; values: number[]; tone?: Tone }[]
    formatValue?: (value: number) => string
    dayLabel?: string
  }>(),
  { formatValue: (value: number) => String(value), dayLabel: '' },
)

const { t } = useI18n()

const barClass: Record<Tone, string> = {
  primary: 'bg-primary',
  info: 'bg-info',
  success: 'bg-success',
  warning: 'bg-warning',
}

const dotClass: Record<Tone, string> = {
  primary: 'bg-primary',
  info: 'bg-info',
  success: 'bg-success',
  warning: 'bg-warning',
}

const rows = computed(() =>
  props.groups.map((group) => {
    const max = Math.max(1, ...group.values)
    return {
      ...group,
      tone: group.tone ?? 'primary',
      total: group.values.reduce((sum, value) => sum + value, 0),
      bars: group.values.map((value) => ({
        value,
        height: `${Math.max(2, (value / max) * 100)}%`,
      })),
    }
  }),
)

function dateLabel(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat(currentLocale(), {
    month: 'short',
    day: 'numeric',
    timeZone: 'UTC',
  }).format(date)
}

const axis = computed(() => {
  const labels = props.labels
  if (labels.length === 0) return []
  const indexes = [...new Set([0, Math.floor((labels.length - 1) / 2), labels.length - 1])]
  return indexes.map((index) => ({ key: index, label: dateLabel(labels[index] ?? '') }))
})

function cellTitle(index: number, value: number): string {
  return `${dateLabel(props.labels[index] ?? '')}: ${props.formatValue(value)}`
}
</script>

<template>
  <figure class="min-w-0">
    <div class="space-y-4">
      <div v-for="row in rows" :key="row.key" class="min-w-0">
        <div class="flex items-baseline justify-between gap-3">
          <div class="flex min-w-0 items-center gap-2">
            <span class="size-1.5 shrink-0 rounded-full" :class="dotClass[row.tone]" />
            <span class="truncate text-xs text-dim">{{ row.label }}</span>
          </div>
          <span class="shrink-0 text-xs tabular-nums text-base-content">
            {{ formatValue(row.total) }}
          </span>
        </div>

        <div
          class="mt-1.5 flex h-14 items-end gap-[3px] rounded-chip bg-base-100/40 p-1.5"
          role="img"
          :aria-label="`${row.label}: ${formatValue(row.total)}`"
        >
          <div
            v-for="(bar, index) in row.bars"
            :key="index"
            class="group relative flex h-full min-w-0 flex-1 items-end"
            :title="cellTitle(index, bar.value)"
          >
            <div
              class="w-full rounded-[2px] transition-colors"
              :class="[barClass[row.tone], 'opacity-55 group-hover:opacity-100']"
              :style="{ height: bar.height }"
            />
          </div>
        </div>
      </div>
    </div>

    <div class="mt-2 flex justify-between px-1 text-2xs text-faint">
      <span v-for="mark in axis" :key="mark.key">{{ mark.label }}</span>
    </div>

    <details class="mt-3 border-t border-line-soft pt-2.5">
      <summary class="cursor-pointer text-2xs text-faint transition-colors hover:text-dim">
        {{ t('charts.viewTable') }}
      </summary>
      <div class="mt-2 overflow-x-auto">
        <table class="ledger min-w-full">
          <thead>
            <tr>
              <th scope="col">{{ dayLabel || t('charts.day') }}</th>
              <th v-for="group in groups" :key="group.key" scope="col">{{ group.label }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(label, index) in labels" :key="label">
              <td class="text-2xs text-dim">{{ dateLabel(label) }}</td>
              <td v-for="group in groups" :key="group.key" class="text-2xs tabular-nums text-dim">
                {{ formatValue(group.values[index] ?? 0) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </details>
  </figure>
</template>

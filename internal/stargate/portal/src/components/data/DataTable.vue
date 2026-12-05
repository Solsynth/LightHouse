<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import DataValue from './DataValue.vue'
import { humanizeKey } from './humanize'

const props = withDefaults(
  defineProps<{
    rows: unknown[]
    limit?: number
  }>(),
  { limit: 50 },
)

const { t } = useI18n()

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

const records = computed(() => props.rows.filter(isRecord))
const visible = computed(() => records.value.slice(0, props.limit))
const columns = computed(() => {
  const keys = new Set<string>()
  for (const row of records.value) {
    for (const key of Object.keys(row)) keys.add(key)
  }
  return [...keys].filter((key) =>
    records.value.some((row) => row[key] !== undefined && row[key] !== null && row[key] !== ''),
  )
})
</script>

<template>
  <div v-if="visible.length" class="overflow-x-auto">
    <table class="ledger min-w-full">
      <thead>
        <tr>
          <th v-for="column in columns" :key="column" scope="col">
            {{ humanizeKey(column) }}
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(row, index) in visible" :key="index">
          <td v-for="column in columns" :key="column">
            <DataValue :value="row[column]" :field="column" />
          </td>
        </tr>
      </tbody>
    </table>
    <p v-if="records.length > visible.length" class="mt-3 text-2xs text-faint">
      {{ t('network.showingRows', { shown: visible.length, total: records.length }) }}
    </p>
  </div>
  <p v-else class="text-xs text-faint">{{ t('common.none') }}</p>
</template>

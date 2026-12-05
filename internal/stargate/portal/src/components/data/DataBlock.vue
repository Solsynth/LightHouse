<script setup lang="ts">
import { computed } from 'vue'

import DataTable from './DataTable.vue'
import DataValue from './DataValue.vue'
import { humanizeKey } from './humanize'

const props = withDefaults(
  defineProps<{
    data: unknown
    /** Guards against pathological nesting; API documents are shallow. */
    depth?: number
    limit?: number
  }>(),
  { depth: 0, limit: 50 },
)

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isTable(value: unknown): value is Record<string, unknown>[] {
  return Array.isArray(value) && value.length > 0 && value.every(isRecord)
}

function isSection(value: unknown): boolean {
  return isRecord(value) || isTable(value)
}

const record = computed(() => (isRecord(props.data) ? props.data : null))
const entries = computed(() => (record.value ? Object.entries(record.value) : []))
const metrics = computed(() =>
  entries.value.filter(([, value]) => typeof value === 'number' && Number.isFinite(value)),
)
const fields = computed(() => entries.value.filter(([, value]) => !isSection(value)))
const sections = computed(() => entries.value.filter(([, value]) => isSection(value)))
const empty = computed(
  () => metrics.value.length + fields.value.length + sections.value.length === 0,
)
</script>

<template>
  <div v-if="record" class="space-y-5">
    <div v-if="metrics.length" class="grid grid-cols-2 gap-2 sm:grid-cols-3">
      <div v-for="[key, value] in metrics" :key="key" class="rounded-chip bg-raised px-3.5 py-3">
        <p class="text-2xs uppercase tracking-[0.1em] text-faint">{{ humanizeKey(key) }}</p>
        <p class="mt-1 text-lg font-bold text-base-content">
          <DataValue :value="value" :field="key" />
        </p>
      </div>
    </div>

    <dl
      v-if="fields.length"
      class="grid gap-x-4 gap-y-2.5 sm:grid-cols-[minmax(7rem,11rem)_minmax(0,1fr)]"
    >
      <template v-for="[key, value] in fields" :key="key">
        <dt class="text-2xs uppercase tracking-[0.12em] text-faint">
          {{ humanizeKey(key) }}
        </dt>
        <dd class="min-w-0 text-xs">
          <DataValue :value="value" :field="key" />
        </dd>
      </template>
    </dl>

    <section v-for="[key, value] in sections" :key="key">
      <h3 class="mb-2 text-2xs uppercase tracking-[0.14em] text-faint">
        {{ humanizeKey(key) }}
      </h3>
      <DataTable v-if="isTable(value)" :rows="value" :limit="limit" />
      <DataBlock
        v-else-if="isRecord(value) && depth < 2"
        :data="value"
        :depth="depth + 1"
        :limit="limit"
      />
      <DataValue v-else :value="value" :field="key" />
    </section>

    <p v-if="empty" class="text-xs text-faint">—</p>
  </div>

  <div v-else>
    <DataTable v-if="isTable(data)" :rows="data" :limit="limit" />
    <DataValue v-else :value="data" />
  </div>
</template>

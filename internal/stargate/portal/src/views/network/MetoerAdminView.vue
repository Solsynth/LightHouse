<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { metoerAdminApi } from '@/lib/api/services'
import { StargateError } from '@/lib/api/client'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'

const { t } = useI18n()

const loading = ref(true)
const error = ref('')
const stats = ref<unknown>(null)
const emailObs = ref<unknown>(null)
const plans = ref<unknown[]>([])

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [st, obs, pl] = await Promise.all([
      metoerAdminApi.stats().catch(() => null),
      metoerAdminApi.emailDeliveryOverview().catch(() => null),
      metoerAdminApi.emailPlans({ take: 25 }).catch(() => []),
    ])
    stats.value = st
    emailObs.value = obs
    plans.value = Array.isArray(pl) ? pl : []
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('network.metoer.title')" :description="t('network.metoer.description')">
      <template #actions>
        <button type="button" class="btn btn-outline btn-sm" @click="load">
          {{ t('common.refresh') }}
        </button>
      </template>
    </PageHeader>
    <AdminNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div v-else class="grid gap-6 lg:grid-cols-2">
      <ConsolePanel :title="t('network.metoer.statsTitle')">
        <pre v-if="stats" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(stats, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.metoer.observabilityTitle')">
        <pre v-if="emailObs" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(emailObs, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.metoer.plansTitle')" class="lg:col-span-2">
        <pre v-if="plans.length" class="max-h-80 overflow-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(plans, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.metoer.noPlans') }}</p>
      </ConsolePanel>
    </div>
  </div>
</template>

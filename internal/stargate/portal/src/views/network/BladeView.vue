<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { bladeApi } from '@/lib/api/services'
import { StargateError } from '@/lib/api/client'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const error = ref('')
const health = ref<unknown>(null)
const wsSummary = ref<unknown>(null)
const relays = ref<unknown>(null)
const routes = ref<unknown>(null)
const siteConfig = ref<unknown>(null)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [h, ws, rel, rt, cfg] = await Promise.all([
      bladeApi.health().catch(() => null),
      bladeApi.wsSummary().catch(() => null),
      bladeApi.relays().catch(() => null),
      bladeApi.routes().catch(() => null),
      bladeApi.siteConfig().catch(() => null),
    ])
    health.value = h
    wsSummary.value = ws
    relays.value = rel
    routes.value = rt
    siteConfig.value = cfg
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function refresh() {
  await load()
  notice.ok(t('common.refresh'))
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('network.blade.title')" :description="t('network.blade.description')">
      <template #actions>
        <button type="button" class="btn btn-outline btn-sm" @click="refresh">
          {{ t('common.refresh') }}
        </button>
      </template>
    </PageHeader>
    <AdminNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div v-else class="grid gap-6 lg:grid-cols-2">
      <ConsolePanel :title="t('network.blade.healthTitle')">
        <pre v-if="health" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(health, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.blade.wsTitle')">
        <pre v-if="wsSummary" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(wsSummary, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.blade.relaysTitle')">
        <pre v-if="relays" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(relays, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.blade.routesTitle')">
        <pre v-if="routes" class="max-h-72 overflow-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(routes, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel v-if="siteConfig" :title="t('network.blade.siteConfigTitle')" class="lg:col-span-2">
        <pre class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(siteConfig, null, 2) }}</pre>
      </ConsolePanel>
    </div>
  </div>
</template>

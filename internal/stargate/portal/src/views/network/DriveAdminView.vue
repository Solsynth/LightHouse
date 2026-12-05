<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { snfsAdminApi } from '@/lib/api/services'
import { StargateError } from '@/lib/api/client'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')

const status = ref<unknown>(null)
const health = ref<unknown>(null)
const stats = ref<unknown>(null)
const failures = ref<unknown>(null)
const config = ref<unknown>(null)
const candidates = ref<unknown>(null)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [st, hl, sa, fl, cfg, cand] = await Promise.all([
      snfsAdminApi.storageStatus().catch(() => null),
      snfsAdminApi.storageHealth().catch(() => null),
      snfsAdminApi.storageStats().catch(() => null),
      snfsAdminApi.storageFailures().catch(() => null),
      snfsAdminApi.storageConfig().catch(() => null),
      snfsAdminApi.reanalysisCandidates().catch(() => null),
    ])
    status.value = st
    health.value = hl
    stats.value = sa
    failures.value = fl
    config.value = cfg
    candidates.value = cand
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function triggerGc() {
  busy.value = true
  try {
    await snfsAdminApi.triggerUploadGc()
    notice.ok(t('network.drive.noticeGcTriggered'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function runReanalysis() {
  busy.value = true
  try {
    await snfsAdminApi.runReanalysis()
    notice.ok(t('network.drive.noticeReanalysisStarted'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('network.drive.title')" :description="t('network.drive.description')">
      <template #actions>
        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-outline btn-sm" :disabled="busy" @click="triggerGc">
            {{ t('network.drive.runGc') }}
          </button>
          <button
            type="button"
            class="btn btn-primary btn-sm"
            :disabled="busy"
            @click="runReanalysis"
          >
            {{ t('network.drive.runReanalysis') }}
          </button>
        </div>
      </template>
    </PageHeader>
    <AdminNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div v-else class="grid gap-6 lg:grid-cols-2">
      <ConsolePanel :title="t('network.drive.healthTitle')">
        <pre v-if="health" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(health, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.drive.statsTitle')">
        <pre v-if="stats" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(stats, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.drive.statusTitle')">
        <pre v-if="status" class="max-h-72 overflow-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(status, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.drive.failuresTitle')">
        <pre v-if="failures" class="max-h-72 overflow-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(failures, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.drive.configTitle')">
        <pre v-if="config" class="max-h-72 overflow-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(config, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.drive.reanalysisTitle')">
        <pre v-if="candidates" class="max-h-72 overflow-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(candidates, null, 2) }}</pre>
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>
    </div>
  </div>
</template>

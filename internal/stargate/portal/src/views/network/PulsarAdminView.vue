<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { messagerAdminApi, pulsarAdminApi } from '@/lib/api/services'
import { StargateError } from '@/lib/api/client'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()

const loading = ref(true)
const error = ref('')
const reviewStats = ref<unknown>(null)
const activityStats = ref<unknown>(null)
const chatSummary = ref<unknown>(null)
const searchQuery = ref('')
const searchResults = ref<unknown>(null)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [rev, act, chat] = await Promise.all([
      pulsarAdminApi.reviewStats().catch(() => null),
      pulsarAdminApi.activityStats().catch(() => null),
      messagerAdminApi.chatSummary().catch(() => null),
    ])
    reviewStats.value = rev
    activityStats.value = act
    chatSummary.value = chat
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function searchMetadata() {
  if (!searchQuery.value.trim()) return
  try {
    searchResults.value = await pulsarAdminApi.searchMetadata(searchQuery.value.trim())
  } catch {
    searchResults.value = null
  }
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('network.pulsar.title')" :description="t('network.pulsar.description')" />
    <AdminNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="3" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <div class="grid gap-6 lg:grid-cols-3">
        <ConsolePanel :title="t('network.pulsar.reviewsTitle')">
          <pre v-if="reviewStats" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(reviewStats, null, 2) }}</pre>
          <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
        </ConsolePanel>

        <ConsolePanel :title="t('network.pulsar.activitiesTitle')">
          <pre v-if="activityStats" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(activityStats, null, 2) }}</pre>
          <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
        </ConsolePanel>

        <ConsolePanel :title="t('network.pulsar.messagerTitle')">
          <pre v-if="chatSummary" class="overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim">{{ JSON.stringify(chatSummary, null, 2) }}</pre>
          <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
        </ConsolePanel>
      </div>

      <ConsolePanel :title="t('network.pulsar.metadataSearchTitle')">
        <form class="flex flex-wrap items-end gap-3" @submit.prevent="searchMetadata">
          <TextField
            id="pulsar-query"
            v-model="searchQuery"
            root-class="min-w-[220px] flex-1"
            :label="t('common.search')"
          />
          <button type="submit" class="btn btn-primary btn-field" :disabled="!searchQuery.trim()">
            {{ t('common.search') }}
          </button>
        </form>
        <pre
          v-if="searchResults"
          class="mt-4 max-h-72 overflow-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim"
        >{{ JSON.stringify(searchResults, null, 2) }}</pre>
      </ConsolePanel>
    </div>
  </div>
</template>

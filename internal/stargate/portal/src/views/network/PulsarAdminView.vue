<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { pulsarAdminApi } from '@/lib/api/services'
import { StargateError } from '@/lib/api/client'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import DataBlock from '@/components/data/DataBlock.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()

const loading = ref(true)
const error = ref('')
const activityStats = ref<unknown>(null)
const searchQuery = ref('')
const searchResults = ref<unknown>(null)
const searching = ref(false)
const searched = ref(false)

async function load() {
  loading.value = true
  error.value = ''
  try {
    activityStats.value = await pulsarAdminApi.activityStats().catch(() => null)
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function searchMetadata() {
  if (!searchQuery.value.trim()) return
  searching.value = true
  searched.value = true
  try {
    searchResults.value = await pulsarAdminApi.searchMetadata(searchQuery.value.trim())
  } catch {
    searchResults.value = null
  } finally {
    searching.value = false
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
      <ConsolePanel :title="t('network.pulsar.activitiesTitle')">
        <DataBlock v-if="activityStats" :data="activityStats" />
        <p v-else class="text-xs text-faint">{{ t('network.unavailable') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('network.pulsar.metadataSearchTitle')">
        <form class="flex flex-wrap items-end gap-3" @submit.prevent="searchMetadata">
          <TextField
            id="pulsar-query"
            v-model="searchQuery"
            root-class="min-w-[220px] flex-1"
            :label="t('common.search')"
          />
          <button
            type="submit"
            class="btn btn-primary btn-field"
            :disabled="!searchQuery.trim() || searching"
          >
            {{ searching ? t('common.loading') : t('common.search') }}
          </button>
        </form>
        <DataBlock v-if="searchResults" :data="searchResults" :limit="20" class="mt-5" />
        <p v-else-if="searched && !searching" class="mt-4 text-xs text-faint">
          {{ t('common.none') }}
        </p>
      </ConsolePanel>
    </div>
  </div>
</template>

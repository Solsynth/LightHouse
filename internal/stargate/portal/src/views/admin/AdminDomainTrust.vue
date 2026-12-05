<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { domainTrustApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { DomainBlock, DomainValidationMetric } from '@/lib/api/types'
import { relative } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')

const blocks = ref<DomainBlock[]>([])
const metrics = ref<DomainValidationMetric[]>([])
const newDomain = ref('')
const newReason = ref('')
const checkInput = ref('')
const checkResult = ref<Record<string, unknown> | null>(null)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [bPage, mPage] = await Promise.all([
      domainTrustApi.list({ take: 50 }).catch(() => ({ items: [], total: 0 })),
      domainTrustApi.metrics({ take: 25 }).catch(() => ({ items: [], total: 0 })),
    ])
    blocks.value = bPage.items
    metrics.value = mPage.items
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function addBlock() {
  if (!newDomain.value.trim()) return
  busy.value = true
  try {
    await domainTrustApi.create({
      domain: newDomain.value.trim(),
      reason: newReason.value.trim() || undefined,
      is_active: true,
    })
    newDomain.value = ''
    newReason.value = ''
    notice.ok(t('admin.domainTrust.noticeAdded'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function removeBlock(id: string) {
  busy.value = true
  try {
    await domainTrustApi.delete(id)
    notice.ok(t('admin.domainTrust.noticeDeleted'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function runCheck() {
  if (!checkInput.value.trim()) return
  busy.value = true
  try {
    const raw = checkInput.value.trim()
    checkResult.value = raw.includes('://')
      ? await domainTrustApi.validate(raw)
      : await domainTrustApi.check(raw)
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
    <PageHeader
      :title="t('admin.domainTrust.title')"
      :description="t('admin.domainTrust.description')"
    />
    <AdminNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <ConsolePanel :title="t('admin.domainTrust.checkTitle')">
        <form class="flex flex-wrap items-end gap-3" @submit.prevent="runCheck">
          <TextField
            id="domain-check"
            v-model="checkInput"
            root-class="min-w-[240px] flex-1"
            :label="t('admin.domainTrust.domainOrUrl')"
            placeholder="example.com"
            control-class="font-mono"
          />
          <button
            type="submit"
            class="btn btn-outline btn-field"
            :disabled="busy || !checkInput.trim()"
          >
            {{ t('admin.domainTrust.checkAction') }}
          </button>
        </form>
        <pre
          v-if="checkResult"
          class="mt-3 overflow-x-auto rounded-chip bg-raised p-3 font-mono text-2xs text-dim"
        >{{ JSON.stringify(checkResult, null, 2) }}</pre>
      </ConsolePanel>

      <ConsolePanel :title="t('admin.domainTrust.blocksTitle')">
        <form class="mb-4 grid gap-3 sm:grid-cols-3" @submit.prevent="addBlock">
          <TextField
            id="block-domain"
            v-model="newDomain"
            :label="t('admin.domainTrust.domain')"
            control-class="font-mono"
          />
          <TextField
            id="block-reason"
            v-model="newReason"
            :label="t('admin.domainTrust.reason')"
          />
          <div class="flex items-end">
            <button
              type="submit"
              class="btn btn-primary btn-field w-full"
              :disabled="busy || !newDomain.trim()"
            >
              {{ t('admin.domainTrust.addBlock') }}
            </button>
          </div>
        </form>

        <div v-if="blocks.length" class="space-y-2">
          <div
            v-for="block in blocks"
            :key="block.id"
            class="flex flex-wrap items-center justify-between gap-2 rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <div>
              <span class="font-mono text-base-content">{{ block.domain || block.pattern }}</span>
              <span v-if="block.reason" class="ml-2 text-2xs text-dim">{{ block.reason }}</span>
            </div>
            <div class="flex items-center gap-2">
              <span class="text-2xs text-faint">{{ relative(block.created_at) }}</span>
              <button
                type="button"
                class="btn btn-ghost btn-xs text-error"
                :disabled="busy"
                @click="removeBlock(block.id)"
              >
                {{ t('common.delete') }}
              </button>
            </div>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('admin.domainTrust.noBlocks') }}</p>
      </ConsolePanel>

      <ConsolePanel v-if="metrics.length" :title="t('admin.domainTrust.metricsTitle')">
        <div class="space-y-2">
          <div
            v-for="(m, idx) in metrics"
            :key="m.id || m.domain || idx"
            class="flex items-center justify-between rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <span class="font-mono text-base-content">{{ m.domain }}</span>
            <span class="font-mono text-2xs text-faint tabular-nums">
              {{ m.blocked_count ?? 0 }} / {{ m.total_checks ?? 0 }}
            </span>
          </div>
        </div>
      </ConsolePanel>
    </div>
  </div>
</template>

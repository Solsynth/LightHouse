<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Currency16 } from '@carbon/icons-vue'

import { walletApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { WalletFund } from '@/lib/api/types'
import { money, relative, utcStamp } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import WalletNav from '@/components/WalletNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')
const funds = ref<WalletFund[]>([])
const fundOpen = ref(false)

const form = ref({
  currency: 'GOLDS',
  total_amount: '',
  amount_of_splits: '1',
  message: '',
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const page = await walletApi.funds({ take: 25 })
    funds.value = page.items
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function createFund() {
  if (!form.value.total_amount.trim()) return
  busy.value = true
  try {
    await walletApi.createFund({
      currency: form.value.currency.trim(),
      total_amount: form.value.total_amount.trim(),
      amount_of_splits: Number(form.value.amount_of_splits) || 1,
      split_type: 0,
      message: form.value.message.trim() || undefined,
    })
    form.value.total_amount = ''
    form.value.message = ''
    fundOpen.value = false
    notice.ok(t('wallet.noticeFundCreated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function receiveFund(id: string) {
  busy.value = true
  try {
    await walletApi.receiveFund(id)
    notice.ok(t('wallet.noticeFundReceived'))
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
    <PageHeader :title="t('wallet.fundsTitle')" :description="t('wallet.fundsDescription')">
      <template #actions>
        <button type="button" class="btn btn-primary btn-sm" @click="fundOpen = true">
          {{ t('wallet.createFund') }}
        </button>
      </template>
    </PageHeader>
    <WalletNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="3" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <ConsolePanel :icon="Currency16" :title="t('wallet.fundsListTitle')">
        <div v-if="funds.length" class="space-y-2">
          <div v-for="fund in funds" :key="fund.id" class="row-tile flex-wrap text-xs">
            <span class="icon-tile" aria-hidden="true">
              <Currency16 />
            </span>
            <div class="min-w-0 flex-1">
              <p class="font-mono text-base-content tabular-nums">
                {{ money(fund.total_amount) }} {{ fund.currency }} · {{ fund.amount_of_splits }}
                {{ t('wallet.splits') }}
              </p>
              <p class="mt-0.5 text-2xs text-faint" :title="utcStamp(fund.created_at)">
                {{ fund.message || fund.id }} · {{ relative(fund.created_at) }}
              </p>
            </div>
            <button
              type="button"
              class="btn btn-outline btn-xs"
              :disabled="busy"
              @click="receiveFund(fund.id)"
            >
              {{ t('wallet.receiveFund') }}
            </button>
          </div>
        </div>
        <EmptyState
          v-else
          :icon="Currency16"
          :title="t('wallet.fundsListTitle')"
          :body="t('wallet.noFunds')"
        >
          <button type="button" class="btn btn-primary btn-sm" @click="fundOpen = true">
            {{ t('wallet.createFund') }}
          </button>
        </EmptyState>
      </ConsolePanel>
    </div>

    <dialog
      v-if="fundOpen"
      class="modal modal-open"
      aria-modal="true"
      aria-labelledby="create-fund-title"
    >
      <div class="modal-box max-w-lg overflow-hidden p-0">
        <div class="bg-base-200/40 px-6 py-5">
          <h2 id="create-fund-title" class="text-sm font-semibold text-base-content">
            {{ t('wallet.createFundTitle') }}
          </h2>
        </div>
        <form class="px-6 py-5" @submit.prevent="createFund">
          <div class="grid gap-3 sm:grid-cols-2">
            <TextField id="fund-currency" v-model="form.currency" :label="t('wallet.currency')" />
            <TextField id="fund-amount" v-model="form.total_amount" :label="t('wallet.amount')" />
            <TextField
              id="fund-splits"
              v-model="form.amount_of_splits"
              :label="t('wallet.splits')"
            />
            <TextField
              id="fund-message"
              v-model="form.message"
              root-class="sm:col-span-2"
              :label="t('wallet.remark')"
            />
          </div>
          <div class="mt-5 flex justify-end gap-2">
            <button
              type="button"
              class="btn btn-ghost btn-sm"
              :disabled="busy"
              @click="fundOpen = false"
            >
              {{ t('common.cancel') }}
            </button>
            <button
              type="submit"
              class="btn btn-primary btn-sm"
              :disabled="busy || !form.total_amount.trim()"
            >
              {{ busy ? t('common.saving') : t('wallet.createFund') }}
            </button>
          </div>
        </form>
      </div>
      <button
        type="button"
        class="modal-backdrop bg-black/60"
        :aria-label="t('common.close')"
        @click="fundOpen = false"
      />
    </dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { walletApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { WalletFund } from '@/lib/api/types'
import { relative, utcStamp } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import WalletNav from '@/components/WalletNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')
const funds = ref<WalletFund[]>([])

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
    <PageHeader :title="t('wallet.fundsTitle')" :description="t('wallet.fundsDescription')" />
    <WalletNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="3" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <ConsolePanel :title="t('wallet.createFundTitle')">
        <form class="grid gap-3 sm:grid-cols-3" @submit.prevent="createFund">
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
          <div class="flex items-end">
            <button
              type="submit"
              class="btn btn-primary btn-field w-full"
              :disabled="busy || !form.total_amount.trim()"
            >
              {{ t('wallet.createFund') }}
            </button>
          </div>
        </form>
      </ConsolePanel>

      <ConsolePanel :title="t('wallet.fundsListTitle')">
        <div v-if="funds.length" class="space-y-2.5">
          <div
            v-for="fund in funds"
            :key="fund.id"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <div>
              <p class="font-mono text-base-content tabular-nums">
                {{ fund.total_amount }} {{ fund.currency }} · {{ fund.amount_of_splits }}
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
        <p v-else class="text-xs text-faint">{{ t('wallet.noFunds') }}</p>
      </ConsolePanel>
    </div>
  </div>
</template>

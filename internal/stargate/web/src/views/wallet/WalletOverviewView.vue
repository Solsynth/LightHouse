<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { walletApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type {
  Wallet,
  WalletExchangeOption,
  WalletOverview,
  WalletTransaction,
} from '@/lib/api/types'
import { relative, utcStamp } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import WalletNav from '@/components/WalletNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'
import CopyButton from '@/components/CopyButton.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const error = ref('')
const busy = ref(false)

const wallets = ref<Wallet[]>([])
const overview = ref<WalletOverview | null>(null)
const pendingTxs = ref<WalletTransaction[]>([])
const transactions = ref<WalletTransaction[]>([])
const exchangeOptions = ref<WalletExchangeOption[]>([])

const newWalletName = ref('')
const transferForm = ref({
  currency: 'GOLDS',
  amount: '',
  payee_public_id: '',
  payee_account_id: '',
  remark: '',
})
const exchangeForm = ref({
  currency: 'GOLDS',
  amount: '',
  remark: '',
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [allWallets, overviewData, pending, txPage, options] = await Promise.all([
      walletApi.all().catch(async () => [await walletApi.primary()]),
      walletApi.overview().catch(() => null),
      walletApi.pendingTransactions().catch(() => []),
      walletApi.transactions({ take: 25 }).catch(() => ({ items: [], total: 0 })),
      walletApi.exchangeOptions().catch(() => []),
    ])
    wallets.value = allWallets
    overview.value = overviewData
    pendingTxs.value = pending
    transactions.value = txPage.items
    exchangeOptions.value = options
    if (options.length > 0 && options[0]) {
      exchangeForm.value.currency = options[0].source_currency
    }
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function createWallet() {
  busy.value = true
  try {
    await walletApi.create({ name: newWalletName.value.trim() || undefined })
    newWalletName.value = ''
    notice.ok(t('wallet.noticeCreated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function setDefault(id: string) {
  busy.value = true
  try {
    await walletApi.setDefault(id)
    notice.ok(t('wallet.noticeDefaultUpdated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function togglePublicId(wallet: Wallet) {
  busy.value = true
  try {
    if (wallet.public_id) await walletApi.disablePublicId(wallet.id)
    else await walletApi.enablePublicId(wallet.id)
    notice.ok(t('wallet.noticePublicIdUpdated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function submitTransfer() {
  if (!transferForm.value.amount.trim()) return
  busy.value = true
  try {
    await walletApi.transfer({
      currency: transferForm.value.currency.trim(),
      amount: transferForm.value.amount.trim(),
      payee_public_id: transferForm.value.payee_public_id.trim() || undefined,
      payee_account_id: transferForm.value.payee_account_id.trim() || undefined,
      remark: transferForm.value.remark.trim() || undefined,
    })
    transferForm.value.amount = ''
    transferForm.value.remark = ''
    notice.ok(t('wallet.noticeTransferred'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function submitExchange() {
  if (!exchangeForm.value.amount.trim()) return
  busy.value = true
  try {
    await walletApi.exchange({
      currency: exchangeForm.value.currency.trim(),
      amount: exchangeForm.value.amount.trim(),
      remark: exchangeForm.value.remark.trim() || undefined,
    })
    exchangeForm.value.amount = ''
    exchangeForm.value.remark = ''
    notice.ok(t('wallet.noticeExchanged'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function decidePending(id: string, accept: boolean) {
  busy.value = true
  try {
    if (accept) await walletApi.confirmTransaction(id)
    else await walletApi.rejectTransaction(id)
    notice.ok(accept ? t('wallet.noticeConfirmed') : t('wallet.noticeRejected'))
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
    <PageHeader :title="t('wallet.title')" :description="t('wallet.description')" />
    <WalletNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2, 2]" header />

    <div v-else class="space-y-6">
      <div v-if="overview" class="grid gap-3 sm:grid-cols-3">
        <div class="rounded-card bg-raised px-4 py-3">
          <p class="text-2xs text-faint">{{ t('wallet.totalIncome') }}</p>
          <p class="mt-1 font-mono text-lg text-base-content tabular-nums">
            {{ overview.total_income }}
          </p>
        </div>
        <div class="rounded-card bg-raised px-4 py-3">
          <p class="text-2xs text-faint">{{ t('wallet.totalSpending') }}</p>
          <p class="mt-1 font-mono text-lg text-base-content tabular-nums">
            {{ overview.total_spending }}
          </p>
        </div>
        <div class="rounded-card bg-raised px-4 py-3">
          <p class="text-2xs text-faint">{{ t('wallet.netTotal') }}</p>
          <p class="mt-1 font-mono text-lg text-base-content tabular-nums">
            {{ overview.net_total }}
          </p>
        </div>
      </div>

      <ConsolePanel :title="t('wallet.walletsTitle')">
        <div v-if="wallets.length" class="space-y-3">
          <div
            v-for="wallet in wallets"
            :key="wallet.id"
            class="rounded-chip bg-raised px-4 py-3"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex items-center gap-2">
                <span class="text-xs font-medium text-base-content">
                  {{ wallet.name || wallet.id }}
                </span>
                <span v-if="wallet.is_primary" class="chip">{{ t('wallet.primary') }}</span>
                <span v-if="wallet.is_default" class="chip">{{ t('wallet.default') }}</span>
              </div>
              <div class="flex flex-wrap items-center gap-1.5">
                <button
                  v-if="!wallet.is_default"
                  type="button"
                  class="btn btn-ghost btn-xs"
                  :disabled="busy"
                  @click="setDefault(wallet.id)"
                >
                  {{ t('wallet.setDefault') }}
                </button>
                <button
                  type="button"
                  class="btn btn-ghost btn-xs"
                  :disabled="busy"
                  @click="togglePublicId(wallet)"
                >
                  {{ wallet.public_id ? t('wallet.disablePublicId') : t('wallet.enablePublicId') }}
                </button>
              </div>
            </div>

            <div v-if="wallet.public_id" class="mt-2 flex items-center gap-2 text-2xs text-faint">
              <span>{{ t('wallet.publicId') }}:</span>
              <span class="font-mono text-dim">{{ wallet.public_id }}</span>
              <CopyButton :value="wallet.public_id" />
            </div>

            <div v-if="wallet.pockets?.length" class="mt-3 flex flex-wrap gap-2">
              <div
                v-for="pocket in wallet.pockets"
                :key="pocket.id"
                class="rounded-chip bg-base-200/70 px-3 py-2 text-xs"
              >
                <span class="font-mono font-medium text-base-content tabular-nums">
                  {{ pocket.available_amount }}
                </span>
                <span class="ml-1.5 text-2xs text-faint">{{ pocket.currency }}</span>
                <span v-if="Number(pocket.held_amount) > 0" class="ml-2 text-2xs text-warning">
                  ({{ t('wallet.held') }}: {{ pocket.held_amount }})
                </span>
              </div>
            </div>
            <p v-else class="mt-2 text-2xs text-faint">{{ t('wallet.noPockets') }}</p>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('wallet.noWallets') }}</p>

        <form class="mt-4 flex flex-wrap items-end gap-3" @submit.prevent="createWallet">
          <TextField
            id="new-wallet-name"
            v-model="newWalletName"
            root-class="min-w-[220px] flex-1"
            :label="t('wallet.newWalletName')"
            :placeholder="t('wallet.newWalletPlaceholder')"
          />
          <button type="submit" class="btn btn-outline btn-field" :disabled="busy">
            {{ t('wallet.createWallet') }}
          </button>
        </form>
      </ConsolePanel>

      <ConsolePanel v-if="pendingTxs.length" :title="t('wallet.pendingTitle')">
        <div class="space-y-2">
          <div
            v-for="tx in pendingTxs"
            :key="tx.id"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <div>
              <p class="font-mono text-base-content tabular-nums">
                {{ tx.amount }} {{ tx.currency }}
              </p>
              <p v-if="tx.remarks" class="text-2xs text-dim">{{ tx.remarks }}</p>
            </div>
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="btn btn-primary btn-xs"
                :disabled="busy"
                @click="decidePending(tx.id, true)"
              >
                {{ t('wallet.confirm') }}
              </button>
              <button
                type="button"
                class="btn btn-ghost btn-xs text-error"
                :disabled="busy"
                @click="decidePending(tx.id, false)"
              >
                {{ t('wallet.reject') }}
              </button>
            </div>
          </div>
        </div>
      </ConsolePanel>

      <div class="grid gap-6 lg:grid-cols-2">
        <ConsolePanel :title="t('wallet.transferTitle')">
          <form class="space-y-3" @submit.prevent="submitTransfer">
            <div class="grid gap-3 sm:grid-cols-2">
              <TextField
                id="transfer-currency"
                v-model="transferForm.currency"
                :label="t('wallet.currency')"
                placeholder="GOLDS"
              />
              <TextField
                id="transfer-amount"
                v-model="transferForm.amount"
                :label="t('wallet.amount')"
                placeholder="10"
              />
            </div>
            <TextField
              id="transfer-public-id"
              v-model="transferForm.payee_public_id"
              :label="t('wallet.payeePublicId')"
              :placeholder="t('wallet.payeePublicIdPlaceholder')"
            />
            <TextField
              id="transfer-account-id"
              v-model="transferForm.payee_account_id"
              :label="t('wallet.payeeAccountId')"
              placeholder="UUID"
            />
            <TextField
              id="transfer-remark"
              v-model="transferForm.remark"
              :label="t('wallet.remark')"
            />
            <button
              type="submit"
              class="btn btn-primary"
              :disabled="busy || !transferForm.amount.trim()"
            >
              {{ t('wallet.sendTransfer') }}
            </button>
          </form>
        </ConsolePanel>

        <ConsolePanel :title="t('wallet.exchangeTitle')">
          <div v-if="exchangeOptions.length" class="mb-4 flex flex-wrap gap-2">
            <span
              v-for="(opt, idx) in exchangeOptions"
              :key="idx"
              class="chip font-mono text-2xs"
            >
              {{ opt.source_amount }} {{ opt.source_currency }} → {{ opt.target_amount }}
              {{ opt.target_currency }}
            </span>
          </div>
          <form class="space-y-3" @submit.prevent="submitExchange">
            <div class="grid gap-3 sm:grid-cols-2">
              <TextField
                id="exchange-currency"
                v-model="exchangeForm.currency"
                :label="t('wallet.currency')"
                placeholder="GOLDS"
              />
              <TextField
                id="exchange-amount"
                v-model="exchangeForm.amount"
                :label="t('wallet.amount')"
                placeholder="10"
              />
            </div>
            <TextField
              id="exchange-remark"
              v-model="exchangeForm.remark"
              :label="t('wallet.remark')"
            />
            <button
              type="submit"
              class="btn btn-outline"
              :disabled="busy || !exchangeForm.amount.trim()"
            >
              {{ t('wallet.exchangeAction') }}
            </button>
          </form>
        </ConsolePanel>
      </div>

      <ConsolePanel :title="t('wallet.transactionsTitle')">
        <div v-if="transactions.length" class="overflow-x-auto">
          <table class="ledger w-full text-left text-xs">
            <thead>
              <tr class="text-2xs text-faint">
                <th class="pb-2 pr-4">{{ t('wallet.amount') }}</th>
                <th class="pb-2 pr-4">{{ t('wallet.remark') }}</th>
                <th class="pb-2 pr-4">{{ t('wallet.status') }}</th>
                <th class="pb-2">{{ t('wallet.time') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="tx in transactions" :key="tx.id">
                <td class="py-2.5 pr-4 font-mono tabular-nums text-base-content">
                  {{ tx.amount }} {{ tx.currency }}
                </td>
                <td class="py-2.5 pr-4 text-dim">{{ tx.remarks || '—' }}</td>
                <td class="py-2.5 pr-4 text-2xs text-faint tabular-nums">{{ tx.status }}</td>
                <td class="py-2.5 text-2xs text-faint" :title="utcStamp(tx.created_at)">
                  {{ relative(tx.created_at) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-else class="text-xs text-faint">{{ t('wallet.noTransactions') }}</p>
      </ConsolePanel>
    </div>
  </div>
</template>

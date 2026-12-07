<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Money16, Receipt16, Wallet16 } from '@carbon/icons-vue'

import { walletApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type {
  Wallet,
  WalletExchangeOption,
  WalletOverview,
  WalletTransaction,
} from '@/lib/api/types'
import { money, relative, utcStamp } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import WalletNav from '@/components/WalletNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TabBox from '@/components/TabBox.vue'
import type { Tab } from '@/components/tab'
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
const walletOpen = ref(false)
const fundMode = ref<'transfer' | 'exchange'>('transfer')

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

const fundTabs = computed<Tab[]>(() => [
  { key: 'transfer', label: t('wallet.transferTitle') },
  { key: 'exchange', label: t('wallet.exchangeTitle') },
])

function selectFund(key: string) {
  fundMode.value = key === 'exchange' ? 'exchange' : 'transfer'
}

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
    walletOpen.value = false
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
    <PageHeader :title="t('wallet.title')" :description="t('wallet.description')">
      <template #actions>
        <button type="button" class="btn btn-primary btn-sm" @click="walletOpen = true">
          {{ t('wallet.createWallet') }}
        </button>
      </template>
    </PageHeader>
    <WalletNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2, 2]" header />

    <div v-else class="space-y-6">
      <!--
        The statement band: the account's net position is the one number a
        wallet page exists to answer, so it leads. Income and spending sit
        beside it on the same baseline, in the mono face the ledger uses.
      -->
      <section v-if="overview" class="rounded-sheet bg-tint px-5 py-5 sm:px-7 sm:py-6">
        <div class="flex flex-wrap items-end justify-between gap-x-10 gap-y-5">
          <div>
            <p class="text-2xs text-faint">{{ t('wallet.netTotal') }}</p>
            <p class="mt-1 font-mono text-3xl font-semibold numeric text-primary sm:text-4xl">
              {{ money(overview.net_total) }}
            </p>
          </div>
          <dl class="flex flex-wrap gap-x-10 gap-y-4">
            <div>
              <dt class="text-2xs text-faint">{{ t('wallet.totalIncome') }}</dt>
              <dd class="mt-1 font-mono text-sm numeric text-dim">{{ money(overview.total_income) }}</dd>
            </div>
            <div>
              <dt class="text-2xs text-faint">{{ t('wallet.totalSpending') }}</dt>
              <dd class="mt-1 font-mono text-sm numeric text-dim">{{ money(overview.total_spending) }}</dd>
            </div>
          </dl>
        </div>
      </section>

      <ConsolePanel :icon="Wallet16" :title="t('wallet.walletsTitle')">
        <div v-if="wallets.length" class="grid gap-3 md:grid-cols-2">
          <article
            v-for="wallet in wallets"
            :key="wallet.id"
            class="rounded-card bg-raised p-4"
          >
            <div class="flex items-start justify-between gap-3">
              <div class="flex min-w-0 items-center gap-3">
                <span class="monogram" aria-hidden="true">
                  {{ (wallet.name || 'W').slice(0, 1).toUpperCase() }}
                </span>
                <div class="min-w-0">
                  <p class="truncate text-[13px] font-semibold text-base-content">
                    {{ wallet.name || wallet.id }}
                  </p>
                  <div class="mt-1 flex flex-wrap gap-1">
                    <span v-if="wallet.is_primary" class="chip">{{ t('wallet.primary') }}</span>
                    <span v-if="wallet.is_default" class="chip">{{ t('wallet.default') }}</span>
                  </div>
                </div>
              </div>
              <button
                v-if="!wallet.is_default"
                type="button"
                class="btn btn-ghost btn-xs"
                :disabled="busy"
                @click="setDefault(wallet.id)"
              >
                {{ t('wallet.setDefault') }}
              </button>
            </div>

            <div v-if="wallet.pockets?.length" class="mt-3 space-y-1.5">
              <div
                v-for="pocket in wallet.pockets"
                :key="pocket.id"
                class="flex items-baseline justify-between gap-3 rounded-chip bg-base-200/60 px-3 py-2"
              >
                <span class="text-2xs text-faint">{{ pocket.currency }}</span>
                <span class="flex items-baseline gap-2">
                  <span class="font-mono text-sm numeric text-base-content">
                    {{ money(pocket.available_amount) }}
                  </span>
                  <span v-if="Number(pocket.held_amount) > 0" class="text-2xs text-warning">
                    {{ t('wallet.held') }} {{ money(pocket.held_amount) }}
                  </span>
                </span>
              </div>
            </div>
            <p v-else class="mt-3 text-2xs text-faint">{{ t('wallet.noPockets') }}</p>

            <div v-if="wallet.public_id" class="mt-3 flex items-center gap-1.5 text-2xs text-faint">
              <span class="shrink-0">{{ t('wallet.publicId') }}</span>
              <span class="truncate font-mono text-dim">{{ wallet.public_id }}</span>
              <CopyButton :value="wallet.public_id" />
            </div>

            <button
              type="button"
              class="btn btn-quiet btn-xs mt-3"
              :disabled="busy"
              @click="togglePublicId(wallet)"
            >
              {{ wallet.public_id ? t('wallet.disablePublicId') : t('wallet.enablePublicId') }}
            </button>
          </article>
        </div>

        <EmptyState
          v-else
          :icon="Wallet16"
          :title="t('wallet.noWallets')"
          :body="t('wallet.description')"
        >
          <button type="button" class="btn btn-primary btn-sm" @click="walletOpen = true">
            {{ t('wallet.createWallet') }}
          </button>
        </EmptyState>
      </ConsolePanel>

      <ConsolePanel v-if="pendingTxs.length" :icon="Receipt16" :title="t('wallet.pendingTitle')">
        <div class="space-y-2">
          <div
            v-for="tx in pendingTxs"
            :key="tx.id"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <div class="min-w-0">
              <p class="font-mono text-sm numeric text-base-content">
                {{ money(tx.amount) }} {{ tx.currency }}
              </p>
              <p v-if="tx.remarks" class="mt-0.5 text-2xs text-dim">{{ tx.remarks }}</p>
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

      <ConsolePanel :icon="Money16" :title="t('wallet.transferTitle')">
        <TabBox
          class="!mb-4"
          :tabs="fundTabs"
          :active="fundMode"
          :label="t('wallet.transferTitle')"
          @select="selectFund"
        />

        <form v-if="fundMode === 'transfer'" class="space-y-3" @submit.prevent="submitTransfer">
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
          <div class="grid gap-3 sm:grid-cols-2">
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
          </div>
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

        <form v-else class="space-y-3" @submit.prevent="submitExchange">
          <div v-if="exchangeOptions.length" class="flex flex-wrap gap-1.5">
            <span
              v-for="(opt, idx) in exchangeOptions"
              :key="idx"
              class="chip font-mono text-2xs"
            >
              {{ money(opt.source_amount) }} {{ opt.source_currency }} → {{ money(opt.target_amount) }}
              {{ opt.target_currency }}
            </span>
          </div>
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
          <TextField id="exchange-remark" v-model="exchangeForm.remark" :label="t('wallet.remark')" />
          <button
            type="submit"
            class="btn btn-outline"
            :disabled="busy || !exchangeForm.amount.trim()"
          >
            {{ t('wallet.exchangeAction') }}
          </button>
        </form>
      </ConsolePanel>

      <ConsolePanel :icon="Receipt16" :title="t('wallet.transactionsTitle')">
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
                  {{ money(tx.amount) }} {{ tx.currency }}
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
        <EmptyState
          v-else
          :icon="Receipt16"
          :title="t('wallet.noTransactions')"
          :body="t('wallet.description')"
        />
      </ConsolePanel>
    </div>

    <dialog
      v-if="walletOpen"
      class="modal modal-open"
      aria-modal="true"
      aria-labelledby="new-wallet-title"
    >
      <div class="modal-box max-w-md overflow-hidden p-0">
        <div class="bg-base-200/40 px-6 py-5">
          <h2 id="new-wallet-title" class="text-sm font-semibold text-base-content">
            {{ t('wallet.createWallet') }}
          </h2>
        </div>
        <form class="px-6 py-5" @submit.prevent="createWallet">
          <TextField
            id="new-wallet-name"
            v-model="newWalletName"
            :label="t('wallet.newWalletName')"
            :placeholder="t('wallet.newWalletPlaceholder')"
          />
          <div class="mt-5 flex justify-end gap-2">
            <button
              type="button"
              class="btn btn-ghost btn-sm"
              :disabled="busy"
              @click="walletOpen = false"
            >
              {{ t('common.cancel') }}
            </button>
            <button type="submit" class="btn btn-primary btn-sm" :disabled="busy">
              {{ busy ? t('common.saving') : t('wallet.createWallet') }}
            </button>
          </div>
        </form>
      </div>
      <button
        type="button"
        class="modal-backdrop bg-black/60"
        :aria-label="t('common.close')"
        @click="walletOpen = false"
      />
    </dialog>
  </div>
</template>

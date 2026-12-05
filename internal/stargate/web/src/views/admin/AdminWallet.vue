<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Checkmark16 } from '@carbon/icons-vue'

import { useNoticeStore } from '@/stores/notice'
import { adminApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type {
  BillingRecord,
  Subscription,
  SubscriptionDefinition,
  WalletOrder,
  WalletProductSummary,
  WalletTransaction,
} from '@/lib/api/types'
import { relative, utcStamp } from '@/lib/format'
import PageHeader from '@/components/PageHeader.vue'
import AdminNav from '@/components/AdminNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const section = ref<'products' | 'payments' | 'subscriptions'>('products')

const product = ref<WalletProductSummary | null>(null)
const orderId = ref('')
const applied = ref<WalletOrder | null>(null)
const loading = ref(true)
const busy = ref(false)
const error = ref('')

const providers = ref<Array<{ name: string; plans: Array<{ id: string; price: number }> }>>([])
const transactions = ref<WalletTransaction[]>([])
const orders = ref<WalletOrder[]>([])
const inboundOrders = ref<BillingRecord[]>([])
const subscriptions = ref<Subscription[]>([])
const subCatalog = ref<SubscriptionDefinition[]>([])

const balanceForm = ref({
  account_id: '',
  wallet_id: '',
  currency: 'GOLDS',
  amount: '',
  remark: '',
  force_operation: false,
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [prod, txPage, ordPage, inPage, subPage, cat] = await Promise.all([
      adminApi.walletProduct().catch(() => null),
      adminApi.paymentTransactions({ take: 25 }).catch(() => ({ items: [], total: 0 })),
      adminApi.paymentOrders({ take: 25 }).catch(() => ({ items: [], total: 0 })),
      adminApi.paymentInboundOrders({ take: 25 }).catch(() => ({ items: [], total: 0 })),
      adminApi.subscriptions({ take: 25 }).catch(() => ({ items: [], total: 0 })),
      adminApi.subscriptionCatalog().catch(() => []),
    ])
    product.value = prod
    providers.value = prod
      ? Object.entries(prod.provider_mappings).map(([name, plans]) => ({
          name,
          plans: Object.entries(plans).map(([id, price]) => ({ id, price })),
        }))
      : []
    transactions.value = txPage.items
    orders.value = ordPage.items
    inboundOrders.value = inPage.items
    subscriptions.value = subPage.items
    subCatalog.value = cat
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('admin.wallet.errorLoad')
  } finally {
    loading.value = false
  }
}

async function applyOrder() {
  const id = orderId.value.trim()
  if (!id) return
  busy.value = true
  try {
    applied.value = await adminApi.applyWalletOrder(id)
    notice.ok(t('admin.wallet.noticeApplied', { id }))
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('admin.wallet.actionFailed'))
  } finally {
    busy.value = false
  }
}

async function adjustBalance() {
  if (!balanceForm.value.amount.trim()) return
  busy.value = true
  try {
    await adminApi.modifyWalletBalance({
      currency: balanceForm.value.currency.trim(),
      amount: balanceForm.value.amount.trim(),
      account_id: balanceForm.value.account_id.trim() || undefined,
      wallet_id: balanceForm.value.wallet_id.trim() || undefined,
      remark: balanceForm.value.remark.trim() || undefined,
      force_operation: balanceForm.value.force_operation,
    })
    balanceForm.value.amount = ''
    balanceForm.value.remark = ''
    notice.ok(t('admin.wallet.noticeBalanceAdjusted'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('admin.wallet.actionFailed'))
  } finally {
    busy.value = false
  }
}

async function runMaintenance(
  job: 'update-expired' | 'activate-pending' | 'cancel-unavailable-in-app-wallet',
) {
  busy.value = true
  try {
    const res = await adminApi.runSubscriptionMaintenance(job)
    notice.ok(t('admin.wallet.noticeMaintenanceDone', { count: res.affected_count }))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('admin.wallet.actionFailed'))
  } finally {
    busy.value = false
  }
}

async function deleteSubDef(identifier: string) {
  busy.value = true
  try {
    await adminApi.deleteSubscriptionDefinition(identifier)
    notice.ok(t('admin.wallet.noticeSubDefDeleted'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('admin.wallet.actionFailed'))
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader :title="t('admin.wallet.title')" :description="t('admin.wallet.description')" />
    <AdminNav />

    <div class="mb-5 flex flex-wrap gap-2">
      <button
        type="button"
        class="btn btn-xs"
        :class="section === 'products' ? 'btn-primary' : 'btn-ghost'"
        @click="section = 'products'"
      >
        {{ t('admin.wallet.tabProducts') }}
      </button>
      <button
        type="button"
        class="btn btn-xs"
        :class="section === 'payments' ? 'btn-primary' : 'btn-ghost'"
        @click="section = 'payments'"
      >
        {{ t('admin.wallet.tabPayments') }}
      </button>
      <button
        type="button"
        class="btn btn-xs"
        :class="section === 'subscriptions' ? 'btn-primary' : 'btn-ghost'"
        @click="section = 'subscriptions'"
      >
        {{ t('admin.wallet.tabSubscriptions') }}
      </button>
    </div>

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>

    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2, 2]" header />

    <div
      v-else-if="section === 'products'"
      class="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_340px]"
    >
      <div class="space-y-6">
        <ConsolePanel
          v-if="product"
          :title="t('admin.wallet.productTitle')"
          :note="product.key"
        >
          <dl class="grid gap-x-6 gap-y-3 sm:grid-cols-2">
            <div class="flex justify-between pb-2 text-xs">
              <dt class="text-faint">{{ t('admin.wallet.identifier') }}</dt>
              <dd class="font-mono text-dim">{{ product.identifier }}</dd>
            </div>
            <div class="flex justify-between pb-2 text-xs">
              <dt class="text-faint">{{ t('admin.wallet.displayName') }}</dt>
              <dd class="text-dim">{{ product.display_name }}</dd>
            </div>
            <div class="flex justify-between pb-2 text-xs">
              <dt class="text-faint">{{ t('admin.wallet.currency') }}</dt>
              <dd class="text-dim">{{ product.currency }}</dd>
            </div>
          </dl>

          <div v-if="providers.length" class="mt-4 space-y-3">
            <div v-for="provider in providers" :key="provider.name">
              <p class="text-2xs uppercase tracking-[0.12em] text-faint">{{ provider.name }}</p>
              <ul class="mt-1 flex flex-wrap gap-2">
                <li v-for="plan in provider.plans" :key="plan.id" class="chip">
                  <span class="font-mono">{{ plan.id }}</span>
                  <span class="text-faint">{{ plan.price }}</span>
                </li>
              </ul>
            </div>
          </div>
        </ConsolePanel>

        <ConsolePanel :title="t('admin.wallet.applyTitle')">
          <form class="flex flex-wrap items-end gap-3" @submit.prevent="applyOrder">
            <TextField
              id="wallet-order"
              v-model="orderId"
              root-class="min-w-[260px] flex-1"
              :label="t('admin.wallet.orderId')"
              :hint="t('admin.wallet.orderHint')"
              placeholder="00000000-0000-0000-0000-000000000000"
              control-class="font-mono"
              autocapitalize="off"
            />
            <button
              type="submit"
              class="btn btn-primary btn-field"
              :disabled="busy || !orderId.trim()"
            >
              <Checkmark16 aria-hidden="true" />
              {{ t('admin.wallet.apply') }}
            </button>
          </form>

          <div v-if="applied" class="mt-5 rounded-card bg-base-200/40 p-4">
            <dl class="grid gap-x-6 gap-y-3 sm:grid-cols-2">
              <div class="flex justify-between text-xs">
                <dt class="text-faint">{{ t('admin.wallet.orderId') }}</dt>
                <dd class="break-all font-mono text-dim">{{ applied.id }}</dd>
              </div>
              <div class="flex justify-between text-xs">
                <dt class="text-faint">{{ t('admin.wallet.status') }}</dt>
                <dd class="tabular-nums text-dim">{{ applied.status }}</dd>
              </div>
              <div class="flex justify-between text-xs">
                <dt class="text-faint">{{ t('admin.wallet.amount') }}</dt>
                <dd class="tabular-nums text-dim">{{ applied.amount }} {{ applied.currency }}</dd>
              </div>
              <div class="flex justify-between text-xs">
                <dt class="text-faint">{{ t('admin.wallet.updated') }}</dt>
                <dd class="text-dim" :title="utcStamp(applied.updated_at)">
                  {{ relative(applied.updated_at) }}
                </dd>
              </div>
            </dl>
          </div>
        </ConsolePanel>
      </div>

      <ConsolePanel :title="t('admin.wallet.guideTitle')">
        <ol class="ml-4 list-decimal space-y-2 text-[12px] text-dim">
          <li>{{ t('admin.wallet.guideLookup') }}</li>
          <li>{{ t('admin.wallet.guideApply') }}</li>
          <li>{{ t('admin.wallet.guideVerify') }}</li>
        </ol>
      </ConsolePanel>
    </div>

    <div v-else-if="section === 'payments'" class="space-y-6">
      <ConsolePanel :title="t('admin.wallet.balanceTitle')">
        <form class="grid gap-3 sm:grid-cols-3" @submit.prevent="adjustBalance">
          <TextField
            id="bal-account"
            v-model="balanceForm.account_id"
            :label="t('admin.wallet.accountId')"
            control-class="font-mono"
          />
          <TextField
            id="bal-currency"
            v-model="balanceForm.currency"
            :label="t('admin.wallet.currency')"
          />
          <TextField
            id="bal-amount"
            v-model="balanceForm.amount"
            :label="t('admin.wallet.amount')"
            placeholder="100 or -50"
          />
          <TextField
            id="bal-remark"
            v-model="balanceForm.remark"
            root-class="sm:col-span-2"
            :label="t('wallet.remark')"
          />
          <div class="flex items-end">
            <button
              type="submit"
              class="btn btn-primary btn-field w-full"
              :disabled="busy || !balanceForm.amount.trim()"
            >
              {{ t('admin.wallet.adjustBalance') }}
            </button>
          </div>
        </form>
      </ConsolePanel>

      <ConsolePanel :title="t('admin.wallet.transactionsTitle')">
        <div v-if="transactions.length" class="space-y-2">
          <div
            v-for="tx in transactions"
            :key="tx.id"
            class="flex flex-wrap items-center justify-between gap-2 rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <div>
              <span class="font-mono text-base-content tabular-nums">
                {{ tx.amount }} {{ tx.currency }}
              </span>
              <span class="ml-2 text-2xs text-dim">{{ tx.remarks || tx.id }}</span>
            </div>
            <span class="text-2xs text-faint" :title="utcStamp(tx.created_at)">
              {{ relative(tx.created_at) }}
            </span>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('wallet.noTransactions') }}</p>
      </ConsolePanel>

      <div class="grid gap-6 lg:grid-cols-2">
        <ConsolePanel :title="t('admin.wallet.ordersTitle')">
          <div v-if="orders.length" class="space-y-2">
            <div
              v-for="ord in orders"
              :key="ord.id"
              class="flex items-center justify-between gap-2 rounded-chip bg-raised px-3.5 py-2.5 text-xs"
            >
              <span class="font-mono text-base-content">
                {{ ord.amount }} {{ ord.currency }}
              </span>
              <span class="text-2xs text-faint">{{ relative(ord.created_at) }}</span>
            </div>
          </div>
          <p v-else class="text-xs text-faint">{{ t('wallet.noOrders') }}</p>
        </ConsolePanel>

        <ConsolePanel :title="t('admin.wallet.inboundOrdersTitle')">
          <div v-if="inboundOrders.length" class="space-y-2">
            <div
              v-for="inb in inboundOrders"
              :key="inb.id"
              class="flex items-center justify-between gap-2 rounded-chip bg-raised px-3.5 py-2.5 text-xs"
            >
              <span class="font-mono text-base-content">
                {{ inb.provider }} · {{ inb.external_id }}
              </span>
              <span class="text-2xs text-faint">{{ relative(inb.created_at) }}</span>
            </div>
          </div>
          <p v-else class="text-xs text-faint">{{ t('wallet.noBilling') }}</p>
        </ConsolePanel>
      </div>
    </div>

    <div v-else class="space-y-6">
      <ConsolePanel :title="t('admin.wallet.maintenanceTitle')">
        <div class="flex flex-wrap gap-2">
          <button
            type="button"
            class="btn btn-outline btn-xs"
            :disabled="busy"
            @click="runMaintenance('update-expired')"
          >
            {{ t('admin.wallet.jobUpdateExpired') }}
          </button>
          <button
            type="button"
            class="btn btn-outline btn-xs"
            :disabled="busy"
            @click="runMaintenance('activate-pending')"
          >
            {{ t('admin.wallet.jobActivatePending') }}
          </button>
          <button
            type="button"
            class="btn btn-outline btn-xs"
            :disabled="busy"
            @click="runMaintenance('cancel-unavailable-in-app-wallet')"
          >
            {{ t('admin.wallet.jobCancelUnavailable') }}
          </button>
        </div>
      </ConsolePanel>

      <ConsolePanel :title="t('admin.wallet.subCatalogTitle')">
        <div v-if="subCatalog.length" class="space-y-2">
          <div
            v-for="def in subCatalog"
            :key="def.identifier"
            class="flex flex-wrap items-center justify-between gap-2 rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <div>
              <span class="font-medium text-base-content">{{ def.display_name }}</span>
              <span class="ml-2 font-mono text-2xs text-faint">{{ def.identifier }}</span>
            </div>
            <div class="flex items-center gap-2">
              <span class="font-mono text-2xs text-dim">
                {{ def.base_price }} {{ def.currency }}
              </span>
              <button
                type="button"
                class="btn btn-ghost btn-xs text-error"
                :disabled="busy"
                @click="deleteSubDef(def.identifier)"
              >
                {{ t('common.delete') }}
              </button>
            </div>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('wallet.noCatalog') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('admin.wallet.subscriptionsTitle')">
        <div v-if="subscriptions.length" class="space-y-2">
          <div
            v-for="sub in subscriptions"
            :key="sub.id"
            class="flex flex-wrap items-center justify-between gap-2 rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <div>
              <span class="font-mono text-base-content">{{ sub.identifier }}</span>
              <span class="ml-2 chip">{{ sub.is_active ? t('wallet.active') : t('wallet.inactive') }}</span>
            </div>
            <span class="text-2xs text-faint">{{ relative(sub.created_at) }}</span>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('wallet.noSubscriptions') }}</p>
      </ConsolePanel>
    </div>
  </div>
</template>

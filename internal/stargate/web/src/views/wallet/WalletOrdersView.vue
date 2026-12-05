<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { orderApi, walletProductApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { WalletOrder, WalletProductSummary } from '@/lib/api/types'
import { relative, utcStamp } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import WalletNav from '@/components/WalletNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')

const orders = ref<WalletOrder[]>([])
const products = ref<WalletProductSummary[]>([])

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [ordersPage, catalog] = await Promise.all([
      orderApi.mine({ take: 25 }).catch(() => ({ items: [], total: 0 })),
      walletProductApi.catalog().catch(() => []),
    ])
    orders.value = ordersPage.items
    products.value = catalog
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function payOrder(id: string) {
  busy.value = true
  try {
    await orderApi.pay(id)
    notice.ok(t('wallet.noticeOrderPaid'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function buyResupply(provider: 'paddle' | 'afdian') {
  busy.value = true
  try {
    const res =
      provider === 'paddle'
        ? await walletProductApi.checkoutPaddle()
        : await walletProductApi.checkoutAfdian()
    if (res.checkout_url) window.open(res.checkout_url, '_blank', 'noopener')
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
    <PageHeader :title="t('wallet.ordersTitle')" :description="t('wallet.ordersDescription')" />
    <WalletNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2, 2]" header />

    <div v-else class="space-y-6">
      <ConsolePanel v-if="products.length" :title="t('wallet.productsTitle')">
        <div class="grid gap-3 md:grid-cols-2">
          <div v-for="prod in products" :key="prod.key" class="rounded-chip bg-raised px-4 py-3">
            <p class="text-xs font-medium text-base-content">{{ prod.display_name }}</p>
            <p class="font-mono text-2xs text-faint">{{ prod.identifier }} · {{ prod.currency }}</p>
            <div class="mt-3 flex gap-2">
              <button
                type="button"
                class="btn btn-outline btn-xs"
                :disabled="busy"
                @click="buyResupply('paddle')"
              >
                Paddle
              </button>
              <button
                type="button"
                class="btn btn-outline btn-xs"
                :disabled="busy"
                @click="buyResupply('afdian')"
              >
                Afdian
              </button>
            </div>
          </div>
        </div>
      </ConsolePanel>

      <ConsolePanel :title="t('wallet.myOrders')">
        <div v-if="orders.length" class="space-y-2.5">
          <div
            v-for="order in orders"
            :key="order.id"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <div>
              <p class="font-mono text-base-content tabular-nums">
                {{ order.amount }} {{ order.currency }}
                <span v-if="order.product_identifier" class="ml-2 text-2xs text-dim">
                  {{ order.product_identifier }}
                </span>
              </p>
              <p class="mt-0.5 text-2xs text-faint" :title="utcStamp(order.created_at)">
                {{ order.remarks || order.id }} · {{ relative(order.created_at) }}
              </p>
            </div>
            <div class="flex items-center gap-2">
              <span class="chip tabular-nums">{{ order.status }}</span>
              <button
                v-if="order.status === 0"
                type="button"
                class="btn btn-primary btn-xs"
                :disabled="busy"
                @click="payOrder(order.id)"
              >
                {{ t('wallet.payOrder') }}
              </button>
            </div>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('wallet.noOrders') }}</p>
      </ConsolePanel>
    </div>
  </div>
</template>

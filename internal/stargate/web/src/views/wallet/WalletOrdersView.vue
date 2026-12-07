<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Receipt16, Wallet16 } from '@carbon/icons-vue'

import { orderApi, walletProductApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { WalletOrder, WalletProductSummary } from '@/lib/api/types'
import { money, relative, utcStamp } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import WalletNav from '@/components/WalletNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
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
      <ConsolePanel v-if="products.length" :icon="Wallet16" :title="t('wallet.productsTitle')">
        <div class="space-y-2">
          <div v-for="prod in products" :key="prod.key" class="row-tile flex-wrap">
            <span class="icon-tile" aria-hidden="true">
              <Wallet16 />
            </span>
            <div class="min-w-0 flex-1">
              <p class="text-[13px] font-semibold text-base-content">{{ prod.display_name }}</p>
              <p class="font-mono text-2xs text-faint">
                {{ prod.identifier }} · {{ prod.currency }}
              </p>
            </div>
            <div class="flex gap-2">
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

      <ConsolePanel :icon="Receipt16" :title="t('wallet.myOrders')">
        <div v-if="orders.length" class="space-y-2">
          <div v-for="order in orders" :key="order.id" class="row-tile flex-wrap text-xs">
            <span class="icon-tile" aria-hidden="true">
              <Receipt16 />
            </span>
            <div class="min-w-0 flex-1">
              <p class="font-mono text-base-content tabular-nums">
                {{ money(order.amount) }} {{ order.currency }}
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
        <EmptyState
          v-else
          :icon="Receipt16"
          :title="t('wallet.myOrders')"
          :body="t('wallet.noOrders')"
        />
      </ConsolePanel>
    </div>
  </div>
</template>

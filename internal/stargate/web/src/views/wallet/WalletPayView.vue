<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { Checkmark16, Receipt16, Wallet16, WarningAlt16 } from '@carbon/icons-vue'

import { orderApi, walletApi } from '@/lib/api'
import type { Wallet, WalletOrder } from '@/lib/api/types'
import { money, utcStamp } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import AppMark from '@/components/AppMark.vue'
import TextField from '@/components/TextField.vue'

const { t } = useI18n()
const route = useRoute()
const notice = useNoticeStore()

const order = ref<WalletOrder | null>(null)
const wallets = ref<Wallet[]>([])
const walletId = ref('')
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const paid = ref(false)

const orderId = computed(() => String(route.params.id ?? ''))
const selectedWallet = computed(() => wallets.value.find((wallet) => wallet.id === walletId.value))
const pockets = computed(() => selectedWallet.value?.pockets ?? [])
const appName = computed(
  () => order.value?.app?.name || order.value?.app_identifier || t('wallet.checkout.provider'),
)

const state = computed<'unpaid' | 'paid' | 'expired' | 'cancelled' | 'unknown'>(() => {
  const status = order.value?.status
  if (status === 1 || status === 3) return 'paid'
  if (status === 4) return 'expired'
  if (status === 2) return 'cancelled'
  if (status === 0) return 'unpaid'
  return 'unknown'
})

const canPay = computed(
  () => state.value === 'unpaid' && Boolean(walletId.value) && !busy.value && !paid.value,
)

/** Warn, but do not block: the API may settle from another pocket. */
const shortOnFunds = computed(() => {
  if (!order.value) return false
  const pocket = pockets.value.find((entry) => entry.currency === order.value?.currency)
  if (!pocket) return true
  return Number(pocket.available_amount) < Number(order.value.amount)
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [wire, allWallets] = await Promise.all([
      orderApi.get(orderId.value),
      walletApi
        .all()
        .catch(async () => [await walletApi.primary()])
        .catch(() => []),
    ])
    order.value = wire
    wallets.value = allWallets
    walletId.value =
      (allWallets.find((wallet) => wallet.is_default) ??
        allWallets.find((wallet) => wallet.is_primary) ??
        allWallets[0])?.id ?? ''
    paid.value = wire.status === 1 || wire.status === 3
  } catch {
    error.value = t('wallet.checkout.notFoundBody')
  } finally {
    loading.value = false
  }
}

async function pay() {
  if (!order.value || !canPay.value) return
  busy.value = true
  try {
    const updated = await orderApi.pay(order.value.id, {
      payer_wallet_id: walletId.value || undefined,
    })
    order.value = updated
    paid.value = true
    notice.ok(t('wallet.checkout.paidTitle'))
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
      :title="t('wallet.checkout.title')"
      :description="t('wallet.checkout.description')"
    />

    <LoadingSkeleton v-if="loading" :rows="3" :columns="[3, 2]" />

    <EmptyState
      v-else-if="error || !order"
      :icon="WarningAlt16"
      :title="t('wallet.checkout.notFound')"
      :body="error || t('wallet.checkout.notFoundBody')"
    />

    <div v-else class="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_340px]">
      <div class="space-y-6">
        <section class="overflow-hidden rounded-sheet bg-tint px-5 py-5 sm:px-7 sm:py-6">
          <div class="flex flex-wrap items-start justify-between gap-4">
            <div class="flex min-w-0 items-center gap-3">
              <AppMark
                :picture="order.app?.picture"
                :name="appName"
                :size="52"
                flat
              />
              <div class="min-w-0">
                <p class="truncate text-[15px] font-semibold text-base-content">{{ appName }}</p>
                <p v-if="order.developer?.publisher_name" class="mt-0.5 text-2xs text-faint">
                  {{ order.developer.publisher_name }}
                </p>
                <span v-if="order.is_system_app" class="chip mt-1.5">
                  {{ t('wallet.checkout.systemApp') }}
                </span>
              </div>
            </div>
            <span
              class="chip"
              :class="{
                'chip-active': state === 'paid',
                'bg-error/12 text-error': state === 'expired' || state === 'cancelled',
              }"
            >
              {{
                state === 'paid'
                  ? t('wallet.checkout.paidTitle')
                  : state === 'expired'
                    ? t('wallet.checkout.expiredTitle')
                    : state === 'cancelled'
                      ? t('wallet.checkout.cancelledTitle')
                      : t('wallet.checkout.unpaidTitle')
              }}
            </span>
          </div>

          <p class="mt-6 font-mono text-4xl font-semibold numeric text-primary">
            {{ money(order.amount) }}
            <span class="text-lg text-dim">{{ order.currency }}</span>
          </p>
          <p v-if="order.remarks" class="mt-2 text-xs leading-relaxed text-dim">
            {{ order.remarks }}
          </p>

          <dl class="mt-5 grid gap-x-8 gap-y-2 text-2xs sm:grid-cols-2">
            <div class="flex items-baseline justify-between gap-4">
              <dt class="text-faint">{{ t('wallet.checkout.orderId') }}</dt>
              <dd class="truncate font-mono text-dim" :title="order.id">{{ order.id }}</dd>
            </div>
            <div v-if="order.expired_at" class="flex items-baseline justify-between gap-4">
              <dt class="text-faint">{{ t('wallet.checkout.expires') }}</dt>
              <dd class="font-mono text-dim">{{ utcStamp(order.expired_at) }}</dd>
            </div>
          </dl>
        </section>

        <ConsolePanel
          v-if="order.items?.length"
          :icon="Receipt16"
          :title="t('wallet.checkout.itemsTitle')"
        >
          <div class="space-y-2">
            <div
              v-for="item in order.items"
              :key="item.id"
              class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-3.5 py-3"
            >
              <div class="min-w-0">
                <p class="truncate font-mono text-xs text-base-content">
                  {{ item.product_identifier }}
                </p>
                <p class="mt-0.5 text-2xs text-faint">
                  {{ item.quantity }} × {{ money(item.unit_price) }} {{ item.currency }}
                </p>
              </div>
              <span class="font-mono text-xs numeric text-dim">
                {{ money(Number(item.unit_price) * item.quantity) }} {{ item.currency }}
              </span>
            </div>
          </div>
        </ConsolePanel>
      </div>

      <div class="space-y-6">
        <ConsolePanel :icon="Wallet16" :title="t('wallet.checkout.payFrom')">
          <div v-if="paid" class="note note-success flex items-start gap-2">
            <Checkmark16 class="mt-0.5 shrink-0" aria-hidden="true" />
            <span>{{ t('wallet.checkout.paidBody') }}</span>
          </div>

          <template v-else-if="state === 'unpaid'">
            <TextField
              id="checkout-wallet"
              v-model="walletId"
              as="select"
              :label="t('wallet.checkout.wallet')"
            >
              <option v-for="wallet in wallets" :key="wallet.id" :value="wallet.id">
                {{ wallet.name }}
              </option>
            </TextField>

            <div v-if="pockets.length" class="mt-3 space-y-1.5">
              <div
                v-for="pocket in pockets"
                :key="pocket.id"
                class="flex items-baseline justify-between gap-3 rounded-chip bg-raised px-3 py-2"
              >
                <span class="text-2xs text-faint">{{ pocket.currency }}</span>
                <span class="font-mono text-xs numeric text-dim">
                  {{ money(pocket.available_amount) }}
                </span>
              </div>
            </div>
            <EmptyState
              v-else
              :icon="Wallet16"
              :title="t('wallet.checkout.payFrom')"
              :body="t('wallet.checkout.noWalletBody')"
            />

            <p v-if="shortOnFunds" class="note note-warning mt-3 text-2xs">
              {{ t('wallet.checkout.shortOnFunds') }}
            </p>

            <button
              type="button"
              class="btn btn-primary mt-4 w-full"
              :disabled="!canPay"
              @click="pay"
            >
              {{
                busy
                  ? t('common.loading')
                  : t('wallet.checkout.payAction', {
                      amount: money(order.amount),
                      currency: order.currency,
                    })
              }}
            </button>
            <p class="mt-3 text-2xs leading-relaxed text-faint">
              {{ t('wallet.checkout.providerNote') }}
            </p>
          </template>

          <p v-else class="text-xs leading-relaxed text-dim">
            {{
              state === 'expired'
                ? t('wallet.checkout.expiredBody')
                : t('wallet.checkout.cancelledBody')
            }}
          </p>
        </ConsolePanel>
      </div>
    </div>
  </div>
</template>

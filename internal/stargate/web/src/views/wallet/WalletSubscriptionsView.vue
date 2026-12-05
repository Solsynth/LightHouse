<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { subscriptionApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { BillingRecord, Subscription, SubscriptionDefinition } from '@/lib/api/types'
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

const mine = ref<Subscription[]>([])
const catalog = ref<SubscriptionDefinition[]>([])
const pending = ref<Subscription[]>([])
const billing = ref<BillingRecord[]>([])

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [mySubs, cat, pend, billPage] = await Promise.all([
      subscriptionApi.mine().catch(() => []),
      subscriptionApi.catalog().catch(() => []),
      subscriptionApi.pendingActivations().catch(() => []),
      subscriptionApi.billing({ take: 20 }).catch(() => ({ items: [], total: 0 })),
    ])
    mine.value = mySubs
    catalog.value = cat
    pending.value = pend
    billing.value = billPage.items
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function cancelSub(identifier: string) {
  busy.value = true
  try {
    await subscriptionApi.cancel(identifier)
    notice.ok(t('wallet.noticeSubCancelled'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function activatePending(sub: Subscription) {
  if (!sub.group_identifier) return
  busy.value = true
  try {
    await subscriptionApi.activateGroup(sub.group_identifier, sub.id)
    notice.ok(t('wallet.noticeSubActivated'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function startCheckout(identifier: string, provider: 'paddle' | 'afdian') {
  busy.value = true
  try {
    const res =
      provider === 'paddle'
        ? await subscriptionApi.checkoutPaddle(identifier)
        : await subscriptionApi.checkoutAfdian(identifier)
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
    <PageHeader
      :title="t('wallet.subscriptionsTitle')"
      :description="t('wallet.subscriptionsDescription')"
    />
    <WalletNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="4" :columns="[3, 2, 2]" header />

    <div v-else class="space-y-6">
      <ConsolePanel :title="t('wallet.mySubscriptions')">
        <div v-if="mine.length" class="space-y-2.5">
          <div
            v-for="sub in mine"
            :key="sub.id"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <div>
              <div class="flex items-center gap-2">
                <span class="font-mono font-medium text-base-content">{{ sub.identifier }}</span>
                <span class="chip">{{ sub.is_active ? t('wallet.active') : t('wallet.inactive') }}</span>
                <span v-if="sub.is_free_trial" class="chip">{{ t('wallet.trial') }}</span>
              </div>
              <p class="mt-1 text-2xs text-faint">
                {{ sub.payment_method }} · {{ sub.base_price }}
                <template v-if="sub.ended_at">
                  · {{ t('wallet.ends') }}: {{ relative(sub.ended_at) }}
                </template>
              </p>
            </div>
            <button
              v-if="sub.is_active"
              type="button"
              class="btn btn-ghost btn-xs text-error"
              :disabled="busy"
              @click="cancelSub(sub.identifier)"
            >
              {{ t('wallet.cancelSub') }}
            </button>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('wallet.noSubscriptions') }}</p>
      </ConsolePanel>

      <ConsolePanel v-if="pending.length" :title="t('wallet.pendingActivations')">
        <div class="space-y-2">
          <div
            v-for="sub in pending"
            :key="sub.id"
            class="flex flex-wrap items-center justify-between gap-3 rounded-chip bg-raised px-4 py-3 text-xs"
          >
            <span class="font-mono text-base-content">{{ sub.identifier }}</span>
            <button
              v-if="sub.group_identifier"
              type="button"
              class="btn btn-primary btn-xs"
              :disabled="busy"
              @click="activatePending(sub)"
            >
              {{ t('wallet.activate') }}
            </button>
          </div>
        </div>
      </ConsolePanel>

      <ConsolePanel :title="t('wallet.catalogTitle')">
        <div v-if="catalog.length" class="grid gap-3 md:grid-cols-2">
          <div
            v-for="item in catalog"
            :key="item.identifier"
            class="rounded-chip bg-raised px-4 py-3.5"
          >
            <div class="flex items-start justify-between gap-2">
              <div>
                <p class="text-xs font-medium text-base-content">{{ item.display_name }}</p>
                <p class="font-mono text-2xs text-faint">{{ item.identifier }}</p>
              </div>
              <span class="font-mono text-xs text-primary tabular-nums">
                {{ item.base_price }} {{ item.currency }}
              </span>
            </div>
            <div class="mt-3 flex flex-wrap gap-2">
              <button
                type="button"
                class="btn btn-outline btn-xs"
                :disabled="busy"
                @click="startCheckout(item.identifier, 'paddle')"
              >
                Paddle
              </button>
              <button
                type="button"
                class="btn btn-outline btn-xs"
                :disabled="busy"
                @click="startCheckout(item.identifier, 'afdian')"
              >
                Afdian
              </button>
            </div>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('wallet.noCatalog') }}</p>
      </ConsolePanel>

      <ConsolePanel :title="t('wallet.billingTitle')">
        <div v-if="billing.length" class="space-y-2">
          <div
            v-for="rec in billing"
            :key="rec.id"
            class="flex flex-wrap items-center justify-between gap-2 rounded-chip bg-raised px-4 py-2.5 text-xs"
          >
            <div>
              <span class="font-mono text-base-content">{{ rec.provider }}</span>
              <span class="ml-2 text-2xs text-dim">{{ rec.product_identifier || rec.external_id }}</span>
            </div>
            <span class="text-2xs text-faint" :title="utcStamp(rec.created_at)">
              {{ relative(rec.created_at) }}
            </span>
          </div>
        </div>
        <p v-else class="text-xs text-faint">{{ t('wallet.noBilling') }}</p>
      </ConsolePanel>
    </div>
  </div>
</template>

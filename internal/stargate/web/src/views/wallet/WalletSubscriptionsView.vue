<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Calendar16, Gift16, Receipt16 } from '@carbon/icons-vue'

import { subscriptionApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { BillingRecord, Subscription } from '@/lib/api/types'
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

const mine = ref<Subscription[]>([])
const pending = ref<Subscription[]>([])
const billing = ref<BillingRecord[]>([])

/**
 * The server keeps `is_active` set until a renewal or expiry job runs, so an
 * `ended_at` in the past is the real answer. A subscription that has lapsed is
 * expired even when the flag still says active.
 */
function isExpired(sub: Subscription): boolean {
  return Boolean(sub.ended_at && new Date(sub.ended_at).getTime() <= Date.now())
}

function state(sub: Subscription): 'expired' | 'active' | 'inactive' {
  if (isExpired(sub)) return 'expired'
  return sub.is_active ? 'active' : 'inactive'
}

function stateLabel(sub: Subscription): string {
  const value = state(sub)
  if (value === 'expired') return t('common.expired')
  if (value === 'active') return t('wallet.active')
  return t('wallet.inactive')
}

/**
 * Cancelling ends the renewal, not the access that has already been paid for.
 * A subscription that never renews has nothing to cancel; it simply ends.
 */
function canCancel(sub: Subscription): boolean {
  return state(sub) === 'active' && Boolean(sub.is_auto_renewal)
}

function endDate(sub: Subscription): string {
  return sub.ended_at ? utcStamp(sub.ended_at).slice(0, 10) : '—'
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [mySubs, pend, billPage] = await Promise.all([
      subscriptionApi.mine().catch(() => []),
      subscriptionApi.pendingActivations().catch(() => []),
      subscriptionApi.billing({ take: 20 }).catch(() => ({ items: [], total: 0 })),
    ])
    mine.value = mySubs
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
      <ConsolePanel :icon="Calendar16" :title="t('wallet.mySubscriptions')">
        <div v-if="mine.length" class="space-y-2">
          <div v-for="sub in mine" :key="sub.id" class="row-tile flex-wrap text-xs">
            <span class="icon-tile" aria-hidden="true">
              <Calendar16 />
            </span>
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <span class="font-mono font-medium text-base-content">{{ sub.identifier }}</span>
                <span
                  class="chip"
                  :class="{
                    'chip-active': state(sub) === 'active',
                    'bg-error/12 text-error': state(sub) === 'expired',
                  }"
                >
                  {{ stateLabel(sub) }}
                </span>
                <span v-if="sub.is_free_trial" class="chip">{{ t('wallet.trial') }}</span>
                <span v-if="sub.is_auto_renewal" class="chip">{{ t('wallet.autoRenew') }}</span>
              </div>
              <p class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-2xs text-faint">
                <span>{{ sub.payment_method }}</span>
                <span class="font-mono text-dim">{{ money(sub.base_price) }}</span>
                <span>
                  {{ t(isExpired(sub) ? 'wallet.ended' : 'wallet.ends') }}:
                  {{ endDate(sub) }}
                </span>
              </p>
            </div>
            <button
              v-if="canCancel(sub)"
              type="button"
              class="btn btn-ghost btn-xs text-error"
              :disabled="busy"
              @click="cancelSub(sub.identifier)"
            >
              {{ t('wallet.cancelSub') }}
            </button>
          </div>
        </div>
        <EmptyState
          v-else
          :icon="Calendar16"
          :title="t('wallet.mySubscriptions')"
          :body="t('wallet.noSubscriptions')"
        />
      </ConsolePanel>

      <ConsolePanel v-if="pending.length" :icon="Gift16" :title="t('wallet.pendingActivations')">
        <div class="space-y-2">
          <div v-for="sub in pending" :key="sub.id" class="row-tile flex-wrap text-xs">
            <span class="icon-tile" aria-hidden="true">
              <Gift16 />
            </span>
            <span class="min-w-0 flex-1 font-mono text-base-content">{{ sub.identifier }}</span>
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

      <ConsolePanel :icon="Receipt16" :title="t('wallet.billingTitle')">
        <div v-if="billing.length" class="space-y-2">
          <div v-for="rec in billing" :key="rec.id" class="row-tile flex-wrap text-xs">
            <span class="icon-tile" aria-hidden="true">
              <Receipt16 />
            </span>
            <div class="min-w-0 flex-1">
              <span class="font-mono text-base-content">{{ rec.provider }}</span>
              <span class="ml-2 text-2xs text-dim">
                {{ rec.product_identifier || rec.external_id }}
              </span>
            </div>
            <span class="text-2xs text-faint" :title="utcStamp(rec.created_at)">
              {{ relative(rec.created_at) }}
            </span>
          </div>
        </div>
        <EmptyState
          v-else
          :icon="Receipt16"
          :title="t('wallet.billingTitle')"
          :body="t('wallet.noBilling')"
        />
      </ConsolePanel>
    </div>
  </div>
</template>

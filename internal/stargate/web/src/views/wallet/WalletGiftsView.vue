<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Gift16 } from '@carbon/icons-vue'

import { subscriptionApi } from '@/lib/api'
import { StargateError } from '@/lib/api/client'
import type { GiftCheckResponse, SubscriptionGift } from '@/lib/api/types'
import { relative, utcStamp } from '@/lib/format'
import { useNoticeStore } from '@/stores/notice'
import PageHeader from '@/components/PageHeader.vue'
import WalletNav from '@/components/WalletNav.vue'
import ConsolePanel from '@/components/ConsolePanel.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingSkeleton from '@/components/LoadingSkeleton.vue'
import TextField from '@/components/TextField.vue'
import CopyButton from '@/components/CopyButton.vue'

const { t } = useI18n()
const notice = useNoticeStore()

const loading = ref(true)
const busy = ref(false)
const error = ref('')

const sent = ref<SubscriptionGift[]>([])
const received = ref<SubscriptionGift[]>([])
const giftCode = ref('')
const checkResult = ref<GiftCheckResponse | null>(null)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [s, r] = await Promise.all([
      subscriptionApi.giftsSent().catch(() => []),
      subscriptionApi.giftsReceived().catch(() => []),
    ])
    sent.value = s
    received.value = r
  } catch (caught) {
    error.value = caught instanceof StargateError ? caught.message : t('errors.requestFailed')
  } finally {
    loading.value = false
  }
}

async function checkGift() {
  if (!giftCode.value.trim()) return
  busy.value = true
  try {
    checkResult.value = await subscriptionApi.checkGift(giftCode.value.trim())
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function redeemGift() {
  if (!giftCode.value.trim()) return
  busy.value = true
  try {
    await subscriptionApi.redeemGift(giftCode.value.trim())
    giftCode.value = ''
    checkResult.value = null
    notice.ok(t('wallet.noticeGiftRedeemed'))
    await load()
  } catch (caught) {
    notice.fail(caught instanceof Error ? caught.message : t('errors.requestFailed'))
  } finally {
    busy.value = false
  }
}

async function cancelGift(id: string) {
  busy.value = true
  try {
    await subscriptionApi.cancelGift(id)
    notice.ok(t('wallet.noticeGiftCancelled'))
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
    <PageHeader :title="t('wallet.giftsTitle')" :description="t('wallet.giftsDescription')" />
    <WalletNav />

    <p v-if="error" class="note note-error mb-4">{{ error }}</p>
    <LoadingSkeleton v-if="loading" :rows="3" :columns="[3, 2]" />

    <div v-else class="space-y-6">
      <ConsolePanel :icon="Gift16" :title="t('wallet.redeemGiftTitle')">
        <form class="flex flex-wrap items-end gap-3" @submit.prevent="redeemGift">
          <TextField
            id="gift-code"
            v-model="giftCode"
            root-class="min-w-[240px] flex-1"
            :label="t('wallet.giftCode')"
            control-class="font-mono"
          />
          <button
            type="button"
            class="btn btn-outline btn-field"
            :disabled="busy || !giftCode.trim()"
            @click="checkGift"
          >
            {{ t('wallet.checkGift') }}
          </button>
          <button
            type="submit"
            class="btn btn-primary btn-field"
            :disabled="busy || !giftCode.trim()"
          >
            {{ t('wallet.redeemGift') }}
          </button>
        </form>
        <div v-if="checkResult" class="mt-3 rounded-chip bg-raised px-3.5 py-2.5 text-xs">
          <p class="font-mono text-base-content">{{ checkResult.subscription_identifier }}</p>
          <p class="mt-0.5 text-2xs" :class="checkResult.can_redeem ? 'text-success' : 'text-error'">
            {{ checkResult.can_redeem ? t('wallet.canRedeem') : checkResult.error }}
          </p>
        </div>
      </ConsolePanel>

      <div class="grid items-start gap-6 lg:grid-cols-2">
        <ConsolePanel :icon="Gift16" :title="t('wallet.giftsSentTitle')">
          <div v-if="sent.length" class="space-y-2">
            <div v-for="gift in sent" :key="gift.id" class="row-tile text-xs">
              <span class="icon-tile" aria-hidden="true">
                <Gift16 />
              </span>
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-1.5">
                  <span class="truncate font-mono text-base-content">{{ gift.gift_code }}</span>
                  <CopyButton :value="gift.gift_code" />
                </div>
                <p class="text-2xs text-faint">
                  {{ gift.subscription_identifier }} · {{ relative(gift.created_at) }}
                </p>
              </div>
              <button
                type="button"
                class="btn btn-ghost btn-xs text-error"
                :disabled="busy"
                @click="cancelGift(gift.id)"
              >
                {{ t('common.cancel') }}
              </button>
            </div>
          </div>
          <EmptyState
            v-else
            :icon="Gift16"
            :title="t('wallet.giftsSentTitle')"
            :body="t('wallet.noGiftsSent')"
          />
        </ConsolePanel>

        <ConsolePanel :icon="Gift16" :title="t('wallet.giftsReceivedTitle')">
          <div v-if="received.length" class="space-y-2">
            <div v-for="gift in received" :key="gift.id" class="row-tile text-xs">
              <span class="icon-tile" aria-hidden="true">
                <Gift16 />
              </span>
              <div class="min-w-0 flex-1">
                <p class="font-mono text-base-content">{{ gift.subscription_identifier }}</p>
                <p v-if="gift.message" class="mt-0.5 text-2xs text-dim">{{ gift.message }}</p>
                <p class="mt-0.5 text-2xs text-faint" :title="utcStamp(gift.created_at)">
                  {{ relative(gift.created_at) }}
                </p>
              </div>
            </div>
          </div>
          <EmptyState
            v-else
            :icon="Gift16"
            :title="t('wallet.giftsReceivedTitle')"
            :body="t('wallet.noGiftsReceived')"
          />
        </ConsolePanel>
      </div>
    </div>
  </div>
</template>

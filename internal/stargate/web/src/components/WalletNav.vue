<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'

import TabBox from '@/components/TabBox.vue'
import type { Tab } from '@/components/tab'

const { t } = useI18n()
const route = useRoute()

const tabs = computed<Tab[]>(() => [
  { key: '/wallet', to: '/wallet', label: t('walletNav.overview') },
  { key: '/wallet/subscriptions', to: '/wallet/subscriptions', label: t('walletNav.subscriptions') },
  { key: '/wallet/gifts', to: '/wallet/gifts', label: t('walletNav.gifts') },
  { key: '/wallet/orders', to: '/wallet/orders', label: t('walletNav.orders') },
  { key: '/wallet/funds', to: '/wallet/funds', label: t('walletNav.funds') },
])
</script>

<template>
  <TabBox :tabs="tabs" :active="route.path" :label="t('walletNav.aria')" />
</template>

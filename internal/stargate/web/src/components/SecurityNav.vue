<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'

import TabBox from '@/components/TabBox.vue'
import type { Tab } from '@/components/tab'
import { MODULES } from '@/lib/modules'
import { useModulesStore } from '@/stores/modules'

const { t } = useI18n()
const route = useRoute()
const modules = useModulesStore()

const allTabs = computed<Tab[]>(() => [
  { key: '/security/sessions', to: '/security/sessions', label: t('securityNav.sessions') },
  { key: '/security/devices', to: '/security/devices', label: t('securityNav.devices') },
  { key: '/security/factors', to: '/security/factors', label: t('securityNav.factors') },
  { key: '/security/passkeys', to: '/security/passkeys', label: t('securityNav.passkeys') },
  { key: '/security/keys', to: '/security/keys', label: t('securityNav.keys') },
  { key: '/security/contacts', to: '/security/contacts', label: t('securityNav.contacts') },
  {
    key: '/security/connections',
    to: '/security/connections',
    label: t('securityNav.connections'),
  },
  {
    key: '/security/preferences',
    to: '/security/preferences',
    label: t('securityNav.preferences'),
  },
  {
    key: '/security/e2ee',
    to: '/security/e2ee',
    label: t('securityNav.e2ee'),
  },
])

// Optional security tabs disappear when their serving modules are not mounted.
const tabs = computed<Tab[]>(() =>
  allTabs.value.filter((tab) => {
    if (tab.key === '/security/keys') return modules.hasAll([MODULES.keys])
    if (tab.key === '/security/e2ee') return modules.hasAll([MODULES.e2ee])
    return true
  }),
)
</script>

<template>
  <TabBox :tabs="tabs" :active="route.path" :label="t('securityNav.aria')" />
</template>

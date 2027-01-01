<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'

import { TabBox, type ConsoleTab } from '@solsynth/island-ui'
import { MODULES } from '@/lib/modules'
import { useModulesStore } from '@/stores/modules'

const { t } = useI18n()
const route = useRoute()
const modules = useModulesStore()

const tabs = computed<ConsoleTab[]>(() => {
  const list: ConsoleTab[] = [
    { key: '/account', to: '/account', label: t('accountNav.profile') },
  ]
  if (
    modules.hasAll([MODULES.accountRecords]) ||
    modules.hasAll([MODULES.progression])
  ) {
    list.push({
      key: '/account/records',
      to: '/account/records',
      label: t('accountNav.records'),
    })
  }
  if (modules.hasAll([MODULES.accountEvents])) {
    list.push({
      key: '/account/events',
      to: '/account/events',
      label: t('accountNav.events'),
    })
  }
  if (
    modules.hasAll([MODULES.nfc]) ||
    modules.hasAll([MODULES.purchases]) ||
    modules.hasAll([MODULES.rewind]) ||
    modules.hasAll([MODULES.ipCheck])
  ) {
    list.push({
      key: '/account/tools',
      to: '/account/tools',
      label: t('accountNav.tools'),
    })
  }
  return list
})
</script>

<template>
  <TabBox v-if="tabs.length > 1" :tabs="tabs" :active="route.path" :label="t('accountNav.aria')" />
</template>

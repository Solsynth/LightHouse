<script setup lang="ts">
import { computed, onMounted, watch } from 'vue'
import { useRoute } from 'vue-router'

import AppShell from './components/AppShell.vue'
import SessionGate from './components/SessionGate.vue'
import { useSessionStore } from './stores/session'

const route = useRoute()
const session = useSessionStore()

// A host opens `/preview` on its own; that surface owns the whole window and
// must not wait on (or paint) the drive's session gate.
const bare = computed(() => route.meta.bare === true)

onMounted(() => {
  if (!bare.value) void session.load()
})

watch(bare, (value) => {
  if (!value && session.state === 'loading') void session.load()
})
</script>

<template>
  <RouterView v-if="bare" />
  <SessionGate v-else>
    <AppShell />
  </SessionGate>
</template>

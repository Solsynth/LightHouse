<script setup lang="ts">
import { computed } from 'vue'

/** The catalog's own mark: a dial with one open segment and a signal dot. */
const props = withDefaults(defineProps<{ size?: number }>(), { size: 22 })

const box = computed(() => ({ width: `${props.size}px`, height: `${props.size}px` }))
</script>

<template>
  <svg :style="box" viewBox="0 0 24 24" fill="none" aria-hidden="true">
    <path
      d="M12 2.75a9.25 9.25 0 1 1-6.54 2.7"
      stroke="currentColor"
      stroke-width="2"
      stroke-linecap="round"
    />
    <circle cx="12" cy="12" r="3.4" fill="currentColor" />
  </svg>
</template>

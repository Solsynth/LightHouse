<script setup lang="ts">
import { Checkmark16, Copy16 } from '@carbon/icons-vue'
import { computed, onBeforeUnmount, ref } from 'vue'

/**
 * A compact copy chip. The label is the accessible name and tooltip naming
 * what is copied ("Copy API key"); after a successful write it swaps to a
 * checkmark and the confirmation label, then returns to rest.
 */
const props = withDefaults(
  defineProps<{
    value: string
    /** Accessible name and tooltip at rest, e.g. "Copy API key". */
    label: string
    /** Accessible name and tooltip after a successful copy. */
    copiedLabel?: string
    /** How long the confirmation stays, in milliseconds. */
    resetAfter?: number
  }>(),
  { copiedLabel: 'Copied', resetAfter: 2000 },
)

const emit = defineEmits<{ copied: [value: string] }>()

const copied = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined

const title = computed(() => (copied.value ? props.copiedLabel : props.label))

async function copy() {
  try {
    await navigator.clipboard.writeText(props.value)
    copied.value = true
    emit('copied', props.value)
    clearTimeout(timer)
    timer = window.setTimeout(() => {
      copied.value = false
    }, props.resetAfter)
  } catch {
    copied.value = false
  }
}

onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <button
    type="button"
    class="chip justify-center"
    :title="title"
    :aria-label="title"
    @click="copy"
  >
    <Checkmark16 v-if="copied" aria-hidden="true" />
    <Copy16 v-else aria-hidden="true" />
  </button>
</template>

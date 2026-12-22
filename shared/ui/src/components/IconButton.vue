<script setup lang="ts">
/**
 * Compact icon-only action for table rows, list items and toolbar headers.
 * The label is both the accessible name and the hover tooltip, so an icon
 * never stands alone without an explanation.
 */
withDefaults(
  defineProps<{
    label: string
    tone?: 'neutral' | 'danger'
    disabled?: boolean
    /** Button size tier, matching the field it sits beside. */
    size?: 'xs' | 'sm'
  }>(),
  { tone: 'neutral', size: 'xs' },
)

const emit = defineEmits<{ click: [event: MouseEvent] }>()
</script>

<template>
  <button
    type="button"
    class="btn btn-quiet px-1"
    :class="[size === 'xs' ? 'btn-xs' : 'btn-sm', tone === 'danger' ? 'hover:text-error' : '']"
    :title="label"
    :aria-label="label"
    :disabled="disabled"
    @click="emit('click', $event)"
  >
    <slot />
  </button>
</template>

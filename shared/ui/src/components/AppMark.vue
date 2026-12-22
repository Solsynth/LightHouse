<script setup lang="ts">
import { Plug16 } from '@carbon/icons-vue'
import { computed, ref } from 'vue'

/**
 * The mark for an app, service, realm or workspace: its artwork when one is
 * supplied, then a monogram of its name, then a neutral glyph. A missing or
 * broken picture never leaves a hole in a row or card.
 *
 * The caller resolves artwork to a URL (`src`); the failure latch is keyed on
 * that URL so a replaced picture gets a fresh chance to load.
 */
const props = withDefaults(
  defineProps<{
    /** Image URL, resolved by the caller. */
    src?: string | null
    name?: string
    /** Rendered box size in pixels. */
    size?: number
    /** `chip` rounds the corners, `mark` squares them, `round` is a circle. */
    shape?: 'chip' | 'mark' | 'round'
  }>(),
  { src: null, name: '', size: 44, shape: 'chip' },
)

const failedSrc = ref<string | null>(null)

const url = computed(() => (props.src && failedSrc.value !== props.src ? props.src : ''))

const monogram = computed(() => {
  const words = (props.name ?? '')
    .trim()
    .split(/[\s\-_.]+/)
    .filter(Boolean)
  if (!words.length) return ''
  if (words.length >= 2) return (words[0]!.slice(0, 1) + words[1]!.slice(0, 1)).toUpperCase()
  return words[0]!.slice(0, 2).toUpperCase()
})

const box = computed(() => ({ width: `${props.size}px`, height: `${props.size}px` }))
const corner = computed(
  () =>
    ({
      chip: 'rounded-chip',
      mark: 'rounded-mark',
      round: 'rounded-full',
    })[props.shape],
)
</script>

<template>
  <img
    v-if="url"
    :src="url"
    alt=""
    :style="box"
    class="shrink-0 object-cover"
    :class="corner"
    @error="failedSrc = src ?? null"
  />
  <span
    v-else
    :style="box"
    class="flex shrink-0 items-center justify-center bg-base-300/60 select-none"
    :class="[corner, monogram ? 'text-base-content' : 'text-faint']"
    aria-hidden="true"
  >
    <span
      v-if="monogram"
      class="font-sans font-semibold"
      :style="{ fontSize: `${Math.round(props.size * 0.36)}px` }"
    >
      {{ monogram }}
    </span>
    <Plug16 v-else />
  </span>
</template>

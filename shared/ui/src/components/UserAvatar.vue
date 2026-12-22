<script setup lang="ts">
import { User16 } from '@carbon/icons-vue'
import { computed, ref } from 'vue'

/**
 * Round identity mark. One component for people and publishers, because both
 * carry a display name and an optional picture and the two are often rendered
 * side by side in a list.
 *
 * A missing picture and a broken image both fall back to initials, and failing
 * that to a neutral glyph, so a stale file reference never leaves a hole. The
 * failure latch is keyed on the source, so a row reused for a different
 * identity retries while one that already failed never re-requests.
 */
const props = withDefaults(
  defineProps<{
    /** Image URL, resolved by the caller. */
    src?: string
    /** Name used for the accessible label and the initials fallback. */
    name?: string | null
    size?: 'xs' | 'sm' | 'md' | 'lg'
    /** Square corner for a list tile rather than a person. */
    square?: boolean
  }>(),
  { size: 'sm', square: false },
)

const failedSrc = ref<string | null>(null)

const showImage = computed(() => Boolean(props.src) && failedSrc.value !== props.src)

const box = computed(
  () =>
    ({
      xs: 'size-5 text-[9px]',
      sm: 'size-7 text-[10px]',
      md: 'size-9 text-xs',
      lg: 'size-12 text-sm',
    })[props.size],
)

const initials = computed(() =>
  (props.name ?? '')
    .trim()
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((part) => part[0]!.toUpperCase())
    .join(''),
)
</script>

<template>
  <span
    class="grid shrink-0 place-items-center overflow-hidden bg-base-300/50 select-none"
    :class="[box, square ? 'rounded-mark' : 'rounded-full', showImage ? '' : 'text-dim']"
  >
    <img
      v-if="showImage"
      :src="src"
      :alt="name ?? ''"
      class="h-full w-full object-cover"
      loading="lazy"
      decoding="async"
      @error="failedSrc = src ?? null"
    />
    <span v-else-if="initials" class="font-semibold" aria-hidden="true">{{ initials }}</span>
    <User16 v-else aria-hidden="true" />
  </span>
</template>

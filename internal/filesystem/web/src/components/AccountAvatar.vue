<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import { buildUrl } from '@/lib/api/client'
import type { AccountIdentity } from '@/lib/api/types'
import { initialOf } from '@/lib/format'

/**
 * The account's portrait, with the monogram as its resting state.
 *
 * A profile picture may carry only a Drive file id: the identity payload
 * resolves the reference for the fleet, but a deployment can answer with the
 * id alone. That reference is read through the drive's own file endpoint, not
 * the thumbnail variant — a portrait uploaded moments ago may not have a
 * generated thumbnail yet, and the thumbnail route answers 404 rather than
 * falling back to the file. Broken images latch against the URL, so a
 * refreshed identity never re-requests one that already failed.
 */
const props = withDefaults(
  defineProps<{
    identity?: AccountIdentity | null
    size?: 'sm' | 'md'
  }>(),
  { identity: null, size: 'md' },
)

const failedSrc = ref('')

const name = computed(() => props.identity?.nick || props.identity?.name || '')
const initial = computed(() => initialOf(name.value))
const src = computed(() => {
  const picture = props.identity?.picture
  if (!picture?.url && !picture?.id) return ''
  return picture.url || buildUrl(`/files/${picture.id}`)
})
const showImage = computed(() => Boolean(src.value) && failedSrc.value !== src.value)

watch(src, () => {
  failedSrc.value = ''
})
</script>

<template>
  <span
    class="grid shrink-0 place-items-center overflow-hidden rounded-full bg-base-300/70 font-semibold text-dim"
    :class="size === 'sm' ? 'size-6 text-[10px]' : 'size-7 text-2xs'"
  >
    <img
      v-if="showImage"
      :src="src"
      alt=""
      class="h-full w-full object-cover"
      loading="lazy"
      decoding="async"
      @error="failedSrc = src"
    />
    <template v-else>{{ initial }}</template>
  </span>
</template>

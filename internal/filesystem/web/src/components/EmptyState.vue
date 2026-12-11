<script setup lang="ts">
import type { Component } from 'vue'

/**
 * An empty region is an invitation, not a mood: one tinted glyph, a plain
 * sentence about what is missing, and the action that fills it. The default
 * slot holds that action, so a caller cannot leave the state without a way
 * out.
 *
 * When a body is present the title is only a caption — the location bar
 * already names the folder — so the explanation carries the weight. A title
 * without a body is the whole message and takes the primary line instead.
 */
withDefaults(
  defineProps<{
    icon?: Component
    title: string
    body?: string
  }>(),
  { icon: undefined, body: '' },
)
</script>

<template>
  <div class="m-auto flex max-w-[420px] flex-col items-center gap-3 px-5 py-10 text-center">
    <span
      v-if="icon"
      class="grid size-12 place-items-center rounded-[16px] bg-base-300/35 text-faint"
    >
      <component :is="icon" class="h-5 w-5" aria-hidden="true" />
    </span>
    <div>
      <p
        class="display-title text-[17px] leading-snug"
        :class="body ? 'text-base-content' : 'text-dim'"
      >
        {{ title }}
      </p>
      <p v-if="body" class="mx-auto mt-2 max-w-sm text-[12.5px] leading-relaxed text-faint">
        {{ body }}
      </p>
    </div>
    <div v-if="$slots.default" class="mt-2">
      <slot />
    </div>
  </div>
</template>

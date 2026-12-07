<script setup lang="ts">
import type { Component } from 'vue'

/**
 * An empty region is an invitation, not a mood: one tinted glyph, a plain
 * sentence about what is missing, and the action that fills it. The default
 * slot holds that action, so a caller cannot leave the state without a way
 * out.
 *
 * When a body is present the title is only a caption — the section header
 * already names the object — so the explanation carries the weight. A title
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
  <div class="flex flex-col items-center gap-2.5 px-5 py-7 text-center">
    <span v-if="icon" class="grid size-10 place-items-center rounded-card bg-base-300/60 text-faint">
      <component :is="icon" aria-hidden="true" />
    </span>
    <div>
      <p
        :class="
          body
            ? 'text-2xs text-faint'
            : 'text-[13px] font-semibold leading-snug text-dim'
        "
      >
        {{ title }}
      </p>
      <p v-if="body" class="mx-auto mt-1 max-w-sm text-[13px] leading-relaxed text-dim">
        {{ body }}
      </p>
    </div>
    <div v-if="$slots.default" class="mt-1">
      <slot />
    </div>
  </div>
</template>

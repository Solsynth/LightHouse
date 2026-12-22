<script setup lang="ts">
defineProps<{
  mark: string
  title: string
  note: string
}>()
</script>

<template>
  <div class="cat-entry">
    <div class="cat-entry-aside">
      <span class="cat-mark">{{ mark }}</span>
      <p>{{ note }}</p>
    </div>
    <div class="cat-entry-body">
      <h3>{{ title }}</h3>
      <slot />
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
</script>

<template>
  <div class="py-4">
    <h1 class="title text-2xl text-base-content">{{ t('notFound.title') }}</h1>
    <p class="voice mt-2">{{ t('notFound.body') }}</p>
    <div class="mt-6">
      <RouterLink to="/admin" class="btn btn-primary btn-sm">
        {{ t('app.titles.admin') }}
      </RouterLink>
    </div>
  </div>
</template>

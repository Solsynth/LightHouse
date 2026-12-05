<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'

import { useSessionStore } from '@/stores/session'
import { useNoticeStore } from '@/stores/notice'

const { t } = useI18n()
const session = useSessionStore()
const notice = useNoticeStore()
const router = useRouter()

async function signOut() {
  await session.signOut()
  notice.ok(t('app.sessionEnded'))
  await router.replace({ name: 'sign-in' })
}
</script>

<template>
  <div class="py-4">
    <h1 class="title text-2xl text-base-content">{{ t('app.titles.admin') }}</h1>
    <p class="voice mt-2">
      {{ session.account?.name ? `@${session.account.name} — ` : '' }}
      {{ t('errors.forbidden') }}
    </p>
    <div class="mt-6 flex items-center gap-3">
      <button type="button" class="btn btn-primary btn-sm" @click="signOut">
        {{ t('app.signOut') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'

import { externalSignInUrl } from '@/router'
import { useSessionStore } from '@/stores/session'
import { useNoticeStore } from '@/stores/notice'

const { t } = useI18n()
const session = useSessionStore()
const notice = useNoticeStore()
const router = useRouter()

async function signOut() {
  await session.signOut()
  notice.ok(t('app.sessionEnded'))
  window.location.assign(externalSignInUrl('/admin'))
}

async function retrySession() {
  try {
    await session.load()
    if (session.signedIn) {
      await router.replace('/admin')
    }
  } catch {}
}

function goToSignIn() {
  window.location.assign(externalSignInUrl('/admin'))
}
</script>

<template>
  <div class="py-4">
    <h1 class="title text-2xl text-base-content">{{ t('app.titles.admin') }}</h1>
    <p class="voice mt-2">
      <template v-if="session.signedIn">
        {{ session.account?.name ? `@${session.account.name} — ` : '' }}
        {{ t('errors.forbidden') }}
      </template>
      <template v-else>
        {{ t('errors.unauthenticated') }}
      </template>
    </p>
    <p v-if="session.signedIn" class="mt-2 font-mono text-2xs text-faint">
      admin.view={{ String(session.canAccessAdmin) }}
    </p>
    <div class="mt-6 flex flex-wrap items-center gap-3">
      <button v-if="session.signedIn" type="button" class="btn btn-primary btn-sm" @click="signOut">
        {{ t('app.signOut') }}
      </button>
      <template v-else>
        <button type="button" class="btn btn-primary btn-sm" @click="goToSignIn">
          {{ t('app.titles.signIn') }}
        </button>
        <button type="button" class="btn btn-outline btn-sm" @click="retrySession">
          {{ t('common.retry') }}
        </button>
      </template>
    </div>
  </div>
</template>

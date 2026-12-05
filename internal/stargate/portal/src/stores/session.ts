import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

import { onElevationRequired, request, StargateError } from '@/lib/api/client'
import type { Account, AuthChallenge, AuthIdentity } from '@/lib/api/types'

/** Shape the sudo challenge returns; only the fields the console reads. */
interface ElevationChallenge extends AuthChallenge {
  sudo_until?: string
}

interface MyPermissionsResponse {
  permissions?: string[]
  is_superuser?: boolean
  can_access_admin?: boolean
}

export const useSessionStore = defineStore('session', () => {
  const identity = ref<AuthIdentity | null>(null)
  const account = ref<Account | null>(null)
  const permissions = ref<string[]>([])
  const canAccessAdminFlag = ref<boolean | null>(null)
  const loading = ref(true)
  const elevationUntil = ref<number | null>(null)
  const elevationOpen = ref(false)
  // Bumped on every grant so views remount and re-run the action that was
  // refused, instead of asking the person to click it again.
  let settleElevation: (() => void) | null = null

  // Any gated call that comes back with AUTH_SUDO_REQUIRED opens the sheet and
  // pauses that request. The client retries it once the grant (or dismissal)
  // settles, so callers do not have to remember to check.
  onElevationRequired(
    () =>
      new Promise<void>((resolve) => {
        settleElevation = resolve
        elevationOpen.value = true
      }),
  )

  const signedIn = computed(() => identity.value !== null)
  const elevated = computed(
    () => elevationUntil.value !== null && elevationUntil.value > Date.now(),
  )

  function hasPermission(key: string): boolean {
    if (identity.value?.is_superuser === true || account.value?.is_superuser === true) return true
    for (const node of permissions.value) {
      if (node === '*' || node === key) return true
      if (node.endsWith('.*') && key.startsWith(node.slice(0, -1))) return true
    }
    return false
  }

  const canAccessAdmin = computed(() => {
    if (!signedIn.value) return false
    if (identity.value?.is_superuser === true || account.value?.is_superuser === true) return true
    if (canAccessAdminFlag.value === true) return true
    return hasPermission('admin.view')
  })

  /**
   * Resolves the current session once at boot. A 401 is the normal signed-out
   * state, so it clears the store instead of surfacing an error.
   */
  async function load() {
    loading.value = true
    try {
      identity.value = await request<AuthIdentity>('/auth/me')
      account.value = await request<Account>('/accounts/me')
      try {
        const perm = await request<MyPermissionsResponse>('/accounts/me/permissions')
        permissions.value = Array.isArray(perm.permissions) ? perm.permissions : []
        canAccessAdminFlag.value =
          typeof perm.can_access_admin === 'boolean' ? perm.can_access_admin : null
      } catch {
        permissions.value = []
        canAccessAdminFlag.value = null
      }
    } catch (error) {
      if (error instanceof StargateError && error.isUnauthenticated) {
        identity.value = null
        account.value = null
        permissions.value = []
        canAccessAdminFlag.value = null
      } else {
        throw error
      }
    } finally {
      loading.value = false
    }
  }

  /** Re-reads the account after a profile or security change. */
  async function refreshAccount() {
    if (!identity.value) return
    account.value = await request<Account>('/accounts/me')
  }

  async function signOut() {
    try {
      await request<void>('/auth/logout', { method: 'POST' })
    } finally {
      identity.value = null
      account.value = null
      permissions.value = []
      canAccessAdminFlag.value = null
      elevationUntil.value = null
    }
  }

  /** Forgets the local session after the server has already closed it. */
  function clear() {
    identity.value = null
    account.value = null
    permissions.value = []
    canAccessAdminFlag.value = null
    elevationUntil.value = null
  }

  /** Records a completed elevation so gated controls unlock immediately. */
  function noteElevation(challenge: ElevationChallenge) {
    if (challenge.sudo_until) {
      elevationUntil.value = new Date(challenge.sudo_until).getTime()
    }
    elevationOpen.value = false
    settleElevation?.()
    settleElevation = null
  }

  /** Releases a paused request when the person abandons the sheet. */
  function dismissElevation() {
    elevationOpen.value = false
    settleElevation?.()
    settleElevation = null
  }

  return {
    identity,
    account,
    permissions,
    loading,
    elevationUntil,
    elevationOpen,
    signedIn,
    elevated,
    canAccessAdmin,
    hasPermission,
    load,
    refreshAccount,
    signOut,
    clear,
    noteElevation,
    dismissElevation,
  }
})

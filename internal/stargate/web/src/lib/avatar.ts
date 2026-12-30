import { buildUrl } from '@/lib/api/client'
import type { Account } from '@/lib/api/types'

/**
 * Avatar URL for an account. A profile picture may carry only a Drive id, so
 * the canonical picture endpoint is the fallback for those references and for
 * payloads that hydrate the account without its profile. A resolved profile
 * without a picture is authoritative and stays blank.
 */
export function accountAvatar(account?: Account | null): string {
  if (!account?.name) return ''
  const canonical = buildUrl(`/accounts/${encodeURIComponent(account.name)}/picture`)
  if (account.profile?.picture) return account.profile.picture.url || canonical
  return account.profile ? '' : canonical
}

import type { SignInConfig } from '@/lib/api/types'

/** Cookie Blade risk control reads from website and API requests. */
export const CAPTCHA_COOKIE_NAME = 'CaptchaToken'

/**
 * Picks the broadest allowed cookie host (from the server's sign-in policy)
 * that covers both the redirect target and this captcha page. Returns null for
 * host-only cookies (localhost, IPs, or when no shared host exists).
 */
export function captchaCookieDomain(
  targetUri: string,
  policy: SignInConfig,
): string | null {
  if (typeof window === 'undefined') return null
  let target: URL
  try {
    target = new URL(targetUri, window.location.origin)
  } catch {
    return null
  }
  if (target.protocol !== 'http:' && target.protocol !== 'https:') return null
  const targetHost = target.hostname.toLowerCase().replace(/\.$/, '')
  const currentHost = window.location.hostname.toLowerCase().replace(/\.$/, '')
  if (!targetHost || !currentHost) return null

  const candidates = (policy.cookie_hosts ?? [])
    .map((host) => host.toLowerCase().replace(/^\.+|\.+$/g, ''))
    .filter((host) => host !== '')
    .filter(
      (host) =>
        (targetHost === host || targetHost.endsWith(`.${host}`)) &&
        (currentHost === host || currentHost.endsWith(`.${host}`)),
    )
    .sort((a, b) => a.length - b.length)

  const domain = candidates[0] ?? null
  if (!domain || domain === currentHost || !domain.includes('.')) return null
  return domain
}

/** Stores the unified captcha proof for the managed website redirect. */
export function setManagedCaptchaCookie(
  token: string,
  maxAgeSeconds: number,
  targetUri: string,
  policy: SignInConfig,
): void {
  const parts = [
    `${CAPTCHA_COOKIE_NAME}=${encodeURIComponent(token)}`,
    'Path=/',
    `Max-Age=${Math.max(1, Math.floor(maxAgeSeconds))}`,
    'SameSite=Lax',
  ]
  if (window.location.protocol === 'https:') parts.push('Secure')
  const domain = captchaCookieDomain(targetUri, policy)
  if (domain) parts.push(`Domain=${domain}`)
  document.cookie = parts.join('; ')
}

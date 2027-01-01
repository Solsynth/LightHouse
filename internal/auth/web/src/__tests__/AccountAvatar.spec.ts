import { describe, expect, it } from 'vitest'

import type { Account } from '@/lib/api/types'
import { accountAvatar } from '@/lib/avatar'

function account(overrides: Partial<Account> = {}): Account {
  return {
    id: 'account-1',
    name: 'alice',
    nick: 'Alice',
    language: 'en',
    region: 'us',
    is_superuser: false,
    perk_level: 0,
    ...overrides,
  }
}

function withProfile(picture?: { id?: string; url?: string }): Account {
  return account({
    profile: {
      id: 'profile-1',
      account_id: 'account-1',
      experience: 0,
      level: 0,
      leveling_progress: 0,
      social_credits: 0,
      social_credits_level: 0,
      picture,
    },
  })
}

describe('accountAvatar', () => {
  it('uses the canonical redirect for a profile picture with only a drive id', () => {
    expect(accountAvatar(withProfile({ id: 'file-1' }))).toBe('/api/accounts/alice/picture')
  })

  it('uses the profile URL when the reference carries one', () => {
    expect(accountAvatar(withProfile({ id: 'file-1', url: 'https://files.example/picture.png' }))).toBe(
      'https://files.example/picture.png',
    )
  })

  it('does not probe the canonical endpoint for a profile without a picture', () => {
    expect(accountAvatar(withProfile())).toBe('')
  })

  it('falls back to the canonical endpoint for profile-less payloads', () => {
    expect(accountAvatar(account())).toBe('/api/accounts/alice/picture')
  })
})

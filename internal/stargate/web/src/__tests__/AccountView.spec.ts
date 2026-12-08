import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import AccountView from '@/views/AccountView.vue'
import { i18n } from '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import type { Account } from '@/lib/api/types'

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn<() => void>(), replace: vi.fn<() => void>() }),
  RouterLink: { template: '<a><slot /></a>' },
}))

vi.mock('@/lib/api', () => ({
  accountApi: {
    updateProfile: vi.fn<() => Promise<void>>(),
    deleteAccount: vi.fn<() => Promise<void>>(),
  },
  accountRecordsApi: { credits: vi.fn<() => Promise<number | null>>().mockResolvedValue(null) },
  statusApi: { current: vi.fn<() => Promise<null>>().mockResolvedValue(null) },
}))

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

describe('AccountView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('uses the canonical picture and background endpoints when references carry only a drive id', async () => {
    const session = useSessionStore()
    session.account = account({
      profile: {
        id: 'profile-1',
        account_id: 'account-1',
        experience: 0,
        level: 0,
        leveling_progress: 0,
        social_credits: 0,
        social_credits_level: 0,
        picture: { id: 'pic-1' },
        background: { id: 'bg-1' },
      },
    })

    const wrapper = mount(AccountView, {
      global: { plugins: [i18n], stubs: { AccountNav: true, RouterLink: true } },
    })
    await flushPromises()

    const srcs = wrapper.findAll('img').map((img) => img.attributes('src'))
    expect(srcs).toContain('/api/accounts/alice/picture')
    expect(srcs).toContain('/api/accounts/alice/background')
    expect(wrapper.find('.relative.z-10').exists()).toBe(true)
  })

  it('uses the reference URL directly when present', async () => {
    const session = useSessionStore()
    session.account = account({
      profile: {
        id: 'profile-1',
        account_id: 'account-1',
        experience: 0,
        level: 0,
        leveling_progress: 0,
        social_credits: 0,
        social_credits_level: 0,
        picture: { id: 'pic-1', url: 'https://files.example/picture.png' },
      },
    })

    const wrapper = mount(AccountView, {
      global: { plugins: [i18n], stubs: { AccountNav: true, RouterLink: true } },
    })
    await flushPromises()

    const srcs = wrapper.findAll('img').map((img) => img.attributes('src'))
    expect(srcs).toContain('https://files.example/picture.png')
  })
})

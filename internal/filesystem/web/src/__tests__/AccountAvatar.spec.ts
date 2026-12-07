import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import type { AccountIdentity } from '@/lib/api/types'
import AccountAvatar from '@/components/AccountAvatar.vue'

function identity(overrides: Partial<AccountIdentity> = {}): AccountIdentity {
  return {
    id: 'account-1',
    name: 'alice',
    nick: 'Alice',
    is_superuser: false,
    ...overrides,
  }
}

describe('AccountAvatar', () => {
  it('reads a picture that carries only a drive id from the file endpoint', () => {
    const wrapper = mount(AccountAvatar, {
      props: { identity: identity({ picture: { id: 'file-1' } }) },
    })

    // The thumbnail variant answers 404 for an upload that has not produced
    // one yet, so an id-only portrait must read the file itself.
    expect(wrapper.get('img').attributes('src')).toBe('/api/files/file-1')
  })

  it('uses the resolved picture URL when the reference carries one', () => {
    const wrapper = mount(AccountAvatar, {
      props: {
        identity: identity({ picture: { id: 'file-1', url: 'https://files.example/me.png' } }),
      },
    })

    expect(wrapper.get('img').attributes('src')).toBe('https://files.example/me.png')
  })

  it('draws the monogram when the account has no picture', () => {
    const wrapper = mount(AccountAvatar, { props: { identity: identity() } })

    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.text()).toBe('A')
  })

  it('falls back to the monogram once a picture fails to load', async () => {
    const wrapper = mount(AccountAvatar, {
      props: { identity: identity({ picture: { id: 'file-1' } }) },
    })

    await wrapper.get('img').trigger('error')

    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.text()).toBe('A')
  })
})

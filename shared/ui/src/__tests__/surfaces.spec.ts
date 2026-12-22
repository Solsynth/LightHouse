import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import AppMark from '../components/AppMark.vue'
import UserAvatar from '../components/UserAvatar.vue'
import ConsolePanel from '../components/ConsolePanel.vue'
import EmptyState from '../components/EmptyState.vue'
import LoadingSkeleton from '../components/LoadingSkeleton.vue'
import PageHeader from '../components/PageHeader.vue'

describe('ConsolePanel', () => {
  it('groups a body under its header, note and footer', () => {
    const wrapper = mount(ConsolePanel, {
      props: { title: 'Sign-in factors', description: 'What can open this account', note: '3 active' },
      slots: { default: '<p>Body</p>', footer: '<span>Footer</span>' },
    })
    expect(wrapper.find('h2').text()).toBe('Sign-in factors')
    expect(wrapper.text()).toContain('What can open this account')
    expect(wrapper.text()).toContain('3 active')
    expect(wrapper.text()).toContain('Body')
    expect(wrapper.text()).toContain('Footer')
    expect(wrapper.classes()).toContain('bg-base-200/50')
  })

  it('drops the header when nothing heads the panel and tints danger panels', () => {
    const wrapper = mount(ConsolePanel, { props: { tone: 'danger', flush: true }, slots: { default: 'Bare' } })
    expect(wrapper.find('header').exists()).toBe(false)
    expect(wrapper.classes()).toContain('bg-error/8')
    expect(wrapper.find('section > div').classes()).not.toContain('px-6')
  })
})

describe('PageHeader', () => {
  it('renders one page title, its explanation and the action slot', () => {
    const wrapper = mount(PageHeader, {
      props: { title: 'Storage', description: 'Where your files live.' },
      slots: { actions: '<button>New pool</button>', meta: '<span>Updated now</span>' },
    })
    expect(wrapper.findAll('h1')).toHaveLength(1)
    expect(wrapper.find('h1').text()).toBe('Storage')
    expect(wrapper.find('.voice').text()).toBe('Where your files live.')
    expect(wrapper.text()).toContain('New pool')
    expect(wrapper.text()).toContain('Updated now')
  })
})

describe('EmptyState', () => {
  it('treats a title alone as the message and a title with a body as its caption', () => {
    const solo = mount(EmptyState, { props: { title: 'No devices yet' } })
    expect(solo.find('p').classes()).toContain('text-dim')

    const explained = mount(EmptyState, {
      props: { title: 'No releases', body: 'Publish a version to see it here.' },
      slots: { default: '<button>New release</button>' },
    })
    const paragraphs = explained.findAll('p')
    expect(paragraphs[0]!.classes()).toContain('text-2xs')
    expect(paragraphs[1]!.text()).toBe('Publish a version to see it here.')
    expect(explained.find('button').text()).toBe('New release')
  })
})

describe('LoadingSkeleton', () => {
  it('draws hidden bars in the requested shape', () => {
    const table = mount(LoadingSkeleton, {
      props: { rows: 3, columns: [3, 1], header: true },
    })
    const bars = table.findAll('.skeleton')
    expect(bars).toHaveLength(2 + 3 * 2)
    expect(bars.every((bar) => bar.attributes('aria-hidden') === 'true')).toBe(true)
    expect(bars[0]!.attributes('style')).toContain('width: 75%')
    expect(bars[1]!.attributes('style')).toContain('width: 25%')

    const rows = mount(LoadingSkeleton, { props: { variant: 'rows', rows: 2 } })
    expect(rows.findAll('.skeleton')).toHaveLength(2 * 4)
    const feed = mount(LoadingSkeleton, { props: { variant: 'feed', rows: 2 } })
    expect(feed.findAll('.skeleton')).toHaveLength(2 * 5)
  })
})

describe('identity marks', () => {
  it('falls back to initials and retries when the picture changes', async () => {
    const wrapper = mount(UserAvatar, {
      props: { name: 'ada lovelace', src: '/ada.png', size: 'lg' },
    })
    expect(wrapper.classes()).toContain('size-12')
    expect(wrapper.find('img').attributes('alt')).toBe('ada lovelace')
    await wrapper.find('img').trigger('error')
    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.text()).toBe('AL')

    await wrapper.setProps({ src: '/ada-2.png' })
    expect(wrapper.find('img').exists()).toBe(true)
  })

  it('draws a monogram or neutral glyph for app marks', () => {
    expect(mount(AppMark, { props: { name: 'Solar Drive' } }).text()).toBe('SD')
    expect(mount(AppMark, { props: { name: 'orbit' } }).text()).toBe('OR')
    const bare = mount(AppMark, { props: { shape: 'round', size: 24 } })
    expect(bare.find('span').classes()).toContain('rounded-full')
    expect(bare.find('span').attributes('style')).toContain('width: 24px')
    expect(bare.find('svg').exists()).toBe(true)
  })
})

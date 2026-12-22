import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import ConfirmAction from '../components/ConfirmAction.vue'
import CopyButton from '../components/CopyButton.vue'
import IconButton from '../components/IconButton.vue'
import StatusNotice from '../components/StatusNotice.vue'

describe('ConfirmAction', () => {
  const props = { title: 'Delete key', body: 'Requests using it will stop working.', action: 'Delete' }

  it('opens as a labelled modal dialog', () => {
    const wrapper = mount(ConfirmAction, { props })
    const dialog = wrapper.find('dialog')
    expect(dialog.exists()).toBe(true)
    expect(dialog.attributes('aria-modal')).toBe('true')
    expect(dialog.attributes('aria-label')).toBe('Delete key')
    expect(wrapper.find('h2').text()).toContain('Delete key')
    expect(dialog.classes()).toContain('modal-open')
  })

  it('emits confirm and cancel from its footer', async () => {
    const wrapper = mount(ConfirmAction, { props: { ...props, tone: 'error' } })
    const buttons = wrapper.findAll('footer button')
    expect(buttons[0]!.text()).toBe('Cancel')
    expect(buttons[1]!.text()).toBe('Delete')
    expect(buttons[1]!.classes()).toContain('btn-error')
    await buttons[0]!.trigger('click')
    await buttons[1]!.trigger('click')
    expect(wrapper.emitted('cancel')).toHaveLength(1)
    expect(wrapper.emitted('confirm')).toHaveLength(1)
  })

  it('disables both actions while busy and shows the working label', () => {
    const wrapper = mount(ConfirmAction, {
      props: { ...props, busy: true, cancelLabel: '取消', workingLabel: '删除中…' },
    })
    const buttons = wrapper.findAll('footer button')
    expect(buttons.every((button) => button.attributes('disabled') !== undefined)).toBe(true)
    expect(buttons[0]!.text()).toBe('取消')
    expect(buttons[1]!.text()).toBe('删除中…')
  })
})

describe('StatusNotice', () => {
  it('renders items with outcome roles and emits dismiss by id', async () => {
    const wrapper = mount(StatusNotice, {
      props: {
        dismissLabel: '关闭',
        items: [
          { id: 'a', tone: 'success', message: 'Saved' },
          { id: 'b', tone: 'error', message: 'Upload failed' },
        ],
      },
    })
    const items = wrapper.findAll('[role="status"], [role="alert"]')
    expect(items).toHaveLength(2)
    expect(items[0]!.attributes('role')).toBe('status')
    expect(items[0]!.text()).toContain('OK')
    expect(items[1]!.attributes('role')).toBe('alert')
    expect(items[1]!.text()).toContain('ERROR')
    const close = items[1]!.find('button')
    expect(close.attributes('aria-label')).toBe('关闭')
    await close.trigger('click')
    expect(wrapper.emitted('dismiss')).toEqual([['b']])
  })
})

describe('CopyButton', () => {
  it('confirms a copy, announces it, and returns to rest', async () => {
    vi.useFakeTimers()
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })
    const wrapper = mount(CopyButton, {
      props: { value: 'sk_live_123', label: 'Copy API key', copiedLabel: '已复制', resetAfter: 1500 },
    })
    expect(wrapper.attributes('aria-label')).toBe('Copy API key')
    await wrapper.trigger('click')
    await Promise.resolve()
    await Promise.resolve()
    expect(writeText).toHaveBeenCalledWith('sk_live_123')
    expect(wrapper.emitted('copied')).toEqual([['sk_live_123']])
    expect(wrapper.attributes('aria-label')).toBe('已复制')
    vi.advanceTimersByTime(1500)
    await Promise.resolve()
    expect(wrapper.attributes('aria-label')).toBe('Copy API key')
    vi.useRealTimers()
  })

  it('stays at rest when the clipboard refuses', async () => {
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: vi.fn().mockRejectedValue(new Error('denied')) },
      configurable: true,
    })
    const wrapper = mount(CopyButton, { props: { value: 'x', label: 'Copy value' } })
    await wrapper.trigger('click')
    await Promise.resolve()
    await Promise.resolve()
    expect(wrapper.attributes('aria-label')).toBe('Copy value')
    expect(wrapper.emitted('copied')).toBeUndefined()
  })
})

describe('IconButton', () => {
  it('names itself for pointer and assistive users and emits clicks', async () => {
    const wrapper = mount(IconButton, {
      props: { label: 'Remove factor', tone: 'danger', size: 'sm' },
      slots: { default: '<svg />' },
    })
    expect(wrapper.attributes('aria-label')).toBe('Remove factor')
    expect(wrapper.attributes('title')).toBe('Remove factor')
    expect(wrapper.classes()).toContain('btn-sm')
    expect(wrapper.classes()).toContain('hover:text-error')
    await wrapper.trigger('click')
    expect(wrapper.emitted('click')).toHaveLength(1)
  })
})

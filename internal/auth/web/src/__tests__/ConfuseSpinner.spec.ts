import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'

import ConfuseSpinner from '@/components/ConfuseSpinner.vue'

describe('ConfuseSpinner', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('cycles 0.o -> o.0 -> 0.o at the configured speed', async () => {
    const wrapper = mount(ConfuseSpinner, {
      props: { text: '0.o o.0', speed: 5 },
    })

    expect(wrapper.text()).toBe('0.o')

    await vi.advanceTimersByTimeAsync(200)
    expect(wrapper.text()).toBe('o.0')

    await vi.advanceTimersByTimeAsync(200)
    expect(wrapper.text()).toBe('0.o')

    wrapper.unmount()
  })

  it('stays on the first frame when paused', async () => {
    const wrapper = mount(ConfuseSpinner, {
      props: { text: '0.o o.0', speed: 5, paused: true },
    })

    expect(wrapper.text()).toBe('0.o')
    await vi.advanceTimersByTimeAsync(600)
    expect(wrapper.text()).toBe('0.o')

    wrapper.unmount()
  })

  it('supports reverse direction', async () => {
    const wrapper = mount(ConfuseSpinner, {
      props: { text: 'a b c', speed: 10, direction: 'reverse' },
    })

    expect(wrapper.text()).toBe('a')
    await vi.advanceTimersByTimeAsync(100)
    expect(wrapper.text()).toBe('c')
    await vi.advanceTimersByTimeAsync(100)
    expect(wrapper.text()).toBe('b')

    wrapper.unmount()
  })
})

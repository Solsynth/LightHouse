import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { defineComponent } from 'vue'

import TabBox from '../components/TabBox.vue'

const LinkStub = defineComponent({
  props: { to: { type: String, default: '' } },
  template: '<a :href="to"><slot /></a>',
})

const tabs = [
  { key: 'overview', label: 'Overview' },
  { key: 'releases', label: 'Releases', to: '/releases' },
]

describe('TabBox', () => {
  it('renders local tabs as pressed toggle buttons and emits selection', async () => {
    const wrapper = mount(TabBox, {
      props: { tabs, active: 'overview', label: 'Sections', linkComponent: LinkStub },
    })
    const nav = wrapper.find('nav')
    expect(nav.attributes('aria-label')).toBe('Sections')
    const button = wrapper.find('button')
    expect(button.text()).toBe('Overview')
    expect(button.attributes('aria-pressed')).toBe('true')
    await wrapper.findAll('button')[0]!.trigger('click')
    expect(wrapper.emitted('select')).toEqual([['overview']])
  })

  it('renders route tabs through the supplied link component', () => {
    const wrapper = mount(TabBox, {
      props: { tabs, active: 'releases', label: 'Sections', linkComponent: LinkStub },
    })
    const link = wrapper.find('a')
    expect(link.attributes('href')).toBe('/releases')
    expect(link.attributes('aria-current')).toBe('page')
    expect(link.classes()).toContain('bg-raised')
    expect(wrapper.find('button').classes()).not.toContain('bg-raised')
  })

  it('carries the bottom rhythm unless flush', () => {
    const spaced = mount(TabBox, {
      props: { tabs: [tabs[0]!], active: 'overview', label: 'Sections', linkComponent: LinkStub },
    })
    expect(spaced.find('nav').classes()).toContain('mb-6')
    const flush = mount(TabBox, {
      props: { tabs: [tabs[0]!], active: 'overview', label: 'Sections', flush: true, linkComponent: LinkStub },
    })
    expect(flush.find('nav').classes()).not.toContain('mb-6')
  })
})

import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import TextField from '../components/TextField.vue'

describe('TextField', () => {
  it('floats the caption once it has a value and emits through v-model', async () => {
    const wrapper = mount(TextField, { props: { label: 'Name', modelValue: '' } })
    expect(wrapper.classes()).not.toContain('is-floated')
    await wrapper.find('input').setValue('Ada')
    expect(wrapper.classes()).toContain('is-floated')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual(['Ada'])
  })

  it('forwards attributes to the control rather than the wrapper', () => {
    const wrapper = mount(TextField, {
      props: { label: 'Email' },
      attrs: { 'aria-label': 'Email address', inputmode: 'email', name: 'email' },
    })
    expect(wrapper.attributes('aria-label')).toBeUndefined()
    const input = wrapper.find('input')
    expect(input.attributes('aria-label')).toBe('Email address')
    expect(input.attributes('inputmode')).toBe('email')
    expect(input.attributes('name')).toBe('email')
  })

  it('keeps the caller id and points its caption at the control', () => {
    const wrapper = mount(TextField, { props: { label: 'Workspace' }, attrs: { id: 'workspace' } })
    expect(wrapper.find('input').attributes('id')).toBe('workspace')
    expect(wrapper.find('label').attributes('for')).toBe('workspace')
  })

  it('marks invalid fields and tones the hint', () => {
    const wrapper = mount(TextField, {
      props: { label: 'Slug', invalid: true, hint: 'Already taken', modelValue: 'drive' },
    })
    expect(wrapper.classes()).toContain('is-invalid')
    expect(wrapper.find('input').attributes('aria-invalid')).toBe('true')
    expect(wrapper.find('.field-hint').classes()).toContain('field-hint-error')

    const warned = mount(TextField, {
      props: { label: 'Redirect', hint: 'Add a production URI', hintTone: 'warning' },
    })
    expect(warned.classes()).not.toContain('is-invalid')
    expect(warned.find('.field-hint').classes()).toContain('field-hint-warning')
  })

  it('drops the caption and notch for bare chrome fields', () => {
    const wrapper = mount(TextField, {
      props: { label: 'Search', bare: true },
      attrs: { 'aria-label': 'Search files', placeholder: 'Search' },
    })
    expect(wrapper.classes()).toContain('field-bare')
    expect(wrapper.classes()).toContain('is-floated')
    expect(wrapper.find('label').exists()).toBe(false)
    expect(wrapper.find('legend').exists()).toBe(false)
    expect(wrapper.find('input').attributes('placeholder')).toBe('Search')
  })

  it('always shows the caption on selects and textareas', () => {
    const select = mount(TextField, {
      props: { as: 'select', label: 'Visibility' },
      slots: { default: '<option value="public">Public</option>' },
    })
    expect(select.classes()).toContain('is-floated')
    expect(select.find('select').exists()).toBe(true)

    const area = mount(TextField, {
      props: { as: 'textarea', label: 'Notes', rows: 5 },
    })
    expect(area.classes()).toContain('is-floated')
    expect(area.find('textarea').attributes('rows')).toBe('5')
  })

  it('coerces a select value when the number modifier is present', async () => {
    const wrapper = mount(TextField, {
      props: {
        as: 'select',
        label: 'Kind',
        modelValue: 1,
        modelModifiers: { number: true },
      },
      slots: { default: '<option value="1">One</option><option value="2">Two</option>' },
    })
    await wrapper.find('select').setValue('2')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([2])
  })
})

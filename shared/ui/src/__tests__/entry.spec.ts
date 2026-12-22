import { describe, expect, it } from 'vitest'
import { createApp } from 'vue'

import SolarUi, { components, THEME_NAMES } from '../index'

describe('@solsynth/ui entry', () => {
  it('maps the theme choices to stylesheet theme names', () => {
    expect(THEME_NAMES).toEqual({ light: 'console-light', dark: 'console' })
  })

  it('registers the whole set under stable global names', () => {
    expect(Object.keys(components)).toHaveLength(12)
    const app = createApp({ template: '<div />' })
    app.use(SolarUi)
    expect(app.component('UiTextField')).toBe(components.UiTextField)
    expect(app.component('UiTabBox')).toBe(components.UiTabBox)
    expect(app.component('UiConsolePanel')).toBe(components.UiConsolePanel)
  })
})

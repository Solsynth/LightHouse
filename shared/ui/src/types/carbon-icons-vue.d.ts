// @carbon/icons-vue publishes runtime components without TypeScript
// declarations. Only the glyphs the shared components import need typing.
declare module '@carbon/icons-vue' {
  import type { DefineComponent } from 'vue'

  export const Checkmark16: DefineComponent
  export const Close16: DefineComponent
  export const Copy16: DefineComponent
  export const Plug16: DefineComponent
  export const User16: DefineComponent
  export const WarningAlt16: DefineComponent
}

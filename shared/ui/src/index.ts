import type { App, Plugin } from 'vue'

import AppMark from './components/AppMark.vue'
import ConfirmAction from './components/ConfirmAction.vue'
import ConsolePanel from './components/ConsolePanel.vue'
import CopyButton from './components/CopyButton.vue'
import EmptyState from './components/EmptyState.vue'
import IconButton from './components/IconButton.vue'
import LoadingSkeleton from './components/LoadingSkeleton.vue'
import PageHeader from './components/PageHeader.vue'
import StatusNotice from './components/StatusNotice.vue'
import TabBox from './components/TabBox.vue'
import TextField from './components/TextField.vue'
import UserAvatar from './components/UserAvatar.vue'

export {
  AppMark,
  ConfirmAction,
  ConsolePanel,
  CopyButton,
  EmptyState,
  IconButton,
  LoadingSkeleton,
  PageHeader,
  StatusNotice,
  TabBox,
  TextField,
  UserAvatar,
}

export { THEME_NAMES } from './types'
export type { ConsoleTab, NoticeItem, ThemeName } from './types'

/** Every component the default export registers, keyed by its global name. */
export const components = {
  UiAppMark: AppMark,
  UiConfirmAction: ConfirmAction,
  UiConsolePanel: ConsolePanel,
  UiCopyButton: CopyButton,
  UiEmptyState: EmptyState,
  UiIconButton: IconButton,
  UiLoadingSkeleton: LoadingSkeleton,
  UiPageHeader: PageHeader,
  UiStatusNotice: StatusNotice,
  UiTabBox: TabBox,
  UiTextField: TextField,
  UiUserAvatar: UserAvatar,
} as const

/**
 * Optional global registration: `app.use(SolarUi)`. Explicit imports are
 * preferred; the plugin exists for prototypes and the catalog.
 */
const SolarUi: Plugin = {
  install(app: App) {
    for (const [name, component] of Object.entries(components)) {
      app.component(name, component)
    }
  },
}

export default SolarUi

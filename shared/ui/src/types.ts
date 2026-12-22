/** A theme name the shared stylesheet declares on `<html data-theme>`. */
export type ThemeName = 'console' | 'console-light'

/** Maps the two theme choices to the `data-theme` values in the stylesheet. */
export const THEME_NAMES = {
  light: 'console-light',
  dark: 'console',
} as const satisfies Record<'light' | 'dark', ThemeName>

/**
 * One entry in the console's tab strip. `to` makes it a route link; a tab
 * without one is a local view switch handled by the page that owns it.
 */
export interface ConsoleTab {
  key: string
  label: string
  to?: string
}

/** One floating status toast. `error` announces assertively, `success` politely. */
export interface NoticeItem {
  id: string
  tone: 'success' | 'error'
  message: string
}

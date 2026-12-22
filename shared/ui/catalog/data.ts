export interface ColorToken {
  role: string
  token: string
  dark: string
  light: string
}

export const surfaceTokens: ColorToken[] = [
  { role: 'Page ground', token: 'base-100', dark: '#171618', light: '#faf7f9' },
  { role: 'Panel', token: 'base-200', dark: '#1d1d20', light: '#f6f2f6' },
  { role: 'Raised step', token: 'base-300', dark: '#2e2e31', light: '#e4e1e5' },
  { role: 'Card sheet', token: 'raised', dark: '#232326', light: '#efebf0' },
  { role: 'Tinted sheet', token: 'tint', dark: '#262833', light: '#e8e9f5' },
  { role: 'Text', token: 'base-content', dark: '#edeaee', light: '#1f1f22' },
  { role: 'Secondary text', token: 'dim', dark: '#c8c5ca', light: '#4b4b4f' },
  { role: 'Faint text', token: 'faint', dark: '#97959b', light: '#636367' },
  { role: 'Hairline', token: 'line', dark: '#4b4b4f', light: '#d3d1d5' },
  { role: 'Soft hairline', token: 'line-soft', dark: '#2a2a2d', light: '#e9e6ea' },
  { role: 'Field well', token: 'field-fill', dark: '#232326', light: '#efeaf0' },
]

export const stateTokens: ColorToken[] = [
  { role: 'Signal, focus, current location', token: 'primary', dark: '#bac3ff', light: '#515b92' },
  { role: 'Elevated sessions, privilege', token: 'accent', dark: '#d9bfcf', light: '#6d5966' },
  { role: 'OK, healthy, verified', token: 'success', dark: '#a8d1a8', light: '#315936' },
  { role: 'Pending, expiring, quota', token: 'warning', dark: '#fdba55', light: '#6f4800' },
  { role: 'Failure, destruction', token: 'error', dark: '#ffb4ab', light: '#9f352d' },
  { role: 'Neutral live state', token: 'info', dark: '#a1cce8', light: '#2d5f79' },
]

export const radii = [
  { name: 'Mark', token: 'rounded-mark', px: 8, use: 'Inline art, small tiles' },
  { name: 'Chip', token: 'rounded-chip', px: 12, use: 'Chips, notes, ledger cells, rows' },
  { name: 'Field', token: 'rounded-input', px: 16, use: 'Inputs, selects, textareas' },
  { name: 'Control', token: 'rounded-control', px: 16, use: 'Buttons, tabs, icon tiles' },
  { name: 'Card', token: 'rounded-card', px: 20, use: 'Panels, plates, tab rails' },
  { name: 'Sheet', token: 'rounded-sheet', px: 28, use: 'Dialogs, page sheets' },
]

export const spacingSteps = [
  { name: 'page', token: '--spacing-page', px: 20, use: 'Viewport gutter' },
  { name: 'page-wide', token: '--spacing-page-wide', px: 32, use: 'Desktop gutter' },
  { name: 'field', token: '--spacing-field', px: 12, use: 'Between a label and its control' },
  { name: 'card', token: '--spacing-card', px: 20, use: 'Inside a panel' },
  { name: 'section', token: '--spacing-section', px: 24, use: 'Between major regions' },
]

export const motionCurves = [
  { name: 'ease-out', token: '--ease-out', value: 'cubic-bezier(0.33, 1, 0.68, 1)', points: [0.33, 1, 0.68, 1] as const, use: 'Default settling, hover tones' },
  { name: 'ease-in', token: '--ease-in', value: 'cubic-bezier(0.32, 0, 0.67, 0)', points: [0.32, 0, 0.67, 0] as const, use: 'Leaving elements' },
  { name: 'ease-in-out', token: '--ease-in-out', value: 'cubic-bezier(0.65, 0, 0.35, 1)', points: [0.65, 0, 0.35, 1] as const, use: 'Position swaps' },
  { name: 'ease-back', token: '--ease-back', value: 'cubic-bezier(0.34, 1.56, 0.64, 1)', points: [0.34, 1.56, 0.64, 1] as const, use: 'Arrivals that overshoot home' },
]

/** SVG path for a cubic-bezier inside a 56 × 56 box (y grows downward). */
export function curvePath(points: readonly [number, number, number, number], size = 56): string {
  const [x1, y1, x2, y2] = points
  return `M0 ${size} C ${x1 * size} ${(1 - y1) * size} ${x2 * size} ${(1 - y2) * size} ${size} 0`
}

export const typeRoles = [
  { role: 'Page title', spec: '24 px, 20 px mobile, 700, -0.01em', sample: 'Storage', cls: 'cat-sample-title' },
  { role: 'Panel label', spec: '11 px, 600, 0.16em, uppercase', sample: 'Storage pools', cls: 'cat-sample-panel' },
  { role: 'Body', spec: '13.5 px, 400, 1.55', sample: 'Objects live in pools on one of the attached nodes.', cls: 'cat-sample-body' },
  { role: 'Voice', spec: '14 px, 400, 1.6', sample: 'Volumes, pools and the objects that sit on them.', cls: 'voice' },
  { role: 'Label', spec: '11 px, 600, 0.14em, uppercase', sample: 'Sign-in factors', cls: 'cat-sample-label' },
  { role: 'Metadata', spec: '11 px, 400', sample: 'Updated 2 minutes ago', cls: 'cat-sample-meta' },
  { role: 'Machine string', spec: '11.5 px, IBM Plex Mono, 400', sample: 'sha256:5c1e9a7f4b2d', cls: 'cat-sample-mono' },
]

export const copyPairs = [
  { use: 'Sign in to publish', avoid: 'No AuthToken cookie' },
  { use: 'Publish it, then confirm “Published”', avoid: 'Submit, then “Success!”' },
  { use: 'No releases yet. Publish a version to make it available.', avoid: 'Oops! Nothing to show.' },
  { use: 'Verification code', avoid: 'OTP token' },
  { use: 'This browser', avoid: "This session's JWT" },
]

export const componentExports = [
  ['ConsolePanel', 'Grouped region: title, description, note, icon, tone, flush'],
  ['PageHeader', 'Route heading with description and action slot'],
  ['TabBox', 'Route or state tabs with active-tab reveal'],
  ['TextField', 'Input, select, textarea with floating caption'],
  ['ConfirmAction', 'Native dialog for destructive or irreversible steps'],
  ['StatusNotice', 'Floating OK / ERROR toast stack'],
  ['EmptyState', 'Empty region with one next action'],
  ['IconButton', 'Labelled icon-only row action'],
  ['CopyButton', 'Copy chip with confirmation state'],
  ['LoadingSkeleton', 'Column, row and feed placeholders'],
  ['UserAvatar', 'Round identity mark with initials fallback'],
  ['AppMark', 'Square mark with monogram or glyph fallback'],
]

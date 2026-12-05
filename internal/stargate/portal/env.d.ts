/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Base URL of the Stargate API (e.g. https://id.solian.app or https://id.solian.app/api). Defaults to /api. */
  readonly VITE_STARGATE_API_URL?: string
  /** Origin of the Solarpass web console for sign-in redirects (default https://id.solian.app). */
  readonly VITE_STARGATE_WEB_URL?: string
  /** Origin of Blade gateway (e.g. https://gateway.solian.app). */
  readonly VITE_BLADE_URL?: string
  /** Origin of the SnFS drive API (default https://api.solian.app). */
  readonly VITE_SNFS_API_URL?: string
  /** Origin of the drive's picker page (default https://fs.solian.app). */
  readonly VITE_SNFS_URL?: string
  /** Origin of Metoer / Ring notification service. */
  readonly VITE_METOER_API_URL?: string
  /** Origin of Sphere social service. */
  readonly VITE_SPHERE_API_URL?: string
  /** Origin of Pulsar media service. */
  readonly VITE_PULSAR_API_URL?: string
  /** Origin of Messager chat service. */
  readonly VITE_MESSAGER_API_URL?: string
}

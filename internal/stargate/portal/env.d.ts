/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Fleet API origin (default https://api.solian.app on solian.app hosts). */
  readonly VITE_SOLIAN_API_URL?: string
  /** Full base URL override for the Stargate API (e.g. https://api.solian.app/stargate). */
  readonly VITE_STARGATE_API_URL?: string
  /** Origin of the Solarpass web console for sign-in redirects (default https://id.solian.app). */
  readonly VITE_STARGATE_WEB_URL?: string
  /** Full base URL override for the Blade gateway (e.g. https://gateway.solian.app). */
  readonly VITE_BLADE_URL?: string
  /** Origin of the SnFS drive API (default https://api.solian.app); its service base is <origin>/drive. */
  readonly VITE_SNFS_API_URL?: string
  /** Origin of the drive's picker page (default https://fs.solian.app). */
  readonly VITE_SNFS_URL?: string
  /** Full base URL override for Metoer / Ring notification service. */
  readonly VITE_METOER_API_URL?: string
  /** Full base URL override for Sphere social service. */
  readonly VITE_SPHERE_API_URL?: string
  /** Full base URL override for Pulsar media service. */
  readonly VITE_PULSAR_API_URL?: string
  /** Full base URL override for Messager chat service. */
  readonly VITE_MESSAGER_API_URL?: string
}

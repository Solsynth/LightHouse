import { createApp } from 'vue'
import { createPinia } from 'pinia'

import '@fontsource/nunito/400.css'
import '@fontsource/nunito/600.css'
import '@fontsource/nunito/700.css'
import '@fontsource/ibm-plex-mono/latin-400.css'
import '@fontsource/ibm-plex-mono/latin-500.css'
import '@fontsource/ibm-plex-mono/latin-600.css'
import './assets/main.css'

import App from './App.vue'
import router from './router'
import { applyLocale, applyTheme, readLocale, readTheme } from './lib/prefs'
import { i18n } from './lib/i18n'

// A deploy replaces hashed chunks while a tab is still open. When a lazy
// import misses, reload once so the tab picks up the new module graph. A
// second miss for the same URL is left to the renderer's error state, so a
// broken deploy cannot trap the tab in a reload loop.
const PRELOAD_RETRY_KEY = 'snfs.preloadRetry'
window.addEventListener('vite:preloadError', (event) => {
  const payload = (event as Event & { payload?: { url?: string } }).payload
  const url = payload?.url || 'unknown'
  let attempted = ''
  try {
    attempted = sessionStorage.getItem(PRELOAD_RETRY_KEY) ?? ''
  } catch {
    // Without sessionStorage, one uninterrupted reload is still safe.
  }
  if (attempted === url) return
  try {
    sessionStorage.setItem(PRELOAD_RETRY_KEY, url)
  } catch {
    // The reload below is the only recovery available.
  }
  event.preventDefault()
  window.location.reload()
})

applyTheme(readTheme())
applyLocale(readLocale())

const app = createApp(App)

app.use(createPinia())
app.use(i18n)
app.use(router)

app.mount('#app')

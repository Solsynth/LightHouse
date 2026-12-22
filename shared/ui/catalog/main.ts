import '@fontsource/nunito/400.css'
import '@fontsource/nunito/600.css'
import '@fontsource/nunito/700.css'
import '@fontsource/nunito/800.css'
import '@fontsource/ibm-plex-mono/400.css'
import '@fontsource/ibm-plex-mono/500.css'

import '../src/styles/index.css'
import './catalog.css'

import { createApp } from 'vue'

import CatalogApp from './CatalogApp.vue'

createApp(CatalogApp).mount('#app')

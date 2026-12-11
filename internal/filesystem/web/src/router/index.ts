import { createRouter, createWebHistory } from 'vue-router'
import type { RouteMeta } from 'vue-router'

import { i18n } from '@/lib/i18n'

declare module 'vue-router' {
  interface RouteMeta {
    mode?: 'drive' | 'unindexed' | 'recycle' | 'shared' | 'preview' | 'storage'
    /** Translation key for the document title, resolved per locale. */
    titleKey?: string
    /** A host-owned surface: no drive shell, session gate, or sidebar. */
    bare?: boolean
  }
}

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    { path: '/', redirect: '/drive' },
    {
      path: '/drive',
      name: 'drive',
      component: () => import('@/views/DriveView.vue'),
      meta: { mode: 'drive', titleKey: 'app.titles.drive' },
    },
    {
      path: '/drive/folder/:id',
      name: 'folder',
      component: () => import('@/views/DriveView.vue'),
      meta: { mode: 'drive', titleKey: 'app.titles.folder' },
    },
    {
      path: '/unindexed',
      name: 'unindexed',
      component: () => import('@/views/DriveView.vue'),
      meta: { mode: 'unindexed', titleKey: 'app.titles.unindexed' },
    },
    {
      path: '/recycle',
      name: 'recycle',
      component: () => import('@/views/DriveView.vue'),
      meta: { mode: 'recycle', titleKey: 'app.titles.recycle' },
    },
    {
      path: '/shared',
      name: 'shared',
      component: () => import('@/views/DriveView.vue'),
      meta: { mode: 'shared', titleKey: 'app.titles.shared' },
    },
    {
      // Preview is a tab of its own: the file's bytes are the tab's content,
      // so several files can be read side by side.
      path: '/file/:id',
      name: 'preview',
      component: () => import('@/views/PreviewView.vue'),
      meta: { mode: 'preview', titleKey: 'app.titles.preview' },
    },
    {
      // A host application opens this address in a webview: the file fills the
      // window and no drive chrome is rendered. The id is accepted in the path
      // or as `?id=`/`?file=` for clients that build query addresses.
      path: '/preview/:id?',
      name: 'preview-screen',
      component: () => import('@/views/PreviewScreenView.vue'),
      meta: { mode: 'preview', titleKey: 'app.titles.preview', bare: true },
    },
    {
      path: '/storage',
      name: 'storage',
      component: () => import('@/views/StorageView.vue'),
      meta: { mode: 'storage', titleKey: 'app.titles.storage' },
    },
    { path: '/:pathMatch(.*)*', redirect: '/drive' },
  ],
  scrollBehavior: () => ({ top: 0 }),
})

/** Sets the document title from the route's translation key. */
export function applyRouteTitle(meta: RouteMeta) {
  const key = typeof meta.titleKey === 'string' ? meta.titleKey : 'app.titles.drive'
  document.title = `${i18n.global.t(key)} · ${i18n.global.t('app.product')}`
}

router.afterEach((to) => {
  applyRouteTitle(to.meta)
})

export default router

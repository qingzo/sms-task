import { createRouter, createWebHashHistory } from 'vue-router'
import { CLIENT_TOKEN } from '@/shared/api'

export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/login', component: () => import('./Login.vue') },
    { path: '/', component: () => import('./Workspace.vue') },
    { path: '/:rest(.*)', redirect: '/' },
  ],
})

router.beforeEach((to) => {
  if (to.path !== '/login' && !localStorage.getItem(CLIENT_TOKEN)) return '/login'
})

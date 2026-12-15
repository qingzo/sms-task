import { createRouter, createWebHashHistory } from 'vue-router'
import { ADMIN_TOKEN } from '@/shared/api'
import Layout from './Layout.vue'

export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/login', component: () => import('./views/Login.vue'), meta: { title: '登录' } },
    {
      path: '/',
      component: Layout,
      redirect: '/overview',
      children: [
        { path: 'overview', component: () => import('./views/Overview.vue'), meta: { title: '概览' } },
        { path: 'tasks', component: () => import('./views/Tasks.vue'), meta: { title: '任务' } },
        { path: 'cards', component: () => import('./views/Cards.vue'), meta: { title: '卡密' } },
        { path: 'devices', component: () => import('./views/Devices.vue'), meta: { title: '设备' } },
        { path: 'settings', component: () => import('./views/Settings.vue'), meta: { title: '设置' } },
        { path: 'logs', component: () => import('./views/Logs.vue'), meta: { title: '日志' } },
      ],
    },
  ],
})

router.beforeEach((to) => {
  if (to.path !== '/login' && !localStorage.getItem(ADMIN_TOKEN)) return '/login'
})

router.afterEach((to) => {
  document.title = `${to.meta.title ?? ''} · AntCode 管理端`
})

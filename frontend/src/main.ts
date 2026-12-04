import { createApp } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import './styles.css'
import App from './App.vue'
import HomeView from './views/HomeView.vue'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'home', component: HomeView },
    { path: '/posts/:id(\\d+)', name: 'article', component: () => import('./views/ArticleView.vue'), meta: { title: '阅读文章' } },
    { path: '/login', name: 'login', component: () => import('./views/AuthView.vue'), meta: { title: '登录' } },
    { path: '/register', name: 'register', component: () => import('./views/AuthView.vue'), meta: { title: '注册' } },
    { path: '/studio', name: 'studio', component: () => import('./views/StudioView.vue'), meta: { title: '工作台' } },
    { path: '/studio/new', name: 'new-post', component: () => import('./views/StudioView.vue'), meta: { title: '新建文章' } },
    { path: '/studio/posts/:id(\\d+)', name: 'edit-post', component: () => import('./views/StudioView.vue'), meta: { title: '编辑文章' } },
    { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('./views/NotFoundView.vue'), meta: { title: '页面未找到' } },
  ],
  scrollBehavior(to, from, saved) {
    if (saved) return saved
    if (to.name === 'home' && to.hash === '#articles') return { el: '#articles' }
    if (to.path === from.path) return false
    return { top: 0 }
  },
})

router.afterEach((to) => {
  document.title = to.meta.title ? `${to.meta.title} · 道三林随笔` : '道三林随笔'
})

createApp(App).use(router).mount('#app')

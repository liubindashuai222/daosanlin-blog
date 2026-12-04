<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowUpRight, Binary } from '@lucide/vue'
import { logout, refreshSession, sessionStatus, user } from './session'

const route = useRoute()
const router = useRouter()
const main = ref<HTMLElement | null>(null)
const logoutError = ref('')
const signingOut = ref(false)

void refreshSession()

watch(() => route.path, async () => {
  logoutError.value = ''
  await nextTick()
  main.value?.focus({ preventScroll: true })
})

async function signOut() {
  if (signingOut.value) return
  signingOut.value = true
  logoutError.value = ''
  try {
    await logout()
    await router.push({ name: 'home' })
  } catch {
    logoutError.value = '暂时无法退出，请重试。'
  } finally {
    signingOut.value = false
  }
}
</script>

<template>
  <a class="skip-link" href="#main-content" @click.prevent="main?.focus()">跳至主要内容</a>

  <header class="site-header">
    <div class="shell site-header-inner">
      <RouterLink class="brand" :to="{ name: 'home' }">
        <Binary :size="19" aria-hidden="true" />
        <span>道三林随笔</span>
      </RouterLink>
      <nav class="site-nav" aria-label="主导航">
        <RouterLink :to="{ name: 'home', hash: '#articles' }">文章</RouterLink>
        <template v-if="user && sessionStatus !== 'loading'">
          <RouterLink :to="{ name: 'studio' }">工作台</RouterLink>
          <button class="text-button" type="button" :disabled="signingOut" @click="signOut">
            {{ signingOut ? '退出中…' : '退出' }}
          </button>
        </template>
        <RouterLink v-else :to="{ name: 'login' }">登录</RouterLink>
      </nav>
    </div>
    <div v-if="logoutError" class="shell nav-error" role="alert">{{ logoutError }}</div>
  </header>

  <main id="main-content" ref="main" class="site-main" tabindex="-1">
    <RouterView />
  </main>

  <footer class="site-footer">
    <div class="shell site-footer-inner">
      <RouterLink :to="{ name: 'home' }">道三林随笔</RouterLink>
      <RouterLink :to="{ name: 'home', hash: '#articles' }">
        文章索引 <ArrowUpRight :size="15" aria-hidden="true" />
      </RouterLink>
    </div>
  </footer>
</template>

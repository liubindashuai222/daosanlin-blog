<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowRight, Eye, EyeOff } from '@lucide/vue'
import { ApiError, errorMessage } from '../api'
import { authenticate, user } from '../session'

const route = useRoute()
const router = useRouter()
const mode = computed(() => route.name === 'register' ? 'register' : 'login')
const label = computed(() => mode.value === 'register' ? '注册作者账号' : '登录')
const email = ref('')
const password = ref('')
const showPassword = ref(false)
const submitting = ref(false)
const error = ref('')
const loginNext = computed(() => {
  const next = route.query.next
  if (typeof next === 'string' && /^\/studio(?:\/new|\/posts\/\d+)?$/.test(next)) return next
  return '/studio'
})

watch(mode, () => {
  password.value = ''
  showPassword.value = false
  error.value = ''
})

async function submit() {
  if (submitting.value) return
  submitting.value = true
  error.value = ''
  const action = mode.value
  const destination = loginNext.value
  try {
    await authenticate(action, email.value.trim(), password.value)
    password.value = ''
    await router.replace(destination)
  } catch (failure) {
    if (mode.value !== action) return
    if (failure instanceof ApiError && failure.status === 401) {
      error.value = '邮箱或密码不正确。'
    } else if (failure instanceof ApiError && failure.status === 409) {
      error.value = '该邮箱已注册，可以直接登录。'
    } else {
      error.value = errorMessage(failure, '暂时无法完成操作，请重试。')
    }
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="shell auth-layout page-section">
    <div class="auth-heading">
      <p class="eyebrow">作者工作台</p>
      <h1 class="page-title">{{ label }}</h1>
      <p class="muted">登录后可以撰写文章并查看审核状态。</p>
    </div>
    <div class="auth-content">
      <div v-if="user" class="stack">
        <p>已登录为 {{ user.email }}。</p>
        <RouterLink class="button primary" :to="loginNext">进入工作台 <ArrowRight :size="18" aria-hidden="true" /></RouterLink>
      </div>
      <template v-else>
        <form class="stack" @submit.prevent="submit">
          <label class="field">
            <span>邮箱</span>
            <input v-model.trim="email" type="email" name="email" autocomplete="email" inputmode="email" required />
          </label>
          <label for="auth-password">密码</label>
          <div class="password-field">
            <input
              id="auth-password"
              v-model="password"
              :type="showPassword ? 'text' : 'password'"
              :autocomplete="mode === 'register' ? 'new-password' : 'current-password'"
              name="password"
              required
            />
            <button type="button" class="icon-button" :aria-label="showPassword ? '隐藏密码' : '显示密码'" @click="showPassword = !showPassword">
              <component :is="showPassword ? EyeOff : Eye" :size="19" aria-hidden="true" />
            </button>
          </div>
          <p v-if="error" class="form-error" role="alert">{{ error }}</p>
          <button class="button primary" type="submit" :disabled="submitting">
            {{ submitting ? '正在提交…' : label }} <ArrowRight :size="18" aria-hidden="true" />
          </button>
        </form>
        <p class="auth-switch">
          {{ mode === 'register' ? '已有账号？' : '还没有账号？' }}
          <RouterLink :to="{ name: mode === 'register' ? 'login' : 'register', query: route.query }">
            {{ mode === 'register' ? '登录' : '注册' }}
          </RouterLink>
        </p>
      </template>
    </div>
  </section>
</template>

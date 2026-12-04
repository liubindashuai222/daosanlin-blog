<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowLeft } from '@lucide/vue'
import { ApiError, formatDate, request } from '../api'
import type { Post } from '../api'
import MarkdownBody from '../components/MarkdownBody.vue'

const route = useRoute()
const post = ref<Post | null>(null)
const status = ref<'loading' | 'missing' | 'error'>('loading')
const attempt = ref(0)

watch([() => route.params.id, attempt], async ([id], _, onCleanup) => {
  if (typeof id !== 'string') return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  post.value = null
  status.value = 'loading'
  try {
    const loaded = await request<Post>(`/api/posts/${encodeURIComponent(id)}`, { signal: controller.signal })
    if (controller.signal.aborted) return
    post.value = loaded
    document.title = `${loaded.title} · 道三林随笔`
  } catch (error) {
    if (controller.signal.aborted) return
    status.value = error instanceof ApiError && error.status === 404 ? 'missing' : 'error'
  }
}, { immediate: true })
</script>

<template>
  <div class="shell reader page-section">
    <RouterLink class="quiet-link" :to="{ name: 'home', hash: '#articles' }">
      <ArrowLeft :size="17" aria-hidden="true" /> 文章索引
    </RouterLink>
    <article v-if="post">
      <header class="article-header">
        <div class="article-meta">
          <RouterLink v-if="post.category" :to="{ name: 'home', query: { category: post.category }, hash: '#articles' }">
            {{ post.category }}
          </RouterLink>
          <time v-if="formatDate(post.created_at)" :datetime="post.created_at">{{ formatDate(post.created_at) }}</time>
        </div>
        <h1 class="page-title">{{ post.title }}</h1>
        <p v-if="post.summary" class="article-summary">{{ post.summary }}</p>
      </header>
      <MarkdownBody :source="post.body" />
    </article>
    <p v-else-if="status === 'loading'" class="list-state" role="status">正在加载文章…</p>
    <div v-else class="list-state">
      <h1 class="page-title">{{ status === 'missing' ? '文章未找到' : '暂时无法加载文章' }}</h1>
      <p v-if="status === 'missing'" class="muted">文章可能已撤回或删除。</p>
      <button v-else class="button secondary" type="button" @click="attempt++">重试</button>
    </div>
  </div>
</template>

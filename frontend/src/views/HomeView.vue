<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowDown, ArrowUpRight, Search } from '@lucide/vue'
import ContourPlot from '../components/ContourPlot.vue'
import { formatDate, request } from '../api'
import type { PostList } from '../api'

const route = useRoute()
const router = useRouter()
const query = computed(() => typeof route.query.q === 'string' ? route.query.q.trim() : '')
const category = computed(() => typeof route.query.category === 'string' ? route.query.category.trim() : '')
const search = ref('')
const result = ref<PostList>({ total: 0, items: [] })
const catalog = ref<string[]>([])
const loading = ref(true)
const error = ref('')
const attempt = ref(0)

const categories = computed(() => [...new Set([
  ...catalog.value,
  ...(result.value.items ?? []).map((post) => post.category),
  category.value,
].filter(Boolean))].sort((a, b) => a.localeCompare(b, 'zh-CN')))

watch(query, (value) => { search.value = value }, { immediate: true })

watch([query, category, attempt], async ([q, selected], _, onCleanup) => {
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  loading.value = true
  error.value = ''
  result.value = { total: 0, items: [] }
  const params = new URLSearchParams()
  if (q) params.set('q', q)
  if (selected) params.set('category', selected)
  const suffix = params.size ? `?${params}` : ''

  if (suffix && catalog.value.length === 0) {
    void request<PostList>('/api/posts', { signal: controller.signal }).then((list) => {
      if (!controller.signal.aborted) catalog.value = (list.items ?? []).map((post) => post.category).filter(Boolean)
    }).catch(() => undefined)
  }

  try {
    const list = await request<PostList>(`/api/posts${suffix}`, { signal: controller.signal })
    if (controller.signal.aborted) return
    result.value = list
    if (!suffix) catalog.value = (list.items ?? []).map((post) => post.category).filter(Boolean)
  } catch {
    if (!controller.signal.aborted) error.value = '暂时无法加载文章，请重试。'
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}, { immediate: true })

function listing(q: string, selected: string) {
  return {
    name: 'home',
    hash: '#articles',
    query: { q: q.trim() || undefined, category: selected || undefined },
  }
}
</script>

<template>
  <section class="hero" aria-labelledby="home-title">
    <div class="shell hero-layout">
      <div class="hero-copy">
        <p class="eyebrow">计算笔记</p>
        <h1 id="home-title">道三林<span>随笔</span></h1>
        <p class="hero-description">记录数学推导、程序实验与工程实践。</p>
        <RouterLink class="button primary" :to="listing(query, category)">
          开始阅读 <ArrowDown :size="18" aria-hidden="true" />
        </RouterLink>
      </div>
      <ContourPlot />
    </div>
  </section>

  <section id="articles" class="shell library" aria-labelledby="articles-heading">
    <div class="library-head">
      <div>
        <p class="eyebrow">文章索引</p>
        <h2 id="articles-heading">{{ query || category ? '筛选结果' : '最新文章' }}</h2>
      </div>
      <form class="search-form" role="search" @submit.prevent="router.push(listing(search, category))">
        <label class="sr-only" for="post-search">搜索文章</label>
        <Search :size="18" aria-hidden="true" />
        <input id="post-search" v-model="search" type="search" placeholder="搜索文章" />
        <button class="text-button" type="submit">搜索</button>
      </form>
    </div>
    <nav v-if="categories.length || query" class="category-nav" aria-label="文章分类">
      <RouterLink :to="listing(query, '')" :aria-current-value="!category ? 'true' : 'false'">全部分类</RouterLink>
      <RouterLink v-for="name in categories" :key="name" :to="listing(query, name)" :aria-current-value="category === name ? 'true' : 'false'">
        {{ name }}
      </RouterLink>
      <RouterLink v-if="query" class="clear-search" aria-current-value="false" :to="listing('', category)">清除搜索</RouterLink>
    </nav>

    <p v-if="loading" class="list-state" role="status">正在加载文章…</p>
    <div v-else-if="error" class="list-state">
      <p role="alert">{{ error }}</p>
      <button class="button secondary" type="button" @click="attempt++">重试</button>
    </div>
    <div v-else-if="!result.items?.length" class="list-state">
      <p role="status">{{ query || category ? '没有找到符合条件的文章。' : '这里还没有已发布的文章。' }}</p>
      <RouterLink v-if="query || category" class="quiet-link" :to="listing('', '')">查看所有文章</RouterLink>
    </div>
    <template v-else>
      <p class="sr-only" role="status">共 {{ result.total }} 篇文章</p>
      <ul class="post-index">
        <li v-for="post in result.items" :key="post.id">
          <RouterLink class="post-row" :to="{ name: 'article', params: { id: post.id } }">
            <span class="post-category">{{ post.category || '随笔' }}</span>
            <div class="post-row-copy">
              <h3>{{ post.title }}</h3>
              <p v-if="post.summary">{{ post.summary }}</p>
            </div>
            <time v-if="formatDate(post.created_at)" :datetime="post.created_at">{{ formatDate(post.created_at) }}</time>
            <ArrowUpRight :size="20" aria-hidden="true" />
          </RouterLink>
        </li>
      </ul>
    </template>
  </section>
</template>

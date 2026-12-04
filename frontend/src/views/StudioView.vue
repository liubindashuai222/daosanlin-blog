<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, ArrowRight, Plus } from '@lucide/vue'
import { ApiError, formatDate, request, statusText } from '../api'
import type { Post, PostList, PostStatus, PostSummary } from '../api'
import { accountKey, refreshSession, requireAccount, sessionStatus, user } from '../session'
import PostEditor from '../components/PostEditor.vue'

const route = useRoute()
const router = useRouter()
const identity = computed(() => accountKey(user.value))
const editingId = computed(() => route.name === 'edit-post' && typeof route.params.id === 'string' ? route.params.id : undefined)
const isNew = computed(() => route.name === 'new-post')
const isList = computed(() => route.name === 'studio')
const admin = computed(() => user.value?.role === 'admin')
const posts = ref<PostSummary[]>([])
const selected = ref<Post>()
const loading = ref(false)
const loadError = ref('')
const missing = ref(false)
const notice = ref('')
const attempt = ref(0)
const filter = ref<PostStatus | 'all'>('all')
const filtered = computed(() => posts.value.filter((post) => filter.value === 'all' || post.status === filter.value))
const loginRoute = computed(() => ({ name: 'login', query: { next: route.path } }))

watch(identity, () => {
  posts.value = []
  selected.value = undefined
  notice.value = ''
  filter.value = 'all'
})

watch([identity, isList, editingId, attempt], async ([, list, id], _, onCleanup) => {
  const current = user.value
  selected.value = undefined
  loadError.value = ''
  missing.value = false
  if (!current || (!list && id === undefined)) {
    loading.value = false
    return
  }
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  loading.value = true
  try {
    await requireAccount(current)
    if (controller.signal.aborted) return
    if (list) {
      const data = await request<PostList>('/api/studio/posts', { signal: controller.signal })
      if (!controller.signal.aborted) posts.value = data.items ?? []
    } else {
      const data = await request<Post>('/api/studio/posts/' + id, { signal: controller.signal })
      if (!controller.signal.aborted) {
        if (typeof data.body !== 'string') throw new Error('Missing Markdown body')
        selected.value = data
      }
    }
  } catch (error) {
    if (!controller.signal.aborted) {
      if (error instanceof ApiError && error.status === 404 && !list) missing.value = true
      else loadError.value = '暂时无法加载工作台文章，请重试。'
      if (error instanceof ApiError && error.status === 401) void refreshSession()
    }
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}, { immediate: true })

function saveNotice(status: PostStatus, previous?: PostStatus) {
  if (status === 'pending') return previous === 'pending' ? '修改已保存，文章仍待审核。' : '文章已提交审核。'
  if (status === 'published') return previous === 'published' ? '已更新已发布的文章。' : '文章已发布。'
  if (previous === 'published') return '发布已撤回，文章已移回草稿。'
  if (previous === 'pending') return admin.value ? '文章已退回草稿。' : '审核已撤回，文章已移回草稿。'
  return '草稿已保存。'
}

async function saved(post: Post, previous?: PostStatus) {
  posts.value = [post, ...posts.value.filter((item) => item.id !== post.id)]
  notice.value = saveNotice(post.status, previous)
  if (isNew.value) await router.replace({ name: 'edit-post', params: { id: post.id } })
}

async function deleted(post: Post) {
  posts.value = posts.value.filter((item) => item.id !== post.id)
  notice.value = '文章已删除。'
  await router.push({ name: 'studio' })
}
</script>

<template>
  <section class="shell page-section studio">
    <p v-if="sessionStatus === 'loading'" role="status">正在检查登录状态…</p>
    <div v-else-if="sessionStatus === 'error'" class="list-state">
      <p role="alert">暂时无法检查登录状态。</p>
      <button class="button secondary" type="button" @click="refreshSession">重试</button>
    </div>
    <template v-else-if="!user">
      <h1 class="page-title">工作台</h1>
      <p class="muted">请登录后管理文章。</p>
      <RouterLink class="button primary" :to="loginRoute">登录 <ArrowRight :size="18" aria-hidden="true" /></RouterLink>
    </template>
    <template v-else>
      <div v-if="isList" class="studio-head">
        <div>
          <p class="eyebrow">{{ admin ? '管理员' : '作者' }} · {{ user.email }}</p>
          <h1 class="page-title">{{ admin ? '管理文章' : '我的文章' }}</h1>
        </div>
        <RouterLink class="button primary" :to="{ name: 'new-post' }">
          <Plus :size="18" aria-hidden="true" /> 新建文章
        </RouterLink>
      </div>
      <RouterLink v-else class="quiet-link editor-back" :to="{ name: 'studio' }">
        <ArrowLeft :size="17" aria-hidden="true" /> 返回工作台
      </RouterLink>

      <p v-if="notice" class="studio-notice" role="status">{{ notice }}</p>
      <PostEditor
        v-if="isNew || selected"
        :key="`${identity}/${editingId ?? 'new'}`"
        :user="user"
        :post="isNew ? undefined : selected"
        @saved="saved"
        @deleted="deleted"
        @clear-notice="notice = ''"
      />
      <p v-else-if="loading" class="list-state" role="status">正在加载文章…</p>
      <div v-else-if="loadError" class="list-state">
        <p role="alert">{{ loadError }}</p>
        <button class="button secondary" type="button" @click="attempt++">重试</button>
      </div>
      <div v-else-if="missing" class="list-state">
        <h1 class="page-title">文章未找到</h1>
        <p class="muted">文章可能已删除，或当前账号没有访问权限。</p>
      </div>

      <template v-else-if="isList">
        <div class="studio-controls">
          <label class="field compact-field">
            <span>文章状态</span>
            <select v-model="filter">
              <option value="all">全部状态</option>
              <option v-for="(label, value) in statusText" :key="value" :value="value">{{ label }}</option>
            </select>
          </label>
          <p class="muted" role="status">共 {{ filtered.length }} 篇</p>
        </div>
        <p v-if="!filtered.length" class="list-state">{{ filter === 'all' ? '工作台还没有文章。' : '当前状态下没有文章。' }}</p>
        <ul v-else class="post-index">
          <li v-for="post in filtered" :key="post.id">
            <RouterLink class="studio-row" :to="{ name: 'edit-post', params: { id: post.id } }">
              <span class="post-status" :class="`status-${post.status}`">{{ statusText[post.status] }}</span>
              <div class="studio-row-title">
                <strong>{{ post.title }}</strong>
                <span v-if="post.category" class="muted">{{ post.category }}</span>
              </div>
              <time v-if="formatDate(post.updated_at)" :datetime="post.updated_at">{{ formatDate(post.updated_at) }}</time>
              <ArrowRight :size="18" aria-hidden="true" />
            </RouterLink>
          </li>
        </ul>
      </template>
    </template>
  </section>
</template>

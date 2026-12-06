<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, reactive, ref, watch } from 'vue'
import { ArrowUpRight, ImagePlus, Trash2 } from '@lucide/vue'
import { errorMessage, request, statusText } from '../api'
import type { Post, PostFields, PostStatus, User } from '../api'
import { readRecovery, recoveryKey, writeRecovery } from '../recovery'
import { requireAccount } from '../session'

const MarkdownBody = defineAsyncComponent(() => import('./MarkdownBody.vue'))
const props = defineProps<{ user: User; post?: Post }>()
const emit = defineEmits<{ saved: [Post, PostStatus?]; deleted: [Post]; 'clear-notice': [] }>()

function postFields(post?: Post): PostFields {
  return {
    title: post?.title ?? '',
    summary: post?.summary ?? '',
    category: post?.category ?? '',
    body: post?.body ?? '',
  }
}

const post = ref(props.post)
const fields = reactive(postFields(props.post))
let baseline = postFields(props.post)
const status = computed(() => post.value?.status ?? 'draft')
const readOnly = computed(() => props.user.role === 'author' && status.value === 'published')
const key = recoveryKey(props.user, props.post?.id)
const recovery = ref(readOnly.value ? null : readRecovery(key))
const conflict = computed(() => recovery.value?.updatedAt !== (post.value?.updated_at ?? ''))
const recoveryUnavailable = ref(false)
const mode = ref<'edit' | 'preview' | 'split'>('edit')
const textArea = ref<HTMLTextAreaElement>()
const fileInput = ref<HTMLInputElement>()
const deleteDialog = ref<HTMLDialogElement>()
const error = ref('')
const busy = ref(false)
const fileNotice = ref('')
const matrix = '\\begin{pmatrix}\n1-p & p \\\\\nq & 1-q\n\\end{pmatrix}'
const bayes = 'P(Y=1\\mid X=x)=\\frac{p(x\\mid Y=1)P(Y=1)}{\\sum_{k\\in\\{0,1\\}}p(x\\mid Y=k)P(Y=k)}'
const codeFence = '```'

const primaryAction = computed<{ status: PostStatus; label: string }>(() => {
  if (props.user.role === 'admin') {
    return { status: 'published', label: status.value === 'published' ? '更新已发布文章' : status.value === 'pending' ? '审核并发布' : '发布文章' }
  }
  return { status: 'pending', label: status.value === 'pending' ? '保存待审核编辑' : '提交审核' }
})

watch(fields, () => {
  if (readOnly.value || recovery.value) return
  const snapshot = { ...fields }
  const changed = (Object.keys(snapshot) as (keyof PostFields)[]).some((field) => snapshot[field] !== baseline[field])
  recoveryUnavailable.value = !writeRecovery(key, changed ? { updatedAt: post.value?.updated_at ?? '', fields: snapshot } : null)
  emit('clear-notice')
}, { flush: 'sync' })

function useRecovery() {
  if (!recovery.value) return
  const saved = recovery.value.fields
  recovery.value = null
  Object.assign(fields, saved)
}

function discardRecovery() {
  recovery.value = null
  recoveryUnavailable.value = !writeRecovery(key, null)
}

function insert(prefix: string, fallback: string, suffix: string, wrapSelection = true) {
  const node = textArea.value
  if (!node) return
  const end = node.selectionEnd
  const start = wrapSelection ? node.selectionStart : end
  const selected = node.value.slice(start, end) || fallback
  node.setRangeText(prefix + selected + suffix, start, end, 'end')
  fields.body = node.value
  node.focus()
  node.setSelectionRange(start + prefix.length, start + prefix.length + selected.length)
}

function insertBayes() {
  insert('\n\n$$\n', bayes, '\n$$\n\n', false)
}

function insertMatrix() {
  insert('\n\n$$\nP = ', matrix, '\n$$\n\n', false)
}

function insertCode() {
  insert('\n\n' + codeFence + 'python\n', 'posterior = likelihood * prior / evidence', '\n' + codeFence + '\n\n')
}

async function upload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || busy.value || readOnly.value) return
  const node = textArea.value
  const start = node?.selectionStart ?? fields.body.length
  const end = node?.selectionEnd ?? start
  busy.value = true
  error.value = ''
  fileNotice.value = '正在上传图片…'
  try {
    await requireAccount(props.user)
    const form = new FormData()
    form.set('file', file)
    const result = await request<{ url: string }>('/api/uploads', { method: 'POST', form })
    if (!/^\/uploads\/[A-Za-z0-9._-]+$/.test(result.url)) throw new Error('Invalid uploaded URL')
    const alt = file.name.replace(/\.[^.]+$/, '').replace(/[\\[\]\r\n]/g, ' ').trim() || '图片'
    const markdown = '\n\n![' + alt + '](' + result.url + ')\n\n'
    fields.body = fields.body.slice(0, start) + markdown + fields.body.slice(end)
    fileNotice.value = '图片已上传。'
    await nextTick()
    node?.setSelectionRange(start + markdown.length, start + markdown.length)
  } catch (failure) {
    error.value = errorMessage(failure, '图片上传失败，请重试。')
    fileNotice.value = ''
  } finally {
    busy.value = false
  }
}

async function save(destination: PostStatus) {
  if (busy.value || readOnly.value || recovery.value) return
  if (!fields.title.trim()) {
    error.value = '请输入文章标题。'
    document.getElementById('post-title')?.focus()
    return
  }
  busy.value = true
  error.value = ''
  fileNotice.value = ''
  emit('clear-notice')
  try {
    await requireAccount(props.user)
    const original = post.value
    const result = await request<Post>(original ? '/api/studio/posts/' + original.id : '/api/studio/posts', {
      method: original ? 'PUT' : 'POST',
      json: { ...fields, status: destination },
    })
    baseline = postFields(result)
    post.value = result
    Object.assign(fields, baseline)
    recoveryUnavailable.value = !writeRecovery(key, null)
    emit('saved', result, original?.status)
  } catch (failure) {
    error.value = errorMessage(failure, '保存失败，请重试。')
  } finally {
    busy.value = false
  }
}

async function remove() {
  const original = post.value
  if (!original || busy.value || readOnly.value) return
  busy.value = true
  error.value = ''
  deleteDialog.value?.close()
  try {
    await requireAccount(props.user)
    await request<void>('/api/studio/posts/' + original.id, { method: 'DELETE' })
    writeRecovery(key, null)
    emit('deleted', original)
  } catch (failure) {
    error.value = errorMessage(failure, '删除失败，请重试。')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="editor">
    <div class="studio-head editor-head">
      <div>
        <p v-if="post" class="eyebrow">{{ statusText[status] }}</p>
        <h1 class="page-title">{{ post ? (readOnly ? '查看文章' : '编辑文章') : '新建文章' }}</h1>
      </div>
      <RouterLink v-if="post && status === 'published'" class="quiet-link" :to="{ name: 'article', params: { id: post.id } }">
        阅读已发布文章 <ArrowUpRight :size="17" aria-hidden="true" />
      </RouterLink>
    </div>

    <div v-if="recovery" class="recovery-panel">
      <p>{{ conflict ? '此标签页的未提交内容来自较早的版本。恢复前请确认需要继续编辑这一版本。' : '此标签页保留了未提交的编辑。' }}</p>
      <div class="button-group">
        <button class="button primary" type="button" @click="useRecovery">恢复编辑</button>
        <button class="button secondary" type="button" @click="discardRecovery">打开服务端版本</button>
      </div>
    </div>
    <div v-else-if="readOnly" class="readonly-post">
      <h2>{{ post?.title }}</h2>
      <p v-if="post?.summary" class="muted">{{ post.summary }}</p>
      <MarkdownBody :source="fields.body" />
    </div>

    <form v-else @submit.prevent="save(status === 'draft' ? 'draft' : status)">
      <fieldset class="editor-fieldset" :disabled="busy">
        <div class="editor-meta">
          <label class="field">
            <span>标题</span>
            <input id="post-title" v-model="fields.title" required />
          </label>
          <label class="field">
            <span>分类</span>
            <input v-model="fields.category" placeholder="例如：数学" />
          </label>
          <label class="field editor-summary">
            <span>摘要</span>
            <textarea v-model="fields.summary" rows="2"></textarea>
          </label>
        </div>

        <div class="editor-surface">
          <div class="editor-modes">
            <button type="button" class="text-button" :aria-pressed="mode === 'edit'" @click="mode = 'edit'">编辑</button>
            <button type="button" class="text-button" :aria-pressed="mode === 'preview'" @click="mode = 'preview'">预览</button>
            <button type="button" class="text-button split-toggle" :aria-pressed="mode === 'split'" @click="mode = 'split'">并排</button>
          </div>

          <div class="editor-panes" :class="{ 'is-split': mode === 'split' }">
            <div v-show="mode !== 'preview'" class="editor-input">
              <div class="editor-tools" role="group" aria-label="快捷插入">
                <button class="tool-button" type="button" @click="insert('$', 'x^2', '$')">行内公式</button>
                <button class="tool-button" type="button" @click="insert('\n\n$$\n', 'E = mc^2', '\n$$\n\n')">独立公式</button>
                <button class="tool-button" type="button" @click="insertMatrix">概率矩阵</button>
                <button class="tool-button" type="button" @click="insertBayes">贝叶斯公式</button>
                <button class="tool-button" type="button" @click="insertCode">代码块</button>
                <button class="tool-button" type="button" @click="fileInput?.click()">
                  <ImagePlus :size="17" aria-hidden="true" /> 上传图片
                </button>
                <input ref="fileInput" hidden type="file" accept="image/png,image/jpeg,image/gif,image/webp" @change="upload" />
              </div>
              <label class="sr-only" for="post-body">Markdown 正文</label>
              <textarea id="post-body" ref="textArea" v-model="fields.body" rows="14" placeholder="在此输入 Markdown，可使用系统听写。" autocomplete="off"></textarea>
            </div>

            <div v-if="mode !== 'edit'" class="editor-preview" role="region" aria-label="文章预览">
              <MarkdownBody v-if="fields.body.trim()" :source="fields.body" />
              <p v-else class="muted">输入正文后即可预览。</p>
            </div>
          </div>
        </div>

        <p v-if="recoveryUnavailable" class="muted" role="status">当前浏览器无法保留本地恢复副本。</p>
        <p v-if="fileNotice" class="muted" role="status">{{ fileNotice }}</p>
        <p v-if="error" class="form-error" role="alert">{{ error }}</p>

        <div class="editor-actions">
          <div class="button-group">
            <button class="button primary" type="button" @click="save(primaryAction.status)">{{ primaryAction.label }}</button>
            <button v-if="status === 'draft' || (status === 'pending' && user.role === 'admin')" class="button secondary" type="submit">
              {{ status === 'pending' ? '保存待审核编辑' : '保存草稿' }}
            </button>
            <button v-if="status !== 'draft'" class="button secondary" type="button" @click="save('draft')">
              {{ status === 'published' ? '撤回发布' : user.role === 'admin' ? '退回草稿' : '撤回审核' }}
            </button>
          </div>
          <button v-if="post" class="text-button delete-button" type="button" @click="deleteDialog?.showModal()">
            <Trash2 :size="17" aria-hidden="true" /> 删除文章
          </button>
        </div>
      </fieldset>
      <p v-if="busy && !fileNotice" class="muted" role="status">正在处理…</p>
    </form>

    <dialog ref="deleteDialog" class="confirm-dialog" aria-labelledby="delete-title">
      <h2 id="delete-title">删除文章？</h2>
      <p>删除「{{ post?.title }}」后无法恢复。</p>
      <div class="button-group">
        <button class="button secondary" type="button" autofocus @click="deleteDialog?.close()">取消</button>
        <button class="button primary" type="button" @click="remove">确认删除</button>
      </div>
    </dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { renderMarkdown } from '../markdown'
import 'katex/dist/katex.min.css'
import '../markdown.css'

const props = defineProps<{ source: string }>()
const html = computed(() => renderMarkdown(props.source ?? ''))
const announcement = ref('')

async function copyCode(event: MouseEvent) {
  if (!(event.target instanceof HTMLButtonElement) || !event.target.matches('.code-copy')) return
  const button = event.target
  const code = button.closest('.code-frame')?.querySelector('pre code')
  if (!code) return

  announcement.value = ''
  try {
    await navigator.clipboard.writeText(code.textContent ?? '')
    button.textContent = '已复制'
    announcement.value = '代码已复制。'
  } catch {
    const selection = window.getSelection()
    if (!selection) return
    const range = document.createRange()
    range.selectNodeContents(code)
    selection.removeAllRanges()
    selection.addRange(range)
    button.textContent = '已选中代码'
    announcement.value = '代码已选中，可以手动复制。'
  }
  window.setTimeout(() => {
    button.textContent = '复制代码'
  }, 1800)
}
</script>

<template>
  <div class="markdown">
    <div class="markdown-content" v-html="html" @click="copyCode"></div>
    <span class="sr-only" role="status">{{ announcement }}</span>
  </div>
</template>

<script setup lang="ts">
import { ArrowLeft } from '@lucide/vue'
</script>

<template>
  <section class="shell narrow page-section">
    <h1 class="page-title">页面未找到</h1>
    <p class="muted">这个地址可能已更改。</p>
    <RouterLink class="quiet-link" :to="{ name: 'home', hash: '#articles' }">
      <ArrowLeft :size="18" aria-hidden="true" /> 返回文章索引
    </RouterLink>
  </section>
</template>

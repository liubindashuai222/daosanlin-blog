<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'

const canvas = ref<HTMLCanvasElement | null>(null)
let observer: ResizeObserver | undefined

function draw() {
  const surface = canvas.value
  const context = surface?.getContext('2d')
  if (!surface || !context) return

  const { width, height } = surface.getBoundingClientRect()
  if (!width || !height) return
  const density = Math.min(window.devicePixelRatio || 1, 2)
  surface.width = Math.round(width * density)
  surface.height = Math.round(height * density)
  context.scale(density, density)

  const unit = Math.min(width / 8.1, height / 6.2)
  const x = (value: number) => width * 0.46 + value * unit
  const y = (value: number) => height * 0.51 - value * unit

  function segment(x1: number, y1: number, x2: number, y2: number) {
    context!.beginPath()
    context!.moveTo(x1, y1)
    context!.lineTo(x2, y2)
    context!.stroke()
  }

  context.fillStyle = '#e9eef7'
  context.fillRect(0, 0, width, height)
  context.lineWidth = 1
  for (let i = -18; i <= 18; i++) {
    context.strokeStyle = i % 4 === 0 ? '#ccd8ea' : '#dce4f0'
    segment(x(i / 4), 0, x(i / 4), height)
    segment(0, y(i / 4), width, y(i / 4))
  }

  context.strokeStyle = '#99afcf'
  segment(0, y(0), width, y(0))
  segment(x(0), 0, x(0), height)

  context.font = '11px ui-monospace, monospace'
  context.fillStyle = '#36557e'
  for (const value of [-3, -2, -1, 1, 2, 3]) {
    if (x(value) > 15 && x(value) < width - 22) {
      segment(x(value), y(0) - 3, x(value), y(0) + 3)
      context.fillText(String(value), x(value) + 4, y(0) + 15)
    }
    if (y(value) > 20 && y(value) < height - 12) {
      segment(x(0) - 3, y(value), x(0) + 3, y(value))
      context.fillText(String(value), x(0) + 6, y(value) - 5)
    }
  }
  context.fillText('x', width - 19, y(0) - 8)
  context.fillText('y', x(0) + 7, 16)

  // Parametrize each level of (x - 0.28y²)² + 0.64y².
  for (let level = 1; level <= 19; level++) {
    const radius = 0.21 + level * 0.127
    context.beginPath()
    for (let step = 0; step <= 200; step++) {
      const angle = step * 2 * Math.PI / 200
      const py = radius * Math.sin(angle) / 0.8
      const px = radius * Math.cos(angle) + 0.28 * py * py
      if (step === 0) context.moveTo(x(px), y(py))
      else context.lineTo(x(px), y(py))
    }
    context.lineWidth = level % 4 === 0 ? 1.5 : 1
    context.strokeStyle = level % 4 === 0 ? '#2458a0' : '#6d93c1'
    context.stroke()
  }

  context.fillStyle = '#164a93'
  context.beginPath()
  context.arc(x(0), y(0), 4, 0, 2 * Math.PI)
  context.fill()
}

onMounted(() => {
  observer = new ResizeObserver(draw)
  if (canvas.value) observer.observe(canvas.value)
  draw()
})

onUnmounted(() => observer?.disconnect())
</script>

<template>
  <figure class="contour-figure">
    <canvas ref="canvas" aria-hidden="true"></canvas>
    <figcaption>
      <span>曲面等高线</span>
      <span class="plot-equation">z = (x − 0.28y²)² + 0.64y²</span>
    </figcaption>
  </figure>
</template>

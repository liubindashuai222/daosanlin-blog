import MarkdownIt from 'markdown-it'
import DOMPurify from 'dompurify'
import katex from 'katex'
import hljs from 'highlight.js/lib/core'
import bash from 'highlight.js/lib/languages/bash'
import go from 'highlight.js/lib/languages/go'
import javascript from 'highlight.js/lib/languages/javascript'
import json from 'highlight.js/lib/languages/json'
import python from 'highlight.js/lib/languages/python'
import sql from 'highlight.js/lib/languages/sql'
import typescript from 'highlight.js/lib/languages/typescript'
import xml from 'highlight.js/lib/languages/xml'
import yaml from 'highlight.js/lib/languages/yaml'

for (const [name, language] of Object.entries({ bash, go, javascript, json, python, sql, typescript, xml, yaml })) {
  hljs.registerLanguage(name, language)
}

const md = new MarkdownIt({
  html: false,
  linkify: true,
  highlight(source, language) {
    if (!language || !hljs.getLanguage(language) || source.length > 30000) return ''
    return hljs.highlight(source, { language, ignoreIllegals: true }).value
  },
})

function wideContent(html: string, label: string): string {
  return '<div class="wide-content" role="region" tabindex="0" aria-label="' + label + '">' + html + '</div>'
}

function renderMath(latex: string, displayMode: boolean) {
  const math = latex.length <= 6000
    ? katex.renderToString(latex, { displayMode, throwOnError: false, trust: false, maxSize: 12, maxExpand: 200 })
    : md.utils.escapeHtml(latex)
  return displayMode ? wideContent(math, '公式（可横向滚动）') : '<span class="inline-math">' + math + '</span>'
}

md.inline.ruler.after('escape', 'inline_math', (state, silent) => {
  if (state.src[state.pos] !== '$') return false
  const start = state.pos + 1
  if (/[\s$]/.test(state.src[start] ?? '$')) return false
  for (let end = start; end < state.posMax; end++) {
    const character = state.src[end]
    if (character === '\n') return false
    if (character === '\\') {
      end++
      continue
    }
    if (character !== '$') continue
    if (end === start || /\s/.test(state.src[end - 1]) || /[\d$]/.test(state.src[end + 1] ?? '')) return false
    if (!silent) state.push('inline_math', '', 0).content = state.src.slice(start, end)
    state.pos = end + 1
    return true
  }
  return false
})

md.block.ruler.before('fence', 'display_math', (state, startLine, endLine, silent) => {
  if (state.sCount[startLine] - state.blkIndent >= 4) return false
  const line = (number: number) => state.src.slice(state.bMarks[number] + state.tShift[number], state.eMarks[number])
  const first = line(startLine).trim()
  if (!first.startsWith('$$')) return false

  let last = startLine
  let content = ''
  if (first === '$$') {
    for (last = startLine + 1; last < endLine; last++) {
      if (line(last).trim() === '$$') break
      if (line(last).trim() && state.sCount[last] < state.blkIndent) return false
    }
    if (last >= endLine) return false
    content = state.getLines(startLine + 1, last, state.blkIndent, false)
  } else if (first.endsWith('$$') && first.length > 4) {
    content = first.slice(2, -2)
  } else {
    return false
  }

  if (!silent) {
    const token = state.push('display_math', '', 0)
    token.block = true
    token.content = content.trim()
    token.map = [startLine, last + 1]
    state.line = last + 1
  }
  return true
}, { alt: ['paragraph', 'blockquote', 'list'] })

md.renderer.rules.inline_math = (tokens, index) => renderMath(tokens[index].content, false)
md.renderer.rules.display_math = (tokens, index) => renderMath(tokens[index].content, true)
const fence = md.renderer.rules.fence!
const codeBlock = md.renderer.rules.code_block!

const languageNames: Record<string, string> = {
  bash: 'Shell', sh: 'Shell', go: 'Go', javascript: 'JavaScript', js: 'JavaScript',
  json: 'JSON', python: 'Python', py: 'Python', sql: 'SQL', typescript: 'TypeScript',
  ts: 'TypeScript', xml: 'XML', html: 'HTML', yaml: 'YAML', yml: 'YAML',
}

function renderCode(html: string, language: string): string {
  const name = languageNames[language.toLowerCase()]
  const title = md.utils.escapeHtml(typeof name === 'string' ? name : language.slice(0, 32) || '代码')
  const tools = '<div class="code-tools"><span>' + title + '</span><button type="button" class="code-copy">复制代码</button></div>'
  return '<div class="code-frame">' + tools + wideContent(html, '代码（可横向滚动）') + '</div>'
}

md.renderer.rules.fence = (...args) => {
  const [tokens, index] = args
  return renderCode(fence(...args), tokens[index].info.trim().split(/\s+/, 1)[0])
}
md.renderer.rules.code_block = (...args) => renderCode(codeBlock(...args), '')
md.renderer.rules.table_open = () => '<div class="wide-content" tabindex="0" role="region" aria-label="表格（可横向滚动）"><table>'
md.renderer.rules.table_close = () => '</table></div>'

export function isUploadedImage(value: string): boolean {
  if (!value.startsWith('/uploads/') || value.includes('\\')) return false
  const url = new URL(value, window.location.origin)
  return url.origin === window.location.origin && url.pathname.startsWith('/uploads/')
}

const imageRule = md.renderer.rules.image!
md.renderer.rules.image = (tokens, index, options, env, renderer) => {
  const image = tokens[index]
  const src = image.attrGet('src')
  if (typeof src !== 'string' || !isUploadedImage(src)) {
    const alt = renderer.renderInlineAsText(image.children ?? [], options, env)
    return md.utils.escapeHtml(alt)
  }
  image.attrSet('loading', 'lazy')
  image.attrSet('decoding', 'async')
  return imageRule(tokens, index, options, env, renderer)
}

export function renderMarkdown(source: string): string {
  return DOMPurify.sanitize(md.render(source), {
    USE_PROFILES: { html: true, mathMl: true, svg: true },
  })
}

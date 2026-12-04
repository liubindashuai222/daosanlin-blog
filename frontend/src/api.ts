export type Role = 'author' | 'admin'
export type PostStatus = 'draft' | 'pending' | 'published'

export interface User {
  id: number
  email: string
  role: Role
}

export interface PostFields {
  title: string
  summary: string
  category: string
  body: string
}

export interface PostSummary extends Omit<PostFields, 'body'> {
  id: number
  author_id: number
  status: PostStatus
  created_at: string
  updated_at: string
}

export interface Post extends PostSummary {
  body: string
}

export interface PostList {
  total: number
  items: PostSummary[] | null
}

export class ApiError extends Error {
  constructor(readonly status: number, message: string) {
    super(message)
    this.name = 'ApiError'
  }
}

interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'DELETE'
  json?: object
  form?: FormData
  signal?: AbortSignal
}

export async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const headers = new Headers({ Accept: 'application/json' })
  if (options.json) headers.set('Content-Type', 'application/json')
  const response = await fetch(path, {
    method: options.method ?? 'GET',
    credentials: 'same-origin',
    cache: 'no-store',
    headers,
    body: options.json ? JSON.stringify(options.json) : options.form,
    signal: options.signal,
  })

  if (response.status === 204) return undefined as T
  const data = await response.json().catch(() => null)
  if (!response.ok) {
    throw new ApiError(response.status, typeof data?.error === 'string' ? data.error : '')
  }
  if (data === null) throw new ApiError(response.status, '服务返回了无法读取的数据。')
  return data as T
}

export function errorMessage(error: unknown, fallback: string): string {
  if (error instanceof ApiError) {
    if (error.status === 401) return '登录已失效，请重新登录。'
    if (error.status === 403) return '当前账号没有权限完成此操作。'
    if (error.status === 413) return error.message || '提交的内容超出大小限制。'
    if (error.status < 500 && error.message) return error.message
  }
  return fallback
}

export const statusText: Record<PostStatus, string> = {
  draft: '草稿',
  pending: '待审核',
  published: '已发布',
}

const dateFormat = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'long' })
export function formatDate(value?: string): string {
  if (!value) return ''
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '' : dateFormat.format(date)
}

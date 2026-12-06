import { shallowRef } from 'vue'
import { ApiError, request } from './api'
import type { User } from './api'
import { clearRecoveries } from './recovery'

export const user = shallowRef<User | null>(null)
export const sessionStatus = shallowRef<'loading' | 'ready' | 'error'>('loading')

let revision = 0
let inFlight: Promise<User | null> | undefined
const channel = typeof BroadcastChannel === 'undefined' ? undefined : new BroadcastChannel('daosanlin-session')

function setSession(current: User | null) {
  user.value = current
  sessionStatus.value = 'ready'
}

export function refreshSession(): Promise<User | null> {
  if (inFlight) return inFlight
  const startedRevision = revision

  inFlight = (async () => {
    try {
      const current = await request<User>('/api/auth/me')
      if (revision === startedRevision) setSession(current)
    } catch (error) {
      if (revision !== startedRevision) return user.value
      if (error instanceof ApiError && error.status === 401) setSession(null)
      else sessionStatus.value = 'error'
    } finally {
      inFlight = undefined
    }
    return sessionStatus.value === 'ready' ? user.value : null
  })()

  return inFlight
}

export async function authenticate(mode: 'login' | 'register', email: string, password: string) {
  const current = await request<User>(`/api/auth/${mode}`, {
    method: 'POST',
    json: { email, password },
  })
  revision++
  setSession(current)
  channel?.postMessage('changed')
}

export async function logout() {
  const previous = user.value
  try {
    await request<void>('/api/auth/logout', { method: 'POST' })
  } catch (error) {
    if (!(error instanceof ApiError && error.status === 401)) throw error
  }
  if (previous) clearRecoveries(previous)
  revision++
  setSession(null)
  channel?.postMessage('changed')
}

export function accountKey(current: User | null): string {
  return current ? `${current.id}:${current.email}:${current.role}` : ''
}

export async function requireAccount(expected: User) {
  const current = await refreshSession()
  if (sessionStatus.value === 'error') throw new Error('Unable to verify session')
  if (accountKey(current) !== accountKey(expected)) throw new ApiError(401, '')
}

channel?.addEventListener('message', () => {
  if (inFlight) {
    revision++
    void inFlight.then(() => refreshSession())
  } else {
    void refreshSession()
  }
})

window.addEventListener('focus', () => { void refreshSession() })

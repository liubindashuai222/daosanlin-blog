import type { PostFields, User } from './api'

interface Recovery {
  updatedAt: string
  fields: PostFields
}

function accountPrefix(user: User) {
  return `daosanlin:recovery:v1:${user.id}:${encodeURIComponent(user.email)}:`
}

export function recoveryKey(user: User, id?: number) {
  return `${accountPrefix(user)}${id ?? 'new'}`
}

export function readRecovery(key: string): Recovery | null {
  try {
    const saved: Partial<Recovery> | null = JSON.parse(sessionStorage.getItem(key) ?? 'null')
    const fields = saved?.fields
    if (typeof saved?.updatedAt === 'string' && fields &&
      [fields.title, fields.summary, fields.category, fields.body].every((value) => typeof value === 'string')) {
      return { updatedAt: saved.updatedAt, fields }
    }
  } catch {
    // The editor remains usable if browser storage is unavailable.
  }
  return null
}

export function writeRecovery(key: string, recovery: Recovery | null): boolean {
  try {
    if (recovery) sessionStorage.setItem(key, JSON.stringify(recovery))
    else sessionStorage.removeItem(key)
    return true
  } catch {
    return false
  }
}

export function clearRecoveries(user: User) {
  try {
    const prefix = accountPrefix(user)
    for (let index = sessionStorage.length - 1; index >= 0; index--) {
      const key = sessionStorage.key(index)
      if (key?.startsWith(prefix)) sessionStorage.removeItem(key)
    }
  } catch {
    // Logout can finish when browser storage is unavailable.
  }
}

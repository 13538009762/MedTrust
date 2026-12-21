import { defineStore } from 'pinia'
import { ref } from 'vue'
import { logoutApi } from '../api'
import type { User } from '../types'

export type { User }

const authClearedListeners = new Set<() => void>()

export function onAuthCleared(cb: () => void): () => void {
  authClearedListeners.add(cb)
  return () => authClearedListeners.delete(cb)
}

function notifyAuthCleared() {
  authClearedListeners.forEach((cb) => {
    try {
      cb()
    } catch {}
  })
}

// 清理历史遗留的全局 localStorage 登录信息，杜绝跨标签页账号冲突
try {
  localStorage.removeItem('medtrust_token')
  localStorage.removeItem('medtrust_user')
} catch {}

function getStoredToken(): string {
  return sessionStorage.getItem('medtrust_token') || ''
}

function getStoredUser(): User | null {
  const raw = sessionStorage.getItem('medtrust_user')
  if (!raw) return null
  try {
    return JSON.parse(raw)
  } catch {
    return null
  }
}

export const useAuthStore = defineStore('auth', () => {
  const token = ref<string>(getStoredToken())
  const user = ref<User | null>(getStoredUser())

  function setToken(newToken: string) {
    token.value = newToken
    sessionStorage.setItem('medtrust_token', newToken)
  }

  function setUser(newUser: User | null) {
    if (newUser) {
      const sanitizedUser = { ...newUser }
      delete (sanitizedUser as Record<string, unknown>).medical_key
      user.value = sanitizedUser
      sessionStorage.setItem('medtrust_user', JSON.stringify(sanitizedUser))
    } else {
      user.value = null
      token.value = ''
      sessionStorage.removeItem('medtrust_user')
      sessionStorage.removeItem('medtrust_token')
      notifyAuthCleared()
    }
  }

  function clearEncounterDrafts() {
    const draftKeys: string[] = ['medtrust_encounter_draft']
    for (let i = 0; i < sessionStorage.length; i++) {
      const key = sessionStorage.key(i)
      if (key && key.startsWith('medtrust_encounter_draft_')) {
        draftKeys.push(key)
      }
    }
    draftKeys.forEach((key) => sessionStorage.removeItem(key))
  }

  function setAuth(newToken: string, newUser: User) {
    const isSwitchingSession =
      (Boolean(token.value) && token.value !== newToken) ||
      (user.value !== null && user.value.id !== newUser.id)
    if (isSwitchingSession) {
      clearEncounterDrafts()
      notifyAuthCleared()
    }
    setToken(newToken)
    setUser(newUser)
  }

  function clearAuth() {
    token.value = ''
    user.value = null
    sessionStorage.removeItem('medtrust_token')
    sessionStorage.removeItem('medtrust_user')
    clearEncounterDrafts()
    try {
      localStorage.removeItem('medtrust_token')
      localStorage.removeItem('medtrust_user')
    } catch {}
    notifyAuthCleared()
  }

  async function logout() {
    const currentToken = token.value || sessionStorage.getItem('medtrust_token')
    if (currentToken) {
      try {
        await logoutApi()
      } catch (err) {
        console.warn('[Auth] Backend logout error or offline:', err)
      }
    }
    clearAuth()
  }

  return {
    token,
    user,
    setAuth,
    setToken,
    setUser,
    clearAuth,
    logout,
  }
})


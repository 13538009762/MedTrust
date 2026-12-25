import { onAuthCleared } from '../stores/auth'

export const ENCOUNTER_DRAFT_PREFIX = 'medtrust_encounter_draft'

export function getEncounterDraftStorageKey(userId?: number | null): string {
  return userId ? `${ENCOUNTER_DRAFT_PREFIX}_${userId}` : ENCOUNTER_DRAFT_PREFIX
}

export function readRawEncounterDraft(userId?: number | null): string | null {
  try {
    const scopedKey = getEncounterDraftStorageKey(userId)
    return sessionStorage.getItem(scopedKey) || sessionStorage.getItem(ENCOUNTER_DRAFT_PREFIX)
  } catch {
    return null
  }
}

export function clearAllEncounterDrafts(): void {
  try {
    const draftKeys: string[] = [ENCOUNTER_DRAFT_PREFIX]
    for (let i = 0; i < sessionStorage.length; i++) {
      const key = sessionStorage.key(i)
      if (key && key.startsWith(`${ENCOUNTER_DRAFT_PREFIX}_`)) {
        draftKeys.push(key)
      }
    }
    draftKeys.forEach((key) => sessionStorage.removeItem(key))
  } catch {
    // ignore storage errors in restricted environments
  }
}

let unregisterCleanup: (() => void) | null = null

export function registerEncounterDraftCleanup(): () => void {
  if (!unregisterCleanup) {
    unregisterCleanup = onAuthCleared(clearAllEncounterDrafts)
  }
  return unregisterCleanup
}

// 模块加载时自动注册，确保任意引入临床草稿模块的上下文都在退出/切换账号时清理草稿
registerEncounterDraftCleanup()

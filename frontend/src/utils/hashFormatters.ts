/**
 * 密码学哈希、交易 ID 与 IPFS CID 截断及纯剪贴板工具函数（无 UI 框架依赖）
 */

/**
 * 首尾保留、中间省略号截断展示哈希字符串。
 * 空值或无效输入安全返回 '—'。
 */
export function formatHashMiddle(
  val?: string | null,
  prefixLen = 8,
  suffixLen = 6
): string {
  if (val === null || val === undefined) return '—'
  const trimmed = String(val).trim()
  if (!trimmed || trimmed === '-' || trimmed === '—') return '—'
  if (trimmed.length <= prefixLen + suffixLen + 3) {
    return trimmed
  }
  return `${trimmed.slice(0, prefixLen)}...${trimmed.slice(-suffixLen)}`
}

/**
 * 将文本写入系统剪贴板（纯能力，不弹出 UI 提示）。
 */
export async function copyRawText(text?: string | null): Promise<boolean> {
  if (!text) return false
  const value = String(text)
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(value)
      return true
    }
    const textArea = document.createElement('textarea')
    textArea.value = value
    textArea.style.position = 'fixed'
    textArea.style.opacity = '0'
    document.body.appendChild(textArea)
    textArea.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(textArea)
    return ok
  } catch {
    return false
  }
}

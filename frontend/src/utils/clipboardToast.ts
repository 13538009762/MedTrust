import { ElMessage } from 'element-plus'
import { copyRawText } from './hashFormatters'

/**
 * 复制文本至系统剪贴板并给出 Element Plus 轻提示。
 */
export async function copyTextToClipboard(
  text?: string | null,
  label = '凭证内容'
): Promise<boolean> {
  if (!text) return false
  const ok = await copyRawText(text)
  if (ok) {
    ElMessage.success(`${label}已复制到剪贴板`)
  } else {
    ElMessage.warning('复制失败，请手动选中复制')
  }
  return ok
}

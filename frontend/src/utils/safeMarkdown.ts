/**
 * Zero-dependency XSS-safe Markdown renderer for MedTrust AI Assistant.
 *
 * Security model:
 * 1. Normalizes line endings and escapes ALL raw HTML characters (&, <, >, ", ') FIRST.
 * 2. Only emits a fixed whitelist of semantic HTML tags and safe attributes.
 * 3. Only allows http:// and https:// URLs in Markdown links (rejects javascript:, data:, vbscript:, etc.).
 */

function escapeHtml(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function sanitizeSafeUrl(rawUrl: string): string | null {
  const trimmed = rawUrl.trim()
  if (/^https?:\/\/[^\s<>"']+$/i.test(trimmed)) {
    return trimmed
  }
  return null
}

function formatInlineMarkdown(escapedText: string): string {
  const inlineCodeTokens: string[] = []
  let text = escapedText.replace(/`([^`\n]+)`/g, (_match, code: string) => {
    const token = `\u0000CODE${inlineCodeTokens.length}\u0000`
    inlineCodeTokens.push(`<code class="md-inline-code">${code}</code>`)
    return token
  })

  // Safe links: [label](https://example.com) — URL was already HTML-escaped so quotes are &quot; etc.
  text = text.replace(/\[([^\[\]]+)\]\(([^()\s]+)\)/g, (_full, label: string, url: string) => {
    const safeUrl = sanitizeSafeUrl(url)
    if (!safeUrl) {
      return `${label} (${url})`
    }
    return `<a class="md-link" href="${safeUrl}" target="_blank" rel="noopener noreferrer">${label}</a>`
  })

  // Bold + italic, bold, strikethrough, italic
  text = text.replace(/\*\*\*([^*\n]+?)\*\*\*/g, '<strong><em>$1</em></strong>')
  text = text.replace(/\*\*([^*\n]+?)\*\*/g, '<strong>$1</strong>')
  text = text.replace(/__([^_\n]+?)__/g, '<strong>$1</strong>')
  text = text.replace(/~~([^~\n]+?)~~/g, '<del>$1</del>')
  text = text.replace(/(?<!\*)\*([^*\n]+?)\*(?!\*)/g, '<em>$1</em>')

  // Restore inline code tokens
  text = text.replace(/\u0000CODE(\d+)\u0000/g, (_match, idxStr: string) => {
    const idx = Number(idxStr)
    return inlineCodeTokens[idx] ?? ''
  })

  return text
}

function splitTableRow(line: string): string[] {
  let trimmed = line.trim()
  if (trimmed.startsWith('|')) {
    trimmed = trimmed.slice(1)
  }
  if (trimmed.endsWith('|')) {
    trimmed = trimmed.slice(0, -1)
  }
  return trimmed.split('|').map((cell) => cell.trim())
}

function isTableSeparatorLine(line: string): boolean {
  const trimmed = line.trim()
  if (!trimmed.includes('|') && !trimmed.includes('-')) {
    return false
  }
  const cells = splitTableRow(trimmed)
  if (cells.length === 0) {
    return false
  }
  return cells.every((cell) => /^:?-{3,}:?$/.test(cell))
}

function parseTableAlignments(separatorLine: string): Array<'left' | 'center' | 'right'> {
  return splitTableRow(separatorLine).map((cell) => {
    const left = cell.startsWith(':')
    const right = cell.endsWith(':')
    if (left && right) return 'center'
    if (right) return 'right'
    return 'left'
  })
}

function isHorizontalRule(line: string): boolean {
  return /^(\s*)(-{3,}|\*{3,}|_{3,})\s*$/.test(line)
}

function isHeadingLine(line: string): boolean {
  return /^(#{1,4})\s+.+$/.test(line)
}

function isUnorderedListLine(line: string): boolean {
  return /^\s*(?:[-*+]|•)\s+.+$/.test(line)
}

function isOrderedListLine(line: string): boolean {
  return /^\s*\d+[.)]\s+.+$/.test(line)
}

function isBlockquoteLine(line: string): boolean {
  return /^\s*&gt;\s?/.test(line)
}

function isSpecialBlockStart(lines: string[], idx: number): boolean {
  const line = lines[idx] ?? ''
  if (/^```/.test(line.trim())) return true
  if (isHeadingLine(line)) return true
  if (isHorizontalRule(line)) return true
  if (isUnorderedListLine(line)) return true
  if (isOrderedListLine(line)) return true
  if (isBlockquoteLine(line)) return true
  if (line.includes('|') && idx + 1 < lines.length && isTableSeparatorLine(lines[idx + 1] ?? '')) {
    return true
  }
  return false
}

export function renderSafeMarkdown(source: string): string {
  if (!source) {
    return ''
  }

  const normalized = source.replace(/\r\n/g, '\n').replace(/\r/g, '\n')
  const escaped = escapeHtml(normalized)
  const lines = escaped.split('\n')
  const htmlBlocks: string[] = []

  let i = 0
  while (i < lines.length) {
    const line = lines[i] ?? ''
    const trimmed = line.trim()

    if (!trimmed) {
      i += 1
      continue
    }

    // 1. Fenced code blocks (accept arbitrary info strings to prevent cursor stall against isSpecialBlockStart)
    const fenceMatch = trimmed.match(/^```([^\n]*)$/)
    if (fenceMatch) {
      const rawInfo = (fenceMatch[1] || '').trim()
      const firstToken = rawInfo.split(/\s+/)[0] || ''
      const lang = firstToken.replace(/[^A-Za-z0-9_+-]/g, '')
      const codeLines: string[] = []
      i += 1
      while (i < lines.length && !(lines[i] ?? '').trim().startsWith('```')) {
        codeLines.push(lines[i] ?? '')
        i += 1
      }
      if (i < lines.length) {
        i += 1
      }
      const langClass = lang ? ` language-${lang}` : ''
      htmlBlocks.push(
        `<pre class="md-code-block"><code class="${langClass.trim()}">${codeLines.join('\n')}</code></pre>`,
      )
      continue
    }

    // 2. Headings (# - #### -> h3 - h5)
    const headingMatch = line.match(/^(#{1,4})\s+(.+)$/)
    if (headingMatch) {
      const level = headingMatch[1].length
      const content = formatInlineMarkdown(headingMatch[2].trim())
      const tag = level <= 2 ? 'h3' : level === 3 ? 'h4' : 'h5'
      htmlBlocks.push(`<${tag} class="md-${tag}">${content}</${tag}>`)
      i += 1
      continue
    }

    // 3. Horizontal rule
    if (isHorizontalRule(line)) {
      htmlBlocks.push('<hr class="md-hr" />')
      i += 1
      continue
    }

    // 4. GFM Pipe Table
    if (line.includes('|') && i + 1 < lines.length && isTableSeparatorLine(lines[i + 1] ?? '')) {
      const headers = splitTableRow(line)
      const alignments = parseTableAlignments(lines[i + 1] ?? '')
      i += 2
      const rows: string[][] = []
      while (i < lines.length) {
        const rowLine = lines[i] ?? ''
        if (!rowLine.trim() || !rowLine.includes('|')) {
          break
        }
        rows.push(splitTableRow(rowLine))
        i += 1
      }
      const thHtml = headers
        .map((cell, colIdx) => {
          const align = alignments[colIdx] ?? 'left'
          return `<th style="text-align:${align}">${formatInlineMarkdown(cell)}</th>`
        })
        .join('')
      const bodyHtml = rows
        .map((row) => {
          const tds = headers
            .map((_h, colIdx) => {
              const align = alignments[colIdx] ?? 'left'
              return `<td style="text-align:${align}">${formatInlineMarkdown(row[colIdx] ?? '')}</td>`
            })
            .join('')
          return `<tr>${tds}</tr>`
        })
        .join('')
      htmlBlocks.push(
        `<div class="md-table-wrap"><table class="md-table"><thead><tr>${thHtml}</tr></thead><tbody>${bodyHtml}</tbody></table></div>`,
      )
      continue
    }

    // 5. Blockquote (note: '>' was escaped to '&gt;')
    if (isBlockquoteLine(line)) {
      const quoteLines: string[] = []
      while (i < lines.length && isBlockquoteLine(lines[i] ?? '')) {
        quoteLines.push((lines[i] ?? '').replace(/^\s*&gt;\s?/, ''))
        i += 1
      }
      const inner = quoteLines.map((ql) => formatInlineMarkdown(ql)).join('<br />')
      htmlBlocks.push(`<blockquote class="md-blockquote">${inner}</blockquote>`)
      continue
    }

    // 6. Unordered list
    if (isUnorderedListLine(line)) {
      const items: string[] = []
      while (i < lines.length && isUnorderedListLine(lines[i] ?? '')) {
        const itemText = (lines[i] ?? '').replace(/^\s*(?:[-*+]|•)\s+/, '')
        items.push(`<li>${formatInlineMarkdown(itemText)}</li>`)
        i += 1
      }
      htmlBlocks.push(`<ul class="md-ul">${items.join('')}</ul>`)
      continue
    }

    // 7. Ordered list
    if (isOrderedListLine(line)) {
      const items: string[] = []
      while (i < lines.length && isOrderedListLine(lines[i] ?? '')) {
        const itemText = (lines[i] ?? '').replace(/^\s*\d+[.)]\s+/, '')
        items.push(`<li>${formatInlineMarkdown(itemText)}</li>`)
        i += 1
      }
      htmlBlocks.push(`<ol class="md-ol">${items.join('')}</ol>`)
      continue
    }

    // 8. Paragraph
    const paraLines: string[] = []
    while (i < lines.length && (lines[i] ?? '').trim() && !isSpecialBlockStart(lines, i)) {
      paraLines.push(formatInlineMarkdown(lines[i] ?? ''))
      i += 1
    }
    if (paraLines.length > 0) {
      htmlBlocks.push(`<p class="md-p">${paraLines.join('<br />')}</p>`)
    } else {
      // Defensive advance: never stall the outer loop on unrecognized special-block syntax
      htmlBlocks.push(`<p class="md-p">${formatInlineMarkdown(line)}</p>`)
      i += 1
    }
  }

  return htmlBlocks.join('')
}

import { describe, it, expect } from 'vitest'
import { renderSafeMarkdown } from '../safeMarkdown'

describe('renderSafeMarkdown', () => {
  it('renders headings, bold, italic, strikethrough, inline code, and lists', () => {
    const input = [
      '### 病历检索概览',
      '- **患者**：张三',
      '- 状态：*已授权* ~~旧状态~~ `ENC001`',
      '',
      '1. 第一条',
      '2. 第二条',
    ].join('\n')

    const html = renderSafeMarkdown(input)
    expect(html).toContain('<h4 class="md-h4">病历检索概览</h4>')
    expect(html).toContain('<ul class="md-ul">')
    expect(html).toContain('<strong>患者</strong>：张三')
    expect(html).toContain('<em>已授权</em>')
    expect(html).toContain('<del>旧状态</del>')
    expect(html).toContain('<code class="md-inline-code">ENC001</code>')
    expect(html).toContain('<ol class="md-ol">')
  })

  it('renders GFM tables wrapped in a scrollable container', () => {
    const input = [
      '| 流水号 | 机构 | 区块高度 |',
      '| :--- | :---: | ---: |',
      '| `ENC001` | 第一人民医院 | #144 |',
      '| `REC002` | 省立中心医院 | #104 |',
    ].join('\n')

    const html = renderSafeMarkdown(input)
    expect(html).toContain('<div class="md-table-wrap"><table class="md-table">')
    expect(html).toContain('<th style="text-align:left">流水号</th>')
    expect(html).toContain('<th style="text-align:center">机构</th>')
    expect(html).toContain('<th style="text-align:right">区块高度</th>')
    expect(html).toContain('<code class="md-inline-code">ENC001</code>')
    expect(html).toContain('<td style="text-align:right">#104</td>')
  })

  it('renders blockquotes, fenced code blocks, horizontal rules, and safe https links', () => {
    const input = [
      '---',
      '```json',
      '{"ok": true}',
      '```',
      '> 安全提示：经由 Go 统一安全网关鉴权返回。',
      '参考文档：[DeepSeek](https://api-docs.deepseek.com)',
    ].join('\n')

    const html = renderSafeMarkdown(input)
    expect(html).toContain('<hr class="md-hr" />')
    expect(html).toContain('<pre class="md-code-block"><code class="language-json">')
    expect(html).toContain('&quot;ok&quot;: true')
    expect(html).toContain('<blockquote class="md-blockquote">安全提示：经由 Go 统一安全网关鉴权返回。</blockquote>')
    expect(html).toContain('href="https://api-docs.deepseek.com"')
    expect(html).toContain('rel="noopener noreferrer"')
  })

  it('escapes raw HTML and neutralizes XSS vectors and javascript links', () => {
    const input = [
      '<script>alert(1)</script>',
      '<img src="x" onerror="alert(2)" />',
      '[点击](javascript:alert(3))',
      '[图片](data:text/html;base64,PHNjcmlwdD4=)',
    ].join('\n')

    const html = renderSafeMarkdown(input)
    expect(html).not.toContain('<script>')
    expect(html).not.toContain('<img ')
    expect(html).not.toContain('href="javascript:')
    expect(html).not.toContain('href="data:')
    expect(html).toContain('&lt;script&gt;alert(1)&lt;/script&gt;')
    expect(html).toContain('&lt;img src=&quot;x&quot; onerror=&quot;alert(2)&quot; /&gt;')
  })

  it('returns empty string for empty input', () => {
    expect(renderSafeMarkdown('')).toBe('')
  })

  it('handles fenced code blocks with non-standard info strings without hanging', () => {
    const input = [
      '```c#',
      'Console.WriteLine("ok");',
      '```',
      '```json:meta',
      '{"a": 1}',
      '```',
      '```python example snippet',
      'print("hi")',
      '```',
    ].join('\n')

    const html = renderSafeMarkdown(input)
    expect(html).toContain('<code class="language-c">')
    expect(html).toContain('<code class="language-jsonmeta">')
    expect(html).toContain('<code class="language-python">')
    expect(html).toContain('Console.WriteLine')
    expect(html).toContain('print(&quot;hi&quot;)')
  })
})

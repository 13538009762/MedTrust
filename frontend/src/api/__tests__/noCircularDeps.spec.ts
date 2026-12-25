import { describe, it, expect } from 'vitest'
import fs from 'node:fs'
import path from 'node:path'

const SRC_ROOT = path.resolve(__dirname, '../..')

function walkFiles(dir: string): string[] {
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === '__tests__' || entry.name === 'node_modules') continue
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      out.push(...walkFiles(full))
    } else if (/\.(ts|vue)$/.test(entry.name) && !entry.name.endsWith('.spec.ts')) {
      out.push(full)
    }
  }
  return out
}

function resolveImport(srcFile: string, spec: string): string | null {
  let target: string
  if (spec.startsWith('@/')) {
    target = path.join(SRC_ROOT, spec.slice(2))
  } else if (spec.startsWith('.')) {
    target = path.resolve(path.dirname(srcFile), spec)
  } else {
    return null
  }
  const candidates = [target, `${target}.ts`, `${target}.vue`, path.join(target, 'index.ts')]
  for (const cand of candidates) {
    if (fs.existsSync(cand) && fs.statSync(cand).isFile()) {
      return path.relative(SRC_ROOT, cand).replace(/\\/g, '/')
    }
  }
  return null
}

describe('Frontend module dependency DAG', () => {
  it('contains zero circular import cycles across production .ts/.vue files', () => {
    const graph = new Map<string, Set<string>>()
    for (const file of walkFiles(SRC_ROOT)) {
      const rel = path.relative(SRC_ROOT, file).replace(/\\/g, '/')
      let text = fs.readFileSync(file, 'utf-8')
      if (file.endsWith('.vue')) {
        const match = text.match(/<script[^>]*>([\s\S]*?)<\/script>/)
        text = match ? match[1] : ''
      }
      const deps = new Set<string>()
      const re = /(?:import|export)\s+(?:type\s+)?(?:[\s\S]*?\s+from\s+)?['"]([^'"]+)['"]/g
      let m: RegExpExecArray | null
      while ((m = re.exec(text)) !== null) {
        const resolved = resolveImport(file, m[1])
        if (resolved) deps.add(resolved)
      }
      graph.set(rel, deps)
    }

    const visited = new Set<string>()
    const inStack = new Set<string>()
    const cycles = new Set<string>()

    function dfs(node: string, stack: string[]) {
      visited.add(node)
      inStack.add(node)
      for (const next of graph.get(node) ?? []) {
        if (inStack.has(next)) {
          const cycle = stack.slice(stack.indexOf(next)).concat(next)
          cycles.add(cycle.join(' -> '))
        } else if (!visited.has(next)) {
          dfs(next, [...stack, next])
        }
      }
      inStack.delete(node)
    }

    for (const node of graph.keys()) {
      if (!visited.has(node)) dfs(node, [node])
    }

    expect(Array.from(cycles)).toEqual([])
  })
})

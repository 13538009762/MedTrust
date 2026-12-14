/**
 * 急诊患者搜索、致敏史判定与院感防护等级格式化工具
 */

const ADVERSATIVE_RE = /但是|然而|不过(?!敏)|唯独|但|却/
const EXACT_SAFE_ALLERGY_RE = /^(?:无|暂无|阴性|未见|未发现|否认|未报告|未登记|不详|无已知|无明确|明确否认.*|否认.*|暂无.*|暂未.*|未见.*|未发现.*|未报告.*|无(?:任何|明显|已知|明确|既往)?(?:药物|食物|临床)?过敏.*|对?[^\s,，;；。]{1,12}(?:药物|食物)?不过敏|[^\s,，;；。]{1,12}皮试阴性)$/

export function hasRealAllergy(candOrAllergies?: any, depth = 0): boolean {
  if (!candOrAllergies || depth > 5) return false
  if (typeof candOrAllergies === 'object') {
    if (typeof candOrAllergies.has_allergies === 'boolean') {
      return candOrAllergies.has_allergies
    }
    return hasRealAllergy(candOrAllergies.allergies, depth + 1)
  }
  const t = String(candOrAllergies).trim()
  if (!t || t === '-' || t === '未登记' || t.toLowerCase() === 'none' || t.toLowerCase() === 'n/a') return false
  const clauses = t.split(/[,，;；。\n]+/).map(s => s.trim()).filter(Boolean)
  if (clauses.length === 0) return false
  return clauses.some(clause => {
    const advMatch = ADVERSATIVE_RE.exec(clause)
    if (advMatch && advMatch.index !== undefined) {
      const left = clause.slice(0, advMatch.index).trim()
      const right = clause.slice(advMatch.index + advMatch[0].length).trim()
      const leftAllergy = left.length > 0 && !EXACT_SAFE_ALLERGY_RE.test(left)
      const rightAllergy = right.length > 0 && !EXACT_SAFE_ALLERGY_RE.test(right)
      return leftAllergy || rightAllergy
    }
    return !EXACT_SAFE_ALLERGY_RE.test(clause)
  })
}

export function formatProtectionLevel(alert?: any): string {
  if (!alert) return '二级防护'
  if (
    alert.risk_level === 'DEIDENTIFIED' ||
    alert.risk_level === 'CRITICAL' ||
    String(alert.precaution_level || '').startsWith('LEVEL_3')
  ) {
    return '三级防护'
  }
  const lvl = alert.level || '二级'
  if (typeof lvl === 'string') {
    if (lvl.endsWith('级防护')) return lvl
    if (lvl.endsWith('级')) return `${lvl}防护`
    if (lvl === '2' || lvl === '二') return '二级防护'
    if (lvl === '3' || lvl === '三') return '三级防护'
    if (lvl === '1' || lvl === '一') return '一级防护'
  }
  return '二级防护'
}

export function formatInfectionSummary(text?: string): string {
  if (!text) return '既往/长期携带病史'
  return text.replace(/必定\/长期携带病史/g, '既往/长期携带病史').replace(/必定携带/g, '长期携带')
}

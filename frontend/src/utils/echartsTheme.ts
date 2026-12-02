// src/utils/echartsTheme.ts — MedTrust 2.0 Swiss Clinical Paper ECharts 统一视觉配置

export const CLINICAL_PALETTE: readonly string[] = [
  '#0284c7',
  '#0d9488',
  '#059669',
  '#d97706',
  '#e11d48',
  '#475569',
]

export const CLINICAL_RISK_PALETTE: readonly string[] = [
  '#059669',
  '#d97706',
  '#dc2626',
  '#0369a1',
]

export const CLINICAL_HEATMAP_RAMP: readonly string[] = [
  '#f8fafc',
  '#e0f2fe',
  '#7dd3fc',
  '#0284c7',
  '#075985',
]

export const CLINICAL_TOOLTIP_STYLE = {
  backgroundColor: 'rgba(255, 255, 255, 0.96)',
  borderColor: '#e2e8f0',
  borderWidth: 1,
  padding: [10, 14] as [number, number],
  textStyle: {
    color: '#0f172a',
    fontSize: 12,
  },
  extraCssText:
    'box-shadow: 0 8px 24px -4px rgba(15, 23, 42, 0.12); border-radius: 8px;',
}

export const CLINICAL_AXIS_LINE = {
  lineStyle: { color: '#e2e8f0' },
}

export const CLINICAL_SPLIT_LINE = {
  lineStyle: { color: '#f1f5f9', type: 'dashed' as const },
}

export const CLINICAL_AXIS_LABEL = {
  color: '#64748b',
  fontSize: 11,
}

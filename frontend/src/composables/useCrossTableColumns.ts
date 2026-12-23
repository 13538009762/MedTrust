// WP-16: 跨院检索表格自定义列持久化记忆 (从 CrossQueryView 迁入, 行为与提示文案保持原样)
import { ref, computed } from 'vue'
import { ElMessage } from 'element-plus'
import type { TableColumnItem } from '@/types/clinical'

const DEFAULT_COLUMNS: TableColumnItem[] = [
  { key: 'record_no', label: '病历单号', visible: true, width: '145' },
  { key: 'patient', label: '就诊患者', visible: true, minWidth: '136' },
  { key: 'hospital', label: '机构 / 开具医生', visible: true, minWidth: '155' },
  { key: 'doctor', label: '开具医生(独立列)', visible: false, width: '115' },
  { key: 'data_type', label: '类别', visible: true, width: '84' },
  { key: 'course', label: '发病与病程', visible: false, width: '130' },
  { key: 'diagnosis', label: '检查项目与临床诊断', visible: true, minWidth: '190' },
  { key: 'tamper', label: '防篡改状态', visible: true, width: '94' },
  { key: 'auth_status', label: '调阅授权状态', visible: true, width: '118' },
  { key: 'date', label: '就诊日期', visible: true, width: '102' },
  { key: 'action', label: '调阅操作', visible: true, width: '196', fixed: 'right' },
]

const STORAGE_KEY_COLUMNS = 'medtrust_doctor_cross_columns_v2'

export function useCrossTableColumns() {
  const tableColumns = ref<TableColumnItem[]>(loadColumnsConfig())

  function loadColumnsConfig(): TableColumnItem[] {
    try {
      const saved = localStorage.getItem(STORAGE_KEY_COLUMNS)
      if (saved) {
        const parsed: Record<string, boolean> = JSON.parse(saved)
        return DEFAULT_COLUMNS.map(col => ({
          ...col,
          visible: parsed[col.key] !== undefined ? parsed[col.key] : col.visible
        }))
      }
    } catch (e) {
      console.warn('Failed to load column config from localStorage', e)
    }
    return DEFAULT_COLUMNS.map(c => ({ ...c }))
  }

  function saveColumnsConfig() {
    try {
      const map: Record<string, boolean> = {}
      tableColumns.value.forEach(col => {
        map[col.key] = col.visible
      })
      localStorage.setItem(STORAGE_KEY_COLUMNS, JSON.stringify(map))
    } catch (e) {
      console.warn('Failed to save column config to localStorage', e)
    }
  }

  function isColumnVisible(key: string): boolean {
    const found = tableColumns.value.find(c => c.key === key)
    return found ? found.visible : true
  }

  function resetColumns() {
    tableColumns.value = DEFAULT_COLUMNS.map(c => ({ ...c }))
    saveColumnsConfig()
    ElMessage.success('已恢复表格默认列显示')
  }

  function selectAllColumns() {
    tableColumns.value.forEach(c => { c.visible = true })
    saveColumnsConfig()
    ElMessage.success('已显示全部列')
  }

  function toggleColumnVisibility(key: string, visible: boolean) {
    const col = tableColumns.value.find(c => c.key === key)
    if (col) {
      col.visible = visible
      saveColumnsConfig()
    }
  }

  const visibleColumnsCount = computed(() => {
    return tableColumns.value.filter(c => c.visible).length
  })

  return { tableColumns, saveColumnsConfig, isColumnVisible, resetColumns, selectAllColumns, toggleColumnVisibility, visibleColumnsCount }
}
// WP-16: 视口尺寸自适应指标（跨视图统一复用）
import { ref, computed, onMounted, onUnmounted } from 'vue'

export interface ViewportMetricsOptions {
  wideBreakpoint?: number
}

export function useViewportMetrics(options: ViewportMetricsOptions = {}) {
  const wideBreakpoint = options.wideBreakpoint ?? 1360
  const windowWidth = ref(typeof window !== 'undefined' ? window.innerWidth : wideBreakpoint)
  const windowHeight = ref(typeof window !== 'undefined' ? window.innerHeight : 900)

  function handleResize() {
    windowWidth.value = window.innerWidth
    windowHeight.value = window.innerHeight
  }

  const isWideScreen = computed(() => windowWidth.value >= wideBreakpoint)

  // 动态自适应表格最大高度：在笔记本或小屏幕上保证底部的水平拖动条和分页栏始终在屏幕内
  const tableMaxHeight = computed(() => {
    const h = windowHeight.value - 410
    return Math.max(h, 320) + 'px'
  })

  onMounted(() => {
    handleResize()
    window.addEventListener('resize', handleResize)
  })

  onUnmounted(() => {
    window.removeEventListener('resize', handleResize)
  })

  return { windowWidth, windowHeight, isWideScreen, tableMaxHeight }
}

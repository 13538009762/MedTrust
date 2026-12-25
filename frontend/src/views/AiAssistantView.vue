<template>
  <div class="ai-workspace-shell">
    <!-- 移动端历史会话遮罩 -->
    <div
      v-if="isCompact && mobileHistoryOpen"
      class="history-backdrop"
      aria-hidden="true"
      @click="mobileHistoryOpen = false"
    ></div>

    <!-- 左侧会话历史栏（支持新建、切换、删除、7 天自动保留） -->
    <aside :class="['ai-history-rail', { 'is-compact': isCompact, 'is-open': isCompact && mobileHistoryOpen }]">
      <div class="rail-header">
        <button
          type="button"
          class="new-chat-btn"
          @click="handleNewChat"
        >
          <el-icon :size="15"><Plus /></el-icon>
          <span>新建对话</span>
        </button>
        <button
          v-if="isCompact"
          type="button"
          class="rail-close-btn"
          aria-label="关闭历史会话栏"
          @click="mobileHistoryOpen = false"
        >
          <el-icon :size="16"><Close /></el-icon>
        </button>
      </div>

      <div class="rail-retention-bar">
        <div class="retention-label">
          <el-icon :size="13"><Clock /></el-icon>
          <span>本地保留 7 天 · 过期自动清理</span>
        </div>
        <button
          v-if="hasHistory"
          type="button"
          class="rail-clear-btn"
          @click="handleClearAll"
        >
          清空
        </button>
      </div>

      <div class="rail-scroll">
        <div v-if="aiChat.groupedConversations.length === 0" class="rail-empty">
          <el-icon :size="24" class="rail-empty-icon"><ChatDotRound /></el-icon>
          <p class="rail-empty-title">暂无历史对话</p>
          <p class="rail-empty-sub">发送消息后将自动保存在本机 7 天，切换页面或刷新不丢失</p>
        </div>

        <div
          v-for="group in aiChat.groupedConversations"
          :key="group.label"
          class="conv-group"
        >
          <div class="conv-group-label">{{ group.label }}</div>
          <div
            v-for="conv in group.items"
            :key="conv.id"
            class="conv-item"
            :class="{ 'is-active': conv.id === aiChat.activeConversationId }"
            role="button"
            tabindex="0"
            @click="handleSelectConversation(conv.id)"
            @keydown.enter.prevent="handleSelectConversation(conv.id)"
          >
            <div class="conv-item-main">
              <div class="conv-item-title" :title="conv.title">{{ conv.title }}</div>
              <div class="conv-item-meta">
                <span>{{ formatRelativeChatTime(conv.updatedAt) }}</span>
                <span
                  v-if="getRetentionRemainingDays(conv.updatedAt) <= 3"
                  class="conv-expire-pill"
                >
                  剩 {{ getRetentionRemainingDays(conv.updatedAt) }} 天
                </span>
              </div>
            </div>
            <button
              type="button"
              class="conv-delete-btn"
              title="删除此对话"
              :aria-label="`删除对话 ${conv.title}`"
              @click.stop="handleDeleteConversation(conv.id)"
            >
              <el-icon :size="13"><Delete /></el-icon>
            </button>
          </div>
        </div>
      </div>

      <div class="rail-footer">
        <div class="rail-footer-badge">
          <span class="rf-dot"></span>
          <span>受控零直连 · Go 网关统一鉴权</span>
        </div>
      </div>
    </aside>

    <!-- 右侧主对话舞台 -->
    <section class="ai-stage">
      <header class="stage-header">
        <div class="stage-header-left">
          <button
            v-if="isCompact"
            type="button"
            class="stage-menu-btn"
            aria-label="打开历史对话列表"
            @click="mobileHistoryOpen = true"
          >
            <el-icon :size="17"><ChatLineSquare /></el-icon>
          </button>
          <div class="stage-title-wrap">
            <h2 class="stage-title">{{ activeTitle }}</h2>
            <span class="stage-role-pill">{{ currentRoleLabel }}</span>
          </div>
        </div>

        <div class="stage-header-right">
          <div class="compliance-pill">
            <el-icon :size="14"><CircleCheck /></el-icon>
            <span>仅在获权范围内检索 · 零诊断零处方</span>
          </div>
          <button
            type="button"
            class="stage-new-btn"
            title="新建对话"
            @click="handleNewChat"
          >
            <el-icon :size="14"><Plus /></el-icon>
            <span>新对话</span>
          </button>
        </div>
      </header>

      <!-- 滚动消息区 -->
      <div ref="messagesEl" class="stage-messages">
        <!-- 空对话欢迎引导 -->
        <div v-if="activeMessages.length === 0" class="welcome-canvas">
          <div class="welcome-emblem-ring">
            <img src="/emblem.png" width="46" height="46" alt="MedTrust AI" class="welcome-emblem" />
          </div>
          <h3 class="welcome-heading">MedTrust 受控检索 AI 助手</h3>
          <p class="welcome-desc">
            已识别您为「<strong>{{ currentRoleLabel }}</strong>」。所有提问均经 Go 统一安全网关校验权限、脱敏处理并记录审计轨迹；支持 Markdown 表格与结构化报告展示。
          </p>
          <div class="starter-grid">
            <button
              v-for="(item, idx) in starterPrompts"
              :key="idx"
              type="button"
              class="starter-card"
              :disabled="aiChat.isAnyLoading"
              @click="sendQuickPrompt(item.prompt)"
            >
              <div class="starter-card-top">
                <span class="starter-tag">{{ item.tag }}</span>
                <el-icon class="starter-arrow" :size="14"><ArrowRight /></el-icon>
              </div>
              <div class="starter-text">{{ item.prompt }}</div>
            </button>
          </div>
        </div>

        <!-- 消息流 -->
        <div v-else class="messages-track">
          <article
            v-for="msg in activeMessages"
            :key="msg.id"
            :class="['msg-row', msg.sender === 'user' ? 'is-user' : 'is-ai']"
          >
            <div class="msg-avatar">
              <el-avatar
                v-if="msg.sender === 'user'"
                :size="34"
                :src="auth.user?.avatar"
                class="user-msg-avatar"
              >
                {{ (auth.user?.real_name || auth.user?.username || '我').charAt(0) }}
              </el-avatar>
              <div v-else class="ai-msg-avatar-box">
                <img src="/emblem.png" width="24" height="24" alt="MedTrust AI" />
              </div>
            </div>

            <div class="msg-body-wrap">
              <div class="msg-meta-row">
                <span class="msg-sender-name">
                  {{ msg.sender === 'user' ? (auth.user?.real_name || '我') : 'MedTrust AI 助手' }}
                </span>
                <span class="msg-time">{{ formatMsgTime(msg.createdAt) }}</span>
              </div>

              <!-- 用户消息纯文本展示 -->
              <div v-if="msg.sender === 'user'" class="user-bubble">
                {{ msg.text }}
              </div>

              <!-- AI 消息统一安全 Markdown 渲染 -->
              <div v-else class="ai-card">
                <div class="mt-markdown-body" v-html="renderSafeMarkdown(msg.text)"></div>

                <!-- 折叠式安全网关鉴权轨迹 -->
                <details v-if="msg.tool_trace && msg.tool_trace.length" class="trace-panel">
                  <summary class="trace-summary">
                    <span class="trace-summary-left">
                      <el-icon :size="14" class="trace-icon"><Connection /></el-icon>
                      <span>安全网关鉴权轨迹（{{ msg.tool_trace.length }} 步 · 点击展开核验）</span>
                    </span>
                    <el-tag
                      size="small"
                      :type="getTraceBadge(msg.tool_trace).type"
                      effect="light"
                    >
                      {{ getTraceBadge(msg.tool_trace).text }}
                    </el-tag>
                  </summary>
                  <div class="trace-list">
                    <div
                      v-for="(trace, tIdx) in msg.tool_trace"
                      :key="tIdx"
                      class="trace-item"
                      :class="trace.status_code === 200 ? 'is-pass' : 'is-intercept'"
                    >
                      <div class="trace-item-top">
                        <code class="trace-tool">{{ trace.tool }}</code>
                        <el-tag
                          size="small"
                          :type="trace.status_code === 200 ? 'success' : 'danger'"
                          effect="light"
                        >
                          HTTP {{ trace.status_code }} · {{ trace.auth_check === 'PASSED' ? '网关核准' : trace.auth_check === 'PARTIAL_MASKED_BY_GATEKEEPER' ? '脱敏放行' : '网关拦截' }}
                        </el-tag>
                      </div>
                      <div class="trace-item-grid">
                        <div class="trace-row">
                          <span class="trace-lbl">端点：</span>
                          <code class="trace-code">{{ trace.endpoint }}</code>
                        </div>
                        <div v-if="trace.gate1_guard" class="trace-row">
                          <span class="trace-lbl">关卡 1：</span>
                          <span>{{ trace.gate1_guard }}</span>
                        </div>
                        <div v-if="trace.gate2_semantic" class="trace-row">
                          <span class="trace-lbl">关卡 2：</span>
                          <span>{{ trace.gate2_semantic }}</span>
                        </div>
                        <div v-if="trace.gate3_post_check" class="trace-row">
                          <span class="trace-lbl">关卡 3：</span>
                          <span>{{ trace.gate3_post_check }}</span>
                        </div>
                      </div>
                    </div>
                  </div>
                </details>

                <div class="ai-card-actions">
                  <button
                    type="button"
                    class="copy-btn"
                    @click="copyMessage(msg.text)"
                  >
                    <el-icon :size="13"><CopyDocument /></el-icon>
                    <span>复制 Markdown</span>
                  </button>
                  <span v-if="msg.tool" class="tool-badge">
                    工具：{{ msg.tool }}
                  </span>
                </div>
              </div>
            </div>
          </article>

          <!-- 生成中状态 -->
          <div v-if="aiChat.isCurrentLoading" class="msg-row is-ai">
            <div class="msg-avatar">
              <div class="ai-msg-avatar-box is-pulsing">
                <img src="/emblem.png" width="24" height="24" alt="MedTrust AI" />
              </div>
            </div>
            <div class="msg-body-wrap">
              <div class="ai-card loading-card">
                <span class="typing-dots" aria-hidden="true">
                  <span></span><span></span><span></span>
                </span>
                <span>正在通过 Go 安全网关鉴权并调用 DeepSeek 组织回复...</span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 底部输入区 -->
      <footer class="stage-composer-dock">
        <div v-if="activeMessages.length > 0" class="composer-chips">
          <button
            v-for="(item, idx) in starterPrompts"
            :key="idx"
            type="button"
            class="composer-chip"
            :disabled="aiChat.isAnyLoading"
            @click="sendQuickPrompt(item.prompt)"
          >
            {{ item.prompt }}
          </button>
        </div>

        <div class="composer-box">
          <textarea
            ref="textareaEl"
            v-model="draftInput"
            class="composer-textarea"
            rows="2"
            :placeholder="inputPlaceholder"
            :disabled="aiChat.isAnyLoading && !aiChat.isCurrentLoading"
            @keydown="handleComposerKeydown"
          ></textarea>
          <div class="composer-toolbar">
            <span class="composer-hint">Enter 发送 · Shift + Enter 换行 · 对话记录在本机保留 7 天</span>
            <button
              v-if="aiChat.isCurrentLoading"
              type="button"
              class="stop-btn"
              @click="aiChat.stopGeneration()"
            >
              <span>停止生成</span>
            </button>
            <button
              v-else
              type="button"
              class="send-btn"
              :disabled="!canSend"
              @click="handleSend"
            >
              <el-icon :size="15"><Promotion /></el-icon>
              <span>发送</span>
            </button>
          </div>
        </div>
      </footer>
    </section>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, nextTick, onMounted, onActivated, onUnmounted } from 'vue'
import {
  Plus,
  Close,
  Clock,
  ChatDotRound,
  ChatLineSquare,
  Delete,
  CircleCheck,
  ArrowRight,
  Connection,
  CopyDocument,
  Promotion,
} from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useAuthStore } from '../stores/auth'
import {
  useAiChatStore,
  formatRelativeChatTime,
  getRetentionRemainingDays,
  type AiToolTraceItem,
} from '../stores/aiChat'
import { renderSafeMarkdown } from '../utils/safeMarkdown'

defineOptions({ name: 'AiAssistantView' })

interface StarterPrompt {
  tag: string
  prompt: string
}

const ROLE_LABEL_MAP: Record<string, string> = {
  doctor: '执业医生',
  patient: '就诊患者',
  supervisor: '卫健监管专员',
  admin: '系统管理员',
}

const auth = useAuthStore()
const aiChat = useAiChatStore()

const messagesEl = ref<HTMLDivElement | null>(null)
const textareaEl = ref<HTMLTextAreaElement | null>(null)
const viewportWidth = ref<number>(window.innerWidth)
const mobileHistoryOpen = ref<boolean>(false)

const isCompact = computed<boolean>(() => viewportWidth.value <= 960)

const currentRoleLabel = computed<string>(() => {
  const role = auth.user?.role ?? ''
  return ROLE_LABEL_MAP[role] ?? '受控用户'
})

const starterPrompts = computed<StarterPrompt[]>(() => {
  const role = auth.user?.role
  if (role === 'patient') {
    return [
      { tag: '授权策略', prompt: '我现在授权了哪些医生？' },
      { tag: '个人病历', prompt: '查询我的最近就诊病历' },
      { tag: '急诊通知', prompt: '查看近期有没有紧急破窗调阅通知' },
    ]
  }
  if (role === 'supervisor') {
    return [
      { tag: '风险审计', prompt: '今天有哪些高风险调阅事件？' },
      { tag: '破窗复核', prompt: '查看待审核的紧急访问事件' },
      { tag: '存证核验', prompt: '核验最近一次归档病历的防篡改状态' },
    ]
  }
  if (role === 'admin') {
    return [
      { tag: '全网态势', prompt: '查看全网存证与风险概况' },
      { tag: '风险审计', prompt: '今天有哪些高风险调阅事件？' },
    ]
  }
  return [
    { tag: '跨院检索', prompt: '查询张三最近的检查记录' },
    { tag: '存证核验', prompt: '核验最近一次门诊病历的防篡改状态' },
    { tag: '接诊总览', prompt: '查询本院近期接诊记录' },
  ]
})

const inputPlaceholder = computed<string>(() => {
  const first = starterPrompts.value[0]?.prompt
  return first ? `输入自然语言指令，如：${first}` : '输入您要检索的医疗数据问题...'
})

const activeMessages = computed(() => aiChat.activeConversation?.messages ?? [])

const activeTitle = computed<string>(() => {
  return aiChat.activeConversation?.title || '新对话'
})

const hasHistory = computed<boolean>(() => {
  return aiChat.conversations.some((c) => c.messages.length > 0)
})

const draftInput = computed<string>({
  get: () => aiChat.getDraft(aiChat.activeConversationId),
  set: (val: string) => {
    if (aiChat.activeConversationId) {
      aiChat.setDraft(aiChat.activeConversationId, val)
    }
  },
})

const canSend = computed<boolean>(() => {
  return Boolean(draftInput.value.trim()) && !aiChat.isAnyLoading
})

function formatMsgTime(ts: number): string {
  const d = new Date(ts)
  const hh = String(d.getHours()).padStart(2, '0')
  const mm = String(d.getMinutes()).padStart(2, '0')
  return `${hh}:${mm}`
}

function getTraceBadge(traceList: AiToolTraceItem[]): { type: 'success' | 'warning' | 'danger'; text: string } {
  if (traceList.some((t) => t.status_code !== 200 || t.auth_check?.startsWith('INTERCEPTED'))) {
    return { type: 'danger', text: '存在合规拦截' }
  }
  if (traceList.some((t) => t.auth_check === 'PARTIAL_MASKED_BY_GATEKEEPER')) {
    return { type: 'warning', text: '部分脱敏放行' }
  }
  return { type: 'success', text: '全部核准通过' }
}

function scrollToBottom(instant = false): void {
  nextTick(() => {
    if (!messagesEl.value) return
    messagesEl.value.scrollTo({
      top: messagesEl.value.scrollHeight,
      behavior: instant ? 'auto' : 'smooth',
    })
  })
}

function handleNewChat(): void {
  aiChat.createNewConversation()
  mobileHistoryOpen.value = false
  nextTick(() => {
    textareaEl.value?.focus()
  })
}

function handleSelectConversation(id: string): void {
  aiChat.selectConversation(id)
  mobileHistoryOpen.value = false
  scrollToBottom(true)
}

function handleDeleteConversation(id: string): void {
  aiChat.deleteConversation(id)
}

async function handleClearAll(): Promise<void> {
  try {
    await ElMessageBox.confirm('确定清空当前账号在本机保存的全部对话记录吗？此操作不可撤销。', '清空历史对话', {
      type: 'warning',
      confirmButtonText: '确认清空',
      cancelButtonText: '取消',
    })
    aiChat.clearAllConversations()
    ElMessage.success('已清空历史对话')
  } catch {
    // cancelled
  }
}

async function handleSend(): Promise<void> {
  if (!canSend.value) return
  const query = draftInput.value.trim()
  await aiChat.sendMessage(query, auth.user?.id)
  scrollToBottom()
}

function sendQuickPrompt(prompt: string): void {
  if (aiChat.isAnyLoading) return
  void aiChat.sendMessage(prompt, auth.user?.id)
  scrollToBottom()
}

function handleComposerKeydown(event: KeyboardEvent): void {
  if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
    event.preventDefault()
    void handleSend()
  }
}

async function copyMessage(text: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success('已复制 Markdown 内容')
  } catch {
    ElMessage.warning('复制失败，请手动选中复制')
  }
}

function handleResize(): void {
  viewportWidth.value = window.innerWidth
  if (!isCompact.value) {
    mobileHistoryOpen.value = false
  }
}

watch(
  () => auth.user?.id,
  (uid) => {
    aiChat.ensureUserSession(uid)
    scrollToBottom(true)
  },
  { immediate: true },
)

watch(
  () => activeMessages.value.length,
  () => {
    scrollToBottom()
  },
)

watch(
  () => aiChat.isCurrentLoading,
  (loading) => {
    if (loading) scrollToBottom()
  },
)

onMounted(() => {
  window.addEventListener('resize', handleResize)
  aiChat.ensureUserSession(auth.user?.id)
  scrollToBottom(true)
})

onActivated(() => {
  aiChat.ensureUserSession(auth.user?.id)
  scrollToBottom(true)
})

onUnmounted(() => {
  window.removeEventListener('resize', handleResize)
})
</script>

<style scoped>
.ai-workspace-shell {
  position: relative;
  display: flex;
  flex: 1;
  min-height: 0;
  height: 100%;
  border-radius: 18px;
  overflow: hidden;
  border: 1px solid rgba(255, 255, 255, 0.94);
  background: linear-gradient(180deg, rgba(255, 255, 255, 0.9) 0%, rgba(247, 251, 255, 0.88) 100%);
  box-shadow:
    0 14px 36px -14px rgba(20, 76, 160, 0.14),
    0 2px 8px rgba(15, 37, 68, 0.04),
    inset 0 1px 0 rgba(255, 255, 255, 0.96);
}

/* 左侧历史会话栏 */
.ai-history-rail {
  width: 272px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  min-height: 0;
  background: linear-gradient(180deg, rgba(244, 249, 255, 0.92) 0%, rgba(238, 245, 254, 0.84) 100%);
  border-right: 1px solid rgba(212, 226, 246, 0.78);
}

.rail-header {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 14px 14px 10px;
  flex-shrink: 0;
}

.new-chat-btn {
  flex: 1;
  height: 40px;
  border: none;
  border-radius: 11px;
  background: linear-gradient(135deg, #2b86ff 0%, #1668f3 100%);
  color: #ffffff;
  font: inherit;
  font-size: 13.5px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  cursor: pointer;
  box-shadow: 0 8px 18px -8px rgba(22, 104, 243, 0.52);
  transition: transform 0.14s ease, box-shadow 0.16s ease, filter 0.16s ease;
}

.new-chat-btn:hover {
  filter: brightness(1.04);
  box-shadow: 0 10px 22px -8px rgba(22, 104, 243, 0.58);
}

.new-chat-btn:active {
  transform: translateY(1px);
}

.rail-close-btn {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  border: 1px solid #d5e4f5;
  background: #ffffff;
  color: #445976;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.rail-retention-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 14px 10px;
  border-bottom: 1px solid rgba(212, 226, 246, 0.6);
  flex-shrink: 0;
}

.retention-label {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  color: #5b7290;
}

.rail-clear-btn {
  border: none;
  background: transparent;
  color: #64748b;
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
  padding: 2px 6px;
  border-radius: 6px;
  transition: color 0.15s ease, background-color 0.15s ease;
}

.rail-clear-btn:hover {
  color: #e11d48;
  background: rgba(225, 29, 72, 0.08);
}

.rail-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 10px 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.rail-empty {
  padding: 38px 16px;
  text-align: center;
  color: #6b7f99;
}

.rail-empty-icon {
  color: #94b3d8;
  margin-bottom: 8px;
}

.rail-empty-title {
  margin: 0 0 6px;
  font-size: 13px;
  font-weight: 600;
  color: #445976;
}

.rail-empty-sub {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: #7b8fa8;
}

.conv-group {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.conv-group-label {
  padding: 0 8px 4px;
  font-size: 11px;
  font-weight: 700;
  color: #6b819d;
  letter-spacing: 0.3px;
}

.conv-item {
  position: relative;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 9px 10px;
  border-radius: 10px;
  cursor: pointer;
  border: 1px solid transparent;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.conv-item:hover {
  background: rgba(255, 255, 255, 0.72);
  border-color: rgba(196, 217, 242, 0.72);
}

.conv-item.is-active {
  background: #ffffff;
  border-color: rgba(22, 119, 255, 0.28);
  box-shadow: 0 4px 12px -8px rgba(22, 104, 243, 0.32);
}

.conv-item.is-active::before {
  content: '';
  position: absolute;
  left: 0;
  top: 9px;
  bottom: 9px;
  width: 3px;
  border-radius: 0 3px 3px 0;
  background: #1677ff;
}

.conv-item-main {
  flex: 1;
  min-width: 0;
}

.conv-item-title {
  font-size: 13px;
  font-weight: 560;
  color: #1e293b;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.conv-item.is-active .conv-item-title {
  color: #0e4cb8;
  font-weight: 650;
}

.conv-item-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 3px;
  font-size: 11px;
  color: #7b8fa8;
}

.conv-expire-pill {
  padding: 0 5px;
  border-radius: 999px;
  background: #fef3c7;
  color: #b45309;
  font-size: 10px;
  font-weight: 600;
}

.conv-delete-btn {
  opacity: 0;
  border: none;
  background: transparent;
  color: #94a3b8;
  width: 24px;
  height: 24px;
  border-radius: 6px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: opacity 0.14s ease, color 0.14s ease, background-color 0.14s ease;
}

.conv-item:hover .conv-delete-btn,
.conv-item.is-active .conv-delete-btn,
.conv-delete-btn:focus-visible {
  opacity: 1;
}

.conv-delete-btn:hover {
  color: #e11d48;
  background: rgba(225, 29, 72, 0.1);
}

.rail-footer {
  padding: 10px 14px;
  border-top: 1px solid rgba(212, 226, 246, 0.65);
  flex-shrink: 0;
}

.rail-footer-badge {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 11.5px;
  font-weight: 600;
  color: #047857;
}

.rf-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #10b981;
  box-shadow: 0 0 0 3px rgba(16, 185, 129, 0.2);
}

/* 右侧主对话舞台 */
.ai-stage {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: rgba(255, 255, 255, 0.56);
}

.stage-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 20px;
  border-bottom: 1px solid rgba(212, 226, 246, 0.72);
  background: rgba(255, 255, 255, 0.78);
  flex-shrink: 0;
}

.stage-header-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.stage-menu-btn {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  border: 1px solid #d5e4f5;
  background: #ffffff;
  color: #3b516e;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
}

.stage-title-wrap {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.stage-title {
  margin: 0;
  font-size: 15px;
  font-weight: 700;
  color: #0f2544;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.stage-role-pill {
  padding: 2px 9px;
  border-radius: 999px;
  background: #eef6ff;
  border: 1px solid #c9e0ff;
  color: #1677ff;
  font-size: 11.5px;
  font-weight: 600;
  white-space: nowrap;
  flex-shrink: 0;
}

.stage-header-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.compliance-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 11px;
  border-radius: 999px;
  background: #ecfdf5;
  border: 1px solid #a7f3d0;
  color: #047857;
  font-size: 12px;
  font-weight: 560;
  white-space: nowrap;
}

.stage-new-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 32px;
  padding: 0 11px;
  border-radius: 9px;
  border: 1px solid #d0e1f5;
  background: #ffffff;
  color: #1d4ed8;
  font: inherit;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.stage-new-btn:hover {
  background: #eef6ff;
  border-color: #93c5fd;
}

/* 消息滚动区 */
.stage-messages {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 20px 24px;
  overscroll-behavior: contain;
}

.welcome-canvas {
  max-width: 780px;
  margin: 4vh auto 0;
  padding: 28px 20px 12px;
  text-align: center;
}

.welcome-emblem-ring {
  width: 72px;
  height: 72px;
  margin: 0 auto 16px;
  border-radius: 22px;
  background: linear-gradient(145deg, #ffffff 0%, #e7f2ff 100%);
  border: 1px solid rgba(191, 219, 254, 0.9);
  box-shadow: 0 12px 28px -12px rgba(22, 119, 255, 0.28);
  display: flex;
  align-items: center;
  justify-content: center;
}

.welcome-emblem {
  object-fit: contain;
}

.welcome-heading {
  margin: 0 0 10px;
  font-size: 22px;
  font-weight: 760;
  color: #0f2544;
  letter-spacing: -0.2px;
}

.welcome-desc {
  margin: 0 auto 28px;
  max-width: 580px;
  font-size: 13.5px;
  line-height: 1.65;
  color: #526780;
}

.starter-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
  gap: 12px;
  text-align: left;
}

.starter-card {
  border: 1px solid rgba(203, 221, 245, 0.9);
  border-radius: 14px;
  padding: 15px 16px;
  background: rgba(255, 255, 255, 0.94);
  cursor: pointer;
  font: inherit;
  transition: transform 0.16s ease, border-color 0.16s ease, box-shadow 0.16s ease;
}

.starter-card:hover:not(:disabled) {
  transform: translateY(-2px);
  border-color: #60a5fa;
  box-shadow: 0 10px 24px -14px rgba(22, 119, 255, 0.35);
}

.starter-card:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.starter-card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.starter-tag {
  font-size: 11px;
  font-weight: 700;
  color: #1677ff;
  background: #eef6ff;
  padding: 2px 8px;
  border-radius: 999px;
}

.starter-arrow {
  color: #93b4dc;
}

.starter-text {
  font-size: 13.5px;
  font-weight: 560;
  line-height: 1.45;
  color: #1e293b;
}

/* 消息轨道 */
.messages-track {
  max-width: 960px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.msg-row {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}

.msg-row.is-user {
  flex-direction: row-reverse;
}

.msg-avatar {
  flex-shrink: 0;
  margin-top: 2px;
}

.user-msg-avatar {
  background: linear-gradient(135deg, #2b86ff 0%, #1668f3 100%);
  color: #ffffff;
  font-weight: 700;
}

.ai-msg-avatar-box {
  width: 34px;
  height: 34px;
  border-radius: 11px;
  background: #ffffff;
  border: 1px solid #d7e6f8;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 4px 10px -6px rgba(22, 85, 178, 0.25);
}

.ai-msg-avatar-box.is-pulsing {
  animation: aiPulse 1.6s ease-in-out infinite;
}

@keyframes aiPulse {
  0%, 100% { box-shadow: 0 0 0 0 rgba(22, 119, 255, 0.22); }
  50% { box-shadow: 0 0 0 6px rgba(22, 119, 255, 0.04); }
}

.msg-body-wrap {
  max-width: min(880px, calc(100% - 48px));
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.msg-row.is-user .msg-body-wrap {
  align-items: flex-end;
}

.msg-meta-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11.5px;
  color: #7b8fa8;
  padding: 0 2px;
}

.msg-sender-name {
  font-weight: 600;
  color: #4a607a;
}

.user-bubble {
  padding: 11px 16px;
  border-radius: 16px 4px 16px 16px;
  background: linear-gradient(135deg, #2b86ff 0%, #1668f3 100%);
  color: #ffffff;
  font-size: 14px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
  box-shadow: 0 8px 20px -10px rgba(22, 104, 243, 0.5);
}

.ai-card {
  width: 100%;
  padding: 15px 18px;
  border-radius: 4px 16px 16px 16px;
  background: #ffffff;
  border: 1px solid #dbe7f5;
  box-shadow: 0 6px 20px -14px rgba(15, 37, 68, 0.16);
}

.loading-card {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  width: auto;
  font-size: 13.5px;
  color: #526780;
}

.typing-dots {
  display: inline-flex;
  gap: 4px;
}

.typing-dots span {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #1677ff;
  animation: dotBounce 1.2s infinite ease-in-out both;
}

.typing-dots span:nth-child(2) { animation-delay: 0.15s; }
.typing-dots span:nth-child(3) { animation-delay: 0.3s; }

@keyframes dotBounce {
  0%, 80%, 100% { opacity: 0.3; transform: scale(0.8); }
  40% { opacity: 1; transform: scale(1); }
}

/* 统一 Markdown 排版样式 */
.mt-markdown-body {
  font-size: 14px;
  line-height: 1.68;
  color: #1e293b;
  word-break: break-word;
}

.mt-markdown-body :deep(.md-h3) {
  margin: 12px 0 8px;
  font-size: 16px;
  font-weight: 740;
  color: #0f2544;
  padding-bottom: 5px;
  border-bottom: 1px solid #e6eef8;
}

.mt-markdown-body :deep(.md-h4) {
  margin: 14px 0 7px;
  font-size: 14.5px;
  font-weight: 700;
  color: #0f3d8a;
}

.mt-markdown-body :deep(.md-h5) {
  margin: 10px 0 6px;
  font-size: 13.5px;
  font-weight: 700;
  color: #334155;
}

.mt-markdown-body :deep(.md-h3:first-child),
.mt-markdown-body :deep(.md-h4:first-child),
.mt-markdown-body :deep(.md-h5:first-child),
.mt-markdown-body :deep(.md-p:first-child) {
  margin-top: 0;
}

.mt-markdown-body :deep(.md-p) {
  margin: 0 0 8px;
}

.mt-markdown-body :deep(.md-p:last-child) {
  margin-bottom: 0;
}

.mt-markdown-body :deep(.md-ul),
.mt-markdown-body :deep(.md-ol) {
  margin: 4px 0 10px;
  padding-left: 20px;
}

.mt-markdown-body :deep(.md-ul li),
.mt-markdown-body :deep(.md-ol li) {
  margin-bottom: 4px;
}

.mt-markdown-body :deep(.md-inline-code) {
  font-family: var(--mt-font-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 12.5px;
  padding: 1px 6px;
  border-radius: 5px;
  background: #f0f6ff;
  border: 1px solid #d9e7fa;
  color: #0f4c9c;
}

.mt-markdown-body :deep(.md-code-block) {
  margin: 10px 0;
  padding: 12px 14px;
  border-radius: 10px;
  background: #0f172a;
  color: #e2e8f0;
  font-family: var(--mt-font-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 12.5px;
  line-height: 1.55;
  overflow-x: auto;
}

.mt-markdown-body :deep(.md-table-wrap) {
  width: 100%;
  overflow-x: auto;
  margin: 10px 0 12px;
  border: 1px solid #d8e5f5;
  border-radius: 10px;
}

.mt-markdown-body :deep(.md-table) {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
  min-width: 520px;
}

.mt-markdown-body :deep(.md-table thead th) {
  background: #f2f7fe;
  color: #244061;
  font-weight: 700;
  padding: 9px 12px;
  border-bottom: 1px solid #d8e5f5;
  white-space: nowrap;
}

.mt-markdown-body :deep(.md-table tbody td) {
  padding: 8px 12px;
  border-bottom: 1px solid #edf3fa;
  color: #1e293b;
  vertical-align: top;
}

.mt-markdown-body :deep(.md-table tbody tr:last-child td) {
  border-bottom: none;
}

.mt-markdown-body :deep(.md-table tbody tr:hover) {
  background: #f8fbff;
}

.mt-markdown-body :deep(.md-blockquote) {
  margin: 12px 0 2px;
  padding: 9px 14px;
  border-left: 3px solid #10b981;
  border-radius: 0 8px 8px 0;
  background: #f0fdf8;
  color: #065f46;
  font-size: 12.5px;
  line-height: 1.58;
}

.mt-markdown-body :deep(.md-hr) {
  border: none;
  border-top: 1px solid #e4edf7;
  margin: 12px 0;
}

.mt-markdown-body :deep(.md-link) {
  color: #1677ff;
  text-decoration: underline;
  text-underline-offset: 2px;
}

/* 鉴权轨迹折叠卡 */
.trace-panel {
  margin-top: 12px;
  border-radius: 10px;
  border: 1px solid #e2ebf6;
  background: #f8fbff;
  padding: 9px 12px;
}

.trace-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12px;
  font-weight: 600;
  color: #334155;
  cursor: pointer;
}

.trace-summary-left {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.trace-icon {
  color: #1677ff;
}

.trace-list {
  margin-top: 9px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.trace-item {
  padding: 9px 11px;
  border-radius: 8px;
  background: #ffffff;
  border: 1px solid #e2ebf6;
  border-left: 3px solid #10b981;
}

.trace-item.is-intercept {
  border-left-color: #e11d48;
}

.trace-item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 5px;
}

.trace-tool {
  font-family: var(--mt-font-mono, monospace);
  font-size: 12px;
  font-weight: 700;
  color: #0f2544;
}

.trace-item-grid {
  display: flex;
  flex-direction: column;
  gap: 3px;
  font-size: 12px;
  color: #475569;
}

.trace-row {
  display: flex;
  gap: 4px;
}

.trace-lbl {
  color: #64748b;
  flex-shrink: 0;
}

.trace-code {
  font-family: var(--mt-font-mono, monospace);
  background: #f1f5f9;
  padding: 0 5px;
  border-radius: 4px;
  font-size: 11.5px;
}

.ai-card-actions {
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px dashed #e6eef8;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.copy-btn {
  border: none;
  background: transparent;
  color: #64748b;
  font: inherit;
  font-size: 11.5px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px;
  border-radius: 6px;
  cursor: pointer;
  transition: color 0.14s ease, background-color 0.14s ease;
}

.copy-btn:hover {
  color: #1677ff;
  background: #eef6ff;
}

.tool-badge {
  font-size: 11px;
  color: #7b8fa8;
}

/* 底部输入坞 */
.stage-composer-dock {
  padding: 10px 24px 16px;
  background: linear-gradient(180deg, rgba(255, 255, 255, 0.4) 0%, rgba(246, 250, 255, 0.94) 40%);
  border-top: 1px solid rgba(212, 226, 246, 0.65);
  flex-shrink: 0;
}

.composer-chips {
  max-width: 960px;
  margin: 0 auto 8px;
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.composer-chip {
  border: 1px solid #d4e3f6;
  background: rgba(255, 255, 255, 0.92);
  color: #385170;
  border-radius: 999px;
  padding: 4px 11px;
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}

.composer-chip:hover:not(:disabled) {
  background: #eef6ff;
  border-color: #93c5fd;
  color: #1677ff;
}

.composer-chip:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.composer-box {
  max-width: 960px;
  margin: 0 auto;
  border: 1px solid #c9ddf5;
  border-radius: 15px;
  background: #ffffff;
  padding: 10px 12px 9px;
  box-shadow: 0 8px 24px -14px rgba(22, 85, 178, 0.22);
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.composer-box:focus-within {
  border-color: #3b82f6;
  box-shadow: 0 0 0 3px rgba(22, 119, 255, 0.12), 0 8px 24px -14px rgba(22, 85, 178, 0.28);
}

.composer-textarea {
  width: 100%;
  border: none;
  outline: none;
  resize: none;
  background: transparent;
  font: inherit;
  font-size: 14px;
  line-height: 1.55;
  color: #1e293b;
  min-height: 44px;
  max-height: 160px;
}

.composer-textarea::placeholder {
  color: #94a3b8;
}

.composer-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-top: 6px;
}

.composer-hint {
  font-size: 11.5px;
  color: #8497b0;
}

.send-btn,
.stop-btn {
  height: 34px;
  padding: 0 16px;
  border-radius: 10px;
  border: none;
  font: inherit;
  font-size: 13px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
  flex-shrink: 0;
  transition: filter 0.15s ease, opacity 0.15s ease;
}

.send-btn {
  background: linear-gradient(135deg, #2b86ff 0%, #1668f3 100%);
  color: #ffffff;
  box-shadow: 0 6px 14px -6px rgba(22, 104, 243, 0.55);
}

.send-btn:hover:not(:disabled) {
  filter: brightness(1.05);
}

.send-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
  box-shadow: none;
}

.stop-btn {
  background: #fff1f2;
  color: #be123c;
  border: 1px solid #fecdd3;
}

.stop-btn:hover {
  background: #ffe4e6;
}

/* 移动端历史抽屉 */
.history-backdrop {
  position: absolute;
  inset: 0;
  z-index: 20;
  background: rgba(15, 23, 42, 0.34);
}

.ai-history-rail.is-compact {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
  z-index: 25;
  transform: translateX(-100%);
  transition: transform 0.22s cubic-bezier(0.2, 0.8, 0.2, 1);
  box-shadow: 12px 0 32px -12px rgba(15, 37, 68, 0.25);
}

.ai-history-rail.is-compact.is-open {
  transform: translateX(0);
}

@media (max-width: 960px) {
  .compliance-pill {
    display: none;
  }
  .stage-header {
    padding: 10px 14px;
  }
  .stage-messages {
    padding: 14px 12px;
  }
  .stage-composer-dock {
    padding: 8px 12px 12px;
  }
  .composer-hint {
    display: none;
  }
  .composer-toolbar {
    justify-content: flex-end;
  }
  .msg-body-wrap {
    max-width: calc(100% - 42px);
  }
  .conv-delete-btn {
    opacity: 1;
  }
}
</style>

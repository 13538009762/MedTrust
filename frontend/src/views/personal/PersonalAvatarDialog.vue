<template>
  <el-dialog
    v-model="visible"
    title="自定义个人头像"
    width="640px"
    class="personal-avatar-dialog"
    :lock-scroll="false"
    :close-on-click-modal="false"
    destroy-on-close
  >
    <div class="avatar-modal-body">
      <el-tabs v-model="avatarActiveTab" class="avatar-tabs">
        <el-tab-pane label="本地照片上传" name="upload">
          <div class="upload-tab-pane">
            <div
              v-if="!previewAvatarUrl"
              class="avatar-drop-zone"
              @click="triggerFileSelect"
              @dragover.prevent
              @drop.prevent="handleFileDrop"
            >
              <div class="drop-icon-box">
                <el-icon :size="44" class="upload-cloud-icon"><UploadFilled /></el-icon>
              </div>
              <div class="drop-text-primary">点击或拖拽本地照片至此</div>
              <div class="drop-text-sub">支持 JPG、PNG、WebP、GIF 等格式，单张最大 8MB</div>
              <el-button type="primary" plain size="small" class="select-photo-btn">选择本地文件</el-button>
            </div>

            <div v-else class="avatar-adjust-wrapper">
              <div class="adjust-preview-row">
                <div class="crop-viewport-box">
                  <div class="crop-viewport">
                    <div
                      class="crop-image-inner"
                      :style="{ transform: `scale(${avatarZoom / 100}) rotate(${avatarRotate}deg)` }"
                    >
                      <img :src="previewAvatarUrl" class="crop-source-img" alt="源图预览" />
                    </div>
                    <div class="crop-circle-guide"></div>
                  </div>
                  <div class="crop-guide-text">圆圈内区域即为最终头像呈现效果</div>
                </div>

                <div class="preview-variants-col">
                  <div class="variant-label">系统多场景实时效果</div>
                  <div class="variant-item">
                    <div class="variant-circle circle-84">
                      <img :src="previewAvatarUrl" :style="{ transform: `scale(${avatarZoom / 100}) rotate(${avatarRotate}deg)` }" alt="主页头像" />
                    </div>
                    <span class="variant-caption">84px 个人中心</span>
                  </div>
                  <div class="variant-item">
                    <div class="variant-circle circle-40">
                      <img :src="previewAvatarUrl" :style="{ transform: `scale(${avatarZoom / 100}) rotate(${avatarRotate}deg)` }" alt="顶栏头像" />
                    </div>
                    <span class="variant-caption">40px 全局顶栏</span>
                  </div>
                  <div class="variant-item">
                    <div class="variant-circle circle-32">
                      <img :src="previewAvatarUrl" :style="{ transform: `scale(${avatarZoom / 100}) rotate(${avatarRotate}deg)` }" alt="AI对话头像" />
                    </div>
                    <span class="variant-caption">32px AI问答</span>
                  </div>
                </div>
              </div>

              <div class="adjust-controls-bar">
                <div class="zoom-control-item">
                  <span class="ctrl-label">缩放调节:</span>
                  <el-slider
                    v-model="avatarZoom"
                    :min="100"
                    :max="250"
                    :step="5"
                    :format-tooltip="(val: number) => `${val}%`"
                    class="zoom-slider"
                  />
                  <span class="zoom-val-text font-mono">{{ avatarZoom }}%</span>
                </div>
                <div class="tool-actions-row">
                  <el-button size="small" :icon="RefreshRight" @click="rotateAvatarClockwise">向右旋转 90°</el-button>
                  <el-button size="small" :icon="Refresh" @click="resetAvatarAdjustments">重置缩放</el-button>
                  <el-button size="small" type="primary" link :icon="Picture" @click="triggerFileSelect">重新选择照片</el-button>
                </div>
              </div>
            </div>

            <input
              ref="fileInputRef"
              type="file"
              accept="image/png,image/jpeg,image/jpg,image/webp,image/gif"
              style="display: none"
              @change="onFileInputChange"
            />
          </div>
        </el-tab-pane>

        <el-tab-pane label="医疗精选预设" name="presets">
          <div class="presets-tab-pane">
            <div class="preset-tip">您可直接选取由 MedTrust 为医疗行业设计的职业身份专属头像形象：</div>
            <div class="preset-avatar-grid">
              <div
                v-for="(item, idx) in presetAvatars"
                :key="idx"
                class="preset-item-card"
                :class="{ active: selectedPresetIdx === idx }"
                @click="selectPreset(item, idx)"
              >
                <div class="preset-img-wrapper" :style="{ background: item.bg }">
                  <img :src="item.url" class="preset-img" :alt="item.name" />
                  <div v-if="selectedPresetIdx === idx" class="preset-selected-badge">
                    <el-icon><Check /></el-icon>
                  </div>
                </div>
                <div class="preset-name">{{ item.name }}</div>
                <el-tag size="small" :type="item.tagType" effect="plain" class="preset-tag">{{ item.tag }}</el-tag>
              </div>
            </div>
          </div>
        </el-tab-pane>
      </el-tabs>

      <div class="default-restore-box">
        <div class="default-restore-left">
          <div class="restore-mini-circle" :style="{ background: avatarGradient }">{{ userInitials }}</div>
          <div>
            <div class="restore-title">系统原生数字印记头像</div>
            <div class="restore-desc">根据真实姓名首字母与执业角色生成的标准身份标识</div>
          </div>
        </div>
        <el-button
          size="small"
          plain
          :disabled="!user?.avatar && !previewAvatarUrl && selectedPresetIdx === -1"
          @click="handleRestoreDefaultAvatar"
        >
          恢复默认印记
        </el-button>
      </div>
    </div>

    <template #footer>
      <div class="dialog-footer-split">
        <span class="footer-tip">
          <el-icon><InfoFilled /></el-icon>
          保存后全网个人主页、系统全局顶栏将立即同步生效
        </span>
        <div class="footer-btn-group">
          <el-button @click="visible = false">取 消</el-button>
          <el-button
            type="primary"
            :loading="savingAvatar"
            :disabled="!previewAvatarUrl && selectedPresetIdx === -1"
            @click="handleSaveAvatar"
          >
            保 存 并 应 用 头 像
          </el-button>
        </div>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { UploadFilled, RefreshRight, Refresh, Picture, Check, InfoFilled } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { updateAvatarApi } from '@/api'
import type { User } from '@/types'
import { presetAvatars, type PresetAvatar } from '@/utils/userProfileUtils'
import { isErrorToastShown, extractApiErrorMessage } from '@/utils/passwordPolicy'

const props = defineProps<{
  user: User | null
  userInitials: string
  avatarGradient: string
}>()

const emit = defineEmits<{
  (e: 'user-updated', user: User): void
}>()

const visible = defineModel<boolean>({ default: false })

const ALLOWED_AVATAR_MIME_TYPES = new Set([
  'image/png',
  'image/jpeg',
  'image/jpg',
  'image/webp',
  'image/gif',
])

const avatarActiveTab = ref('upload')
const previewAvatarUrl = ref('')
const avatarZoom = ref(100)
const avatarRotate = ref(0)
const selectedPresetIdx = ref(-1)
const savingAvatar = ref(false)
const fileInputRef = ref<HTMLInputElement | null>(null)

function open() {
  previewAvatarUrl.value = props.user?.avatar || ''
  avatarZoom.value = 100
  avatarRotate.value = 0
  selectedPresetIdx.value = -1
  avatarActiveTab.value = 'upload'
  visible.value = true
}

function triggerFileSelect() {
  if (fileInputRef.value) {
    fileInputRef.value.value = ''
    fileInputRef.value.click()
  }
}

function onFileInputChange(event: Event) {
  const target = event.target as HTMLInputElement
  const file = target.files?.[0]
  if (file) processSelectedImage(file)
}

function handleFileDrop(event: DragEvent) {
  const file = event.dataTransfer?.files?.[0]
  if (file) processSelectedImage(file)
}

function processSelectedImage(file: File) {
  const lowerName = (file.name || '').toLowerCase()
  const mime = (file.type || '').toLowerCase()
  if (mime === 'image/svg+xml' || lowerName.endsWith('.svg') || lowerName.endsWith('.svgz')) {
    ElMessage.warning('出于安全合规要求，禁止上传 SVG 矢量图像，请选择 PNG、JPG、WebP 或 GIF 图片')
    return
  }
  if (!ALLOWED_AVATAR_MIME_TYPES.has(mime)) {
    ElMessage.warning('仅支持上传 PNG、JPG、WebP、GIF 格式图片')
    return
  }
  if (file.size > 8 * 1024 * 1024) {
    ElMessage.warning('图片大小不能超过 8MB')
    return
  }
  const reader = new FileReader()
  reader.onload = (e) => {
    previewAvatarUrl.value = typeof e.target?.result === 'string' ? e.target.result : ''
    selectedPresetIdx.value = -1
    avatarZoom.value = 100
    avatarRotate.value = 0
    ElMessage.success('已载入本地照片，您可使用缩放与旋转工具微调')
  }
  reader.readAsDataURL(file)
}

function rotateAvatarClockwise() {
  avatarRotate.value = (avatarRotate.value + 90) % 360
}

function resetAvatarAdjustments() {
  avatarZoom.value = 100
  avatarRotate.value = 0
}

function selectPreset(item: PresetAvatar, idx: number) {
  selectedPresetIdx.value = idx
  previewAvatarUrl.value = item.url
  avatarZoom.value = 100
  avatarRotate.value = 0
}

async function generateOptimizedAvatarBase64(sourceUrl?: string): Promise<string> {
  return new Promise((resolve) => {
    const targetUrl = sourceUrl || previewAvatarUrl.value
    if (!targetUrl) {
      resolve('')
      return
    }
    const isSvgSource = targetUrl.startsWith('data:image/svg+xml')
    const img = new Image()
    img.crossOrigin = 'anonymous'
    img.onload = () => {
      const canvas = document.createElement('canvas')
      const size = 360
      canvas.width = size
      canvas.height = size
      const ctx = canvas.getContext('2d')
      if (!ctx) {
        resolve(isSvgSource ? '' : targetUrl)
        return
      }
      ctx.clearRect(0, 0, size, size)
      ctx.save()
      ctx.translate(size / 2, size / 2)
      ctx.rotate((avatarRotate.value * Math.PI) / 180)
      const scale = avatarZoom.value / 100
      const srcW = img.naturalWidth || img.width || size
      const srcH = img.naturalHeight || img.height || size
      const minDimension = Math.min(srcW, srcH)
      const drawWidth = (srcW / minDimension) * size * scale
      const drawHeight = (srcH / minDimension) * size * scale
      ctx.drawImage(img, -drawWidth / 2, -drawHeight / 2, drawWidth, drawHeight)
      ctx.restore()
      try {
        resolve(isSvgSource ? canvas.toDataURL('image/png') : canvas.toDataURL('image/jpeg', 0.88))
      } catch {
        resolve(isSvgSource ? '' : targetUrl)
      }
    }
    img.onerror = () => resolve(isSvgSource ? '' : targetUrl)
    img.src = targetUrl
  })
}

async function handleSaveAvatar() {
  savingAvatar.value = true
  try {
    let finalAvatarData = ''
    if (avatarActiveTab.value === 'presets' && selectedPresetIdx.value >= 0) {
      finalAvatarData = await generateOptimizedAvatarBase64(presetAvatars[selectedPresetIdx.value].url)
    } else if (previewAvatarUrl.value) {
      finalAvatarData = await generateOptimizedAvatarBase64()
    }
    if (!finalAvatarData) {
      ElMessage.warning('请先选择或上传一张头像照片')
      return
    }
    const res = await updateAvatarApi(finalAvatarData)
    if (res.code === 200 && res.data) {
      emit('user-updated', res.data)
      ElMessage.success('自定义头像更换成功，全系统已同步生效！')
      visible.value = false
    } else {
      ElMessage.error(res?.message || '保存头像失败，请缩小图片体积后重试')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '保存头像失败，请检查图片大小或网络后重试'))
    }
  } finally {
    savingAvatar.value = false
  }
}

async function handleRestoreDefaultAvatar() {
  savingAvatar.value = true
  try {
    const res = await updateAvatarApi('')
    if (res.code === 200) {
      if (res.data) {
        emit('user-updated', res.data)
      } else if (props.user) {
        emit('user-updated', { ...props.user, avatar: '' })
      }
      previewAvatarUrl.value = ''
      selectedPresetIdx.value = -1
      ElMessage.success('已恢复为系统默认头像')
      visible.value = false
    } else {
      ElMessage.error(res?.message || '恢复默认头像失败，请稍后重试')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '恢复默认头像失败，请稍后重试'))
    }
  } finally {
    savingAvatar.value = false
  }
}

defineExpose({ open })
</script>

<style scoped>
.personal-avatar-dialog :deep(.el-dialog__body) { padding: 16px 24px; }
.avatar-tabs :deep(.el-tabs__nav-wrap::after) { height: 1px; }
.avatar-modal-body { display: flex; flex-direction: column; gap: 16px; }
.avatar-drop-zone { border: 2px dashed #cbd5e1; border-radius: 8px; padding: 32px 20px; text-align: center; background: #f8fafc; cursor: pointer; transition: border-color 0.18s ease, background-color 0.18s ease; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 10px; }
.avatar-drop-zone:hover { border-color: var(--mt-primary, #0284c7); background: var(--mt-primary-soft, #f0f9ff); }
.drop-icon-box { width: 56px; height: 56px; border-radius: 8px; background: var(--mt-primary-soft, #f0f9ff); color: var(--mt-primary, #0284c7); display: flex; align-items: center; justify-content: center; }
.drop-text-primary { font-size: 15px; font-weight: 700; color: #1e293b; }
.drop-text-sub { font-size: 12px; color: #64748b; margin-bottom: 6px; }
.avatar-adjust-wrapper { display: flex; flex-direction: column; gap: 16px; }
.adjust-preview-row { display: flex; align-items: center; gap: 24px; background: #f8fafc; padding: 18px; border-radius: 12px; border: 1px solid #e2e8f0; }
.crop-viewport-box { display: flex; flex-direction: column; align-items: center; gap: 8px; }
.crop-viewport { width: 180px; height: 180px; border-radius: 12px; background: #0f172a; position: relative; overflow: hidden; box-shadow: inset 0 2px 8px rgba(0, 0, 0, 0.4); }
.crop-image-inner { width: 100%; height: 100%; display: flex; align-items: center; justify-content: center; transition: transform 0.15s ease-out; }
.crop-source-img { width: 100%; height: 100%; object-fit: cover; pointer-events: none; }
.crop-circle-guide { position: absolute; inset: 0; border-radius: 50%; box-shadow: 0 0 0 9999px rgba(15, 23, 42, 0.55); border: 2px solid var(--mt-primary, #0284c7); pointer-events: none; }
.crop-guide-text { font-size: 11px; color: #64748b; }
.preview-variants-col { flex: 1; display: flex; flex-direction: column; gap: 12px; }
.variant-label { font-size: 12px; font-weight: 700; color: #475569; }
.variant-item { display: flex; align-items: center; gap: 14px; }
.variant-circle { border-radius: 50%; overflow: hidden; box-shadow: 0 2px 8px rgba(0, 0, 0, 0.12); border: 2px solid #ffffff; background: #f1f5f9; flex-shrink: 0; display: flex; align-items: center; justify-content: center; }
.variant-circle img { width: 100%; height: 100%; object-fit: cover; }
.circle-84 { width: 64px; height: 64px; }
.circle-40 { width: 40px; height: 40px; }
.circle-32 { width: 32px; height: 32px; }
.variant-caption { font-size: 12px; color: #64748b; font-weight: 500; }
.adjust-controls-bar { background: #ffffff; padding: 12px 16px; border-radius: 10px; border: 1px solid #e2e8f0; display: flex; flex-direction: column; gap: 10px; }
.zoom-control-item { display: flex; align-items: center; gap: 12px; }
.ctrl-label { font-size: 12px; font-weight: 600; color: #334155; width: 60px; flex-shrink: 0; }
.zoom-slider { flex: 1; }
.zoom-val-text { width: 44px; font-size: 12px; font-weight: 700; color: var(--mt-primary, #0284c7); text-align: right; }
.font-mono { font-family: 'JetBrains Mono', Consolas, Monaco, monospace; }
.tool-actions-row { display: flex; align-items: center; justify-content: flex-end; gap: 10px; }
.presets-tab-pane { display: flex; flex-direction: column; gap: 12px; }
.preset-tip { font-size: 12px; color: #64748b; }
.preset-avatar-grid { display: grid; grid-template-columns: repeat(4, 1fr); gap: 12px; }
.preset-item-card { border: 1.5px solid #e2e8f0; border-radius: 12px; padding: 12px 8px; text-align: center; cursor: pointer; transition: border-color 0.18s ease, transform 0.18s ease, box-shadow 0.18s ease; background: #ffffff; display: flex; flex-direction: column; align-items: center; gap: 6px; }
.preset-item-card:hover { border-color: var(--mt-primary-border, #bae6fd); transform: translate3d(0, -2px, 0); box-shadow: 0 4px 12px rgba(2, 132, 199, 0.12); }
.preset-item-card.active { border-color: var(--mt-primary, #0284c7); background: var(--mt-primary-soft, #f0f9ff); box-shadow: 0 4px 14px rgba(2, 132, 199, 0.16); }
.preset-img-wrapper { width: 56px; height: 56px; border-radius: 50%; display: flex; align-items: center; justify-content: center; position: relative; box-shadow: 0 2px 6px rgba(0, 0, 0, 0.08); }
.preset-img { width: 52px; height: 52px; border-radius: 50%; display: block; }
.preset-selected-badge { position: absolute; right: -2px; bottom: -2px; width: 18px; height: 18px; background: var(--mt-primary, #0284c7); color: #ffffff; border-radius: 50%; display: flex; align-items: center; justify-content: center; font-size: 11px; border: 2px solid #ffffff; }
.preset-name { font-size: 12px; font-weight: 700; color: #1e293b; }
.preset-tag { font-size: 12px; height: 22px; padding: 0 6px; }
.default-restore-box { display: flex; align-items: center; justify-content: space-between; background: #f8fafc; border: 1px dashed #cbd5e1; padding: 12px 16px; border-radius: 10px; margin-top: 4px; }
.default-restore-left { display: flex; align-items: center; gap: 12px; }
.restore-mini-circle { width: 36px; height: 36px; border-radius: 50%; color: #ffffff; font-weight: 800; display: flex; align-items: center; justify-content: center; font-size: 15px; flex-shrink: 0; box-shadow: 0 2px 6px rgba(0, 0, 0, 0.15); }
.restore-title { font-size: 13px; font-weight: 700; color: #1e293b; }
.restore-desc { font-size: 11px; color: #64748b; }
.dialog-footer-split { display: flex; align-items: center; justify-content: space-between; }
.footer-tip { font-size: 12px; color: #64748b; display: flex; align-items: center; gap: 4px; }
.footer-btn-group { display: flex; align-items: center; gap: 10px; }
</style>

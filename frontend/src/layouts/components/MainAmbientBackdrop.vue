<template>
  <!-- 全画幅清透冰蓝光影与丝绸流光背景层 -->
  <div class="layout-ambient-backdrop" aria-hidden="true">
    <div class="ambient-mesh-orb orb-center-left"></div>
    <div class="ambient-mesh-orb orb-center-right"></div>
    <div class="ambient-mesh-orb orb-bottom-center"></div>
    <svg class="ambient-silk-svg" viewBox="0 0 1440 360" preserveAspectRatio="none">
      <defs>
        <linearGradient id="mtTopWash" x1="15%" y1="0%" x2="90%" y2="100%">
          <stop offset="0%" stop-color="#e3f0ff" stop-opacity="0.15" />
          <stop offset="48%" stop-color="#c9e2ff" stop-opacity="0.62" />
          <stop offset="82%" stop-color="#b6d7ff" stop-opacity="0.52" />
          <stop offset="100%" stop-color="#dcecff" stop-opacity="0.1" />
        </linearGradient>
        <linearGradient id="mtSilkRibbonA" x1="0%" y1="100%" x2="100%" y2="0%">
          <stop offset="0%" stop-color="#ffffff" stop-opacity="0.05" />
          <stop offset="35%" stop-color="#ffffff" stop-opacity="0.72" />
          <stop offset="70%" stop-color="#d4e8ff" stop-opacity="0.68" />
          <stop offset="100%" stop-color="#b3d4ff" stop-opacity="0.32" />
        </linearGradient>
        <linearGradient id="mtSilkRibbonB" x1="10%" y1="100%" x2="95%" y2="0%">
          <stop offset="0%" stop-color="#cbe3ff" stop-opacity="0.12" />
          <stop offset="45%" stop-color="#a8ceff" stop-opacity="0.38" />
          <stop offset="78%" stop-color="#ffffff" stop-opacity="0.68" />
          <stop offset="100%" stop-color="#d8ebff" stop-opacity="0.18" />
        </linearGradient>
        <linearGradient id="mtSilkCrest" x1="0%" y1="100%" x2="100%" y2="0%">
          <stop offset="0%" stop-color="#ffffff" stop-opacity="0" />
          <stop offset="45%" stop-color="#ffffff" stop-opacity="0.85" />
          <stop offset="100%" stop-color="#ffffff" stop-opacity="0.15" />
        </linearGradient>
      </defs>
      <path d="M236,0 L1440,0 L1440,245 C1240,210 1050,275 830,195 C620,120 420,185 236,130 Z" fill="url(#mtTopWash)" />
      <path d="M320,250 C520,175 680,15 960,0 L1185,0 C930,68 780,225 510,278 C420,295 360,280 320,250 Z" fill="url(#mtSilkRibbonA)" />
      <path d="M560,295 C775,200 945,48 1280,0 L1440,0 L1440,125 C1210,132 1030,245 780,315 C680,342 610,325 560,295 Z" fill="url(#mtSilkRibbonB)" />
      <path d="M415,245 C625,168 775,38 1045,0" fill="none" stroke="url(#mtSilkCrest)" stroke-width="2.2" />
      <path d="M645,286 C860,182 1020,58 1345,0" fill="none" stroke="url(#mtSilkCrest)" stroke-width="1.8" />
    </svg>
  </div>
</template>

<script setup lang="ts">
// 纯视觉环境背景组件
</script>

<style scoped>
.layout-ambient-backdrop {
  position: absolute;
  inset: 0;
  pointer-events: none;
  z-index: 1;
  overflow: hidden;
  contain: strict;
}

.ambient-mesh-orb {
  position: absolute;
  border-radius: 50%;
  pointer-events: none;
}

.orb-center-left {
  width: 720px;
  height: 720px;
  left: 12%;
  top: 16%;
  background: radial-gradient(circle, rgba(96, 165, 250, 0.24) 0%, rgba(147, 197, 253, 0.12) 42%, rgba(147, 197, 253, 0) 70%);
}

.orb-center-right {
  width: 780px;
  height: 780px;
  right: -10%;
  top: 24%;
  background: radial-gradient(circle, rgba(129, 140, 248, 0.22) 0%, rgba(96, 165, 250, 0.12) 42%, rgba(96, 165, 250, 0) 70%);
}

.orb-bottom-center {
  width: 840px;
  height: 560px;
  left: 28%;
  bottom: -20%;
  background: radial-gradient(circle, rgba(56, 189, 248, 0.2) 0%, rgba(147, 197, 253, 0.1) 44%, rgba(147, 197, 253, 0) 72%);
}

.ambient-silk-svg {
  position: relative;
  z-index: 1;
  width: 100%;
  height: 360px;
  display: block;
}
</style>

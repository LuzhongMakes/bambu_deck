<script setup lang="ts">
import { useSlots } from "vue";

defineProps<{ title: string; subtitle?: string; back?: boolean; busy?: boolean }>();
const emit = defineEmits<{ back: []; refresh: [] }>();
const slots = useSlots();

function handleBack() {
  emit("back");
}

function handleRefresh() {
  emit("refresh");
}
</script>

<template>
  <view class="app-header safe-top">
    <view class="header-leading">
      <button v-if="back" class="header-icon" aria-label="返回" @tap="handleBack">
        <wd-icon name="arrow-left" size="42rpx" />
      </button>
      <image v-else class="header-logo" src="/static/bambu-deck-logo.png" mode="aspectFit" />
    </view>
    <view class="header-copy">
      <text class="header-title">{{ title }}</text>
      <text v-if="subtitle" class="header-subtitle">{{ subtitle }}</text>
    </view>
    <view class="header-actions" :class="{ 'has-slot': Boolean(slots.action) }">
      <slot name="action">
        <button class="header-icon" :class="{ spinning: busy }" aria-label="刷新" @tap="handleRefresh">
          <wd-icon name="refresh" size="38rpx" />
        </button>
      </slot>
    </view>
  </view>
</template>

<style lang="scss" scoped>
.app-header {
  position: sticky;
  z-index: 30;
  top: 0;
  min-height: 116rpx;
  display: flex;
  align-items: center;
  gap: 18rpx;
  padding: 18rpx 28rpx;
  border-bottom: 1px solid rgba(199, 210, 222, 0.78);
  background: rgba(238, 243, 247, 0.94);
  backdrop-filter: blur(18px);
}

.safe-top { padding-top: calc(18rpx + env(safe-area-inset-top)); }
.header-leading,
.header-actions { width: 72rpx; min-width: 72rpx; flex: 0 0 72rpx; display: flex; align-items: center; justify-content: center; }
.header-actions.has-slot { width: auto; min-width: auto; flex: 0 0 auto; }
.header-actions :deep(> view) { display: flex; align-items: center; gap: 8rpx; }
.header-actions :deep(button) { flex: 0 0 auto; }
.header-logo { width: 72rpx; height: 72rpx; border-radius: 18rpx; background: #172231; }
.header-copy { min-width: 0; flex: 1; display: flex; flex-direction: column; }
.header-title { overflow: hidden; color: #111827; font-size: 34rpx; font-weight: 800; text-overflow: ellipsis; white-space: nowrap; }
.header-subtitle { margin-top: 3rpx; overflow: hidden; color: #64748b; font-size: 22rpx; text-overflow: ellipsis; white-space: nowrap; }
.header-icon { width: 72rpx; height: 72rpx; display: inline-flex; align-items: center; justify-content: center; margin: 0; padding: 0; border: 1px solid #c7d2de; border-radius: 22rpx; background: #fff; color: #203044; line-height: 1; box-shadow: 0 7rpx 16rpx rgba(27, 50, 72, 0.08); }
.header-icon.spinning { animation: spin 0.8s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
</style>

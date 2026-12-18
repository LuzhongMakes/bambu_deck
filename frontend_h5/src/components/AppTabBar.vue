<script setup lang="ts">
const props = defineProps<{ active: "home" | "models" | "account" }>();

const items = [
  { key: "home", label: "群控", icon: "home", url: "/pages/home/index" },
  { key: "models", label: "模型库", icon: "folder", url: "/pages/models/index" },
  { key: "account", label: "账号", icon: "user", url: "/pages/account/index" }
] as const;

function open(item: (typeof items)[number]) {
  if (item.key === props.active) return;
  uni.reLaunch({ url: item.url });
}
</script>

<template>
  <view class="app-tabbar safe-bottom">
    <button
      v-for="item in items"
      :key="item.key"
      class="tabbar-item"
      :class="{ active: item.key === active }"
      :aria-label="item.label"
      @tap="open(item)"
    >
      <wd-icon :name="item.icon" size="42rpx" />
      <text>{{ item.label }}</text>
    </button>
  </view>
</template>

<style lang="scss" scoped>
.app-tabbar {
  position: fixed;
  z-index: 50;
  right: 24rpx;
  bottom: 22rpx;
  left: 24rpx;
  min-height: 112rpx;
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  padding: 10rpx;
  border: 1px solid rgba(255, 255, 255, 0.14);
  border-radius: 34rpx;
  background: rgba(22, 32, 44, 0.96);
  box-shadow: 0 18rpx 46rpx rgba(15, 23, 42, 0.28);
  backdrop-filter: blur(18px);
}

.tabbar-item {
  min-height: 88rpx;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4rpx;
  margin: 0;
  padding: 0;
  border-radius: 26rpx;
  background: transparent;
  color: #9eabb9;
  font-size: 22rpx;
  line-height: 1.2;
}

.tabbar-item.active {
  background: #dff3fa;
  color: #0b5e80;
  font-weight: 700;
}

.safe-bottom {
  padding-bottom: calc(10rpx + env(safe-area-inset-bottom));
}
</style>

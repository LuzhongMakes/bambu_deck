<script setup lang="ts">
import { computed, ref } from "vue";

const props = defineProps<{ value?: string; compact?: boolean }>();
const revealed = ref(false);
const text = computed(() => {
  const value = String(props.value || "");
  if (revealed.value || value.length <= 7) return value || "序列号未知";
  return `${value.slice(0,3)}${"*".repeat(Math.max(4,value.length-7))}${value.slice(-4)}`;
});
</script>

<template>
  <button class="masked-serial" :class="{ compact }" :aria-label="revealed ? '隐藏完整序列号' : '查看完整序列号'" @tap.stop="revealed = !revealed">{{ text }}</button>
</template>

<style lang="scss" scoped>
.masked-serial{max-width:100%;height:auto;display:inline-block;overflow:hidden;margin:0;padding:3rpx 8rpx;border:1px dashed #9cadba;border-radius:999rpx;background:#eef3f7;color:#52677a;font-family:ui-monospace,SFMono-Regular,Consolas,monospace;font-size:17rpx;font-weight:400;line-height:1.4;text-overflow:ellipsis;white-space:nowrap}.masked-serial.compact{padding:2rpx 6rpx;font-size:14rpx}
</style>

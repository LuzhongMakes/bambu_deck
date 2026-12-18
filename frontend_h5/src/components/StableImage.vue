<script setup lang="ts">
import { computed, ref, watch } from "vue";

const props = defineProps<{ src: string; mode?: "aspectFill" | "aspectFit"; alt?: string }>();
const displayed = ref("");
const pending = ref("");
const loading = ref(false);
const failed = ref(false);

watch(
  () => props.src,
  (value) => {
    if (!value) {
      pending.value = "";
      loading.value = false;
      if (!displayed.value) failed.value = false;
      return;
    }
    if (value === displayed.value || value === pending.value) return;
    failed.value = false;
    loading.value = true;
    pending.value = value;
    if (!displayed.value) displayed.value = value;
  },
  { immediate: true }
);

const visibleSrc = computed(() => displayed.value || pending.value);
const preloading = computed(() => Boolean(displayed.value && pending.value && displayed.value !== pending.value));

function handleVisibleLoad(src: string) {
  if (pending.value && src !== pending.value) {
    failed.value = false;
    return;
  }
  if (pending.value) {
    displayed.value = pending.value;
    pending.value = "";
  }
  loading.value = false;
  failed.value = false;
}

function handlePendingLoad() {
  if (pending.value) displayed.value = pending.value;
  pending.value = "";
  loading.value = false;
  failed.value = false;
}

function handleError(src: string) {
  if (pending.value && src !== pending.value) return;
  if (pending.value && displayed.value === pending.value) displayed.value = "";
  if (pending.value === src) pending.value = "";
  if (!pending.value) loading.value = false;
  failed.value = !displayed.value;
}
</script>

<template>
  <view class="stable-image" :class="{ loading, failed }">
    <image
      v-if="visibleSrc"
      class="stable-image-content"
      :src="visibleSrc"
      :mode="mode || 'aspectFill'"
      :aria-label="alt || ''"
      @load="handleVisibleLoad(visibleSrc)"
      @error="handleError(visibleSrc)"
    />
    <image v-if="preloading" class="stable-image-preload" :src="pending" @load="handlePendingLoad" @error="handleError(pending)" />
    <view v-if="!visibleSrc" class="stable-image-empty"><slot /></view>
    <view v-if="loading && visibleSrc" class="stable-image-pulse"></view>
  </view>
</template>

<style scoped>
.stable-image { position: relative; width: 100%; height: 100%; overflow: hidden; background: #1b2734; }
.stable-image-content { width: 100%; height: 100%; display: block; }
.stable-image-preload { position: absolute; width: 1px; height: 1px; opacity: 0; pointer-events: none; }
.stable-image-empty { width: 100%; height: 100%; display: flex; align-items: center; justify-content: center; color: #9aabba; }
.stable-image-pulse { position: absolute; top: 12rpx; right: 12rpx; width: 13rpx; height: 13rpx; border-radius: 50%; background: #7dd3fc; box-shadow: 0 0 0 8rpx rgba(125, 211, 252, 0.16); }
</style>

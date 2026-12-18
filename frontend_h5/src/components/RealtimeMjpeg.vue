<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import StableImage from "./StableImage.vue";
import { runtimePlatform } from "../platform/runtime";

const props = defineProps<{ src: string; snapshot?: string; enabled: boolean; active: boolean }>();
const sourceImage = ref<HTMLImageElement | null>(null);
const outputCanvas = ref<HTMLCanvasElement | null>(null);
const failed = ref(false);
const renderingFrame = ref(false);
const available = runtimePlatform() === "h5";

let animationFrame: number | undefined;
let previousFrame: HTMLCanvasElement | undefined;
let nextFrame: HTMLCanvasElement | undefined;
let sampleFrame: HTMLCanvasElement | undefined;
let lastSampleAt = 0;
let lastSignature = "";
let transitionAt = 0;
let hasFrame = false;

function ensureSize(canvas: HTMLCanvasElement, width: number, height: number) {
  if (canvas.width !== width) canvas.width = width;
  if (canvas.height !== height) canvas.height = height;
}
function signature(source: HTMLImageElement) {
  sampleFrame ||= document.createElement("canvas");
  sampleFrame.width = 32;
  sampleFrame.height = 18;
  const context = sampleFrame.getContext("2d", { willReadFrequently: true });
  if (!context) return "";
  context.drawImage(source, 0, 0, 32, 18);
  const pixels = context.getImageData(0, 0, 32, 18).data;
  let hash = 2166136261;
  for (let index = 0; index < pixels.length; index += 4) {
    hash ^= pixels[index] + pixels[index + 1] * 3 + pixels[index + 2] * 7;
    hash = Math.imul(hash, 16777619);
  }
  return String(hash >>> 0);
}
function stop() {
  if (animationFrame !== undefined) window.cancelAnimationFrame(animationFrame);
  animationFrame = undefined;
  lastSampleAt = 0;
  lastSignature = "";
  transitionAt = 0;
  hasFrame = false;
  renderingFrame.value = false;
}
function start() {
  stop();
  if (!available || !props.enabled || !props.active) return;
  const source = sourceImage.value;
  const output = outputCanvas.value;
  if (!source || !output) return;
  previousFrame ||= document.createElement("canvas");
  nextFrame ||= document.createElement("canvas");
  const render = (timestamp: number) => {
    if (!props.enabled || !props.active) return stop();
    const width = source.naturalWidth;
    const height = source.naturalHeight;
    if (width > 0 && height > 0) {
      ensureSize(output, width, height);
      ensureSize(previousFrame!, width, height);
      ensureSize(nextFrame!, width, height);
      const outputContext = output.getContext("2d");
      const previousContext = previousFrame!.getContext("2d");
      const nextContext = nextFrame!.getContext("2d");
      if (outputContext && previousContext && nextContext && timestamp - lastSampleAt >= 100) {
        lastSampleAt = timestamp;
        try {
          const current = signature(source);
          if (current && current !== lastSignature) {
            previousContext.clearRect(0, 0, width, height);
            previousContext.drawImage(hasFrame ? output : source, 0, 0, width, height);
            nextContext.clearRect(0, 0, width, height);
            nextContext.drawImage(source, 0, 0, width, height);
            lastSignature = current;
            transitionAt = timestamp;
            hasFrame = true;
            renderingFrame.value = true;
          }
        } catch {
          renderingFrame.value = false;
        }
      }
      if (outputContext && hasFrame) {
        const progress = Math.min(1, Math.max(0, (timestamp - transitionAt) / 300));
        outputContext.clearRect(0, 0, width, height);
        outputContext.globalAlpha = 1;
        outputContext.drawImage(previousFrame!, 0, 0, width, height);
        outputContext.globalAlpha = progress;
        outputContext.drawImage(nextFrame!, 0, 0, width, height);
        outputContext.globalAlpha = 1;
      }
    }
    animationFrame = window.requestAnimationFrame(render);
  };
  animationFrame = window.requestAnimationFrame(render);
}
async function restart() { stop(); failed.value = false; await nextTick(); start(); }

watch(() => [props.enabled, props.active, props.src], restart, { flush: "post" });
onMounted(restart);
onBeforeUnmount(stop);
</script>

<template>
  <view class="realtime-mjpeg">
    <!-- #ifdef H5 -->
    <img v-if="available && active" ref="sourceImage" class="mjpeg-source" :class="{ hidden: enabled && renderingFrame }" :src="src" alt="实时画面" @load="restart" @error="failed = true" />
    <canvas v-show="enabled && renderingFrame" ref="outputCanvas" class="mjpeg-canvas"></canvas>
    <!-- #endif -->
    <view v-if="!available || failed" class="mjpeg-fallback"><StableImage :src="snapshot || ''"><wd-icon name="camera-off" size="72rpx" /></StableImage><view class="fallback-label"><wd-icon name="info-circle" size="27rpx" /><text>{{ failed ? '实时流连接失败，显示最近快照' : '当前平台暂不支持 MJPEG 实时流' }}</text></view></view>
  </view>
</template>

<style scoped>
.realtime-mjpeg{position:relative;width:100%;height:100%;display:grid;place-items:center;overflow:hidden;background:#08111b}.mjpeg-source,.mjpeg-canvas{grid-area:1/1;width:100%;height:100%;display:block;object-fit:contain}.mjpeg-source.hidden{opacity:0;pointer-events:none}.mjpeg-fallback{position:absolute;inset:0}.fallback-label{position:absolute;right:20rpx;bottom:20rpx;left:20rpx;display:flex;align-items:center;justify-content:center;gap:8rpx;padding:12rpx 16rpx;border-radius:999rpx;background:rgba(16,28,40,.84);color:#dce8f2;font-size:19rpx}
</style>

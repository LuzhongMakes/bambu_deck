<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";

const props = defineProps<{
  src: string;
  enabled: boolean;
  active: boolean;
  compact?: boolean;
}>();

const sourceImage = ref<HTMLImageElement | null>(null);
const outputCanvas = ref<HTMLCanvasElement | null>(null);

const SAMPLE_INTERVAL_MS = 100;
const BLEND_DURATION_MS = 300;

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

function frameSignature(source: HTMLImageElement) {
  sampleFrame ||= document.createElement("canvas");
  sampleFrame.width = 32;
  sampleFrame.height = 18;
  const context = sampleFrame.getContext("2d", { willReadFrequently: true });
  if (!context) return "";
  context.drawImage(source, 0, 0, sampleFrame.width, sampleFrame.height);
  const pixels = context.getImageData(0, 0, sampleFrame.width, sampleFrame.height).data;
  let hash = 2166136261;
  for (let index = 0; index < pixels.length; index += 4) {
    hash ^= pixels[index] + pixels[index + 1] * 3 + pixels[index + 2] * 7;
    hash = Math.imul(hash, 16777619);
  }
  return String(hash >>> 0);
}

function stopInterpolation() {
  if (animationFrame !== undefined) {
    window.cancelAnimationFrame(animationFrame);
    animationFrame = undefined;
  }
  lastSampleAt = 0;
  lastSignature = "";
  transitionAt = 0;
  hasFrame = false;
}

function startInterpolation() {
  stopInterpolation();
  if (!props.enabled || !props.active) return;
  const source = sourceImage.value;
  const output = outputCanvas.value;
  if (!source || !output) return;
  previousFrame ||= document.createElement("canvas");
  nextFrame ||= document.createElement("canvas");

  const render = (timestamp: number) => {
    if (!props.enabled || !props.active) {
      stopInterpolation();
      return;
    }
    const width = source.naturalWidth;
    const height = source.naturalHeight;
    if (width > 0 && height > 0) {
      ensureSize(output, width, height);
      ensureSize(previousFrame!, width, height);
      ensureSize(nextFrame!, width, height);
      const outputContext = output.getContext("2d");
      const previousContext = previousFrame!.getContext("2d");
      const nextContext = nextFrame!.getContext("2d");
      if (outputContext && previousContext && nextContext && timestamp - lastSampleAt >= SAMPLE_INTERVAL_MS) {
        lastSampleAt = timestamp;
        try {
          const signature = frameSignature(source);
          if (signature && signature !== lastSignature) {
            previousContext.clearRect(0, 0, width, height);
            previousContext.drawImage(hasFrame ? output : source, 0, 0, width, height);
            nextContext.clearRect(0, 0, width, height);
            nextContext.drawImage(source, 0, 0, width, height);
            lastSignature = signature;
            transitionAt = timestamp;
            hasFrame = true;
          }
        } catch {
          // MJPEG may be between decoded frames; the next sample retries.
        }
      }
      if (outputContext && hasFrame) {
        const progress = Math.min(1, Math.max(0, (timestamp - transitionAt) / BLEND_DURATION_MS));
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

async function restartInterpolation() {
  stopInterpolation();
  await nextTick();
  startInterpolation();
}

watch(() => [props.enabled, props.active, props.src], restartInterpolation, { flush: "post" });
onMounted(restartInterpolation);
onBeforeUnmount(stopInterpolation);
</script>

<template>
  <div class="interpolated-mjpeg" :class="{ 'is-compact': compact }">
    <img
      ref="sourceImage"
      class="interpolated-mjpeg-source"
      :class="{ 'is-interpolating': enabled && active }"
      :src="src"
      alt="实时画面"
      @load="restartInterpolation"
    />
    <canvas
      v-show="enabled && active"
      ref="outputCanvas"
      class="interpolated-mjpeg-canvas"
      aria-label="插帧实时画面"
    ></canvas>
  </div>
</template>

<style scoped>
.interpolated-mjpeg {
  position: relative;
  display: grid;
  width: 100%;
  min-height: 420px;
  place-items: center;
  overflow: hidden;
  border-radius: 8px;
  background: #020617;
}

.interpolated-mjpeg-source,
.interpolated-mjpeg-canvas {
  grid-area: 1 / 1;
  display: block;
  width: 100%;
  max-height: 68vh;
  object-fit: contain;
  border-radius: 8px;
}

.interpolated-mjpeg-source.is-interpolating {
  opacity: 0;
  pointer-events: none;
}

.interpolated-mjpeg-canvas {
  height: auto;
}
</style>

<style scoped>
.interpolated-mjpeg.is-compact {
  min-height: 220px;
  height: 220px;
  border-radius: 0;
}

.interpolated-mjpeg.is-compact .interpolated-mjpeg-source,
.interpolated-mjpeg.is-compact .interpolated-mjpeg-canvas {
  width: 100%;
  height: 220px;
  max-height: none;
  object-fit: cover;
  border-radius: 0;
}
</style>

<script setup lang="ts">
import { computed } from "vue";
import type { AIDetectionState, Printer } from "../types";
import { printerFrame, printerStream } from "../services/farm";
import StableImage from "./StableImage.vue";
import RealtimeMjpeg from "./RealtimeMjpeg.vue";

const props = withDefaults(defineProps<{ printer: Printer; snapshotRevision?: number; viewMode?: "info" | "camera"; aiState?: AIDetectionState | null; cameraActive?: boolean }>(), {
  viewMode: "info",
  cameraActive: true
});
const emit = defineEmits<{ open: [serial: string]; history: [serial: string]; aiLog: [serial: string]; toggleCamera: [serial: string] }>();

const statusClass = computed(() => {
  if (!props.printer.online) return "offline";
  if (props.printer.hms?.active || props.printer.job?.status?.state === "error") return "error";
  if (props.printer.job?.active) return props.printer.job?.status?.state === "pause" ? "paused" : "printing";
  return "idle";
});

const statusLabel = computed(() => {
  if (!props.printer.online) return "离线";
  if (props.printer.hms?.active) return "HMS 告警";
  return props.printer.job?.status?.label || (props.printer.job?.active ? "打印中" : "空闲");
});

function temperature(value?: number | null, target?: number | null) {
  const current = value == null ? "--" : Math.round(value);
  const targetText = target ? `/${Math.round(target)}` : "";
  return `${current}${targetText}°`;
}
function bedLabel(value?: string) {
  return ({ textured_plate:"纹理 PEI", smooth_pei_plate:"光面 PEI", supertack_plate:"冷打板", cool_plate:"冷板", eng_plate:"工程板", hot_plate:"高温板" } as Record<string,string>)[String(value || "").toLowerCase()] || value || "打印板未维护";
}
function aiLabel(value?: string) {
  return ({ normal: "AI 正常", spaghetti: "AI 炒面", suspect_spaghetti: "AI 疑似", unknown: "AI 待检测" } as Record<string, string>)[String(value || "unknown")] || "AI 待检测";
}
function aiClass(value?: string) {
  return value === "spaghetti" ? "danger" : value === "suspect_spaghetti" ? "warning" : value === "normal" ? "success" : "muted";
}
</script>

<template>
  <article class="printer-card" @tap="$emit('open', printer.serial)">
    <view class="printer-visual" :class="{ 'camera-mode': viewMode === 'camera' }">
      <RealtimeMjpeg v-if="viewMode === 'camera'" :src="printerStream(printer)" :snapshot="printerFrame(printer, snapshotRevision || 0)" :enabled="false" :active="cameraActive && Boolean(printer.online)" />
      <view v-if="viewMode === 'camera' && !cameraActive" class="camera-queued"><wd-icon name="time" size="48rpx" /><text>摄像头资源排队中</text><small>当前最多同时显示 5 路</small></view>
      <StableImage v-else :src="printerFrame(printer, snapshotRevision || 0)" :alt="printer.name">
        <wd-icon name="camera-off" size="54rpx" />
      </StableImage>
      <view class="visual-shade"></view>
      <view class="printer-name-row">
        <span class="online-dot" :class="statusClass"></span>
        <text>{{ printer.name || "未命名打印机" }}</text>
      </view>
      <view class="visual-pills"><button class="camera-pill" @tap.stop="emit('toggleCamera', printer.serial)"><wd-icon :name="viewMode === 'camera' ? 'apps' : 'camera'" size="22rpx" />{{ viewMode === 'camera' ? '信息' : (printer.connection?.source === 'cloud' ? '云视频' : '视频') }}</button><view class="status-pill" :class="statusClass">{{ statusLabel }}</view><button v-if="aiState" class="ai-pill" :class="aiClass(aiState.last_status)" @tap.stop="emit('aiLog', printer.serial)">{{ aiLabel(aiState.last_status) }}</button></view>
    </view>

    <view class="printer-body">
      <view v-if="printer.job?.active" class="job-row">
        <view class="job-copy">
          <text class="job-name">{{ printer.job.name || printer.job.file || "打印任务" }}</text>
          <text class="job-meta">第 {{ printer.job.current_layer || 0 }}/{{ printer.job.total_layers || 0 }} 层 · 剩余 {{ printer.job.remaining_minutes || 0 }} 分钟</text>
        </view>
        <strong>{{ Math.round(printer.job.progress || 0) }}%</strong>
      </view>
      <view v-if="printer.job?.active" class="progress-track"><span :style="{ width: `${Math.max(0, Math.min(100, printer.job.progress || 0))}%` }"></span></view>

      <view class="metric-grid">
        <view><small>喷嘴</small><strong>{{ temperature(printer.temperature?.nozzle, printer.temperature?.nozzle_target) }}</strong></view>
        <view><small>热床</small><strong>{{ temperature(printer.temperature?.bed, printer.temperature?.bed_target) }}</strong></view>
        <view><small>速度</small><strong>{{ printer.speed?.percent ? `${printer.speed.percent}%` : printer.speed?.label || "--" }}</strong></view>
        <view><small>仓灯</small><strong>{{ printer.light?.on ? "已开启" : "已关闭" }}</strong></view>
      </view>

      <view class="printer-foot">
        <span>{{ printer.machine_group || "未分组" }}</span>
        <span class="bed">{{ bedLabel(printer.bed_type) }}</span>
        <span>{{ printer.connection?.label || (printer.online ? "已连接" : "无连接") }}</span>
        <wd-icon name="arrow-right" size="30rpx" />
      </view>
      <view class="card-actions">
        <button @tap.stop="emit('open', printer.serial)"><wd-icon name="setting" size="25rpx" />详情与控制</button>
        <button @tap.stop="emit('history', printer.serial)"><wd-icon name="time" size="25rpx" />云历史</button>
      </view>
    </view>
  </article>
</template>

<style lang="scss" scoped>
.printer-card { overflow: hidden; border: 1px solid #b8c5d2; border-radius: 26rpx; background: #fff; box-shadow: var(--farm-shadow); }
.printer-visual { position: relative; height: 270rpx; background: #1b2734; }.printer-visual.camera-mode{height:330rpx}.printer-visual.camera-mode :deep(.realtime-mjpeg){height:100%}
.camera-queued{position:absolute;inset:0;display:flex;align-items:center;justify-content:center;flex-direction:column;gap:8rpx;background:#101d29;color:#d5e3ec}.camera-queued text{font-size:23rpx;font-weight:800}.camera-queued small{color:#91a6b7;font-size:18rpx}
.visual-shade { position: absolute; inset: 45% 0 0; background: linear-gradient(transparent, rgba(8, 15, 24, 0.82)); pointer-events: none; }
.printer-name-row { position: absolute; right: 20rpx; bottom: 18rpx; left: 20rpx; display: flex; align-items: center; gap: 12rpx; color: #fff; font-size: 29rpx; font-weight: 800; }
.printer-name-row text { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.online-dot { width: 16rpx; height: 16rpx; flex: 0 0 auto; border: 3rpx solid rgba(255,255,255,.75); border-radius: 50%; background: #94a3b8; }
.online-dot.idle { background: #42c79a; }.online-dot.printing { background: #f6c453; }.online-dot.paused { background: #72aaf5; }.online-dot.error { background: #ff5969; }
.visual-pills{position:absolute;top:18rpx;right:18rpx;display:flex;align-items:center;gap:8rpx}.status-pill { position: static; padding: 9rpx 18rpx; border: 1px solid rgba(255,255,255,.54); border-radius: 999rpx; background: rgba(41, 52, 64, .86); color: #fff; font-size: 22rpx; font-weight: 700; }
.camera-pill{height:52rpx;display:flex;align-items:center;gap:4rpx;margin:0;padding:0 11rpx;border:1px solid rgba(255,255,255,.62);border-radius:999rpx;background:rgba(41,52,64,.82);color:#fff;font-size:17rpx;font-weight:750}
.status-pill.printing { background: rgba(17, 125, 94, .92); }.status-pill.paused { background: rgba(48, 104, 181, .92); }.status-pill.error { background: rgba(190, 52, 67, .94); }
.ai-pill{height:52rpx;margin:0;padding:0 13rpx;border:1px solid rgba(255,255,255,.6);border-radius:999rpx;background:rgba(41,52,64,.84);color:#fff;font-size:18rpx;font-weight:750}.ai-pill.success{background:rgba(20,125,100,.92)}.ai-pill.warning{background:rgba(183,121,31,.94)}.ai-pill.danger{background:rgba(190,52,67,.94)}.ai-pill.muted{background:rgba(41,52,64,.84)}
.printer-body { padding: 22rpx; }
.job-row { display: flex; align-items: center; gap: 18rpx; }.job-copy { min-width: 0; flex: 1; display: flex; flex-direction: column; gap: 5rpx; }.job-name { overflow: hidden; font-size: 28rpx; font-weight: 750; text-overflow: ellipsis; white-space: nowrap; }.job-meta { color: #64748b; font-size: 21rpx; }.job-row > strong { color: #0f735c; font-size: 33rpx; }
.progress-track { height: 12rpx; overflow: hidden; margin-top: 16rpx; border-radius: 999rpx; background: #d9e2ea; }.progress-track span { height: 100%; display: block; border-radius: inherit; background: #1f9d79; transition: width .3s ease; }
.metric-grid { display: grid; grid-template-columns: repeat(4, 1fr); gap: 10rpx; margin-top: 20rpx; }.metric-grid view { min-width: 0; padding: 13rpx 6rpx; border: 1px solid #ced8e2; border-radius: 16rpx; background: #eef3f7; text-align: center; }.metric-grid small { display: block; color: #64748b; font-size: 19rpx; }.metric-grid strong { display: block; margin-top: 4rpx; overflow: hidden; font-size: 22rpx; text-overflow: ellipsis; white-space: nowrap; }
.printer-foot { display: flex; flex-wrap:wrap; align-items: center; gap: 10rpx; margin-top: 18rpx; color: #607085; font-size: 21rpx; }.printer-foot span { padding: 7rpx 13rpx; border-radius: 999rpx; background: #e8eef4; }.printer-foot span.bed{border:1px solid #d5b55f;background:#fff2cf;color:#745713}.printer-foot .wd-icon { margin-left: auto; color: #203044; }
.card-actions{display:grid;grid-template-columns:1fr 1fr;gap:8rpx;margin-top:15rpx}.card-actions button{height:59rpx;display:flex;align-items:center;justify-content:center;gap:7rpx;margin:0;border:1px solid #aec1cd;border-radius:16rpx;background:#eaf1f5;color:#29465b;font-size:19rpx;font-weight:750}.card-actions button:last-child{border-color:#8eb5cc;background:#e4f3f8;color:#145e7a}
</style>

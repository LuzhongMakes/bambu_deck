<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import { onHide, onLoad, onShow } from "@dcloudio/uni-app";
import AppHeader from "../../components/AppHeader.vue";
import StableImage from "../../components/StableImage.vue";
import RealtimeMjpeg from "../../components/RealtimeMjpeg.vue";
import { resolveApiUrl, supportsMjpeg } from "../../platform/runtime";
import { colorMappingApi, dashboardApi, hmsApi, printerFrame, printerStream } from "../../services/farm";
import { tapCode } from "../../services/tap";
import { request, showError } from "../../services/http";
import { useDashboardStore } from "../../stores/dashboard";
import type { Printer } from "../../types";

const dashboard = useDashboardStore();
const serial = ref("");
const revealSerial = ref(false);
const busy = ref("");
const tempVisible = ref(false);
const nozzleTemp = ref(0);
const bedTemp = ref(0);
const videoVisible = ref(false);
const interpolationEnabled = ref(Boolean(uni.getStorageSync("bambuDeck.mobile.cameraInterpolation.v1")));
const configVisible = ref(false);
const groupDraft = ref("");
const bedTypeDraft = ref("");
const configSaving = ref(false);
const fanVisible = ref(false);
const fanPercent = ref(0);
const fanTarget = ref<{ key: string; label: string } | null>(null);
const bedTypes = [
  { value:"textured_plate", label:"纹理 PEI 板" },
  { value:"smooth_pei_plate", label:"光面 PEI 板" },
  { value:"supertack_plate", label:"冷打板" },
  { value:"cool_plate", label:"冷板" },
  { value:"eng_plate", label:"工程板" },
  { value:"hot_plate", label:"高温板" }
];
const colorVisible = ref(false);
const colorSaving = ref(false);
const colorForm = ref({ rgb_code:"", label:"" });
const hmsVisible = ref(false);
const hmsSaving = ref(false);
const hmsForm = ref({ hms_code:"", title:"", description:"", suggestion:"" });
let timer: ReturnType<typeof setInterval> | null = null;

const printer = computed(() => dashboard.printers.find((item) => item.serial === serial.value));
const paused = computed(() => /pause/i.test(printer.value?.job?.status?.state || "") || /暂停/.test(printer.value?.job?.status?.label || ""));
const canControlJob = computed(() => Boolean(printer.value?.online && printer.value?.job?.active));
const activeMaterialLabel = computed(() => {
  for (const unit of printer.value?.ams_units || []) {
    const tray = (unit.trays || []).find((item) => item.active);
    if (tray) return `AMS ${Number(unit.id || 0) + 1} · ${Number(tray.id || 0) + 1} 号使用中`;
  }
  return printer.value?.external_spool?.active ? "外挂耗材使用中" : "";
});
const displaySerial = computed(() => {
  const value = serial.value;
  if (revealSerial.value || value.length <= 7) return value;
  return `${value.slice(0, 3)}${"*".repeat(Math.max(4, value.length - 7))}${value.slice(-4)}`;
});

type FanItem = NonNullable<Printer["fans"]>[number];

const tag = ref("");
const tagError = ref("");
const previousGroup = dashboard.selectedGroup;
let resolving = false;
let mounted = true;
async function loadTag() {
  if (resolving || !tag.value) return;
  resolving = true;
  try {
    const target = await request<{serial: string}>(`/api/printer-labels/${tag.value}`);
    if (!mounted) return;
    if (!target.serial || (serial.value && target.serial !== serial.value)) throw new Error("标签绑定已变化，请重新碰一碰或扫码");
    // Ignore the saved dashboard filter for this page only. Do not persist a different group.
    dashboard.selectedGroup = "__all__";
    await dashboard.load(true);
    if (!dashboard.printers.some(p => p.serial === target.serial)) throw new Error("找不到该设备，请检查当前账号");
    serial.value = target.serial;
    tagError.value = "";
  } catch (e) {
    tagError.value = e instanceof Error ? e.message : "无法读取设备标签";
    videoVisible.value = false;
    stopPolling();
  } finally { resolving = false; }
}
onLoad(async (query) => {
  if (query?.tag !== undefined) {
    tag.value = tapCode(query.tag);
    if (!tag.value) tagError.value = "设备标签格式无效";
    return;
  }
  serial.value = decodeURIComponent(String(query?.serial || ""));
  if (!dashboard.initialized) await dashboard.load().catch((error) => showError(error));
  if (!printer.value) uni.navigateBack();
});
function startPolling() {
  stopPolling();
  if (tag.value) {
    void loadTag();
    timer = setInterval(loadTag, 4000);
  } else if (!tagError.value) {
    if (dashboard.initialized) dashboard.load(true).catch(() => undefined);
    timer = setInterval(() => dashboard.load(true).catch(() => undefined), 4000);
  }
}
onShow(startPolling);
onHide(() => { stopPolling(); videoVisible.value = false; });
onBeforeUnmount(() => {
  mounted = false;
  stopPolling();
  if (tag.value) dashboard.selectedGroup = previousGroup;
});
function stopPolling() { if (timer) clearInterval(timer); timer = null; }

function back() {
  if (tag.value || tagError.value) {
    dashboard.selectedGroup = previousGroup;
    uni.reLaunch({url:"/pages/home/index"});
    return;
  }
  uni.navigateBack({
    delta: 1,
    fail: () => {
      const browserWindow = (globalThis as { window?: { history?: { length: number; back: () => void } } }).window;
      if (browserWindow?.history && browserWindow.history.length > 1) {
        browserWindow.history.back();
        return;
      }
      uni.reLaunch({ url: "/pages/home/index" });
    }
  });
}
function openFeature(page: "storage" | "cloud-history") {
  uni.navigateTo({ url: `/pages/${page}/index?serial=${encodeURIComponent(serial.value)}` });
}
function hasCamera() {
  return Boolean(printer.value?.online && (printer.value.snapshot_enabled || printer.value.connection?.source === "cloud"));
}
function openVideo() {
  if (!hasCamera()) return uni.showToast({ title: "当前摄像头暂不可用", icon: "none" });
  videoVisible.value = true;
}
function setInterpolation(event: Event) {
  interpolationEnabled.value = Boolean((event as CustomEvent<{ value: boolean }>).detail?.value);
  uni.setStorageSync("bambuDeck.mobile.cameraInterpolation.v1", interpolationEnabled.value);
}
function closeVideo() {
  videoVisible.value = false;
  dashboard.snapshotRevision[serial.value] = Date.now();
}
function streamUrl() { return printer.value ? printerStream(printer.value) : ""; }

async function refresh() {
  if (tagError.value) return startPolling();
  if (!serial.value || busy.value) return;
  busy.value = "refresh";
  try { await dashboard.refreshPrinter(serial.value); }
  catch (error) { showError(error, "刷新失败"); }
  finally { busy.value = ""; }
}

async function runCommand(command: string) {
  if (!printer.value || busy.value) return;
  if (command === "stop") {
    const result = await uni.showModal({ title: "停止打印", content: "将终止当前任务，确认继续？", confirmText: "停止", confirmColor: "#c43d4b" });
    if (!result.confirm) return;
  }
  busy.value = command;
  const current = printer.value;
  if (command === "light-on" || command === "light-off") dashboard.updatePrinter(serial.value, { light: { on: command === "light-on" } });
  if (command === "pause" || command === "resume") dashboard.updatePrinter(serial.value, { job: { ...current.job, status: { ...current.job?.status, state: command === "pause" ? "pause" : "running", label: command === "pause" ? "已暂停" : "打印中" } } });
  try {
    await dashboardApi.command(serial.value, command);
    uni.showToast({ title: "命令已发送", icon: "success" });
    await dashboard.refreshPrinter(serial.value, 1500);
  } catch (error) {
    showError(error);
    await dashboard.load(true).catch(() => undefined);
  } finally { busy.value = ""; }
}

function openTemperature() {
  nozzleTemp.value = Math.round(printer.value?.temperature?.nozzle_target || printer.value?.temperature?.nozzle || 0);
  bedTemp.value = Math.round(printer.value?.temperature?.bed_target || printer.value?.temperature?.bed || 0);
  tempVisible.value = true;
}

async function saveTemperature() {
  if (!printer.value || busy.value) return;
  if (nozzleTemp.value < 0 || nozzleTemp.value > 285 || bedTemp.value < 0 || bedTemp.value > 90) {
    uni.showToast({ title: "温度超出 P1S 范围", icon: "none" });
    return;
  }
  busy.value = "temperature";
  try {
    await dashboardApi.temperature(serial.value, nozzleTemp.value, bedTemp.value);
    tempVisible.value = false;
    uni.showToast({ title: "目标温度已更新", icon: "success" });
    await dashboard.refreshPrinter(serial.value, 1200);
  } catch (error) { showError(error, "调温失败"); }
  finally { busy.value = ""; }
}

async function setSpeed(level: number) {
  if (!printer.value || busy.value) return;
  busy.value = `speed-${level}`;
  try { await dashboardApi.speed(serial.value, level); await dashboard.refreshPrinter(serial.value, 700); }
  catch (error) { showError(error, "速度调整失败"); }
  finally { busy.value = ""; }
}

function fanList(value?: Printer): FanItem[] {
  const fallback: FanItem[] = [
    { key: "part", label: "部件风扇", percent: 0, known: false },
    { key: "aux", label: "辅助风扇", percent: 0, known: false },
    { key: "chamber", label: "机箱风扇", percent: 0, known: false }
  ];
  const fans = Array.isArray(value?.fans) ? value.fans : [];
  return fallback.map((item) => ({ ...item, ...(fans.find((fan) => fan.key === item.key) || {}) }));
}
function clampFanPercent(value: number) {
  const numeric = Number(value);
  if (!Number.isFinite(numeric)) return 0;
  return Math.max(0, Math.min(100, Math.round(numeric)));
}
function applyLocalFan(fanKey: string, percent: number) {
  dashboard.updatePrinter(serial.value, { fans: fanList(printer.value).map((fan) => fan.key === fanKey ? { ...fan, percent, known: true } : fan) });
}
async function setFan(fanKey?: string, percent = 0) {
  if (!printer.value || !printer.value.online || !fanKey || busy.value) return false;
  const normalized = clampFanPercent(percent);
  busy.value = `fan-${fanKey}-${normalized}`;
  try {
    await dashboardApi.fan(serial.value, fanKey, normalized);
    applyLocalFan(fanKey, normalized);
    uni.showToast({ title: "风扇命令已发送", icon: "success" });
    await dashboard.refreshPrinter(serial.value, 900);
    return true;
  } catch (error) { showError(error, "风扇设置失败"); return false; }
  finally { busy.value = ""; }
}
function openFanEditor(fan: FanItem) {
  if (!printer.value?.online || !fan.key || busy.value) return;
  fanTarget.value = { key: fan.key, label: fan.label || "风扇" };
  fanPercent.value = clampFanPercent(fan.percent || 0);
  fanVisible.value = true;
}
function closeFanEditor() {
  fanVisible.value = false;
  fanTarget.value = null;
}
async function saveFan() {
  const target = fanTarget.value;
  if (!target) return;
  if (await setFan(target.key, fanPercent.value)) closeFanEditor();
}

async function move(axis: "X" | "Y" | "Z" | "HOME", distance?: number) {
  if (!printer.value || busy.value) return;
  busy.value = `axis-${axis}`;
  try { await dashboardApi.axis(serial.value, axis, distance); uni.showToast({ title: axis === "HOME" ? "正在回中" : "移动命令已发送", icon: "none" }); }
  catch (error) { showError(error, "轴控制失败"); }
  finally { busy.value = ""; }
}

function materialColor(value?: string) {
  const clean = String(value || "").replace("#", "").slice(0, 6);
  return /^[0-9a-f]{6}$/i.test(clean) ? `#${clean}` : "#ffffff";
}
function normalizeColorCode(value?: string) { return String(value || "").trim().replace(/^#/, "").toUpperCase(); }
function openColorMapping(tray?: { color_text?: string; color_label?: string }) {
  const rgbCode = normalizeColorCode(tray?.color_text);
  if (!rgbCode) return;
  colorForm.value = { rgb_code:rgbCode, label:String(tray?.color_label || "") };
  colorVisible.value = true;
}
function colorLabelStyle(tray?: { color?: string; color_text?: string; color_label?: string }) {
  const label = String(tray?.color_label || "").trim();
  if (!label) return {};
  const white = /^白色$|^white$/i.test(label) || /^F{6,8}$/i.test(normalizeColorCode(tray?.color_text));
  const color = white ? "#111820" : materialColor(tray?.color || tray?.color_text);
  return { borderColor:color, color, background:white ? "#fff" : "#f8fafc" };
}
async function saveColorMapping() {
  if (colorSaving.value) return;
  colorSaving.value = true;
  try {
    await colorMappingApi.save(colorForm.value.rgb_code, colorForm.value.label.trim());
    colorVisible.value = false;
    await dashboard.load(true);
    uni.showToast({ title:colorForm.value.label.trim() ? "颜色映射已保存" : "颜色映射已清除", icon:"success" });
  } catch (error) { showError(error, "颜色映射保存失败"); }
  finally { colorSaving.value = false; }
}
function bedTypeLabel(value?: string) {
  return bedTypes.find((item) => item.value.toLowerCase() === String(value || "").toLowerCase())?.label || value || "未维护";
}
function jobStartedLabel(value?: string, source?: string) {
  const timestamp = Date.parse(String(value || ""));
  if (!Number.isFinite(timestamp)) return "";
  const time = new Date(timestamp).toLocaleTimeString("zh-CN", { hour:"2-digit", minute:"2-digit", hour12:false });
  return `开始 ${time} · ${source === "mqtt" ? "MQTT" : "云端"}`;
}
function openConfig() {
  groupDraft.value = printer.value?.machine_group || "未分组";
  bedTypeDraft.value = printer.value?.bed_type || "";
  configVisible.value = true;
}
async function saveGroup(group = groupDraft.value) {
  const clean = group.trim() || "未分组";
  if (configSaving.value) return;
  configSaving.value = true;
  try {
    const data = await dashboardApi.group(serial.value, clean);
    dashboard.updatePrinter(serial.value, { machine_group: data.group || clean });
    groupDraft.value = data.group || clean;
    if (dashboard.selectedGroup !== "__all__" && dashboard.selectedGroup !== groupDraft.value) dashboard.setGroup("__all__");
    uni.showToast({ title:"分组已更新", icon:"success" });
  } catch (error) { showError(error, "分组保存失败"); }
  finally { configSaving.value = false; }
}
async function saveBedType(value = bedTypeDraft.value) {
  if (configSaving.value) return;
  configSaving.value = true;
  try {
    const data = await dashboardApi.bedType(serial.value, value);
    bedTypeDraft.value = data.bed_type || value;
    dashboard.updatePrinter(serial.value, { bed_type: bedTypeDraft.value });
    uni.showToast({ title:"打印板已更新", icon:"success" });
  } catch (error) { showError(error, "打印板保存失败"); }
  finally { configSaving.value = false; }
}
function hmsText(item: NonNullable<NonNullable<Printer["hms"]>["items"]>[number]) {
  const message = item.message;
  return typeof message === "string" ? message : message?.title || "未知 HMS 异常";
}
function hmsDescription(item: NonNullable<NonNullable<Printer["hms"]>["items"]>[number]) {
  const message = item.message;
  return typeof message === "string" ? "" : message?.description || "";
}
function hmsKnown(item: NonNullable<NonNullable<Printer["hms"]>["items"]>[number]) {
  const message = item.message;
  return typeof message !== "string" && message?.known === true;
}
function openHmsEditor(item: NonNullable<NonNullable<Printer["hms"]>["items"]>[number]) {
  const code = String(item.hms_code || "").trim();
  if (!code) return uni.showToast({ title:"缺少 HMS 错误代码", icon:"none" });
  const message = item.message;
  hmsForm.value = { hms_code:code, title:hmsKnown(item) ? hmsText(item) : "", description:hmsKnown(item) ? hmsDescription(item) : "", suggestion:typeof message === "string" ? "" : message?.suggestion || "" };
  hmsVisible.value = true;
}
function applyHmsLocally(code: string) {
  const target = printer.value?.hms?.items?.find((item) => String(item.hms_code || "").trim().toUpperCase() === code.trim().toUpperCase());
  if (!target) return;
  target.message = { known:true, source:"local", title:hmsForm.value.title.trim(), description:hmsForm.value.description.trim(), suggestion:hmsForm.value.suggestion.trim() };
}
async function saveHms() {
  if (hmsSaving.value || !hmsForm.value.hms_code.trim()) return;
  hmsSaving.value = true;
  try {
    await hmsApi.saveMapping({ hms_code:hmsForm.value.hms_code.trim(), title:hmsForm.value.title.trim(), description:hmsForm.value.description.trim(), suggestion:hmsForm.value.suggestion.trim() });
    applyHmsLocally(hmsForm.value.hms_code);
    hmsVisible.value = false;
    uni.showToast({ title:"HMS 说明已保存", icon:"success" });
  } catch (error) { showError(error, "保存 HMS 说明失败"); }
  finally { hmsSaving.value = false; }
}
</script>

<template>
  <view class="detail-page">
    <AppHeader :title="printer?.name || '打印机详情'" :subtitle="printer?.machine_group || '未分组'" back :busy="busy === 'refresh'" @back="back" @refresh="refresh" />
    <view v-if="tagError || (tag && !printer)" class="tap-card">
      <text>{{ tagError || '正在核对设备标签…' }}</text>
      <button v-if="tagError && tag" @tap="startPolling">重试</button>
      <button @tap="back">返回群控</button>
    </view>
    <view v-else-if="printer" class="detail-content">
      <view v-if="tag" class="tap-card">
        <text>标签直达 · {{ printer.name }} · {{ printer.online ? printer.job?.status?.label || '在线' : '离线' }}</text>
        <text v-if="!printer.online">设备离线，请先核对连接。</text>
        <text v-else-if="printer.hms?.active">有 HMS 告警，操作前请先核对设备。</text>
        <button v-else-if="canControlJob && paused" :disabled="!!busy" @tap="runCommand('resume')">继续当前打印</button>
        <button v-else-if="canControlJob && hasCamera()" @tap="openVideo">查看摄像头</button>
        <button v-else-if="!canControlJob" @tap="openFeature('cloud-history')">查看历史并再次打印</button>
      </view>
      <view class="hero-frame">
        <view class="hero-media" @tap="openVideo"><StableImage :src="printerFrame(printer, dashboard.snapshotRevision[serial] || 0)" :alt="printer.name"><wd-icon name="camera-off" size="68rpx" /></StableImage><button v-if="hasCamera()" class="live-button"><wd-icon name="play-circle" size="30rpx" />{{ printer.connection?.source === 'cloud' ? '云端实时' : '实时' }}</button></view>
        <view class="hero-bottom">
          <view><text class="hero-state" :class="{ online: printer.online }">{{ printer.online ? (printer.job?.status?.label || '在线') : '离线' }}</text><text class="hero-serial" @tap="revealSerial = !revealSerial">{{ displaySerial }}</text></view>
          <text v-if="printer.job?.active" class="hero-progress">{{ Math.round(printer.job.progress || 0) }}%</text>
        </view>
      </view>

      <view class="device-facts"><text>{{ printer.model || 'P1S' }}</text><text>{{ printer.nozzle?.diameter ? `${printer.nozzle.diameter}mm` : '口径待同步' }}</text><text>{{ printer.nozzle?.type_label || '喷嘴材质待同步' }}</text></view>

      <view class="device-config-row" @tap="openConfig">
        <view><small>设备配置</small><text>分组与打印板</text></view>
        <view class="config-pills"><text><wd-icon name="folder" size="23rpx" />{{ printer.machine_group || '未分组' }}</text><text class="bed"><wd-icon name="view-list" size="23rpx" />{{ bedTypeLabel(printer.bed_type) }}</text></view>
        <wd-icon name="arrow-right" size="28rpx" />
      </view>

      <view v-if="printer.job?.active" class="job-panel" :class="{ 'with-thumbnail':printer.job.thumbnail_url }">
        <view v-if="printer.job.thumbnail_url" class="job-thumbnail"><StableImage :src="resolveApiUrl(printer.job.thumbnail_url)"><wd-icon name="file" size="48rpx" /></StableImage></view>
        <view class="job-main"><view class="section-head"><view><text>当前任务</text><small>{{ printer.job.name || printer.job.file }}</small></view><text>{{ printer.job.remaining_minutes || 0 }} 分钟</text></view>
        <view class="progress-track"><view :style="{ width: `${printer.job.progress || 0}%` }"></view></view>
        <view class="job-stats"><text>第 {{ printer.job.current_layer || 0 }}/{{ printer.job.total_layers || 0 }} 层</text><text v-if="jobStartedLabel(printer.job.started_at,printer.job.started_at_source)">{{ jobStartedLabel(printer.job.started_at,printer.job.started_at_source) }}</text><text>{{ bedTypeLabel(printer.job.cloud_task?.bed_type || printer.bed_type) }}</text><text>{{ printer.job.cloud_task?.filament_usage?.summary_label || '耗材待同步' }}</text></view></view>
      </view>

      <view class="telemetry-panel">
        <view><small>喷嘴</small><text>{{ Math.round(printer.temperature?.nozzle || 0) }}°</text><span>/ {{ Math.round(printer.temperature?.nozzle_target || 0) }}°</span></view>
        <view><small>热床</small><text>{{ Math.round(printer.temperature?.bed || 0) }}°</text><span>/ {{ Math.round(printer.temperature?.bed_target || 0) }}°</span></view>
        <view><small>速度</small><text>{{ printer.speed?.percent || '--' }}</text><span>{{ printer.speed?.percent ? '%' : '' }}</span></view>
        <view><small>仓灯</small><text>{{ printer.light?.on ? '开' : '关' }}</text></view>
      </view>

      <view class="control-panel">
        <view class="section-head"><view><text>快捷控制</text><small>{{ printer.connection?.label || '连接状态待同步' }}</small></view></view>
        <view class="control-grid">
          <button :disabled="!printer.online || !!busy" @tap="runCommand(printer.light?.on ? 'light-off' : 'light-on')"><wd-icon :name="printer.light?.on ? 'close' : 'sunny'" size="34rpx" /><text>{{ printer.light?.on ? '关灯' : '开灯' }}</text></button>
          <button :disabled="!canControlJob || !!busy" :class="{ resume: paused }" @tap="runCommand(paused ? 'resume' : 'pause')"><wd-icon :name="paused ? 'play-circle' : 'pause-circle'" size="34rpx" /><text>{{ paused ? '继续' : '暂停' }}</text></button>
          <button :disabled="!printer.online || !!busy" @tap="openTemperature"><wd-icon name="thermometer" size="34rpx" /><text>调温</text></button>
          <button class="danger" :disabled="!canControlJob || !!busy" @tap="runCommand('stop')"><wd-icon name="poweroff" size="34rpx" /><text>停止</text></button>
        </view>
      </view>

      <view class="feature-links">
        <button :disabled="!printer.storage_enabled" @tap="openFeature('storage')"><wd-icon name="folder" size="34rpx" /><view><text>存储模型</text><small>{{ printer.storage_enabled ? 'Cache 与 SD 卡' : '需要本地连接' }}</small></view><wd-icon name="arrow-right" size="28rpx" /></button>
        <button @tap="openFeature('cloud-history')"><wd-icon name="time" size="34rpx" /><view><text>云历史</text><small>查看并再次打印</small></view><wd-icon name="arrow-right" size="28rpx" /></button>
      </view>

      <view class="material-panel">
        <view class="section-head"><view><text>耗材</text><small>{{ printer.ams_units?.length ? `${printer.ams_units.length} 组 AMS` : '外挂耗材' }}</small></view><text v-if="activeMaterialLabel" class="active-material-pill">{{ activeMaterialLabel }}</text></view>
        <view v-for="unit in printer.ams_units || []" :key="unit.id" class="ams-unit">
          <view class="ams-unit-head"><text>AMS {{ Number(unit.id || 0) + 1 }}</text><small>湿度 {{ unit.humidity || '--' }}</small></view>
          <view class="tray-grid">
            <view v-for="tray in unit.trays || []" :key="tray.id" class="tray" :class="{ active: tray.active }">
              <view class="tray-color" :style="{ background: materialColor(tray.color || tray.color_text) }"></view>
              <text>{{ tray.type || '空槽' }}</text><small>{{ Number(tray.id || 0) + 1 }} 号</small><button v-if="tray.color_text" class="color-code" :class="{ mapped:tray.color_label }" :style="colorLabelStyle(tray)" @tap.stop="openColorMapping(tray)">{{ tray.color_label || tray.color_text }}</button>
            </view>
          </view>
        </view>
        <view v-if="printer.external_spool" class="external-tray" :class="{ active:printer.external_spool.active }"><view class="tray-color" :style="{ background: materialColor(printer.external_spool.color || printer.external_spool.color_text) }"></view><text>外挂 · {{ printer.external_spool.type || '未知耗材' }}</text><button v-if="printer.external_spool.color_text" class="color-code" :class="{ mapped:printer.external_spool.color_label }" :style="colorLabelStyle(printer.external_spool)" @tap="openColorMapping(printer.external_spool)">{{ printer.external_spool.color_label || printer.external_spool.color_text }}</button></view>
      </view>

      <view class="speed-panel">
        <view class="section-head"><view><text>打印速度</text><small>{{ printer.speed?.label || '标准' }}</small></view></view>
        <view class="speed-grid"><button v-for="item in [{n:1,l:'静音'},{n:2,l:'标准'},{n:3,l:'运动'},{n:4,l:'狂暴'}]" :key="item.n" :class="{ active: printer.speed?.level === item.n }" :disabled="!printer.online || !!busy" @tap="setSpeed(item.n)">{{ item.l }}</button></view>
      </view>

      <view class="fan-panel">
        <view class="section-head"><view><text>风扇控制</text><small>部件、辅助、机箱三路百分比</small></view></view>
        <view class="fan-grid">
          <view v-for="fan in fanList(printer)" :key="fan.key" class="fan-card" :class="{ unknown: !fan.known }">
            <view class="fan-card-head"><text>{{ fan.label }}</text><button :disabled="!printer.online || !!busy" @tap="openFanEditor(fan)">{{ fan.known ? `${fan.percent || 0}%` : '未知' }}</button></view>
            <view class="fan-actions"><button v-for="value in [0,50,100]" :key="value" :class="{ active: fan.known && fan.percent === value }" :disabled="!printer.online || !!busy" @tap="setFan(fan.key, value)">{{ value }}%</button></view>
          </view>
        </view>
      </view>

      <view v-if="!printer.job?.active" class="axis-panel">
        <view class="section-head"><view><text>运动控制</text><small>仅非打印状态可用</small></view><button @tap="move('HOME')">一键回中</button></view>
        <view class="axis-row"><text>X</text><button @tap="move('X',-10)">-10</button><button @tap="move('X',-1)">-1</button><button @tap="move('X',1)">+1</button><button @tap="move('X',10)">+10</button></view>
        <view class="axis-row"><text>Y</text><button @tap="move('Y',-10)">-10</button><button @tap="move('Y',-1)">-1</button><button @tap="move('Y',1)">+1</button><button @tap="move('Y',10)">+10</button></view>
        <view class="axis-row"><text>Z</text><button @tap="move('Z',10)">-10</button><button @tap="move('Z',1)">-1</button><button @tap="move('Z',-1)">+1</button><button @tap="move('Z',-10)">+10</button></view>
      </view>

      <view v-if="printer.hms?.active" class="hms-panel"><view class="section-head"><view><text>HMS 告警</text><small>{{ printer.hms.count || 0 }} 条 · 未维护的错误码可直接补充</small></view></view><view v-for="item in printer.hms.items || []" :key="item.hms_code" class="hms-row"><view class="hms-row-head"><text>{{ item.hms_code || '未知代码' }}</text><button v-if="item.hms_code && !hmsKnown(item)" @tap="openHmsEditor(item)">维护说明</button><text v-else class="hms-maintained">已维护</text></view><small>{{ hmsText(item) }}{{ hmsDescription(item) ? `：${hmsDescription(item)}` : '' }}</small></view></view>
    </view>

    <view v-if="tempVisible" class="modal-mask" @tap="tempVisible = false">
      <view class="temp-sheet" @tap.stop>
        <view class="sheet-handle"></view><view class="section-head"><view><text>温度控制</text><small>P1S 安全范围</small></view><button @tap="tempVisible = false"><wd-icon name="close" size="32rpx" /></button></view>
        <view class="temp-inputs"><label><text>喷嘴温度</text><input v-model.number="nozzleTemp" type="number" /><small>0-285°C</small></label><label><text>热床温度</text><input v-model.number="bedTemp" type="number" /><small>0-90°C</small></label></view>
        <button class="sheet-submit" :disabled="!!busy" @tap="saveTemperature">应用目标温度</button>
      </view>
    </view>
    <view v-if="videoVisible && printer" class="video-mask" @tap="closeVideo"><view class="video-sheet" @tap.stop><view class="video-head"><view><text>{{ printer.name || '实时画面' }}</text><text>{{ printer.connection?.source === 'cloud' ? '云端 MJPEG' : (supportsMjpeg() ? '本地 MJPEG' : '静态快照模式') }}</text></view><view class="interpolation-switch"><text>插帧</text><switch :checked="interpolationEnabled" :disabled="!supportsMjpeg()" color="#146c94" @change="setInterpolation" /></view><button @tap="closeVideo"><wd-icon name="close" size="32rpx" /></button></view><view class="video-stage"><RealtimeMjpeg :src="streamUrl()" :snapshot="printerFrame(printer, dashboard.snapshotRevision[serial] || 0)" :enabled="interpolationEnabled" :active="videoVisible" /></view></view></view>
    <view v-if="fanVisible && fanTarget" class="modal-mask" @tap="closeFanEditor">
      <view class="fan-sheet" @tap.stop>
        <view class="sheet-handle"></view><view class="section-head"><view><text>{{ fanTarget.label }}</text><small>设置风扇百分比，范围 0-100</small></view><button @tap="closeFanEditor"><wd-icon name="close" size="31rpx" /></button></view>
        <view class="fan-input-card"><text>目标百分比</text><input v-model.number="fanPercent" type="number" confirm-type="done" @confirm="saveFan" /><small>%</small></view>
        <view class="fan-sheet-actions"><button v-for="value in [0,50,100]" :key="value" @tap="fanPercent = value">{{ value }}%</button></view>
        <button class="sheet-submit" :disabled="!!busy" @tap="saveFan">保存并下发</button>
      </view>
    </view>
    <view v-if="configVisible && printer" class="modal-mask" @tap="configVisible=false">
      <view class="config-sheet" @tap.stop>
        <view class="section-head"><view><text>设备配置</text><small>{{ printer.name }} · 保存后立即应用</small></view><button @tap="configVisible=false"><wd-icon name="close" size="31rpx" /></button></view>
        <view class="config-section"><view class="config-title"><text>打印机分组</text><small>输入新分组后按回车可直接保存</small></view><view class="group-input"><input v-model="groupDraft" confirm-type="done" placeholder="未分组" @confirm="saveGroup()" /><button :disabled="configSaving" @tap="saveGroup()">保存</button></view><scroll-view scroll-x :show-scrollbar="false"><view class="group-chips"><button v-for="group in dashboard.groups" :key="group.name" :class="{ active:groupDraft === group.name }" @tap="groupDraft=group.name; saveGroup(group.name)">{{ group.name }} <small>{{ group.count }}</small></button></view></scroll-view></view>
        <view class="config-section"><view class="config-title"><text>当前打印板</text><small>发起打印时用于一致性提醒，打印成功后自动回写</small></view><view class="bed-grid"><button v-for="item in bedTypes" :key="item.value" :class="{ active:bedTypeDraft === item.value }" :disabled="configSaving" @tap="bedTypeDraft=item.value; saveBedType(item.value)"><wd-icon :name="bedTypeDraft === item.value ? 'check' : 'view-list'" size="26rpx" />{{ item.label }}</button></view></view>
      </view>
    </view>
    <view v-if="colorVisible" class="modal-mask" @tap="colorVisible=false"><view class="color-sheet" @tap.stop><view class="section-head"><view><text>耗材颜色映射</text><small>下次展示优先使用中文注释</small></view><button @tap="colorVisible=false"><wd-icon name="close" size="31rpx" /></button></view><view class="mapping-card"><view class="mapping-source"><small>RGB 编码</small><i :style="{ background:materialColor(colorForm.rgb_code) }"></i><text>{{ colorForm.rgb_code }}</text></view><wd-icon name="arrow-right" size="34rpx" /><label><small>中文注释</small><input v-model="colorForm.label" maxlength="40" placeholder="例如 象牙白，可留空清除" /></label></view><button class="mapping-save" :loading="colorSaving" @tap="saveColorMapping">保存映射</button></view></view>
    <view v-if="hmsVisible" class="modal-mask" @tap="hmsVisible=false"><view class="hms-sheet" @tap.stop><view class="section-head"><view><text>维护 HMS 说明</text><small>{{ hmsForm.hms_code }} · 保存到本地数据库</small></view><button @tap="hmsVisible=false"><wd-icon name="close" size="31rpx" /></button></view><label><text>错误标题</text><input v-model="hmsForm.title" maxlength="80" placeholder="例如 AMS 缺料" /></label><label><text>详细说明</text><textarea v-model="hmsForm.description" maxlength="240" placeholder="填写这个 HMS 代码的含义" /></label><label><text>处理建议</text><textarea v-model="hmsForm.suggestion" maxlength="240" placeholder="例如 检查耗材并重新装载" /></label><button class="sheet-submit" :loading="hmsSaving" @tap="saveHms">保存说明</button></view></view>
  </view>
</template>

<style lang="scss" scoped>
.tap-card { display:grid; gap:14rpx; margin:20rpx 0; padding:24rpx; border-radius:20rpx; background:#e2f3fa; color:#115576; font-size:26rpx; font-weight:700; overflow-wrap:anywhere; }
.tap-card button { background:#146c94; color:white; font-size:26rpx; width:100%; }

.detail-page { min-height: 100vh; }.detail-content { padding: 20rpx 24rpx 70rpx; }.hero-frame { position: relative; height: 390rpx; overflow: hidden; border: 1px solid #aebdca; border-radius: 28rpx; background: #1b2734; box-shadow: var(--farm-shadow); }.hero-media{position:absolute;inset:0}.live-button{position:absolute;top:17rpx;right:17rpx;height:58rpx;display:flex;align-items:center;gap:7rpx;margin:0;padding:0 16rpx;border:1px solid rgba(255,255,255,.7);border-radius:999rpx;background:rgba(12,27,40,.78);color:#fff;font-size:19rpx}.hero-bottom { position:absolute; right:0; bottom:0; left:0; display:flex; align-items:flex-end; justify-content:space-between; padding:64rpx 24rpx 22rpx; background:linear-gradient(transparent,rgba(9,17,27,.9)); color:#fff; pointer-events:none }.hero-bottom>view { display:flex; flex-direction:column; gap:7rpx; pointer-events:auto }.hero-state { font-size:30rpx; font-weight:800; }.hero-state.online::before { content:""; width:14rpx; height:14rpx; display:inline-block; margin-right:10rpx; border-radius:50%; background:#42c79a; }.hero-serial { font-size:21rpx; opacity:.78; }.hero-progress { font-size:43rpx; font-weight:850; }
.job-panel,.control-panel,.material-panel,.speed-panel,.fan-panel,.axis-panel,.hms-panel { margin-top:20rpx; padding:24rpx; border:1px solid #bdc9d5; border-radius:24rpx; background:#fff; box-shadow:0 8rpx 22rpx rgba(27,50,72,.07); }.section-head { display:flex; align-items:center; justify-content:space-between; gap:16rpx; }.section-head>view { min-width:0; display:flex; flex-direction:column; gap:5rpx; }.section-head text { font-size:28rpx; font-weight:800; }.section-head small { overflow:hidden; color:#64748b; font-size:21rpx; text-overflow:ellipsis; white-space:nowrap; }.section-head>text { color:#52667a; font-size:22rpx; font-weight:650; }
.device-config-row { display:grid; grid-template-columns:auto 1fr auto; align-items:center; gap:13rpx; margin-top:16rpx; padding:16rpx 18rpx; border:1px solid #aebdca; border-radius:21rpx; background:#fff; box-shadow:0 7rpx 18rpx rgba(27,50,72,.06); }.device-config-row>view:first-child { display:flex; flex-direction:column; gap:2rpx; }.device-config-row>view:first-child small { color:#768695; font-size:17rpx; }.device-config-row>view:first-child text { font-size:22rpx; font-weight:800; }.config-pills { min-width:0; display:flex; justify-content:flex-end; gap:8rpx; }.config-pills text { max-width:210rpx; display:flex; align-items:center; gap:6rpx; overflow:hidden; padding:8rpx 12rpx; border:1px solid #9cbac9; border-radius:999rpx; background:#e6f2f7; color:#225b71; font-size:18rpx; text-overflow:ellipsis; white-space:nowrap; }.config-pills text.bed { border-color:#d4b76c; background:#fff4d8; color:#745714; }
.device-facts{display:flex;flex-wrap:wrap;gap:8rpx;margin-top:16rpx}.device-facts text{padding:8rpx 13rpx;border:1px solid #afc0cc;border-radius:999rpx;background:#d8e1ea;color:#3d5366;font-size:18rpx}.device-facts text:first-child{border-color:#76aac0;background:#dff3fa;color:#0c5e80;font-weight:750}
.progress-track { height:14rpx; overflow:hidden; margin-top:20rpx; border-radius:999rpx; background:#dae3eb; }.progress-track view { height:100%; border-radius:inherit; background:#1f9d79; }.job-stats { display:flex; flex-wrap:wrap; gap:10rpx; margin-top:18rpx; }.job-stats text { padding:8rpx 14rpx; border-radius:999rpx; background:#e8eef4; color:#45596d; font-size:20rpx; }
.job-panel.with-thumbnail{display:grid;grid-template-columns:145rpx minmax(0,1fr);gap:18rpx}.job-thumbnail{height:145rpx;overflow:hidden;border:1px solid #aabdc9;border-radius:18rpx;background:#d8e1ea}.job-main{min-width:0}.job-panel.with-thumbnail .progress-track{margin-top:14rpx}.job-panel.with-thumbnail .job-stats{gap:6rpx;margin-top:12rpx}.job-panel.with-thumbnail .job-stats text{padding:6rpx 9rpx;font-size:16rpx}@media(max-width:360px){.job-panel.with-thumbnail{grid-template-columns:115rpx minmax(0,1fr)}.job-thumbnail{height:115rpx}}
.telemetry-panel { display:grid; grid-template-columns:repeat(4,1fr); gap:10rpx; margin-top:20rpx; }.telemetry-panel>view { min-width:0; padding:17rpx 7rpx; border:1px solid #b9c6d2; border-radius:19rpx; background:#d8e1ea; text-align:center; }.telemetry-panel small { display:block; color:#5d7083; font-size:19rpx; }.telemetry-panel text { display:inline-block; margin-top:5rpx; font-size:27rpx; font-weight:800; }.telemetry-panel span { color:#617386; font-size:18rpx; }
.config-sheet { width:100%; max-height:82vh; overflow-y:auto; padding:28rpx 24rpx calc(30rpx + env(safe-area-inset-bottom)); border:1px solid #a8b8c6; border-bottom:0; border-radius:31rpx 31rpx 0 0; background:#f6f9fb; box-shadow:0 -20rpx 60rpx rgba(5,16,26,.25); }.config-sheet .section-head>button { width:60rpx; height:60rpx; display:grid; place-items:center; margin:0; padding:0; border:1px solid #c4cfd8; border-radius:50%; background:#e6edf2; }.config-section { margin-top:19rpx; padding:20rpx; border:1px solid #c1ccd5; border-radius:22rpx; background:#fff; }.config-title { display:flex; flex-direction:column; gap:4rpx; }.config-title text { font-size:24rpx; font-weight:800; }.config-title small { color:#6a7b8b; font-size:18rpx; }.group-input { display:flex; gap:10rpx; margin-top:15rpx; }.group-input input { box-sizing:border-box; min-width:0; height:70rpx; flex:1; padding:0 16rpx; border:1px solid #aebdca; border-radius:18rpx; background:#eef3f7; font-size:22rpx; }.group-input button { width:112rpx; height:70rpx; margin:0; padding:0; border-radius:18rpx; background:#176c8e; color:#fff; font-size:20rpx; font-weight:800; }.group-chips { display:flex; gap:9rpx; margin-top:13rpx; padding-bottom:3rpx; }.group-chips button { height:57rpx; flex:0 0 auto; margin:0; padding:0 16rpx; border:1px solid #b5c2cd; border-radius:999rpx; background:#eef3f7; color:#3c5265; font-size:18rpx; }.group-chips button.active { border-color:#75b5ce; background:#dff2fa; color:#145d7a; font-weight:800; }.group-chips small { margin-left:4rpx; opacity:.7; }.bed-grid { display:grid; grid-template-columns:1fr 1fr; gap:10rpx; margin-top:15rpx; }.bed-grid button { min-height:66rpx; display:flex; align-items:center; justify-content:center; gap:7rpx; margin:0; padding:8rpx 10rpx; border:1px solid #bac7d1; border-radius:18rpx; background:#eef3f7; color:#3c5265; font-size:19rpx; }.bed-grid button.active { border-color:#d8aa36; background:#fff0c9; color:#715411; font-weight:800; box-shadow:0 0 0 2rpx rgba(216,170,54,.13); }
.control-grid { display:grid; grid-template-columns:repeat(4,1fr); gap:10rpx; margin-top:20rpx; }.control-grid button { min-height:90rpx; display:flex; flex-direction:column; align-items:center; justify-content:center; gap:7rpx; margin:0; padding:8rpx; border:1px solid #8498aa; border-radius:20rpx; background:#edf2f6; color:#233649; font-size:21rpx; }.control-grid button.resume { background:#dff5ed; color:#11634f; }.control-grid button.danger { background:#ee6673; color:#131820; font-weight:800; }.control-grid button[disabled] { border-color:#d1d9e0; background:#e5e9ed; color:#98a3ae; }
.feature-links { display:grid; grid-template-columns:1fr 1fr; gap:12rpx; margin-top:20rpx; }.feature-links button { min-width:0; display:flex; align-items:center; gap:12rpx; margin:0; padding:18rpx; border:1px solid #aebdca; border-radius:21rpx; background:#d8e1ea; color:#263a4d; text-align:left; }.feature-links button>view { min-width:0; flex:1; display:flex; flex-direction:column; gap:3rpx; }.feature-links button text { font-size:23rpx; font-weight:800; }.feature-links button small { overflow:hidden; color:#64778a; font-size:18rpx; text-overflow:ellipsis; white-space:nowrap; }.feature-links button[disabled] { opacity:.5; }
.ams-unit { margin-top:18rpx; padding:18rpx; border:1px solid #aebdca; border-radius:20rpx; background:#d8e1ea; }.ams-unit-head { display:flex; justify-content:space-between; margin-bottom:14rpx; }.ams-unit-head text { font-size:23rpx; font-weight:750; }.ams-unit-head small { color:#607286; font-size:20rpx; }.tray-grid { display:grid; grid-template-columns:repeat(4,1fr); gap:9rpx; }.tray { min-width:0; padding:13rpx 5rpx; border:2px solid #fff; border-radius:16rpx; background:#f6f8fa; text-align:center; }.tray.active { border-color:#e7af28; background:#fff2cf; }.tray-color { width:30rpx; height:30rpx; margin:0 auto 7rpx; border:2rpx solid #18202a; border-radius:50%; }.tray text,.tray small { display:block; overflow:hidden; font-size:19rpx; text-overflow:ellipsis; white-space:nowrap; }.tray small { margin-top:2rpx; color:#748293; font-size:17rpx; }.external-tray { display:flex; align-items:center; gap:12rpx; margin-top:14rpx; padding:14rpx 18rpx; border:1px solid #aebdca; border-radius:18rpx; background:#d8e1ea; font-size:22rpx; }.external-tray .tray-color { margin:0; }
.active-material-pill{max-width:310rpx;overflow:hidden;padding:8rpx 13rpx!important;border:2rpx solid #ddb13c;border-radius:999rpx;background:#fff2cf;color:#725515!important;font-size:18rpx!important;font-weight:750!important;text-overflow:ellipsis;white-space:nowrap}.external-tray.active{border:3rpx solid #e7af28;background:#fff2cf}
.speed-grid { display:grid; grid-template-columns:repeat(4,1fr); gap:10rpx; margin-top:18rpx; }.speed-grid button,.axis-row button,.section-head>button { margin:0; border:1px solid #aebdca; border-radius:16rpx; background:#edf2f6; color:#2e4356; font-size:21rpx; }.speed-grid button { height:68rpx; padding:0; }.speed-grid button.active { border-color:#257da2; background:#dff3fa; color:#0c5e80; font-weight:750; }
.fan-grid{display:grid;grid-template-columns:1fr;gap:12rpx;margin-top:18rpx}.fan-card{padding:16rpx;border:1px solid #a9bdc9;border-radius:20rpx;background:#d8e1ea;box-shadow:inset 0 0 0 1rpx rgba(255,255,255,.55)}.fan-card.unknown{background:#eef3f7}.fan-card-head{display:flex;align-items:center;justify-content:space-between;gap:12rpx}.fan-card-head text{font-size:22rpx;font-weight:800;color:#22364a}.fan-card-head button{height:52rpx;min-width:96rpx;margin:0;padding:0 15rpx;border:1px solid #347f9d;border-radius:999rpx;background:#e4f5fb;color:#0d5e7d;font-size:20rpx;font-weight:800}.fan-card-head button[disabled]{border-color:#c6d0d8;background:#e4e9ee;color:#8d9aa6}.fan-actions{display:grid;grid-template-columns:repeat(3,1fr);gap:8rpx;margin-top:13rpx}.fan-actions button{height:58rpx;margin:0;padding:0;border:1px solid #9dafbc;border-radius:16rpx;background:#fff;color:#31485c;font-size:20rpx}.fan-actions button.active{border-color:#2585a8;background:#dff3fa;color:#0b607e;font-weight:800}.fan-actions button[disabled]{opacity:.5}.fan-sheet{width:100%;padding:14rpx 28rpx calc(34rpx + env(safe-area-inset-bottom));border:1px solid #a7b9c7;border-bottom:0;border-radius:32rpx 32rpx 0 0;background:#f5f8fa;box-shadow:0 -20rpx 60rpx rgba(5,16,26,.25)}.fan-sheet .section-head>button{width:60rpx;height:60rpx;display:grid;place-items:center;margin:0;padding:0;border-radius:50%;background:#e4eaf0}.fan-input-card{display:grid;grid-template-columns:auto 1fr auto;align-items:center;gap:12rpx;margin-top:22rpx;padding:18rpx;border:1px solid #b6c5d0;border-radius:21rpx;background:#fff}.fan-input-card text,.fan-input-card small{color:#53687b;font-size:21rpx;font-weight:750}.fan-input-card input{height:72rpx;min-width:0;padding:0 14rpx;border:1px solid #9fb6c6;border-radius:17rpx;background:#eef3f7;font-size:30rpx;font-weight:850;text-align:center}.fan-sheet-actions{display:grid;grid-template-columns:repeat(3,1fr);gap:10rpx;margin-top:14rpx}.fan-sheet-actions button{height:64rpx;margin:0;border:1px solid #9dafbc;border-radius:18rpx;background:#fff;color:#31485c;font-size:21rpx;font-weight:750}@media(min-width:760px){.fan-grid{grid-template-columns:repeat(3,minmax(0,1fr))}}
.axis-panel .section-head>button { padding:8rpx 18rpx; border-radius:999rpx; }.axis-row { display:grid; grid-template-columns:40rpx repeat(4,1fr); gap:9rpx; margin-top:14rpx; }.axis-row>text { align-self:center; font-weight:850; }.axis-row button { height:62rpx; padding:0; }.hms-panel { border-color:#e4b74c; background:#fff8e8; }.hms-row { display:flex; flex-direction:column; gap:5rpx; margin-top:14rpx; padding:14rpx; border-radius:15rpx; background:#fff; }.hms-row text { color:#a23d47; font-size:21rpx; font-weight:750; }.hms-row small { color:#58697b; font-size:20rpx; }
.modal-mask { position:fixed; z-index:100; inset:0; display:flex; align-items:flex-end; background:rgba(11,18,27,.52); }.temp-sheet { width:100%; padding:14rpx 28rpx calc(34rpx + env(safe-area-inset-bottom)); border-radius:32rpx 32rpx 0 0; background:#f6f8fa; }.sheet-handle { width:74rpx; height:8rpx; margin:0 auto 22rpx; border-radius:999rpx; background:#bdc8d2; }.temp-sheet .section-head>button { width:64rpx; height:64rpx; padding:0; }.temp-inputs { display:grid; grid-template-columns:1fr 1fr; gap:16rpx; margin-top:24rpx; }.temp-inputs label { padding:20rpx; border:1px solid #bdc9d5; border-radius:20rpx; background:#fff; }.temp-inputs label>text { display:block; color:#45596d; font-size:22rpx; }.temp-inputs input { height:78rpx; margin:12rpx 0 7rpx; padding:0 14rpx; border:1px solid #aac0ce; border-radius:15rpx; background:#eef3f7; font-size:31rpx; font-weight:800; text-align:center; }.temp-inputs small { display:block; color:#7b8998; font-size:18rpx; text-align:center; }.sheet-submit { width:100%; height:88rpx; margin-top:24rpx; border-radius:22rpx; background:#146c94; color:#fff; font-size:28rpx; font-weight:750; }
.video-mask{position:fixed;z-index:110;inset:0;display:flex;align-items:center;justify-content:center;padding:24rpx;background:rgba(7,13,20,.75)}.video-sheet{width:100%;max-width:1080rpx;overflow:hidden;border:1px solid #71889b;border-radius:28rpx;background:#111d29;box-shadow:0 24rpx 70rpx rgba(0,0,0,.38)}.video-head{min-height:92rpx;display:flex;align-items:center;gap:15rpx;padding:12rpx 18rpx;background:#d8e1ea}.video-head>view:first-child{min-width:0;flex:1;display:flex;flex-direction:column;gap:3rpx}.video-head>view:first-child>text:first-child{overflow:hidden;font-size:25rpx;font-weight:850;text-overflow:ellipsis;white-space:nowrap}.video-head>view:first-child>text:last-child{color:#617487;font-size:18rpx}.interpolation-switch{display:flex;align-items:center;gap:7rpx;color:#42586b;font-size:19rpx}.video-head>button{width:58rpx;height:58rpx;display:grid;place-items:center;margin:0;padding:0;border-radius:17rpx;background:#eef3f7}.video-stage{height:min(62vh,720rpx);background:#07111b}@media(max-width:420px){.video-mask{padding:12rpx}.video-stage{height:52vh}.video-head{padding:10rpx 12rpx}.interpolation-switch>text{display:none}}
.color-code{max-width:100%;height:34rpx;display:block;overflow:hidden;margin:7rpx auto 0;padding:0 8rpx;border:1px solid #7fa9bd;border-radius:999rpx;background:#e4f2f8;color:#225f78;font-size:13rpx;font-weight:400;line-height:32rpx;text-overflow:ellipsis;white-space:nowrap}.color-code.mapped{background:#f8fafc;font-weight:400}.external-tray .color-code{margin:0 0 0 auto;flex:0 1 auto}.color-sheet{width:100%;padding:27rpx 25rpx calc(31rpx + env(safe-area-inset-bottom));border-radius:31rpx 31rpx 0 0;background:#f5f8fa}.color-sheet .section-head>button{width:60rpx;height:60rpx;display:grid;place-items:center;margin:0;padding:0;border-radius:50%;background:#e4eaf0}.mapping-card{display:grid;grid-template-columns:150rpx auto 1fr;align-items:center;gap:13rpx;margin-top:20rpx;padding:20rpx;border:1px solid #b8c6d1;border-radius:21rpx;background:#fff}.mapping-source{display:flex;align-items:center;flex-direction:column;gap:7rpx}.mapping-source small,.mapping-card label small{color:#6c7d8d;font-size:17rpx}.mapping-source i{width:48rpx;height:48rpx;border:2rpx solid #111820;border-radius:50%}.mapping-source text{font-size:18rpx}.mapping-card label{min-width:0}.mapping-card input{box-sizing:border-box;width:100%;height:68rpx;margin-top:8rpx;padding:0 13rpx;border:1px solid #aebdca;border-radius:16rpx;background:#eef3f7;font-size:21rpx}.mapping-save{width:100%;height:80rpx;margin-top:18rpx;border-radius:20rpx;background:#146c94;color:#fff;font-size:24rpx;font-weight:800}
.hms-row-head{display:flex;align-items:center;justify-content:space-between;gap:10rpx}.hms-row-head button{height:48rpx;margin:0;padding:0 12rpx;border:1px solid #d6ad43;border-radius:999rpx;background:#fff2cf;color:#805b16;font-size:18rpx;font-weight:750}.hms-maintained{padding:5rpx 9rpx;border-radius:999rpx;background:#dff5ed;color:#12634f!important;font-size:16rpx!important}.hms-row small{line-height:1.4}.hms-sheet{width:100%;padding:27rpx 25rpx calc(31rpx + env(safe-area-inset-bottom));border-radius:31rpx 31rpx 0 0;background:#f5f8fa}.hms-sheet label{display:block;margin-top:15rpx}.hms-sheet label>text{display:block;margin:0 0 7rpx 4rpx;color:#52697a;font-size:19rpx;font-weight:750}.hms-sheet input,.hms-sheet textarea{box-sizing:border-box;width:100%;padding:0 14rpx;border:1px solid #aebdca;border-radius:16rpx;background:#fff;font-size:22rpx}.hms-sheet input{height:70rpx}.hms-sheet textarea{height:120rpx;padding-top:12rpx}
</style>

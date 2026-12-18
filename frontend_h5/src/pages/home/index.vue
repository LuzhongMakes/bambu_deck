<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import { onHide, onLoad, onPullDownRefresh, onShow } from "@dcloudio/uni-app";
import AppHeader from "../../components/AppHeader.vue";
import AppTabBar from "../../components/AppTabBar.vue";
import PrinterCard from "../../components/PrinterCard.vue";
import MaskedSerial from "../../components/MaskedSerial.vue";
import { useAuthStore } from "../../stores/auth";
import { useDashboardStore } from "../../stores/dashboard";
import { showError } from "../../services/http";
import { resolveApiUrl } from "../../platform/runtime";
import { aiApi, dashboardApi } from "../../services/farm";
import type { AIDetectionLog, AIDetectionState } from "../../types";

const auth = useAuthStore();
const dashboard = useDashboardStore();
const filter = ref<"all" | "online" | "printing" | "error">("all");
const eventsOpen = ref(false);
const orderVisible = ref(false);
const orderSaving = ref(false);
const orderSerials = ref<string[]>([]);
const viewMode = ref<"info" | "camera">(String(uni.getStorageSync("bambuDeck.mobile.homeView.v1") || "info") === "camera" ? "camera" : "info");
const cameraOverrides = ref<Record<string, boolean>>({});
const aiStates = ref<Record<string, AIDetectionState>>({});
const aiLogs = ref<AIDetectionLog[]>([]);
const aiLogSerial = ref("");
const aiLogsVisible = ref(false);
const aiLogsLoading = ref(false);
let timer: ReturnType<typeof setInterval> | null = null;
let showRefreshTimer: ReturnType<typeof setTimeout> | null = null;

const printers = computed(() => dashboard.printers.filter((printer) => {
  if (filter.value === "online") return printer.online;
  if (filter.value === "printing") return printer.online && printer.job?.active;
  if (filter.value === "error") return printer.hms?.active || printer.job?.status?.state === "error";
  return true;
}));

async function ensureReady() {
  try {
    if (!(await auth.check())) {
      uni.reLaunch({ url: "/pages/login/index" });
      return false;
    }
    await dashboard.load();
    await loadAiStatus();
    return true;
  } catch (error) {
    showError(error, "读取打印机失败");
    return false;
  }
}
async function loadAiStatus() {
  try {
    const data = await aiApi.status();
    aiStates.value = Object.fromEntries((data.printers || []).map((item) => [String(item.serial || "").toUpperCase(), item]).filter(([key]) => key));
  } catch { /* AI 检测未配置时不影响群控首页 */ }
}

function startPolling() {
  stopPolling();
  if (dashboard.initialized) {
    dashboard.load(true).catch(() => undefined);
    loadAiStatus().catch(() => undefined);
    scheduleDeviceRefresh();
  }
  timer = setInterval(() => { dashboard.load(true).catch(() => undefined); loadAiStatus().catch(() => undefined); }, 5000);
}
function scheduleDeviceRefresh() {
  if (showRefreshTimer) clearTimeout(showRefreshTimer);
  showRefreshTimer = setTimeout(() => dashboard.requestRefresh().catch(() => undefined), 900);
}
function stopPolling() {
  if (timer) clearInterval(timer);
  if (showRefreshTimer) clearTimeout(showRefreshTimer);
  timer = null;
  showRefreshTimer = null;
}

onLoad(async () => {
  if (await ensureReady()) scheduleDeviceRefresh();
});
onShow(startPolling);
onHide(stopPolling);
onBeforeUnmount(stopPolling);
onPullDownRefresh(async () => {
  try { await dashboard.requestRefresh(); await dashboard.load(true); }
  catch (error) { showError(error, "刷新失败"); }
  finally { uni.stopPullDownRefresh(); }
});

async function selectGroup(group: string) {
  dashboard.setGroup(group);
  try { await dashboard.load(); await dashboard.requestRefresh(); }
  catch (error) { showError(error, "切换分组失败"); }
}

function openPrinter(serial: string) {
  uni.navigateTo({ url: `/pages/printer/index?serial=${encodeURIComponent(serial)}` });
}
function setViewMode(mode: "info" | "camera") {
  viewMode.value = mode;
  uni.setStorageSync("bambuDeck.mobile.homeView.v1", mode);
}
const cameraCount = computed(() => printers.value.filter((printer) => cameraOverrides.value[printer.serial] ?? viewMode.value === "camera").length);
function cardViewMode(serial: string) { return (cameraOverrides.value[serial] ?? viewMode.value === "camera") ? "camera" : "info"; }
function cameraIsActive(serial: string) {
  const cameraSerials = printers.value.filter((printer) => cardViewMode(printer.serial) === "camera").map((printer) => printer.serial);
  return cameraSerials.slice(0, 5).includes(serial);
}
function toggleCardCamera(serial: string) {
  const next = !(cameraOverrides.value[serial] ?? viewMode.value === "camera");
  if (next && cameraCount.value >= 5) return uni.showToast({ title:"最多同时打开 5 路摄像头", icon:"none" });
  cameraOverrides.value = { ...cameraOverrides.value, [serial]: next };
}
function openHistory(serial: string) {
  uni.navigateTo({ url: `/pages/cloud-history/index?serial=${encodeURIComponent(serial)}` });
}
async function openAiLogs(serial: string) {
  aiLogSerial.value = serial;
  aiLogsVisible.value = true;
  aiLogsLoading.value = true;
  try { const data = await aiApi.logs(serial, 50); aiLogs.value = data.logs || []; }
  catch (error) { showError(error, "读取 AI 检测日志失败"); }
  finally { aiLogsLoading.value = false; }
}
function aiStatusLabel(value?: string) { return ({ normal: "正常", spaghetti: "炒面", suspect_spaghetti: "疑似", unknown: "待检测" } as Record<string, string>)[String(value || "unknown")] || "待检测"; }
function aiLogTime(value?: string) { if (!value) return "时间未记录"; const date = new Date(value); return Number.isNaN(date.getTime()) ? value : date.toLocaleString("zh-CN", { hour12: false }); }
function aiLogPrinterName() { return dashboard.printers.find((item) => item.serial === aiLogSerial.value)?.name || aiLogSerial.value; }
function aiImageUrl(path?: string) { return path ? resolveApiUrl(path) : ""; }
async function openOrder() {
  try {
    if (dashboard.selectedGroup !== "__all__") {
      dashboard.setGroup("__all__");
      await dashboard.load();
    }
    orderSerials.value = dashboard.printers.map((item) => item.serial);
    orderVisible.value = true;
  } catch (error) { showError(error, "读取打印机顺序失败"); }
}
function moveOrder(index:number, direction:-1 | 1) {
  const target = index + direction;
  if (target < 0 || target >= orderSerials.value.length) return;
  const next = [...orderSerials.value];
  [next[index], next[target]] = [next[target], next[index]];
  orderSerials.value = next;
}
async function saveOrder() {
  if (!orderSerials.value.length || orderSaving.value) return;
  orderSaving.value = true;
  try { await dashboardApi.order(orderSerials.value); orderVisible.value = false; await dashboard.load(true); uni.showToast({ title:"打印机顺序已保存", icon:"success" }); }
  catch (error) { showError(error, "保存顺序失败"); }
  finally { orderSaving.value = false; }
}
</script>

<template>
  <view class="page-shell">
    <AppHeader title="打印机群控" :subtitle="dashboard.cloudUsername || '中国区拓竹云'" :busy="dashboard.refreshing" @refresh="dashboard.requestRefresh"><template #action><view class="header-actions"><button :class="{ active:viewMode === 'camera' }" aria-label="切换信息和视频" @tap="setViewMode(viewMode === 'info' ? 'camera' : 'info')"><wd-icon :name="viewMode === 'camera' ? 'apps' : 'camera'" size="34rpx" /></button><button aria-label="打印机排序" @tap="openOrder"><wd-icon name="sort" size="34rpx" /></button><button :class="{ spinning:dashboard.refreshing }" aria-label="刷新" @tap="dashboard.requestRefresh"><wd-icon name="refresh" size="36rpx" /></button></view></template></AppHeader>

    <main class="page-content">
      <scroll-view class="group-strip" scroll-x :show-scrollbar="false">
        <view class="group-row">
          <button :class="{ active: dashboard.selectedGroup === '__all__' }" @tap="selectGroup('__all__')">全部</button>
          <button v-for="group in dashboard.groups" :key="group.name" :class="{ active: dashboard.selectedGroup === group.name }" @tap="selectGroup(group.name)">
            {{ group.name }} <small>{{ group.count }}</small>
          </button>
        </view>
      </scroll-view>

      <view class="view-mode-bar"><view><text>{{ viewMode === 'camera' ? '摄像头概览' : '信息概览' }}</text><small>{{ viewMode === 'camera' ? '本地 MQTT 与拓竹云摄像头均可展示，资源不可用时保留快照' : '查看模型、进度、温度和设备状态' }}</small></view><view class="mode-switch"><button :class="{ active:viewMode === 'info' }" @tap="setViewMode('info')">信息</button><button :class="{ active:viewMode === 'camera' }" @tap="setViewMode('camera')">视频</button></view></view>

      <view class="fleet-summary">
        <button :class="{ active: filter === 'online' }" @tap="filter = filter === 'online' ? 'all' : 'online'"><small>在线</small><strong>{{ dashboard.onlineCount }}</strong></button>
        <button :class="{ active: filter === 'printing' }" @tap="filter = filter === 'printing' ? 'all' : 'printing'"><small>打印中</small><strong>{{ dashboard.printingCount }}</strong></button>
        <button :class="{ active: filter === 'error' }" @tap="filter = filter === 'error' ? 'all' : 'error'"><small>需关注</small><strong>{{ dashboard.errorCount }}</strong></button>
      </view>

      <view v-if="dashboard.loading && !dashboard.initialized" class="loading-state"><wd-loading color="#146c94" /><text>正在读取打印机</text></view>
      <view v-else-if="printers.length" class="printer-list">
        <PrinterCard v-for="printer in printers" :key="printer.serial" :printer="printer" :snapshot-revision="dashboard.snapshotRevision[printer.serial]" :view-mode="cardViewMode(printer.serial)" :camera-active="cameraIsActive(printer.serial)" :ai-state="aiStates[printer.serial.toUpperCase()]" @open="openPrinter" @history="openHistory" @ai-log="openAiLogs" @toggle-camera="toggleCardCamera" />
      </view>
      <view v-else class="empty-state"><wd-icon name="inbox" size="72rpx" /><strong>当前筛选下没有打印机</strong><button @tap="filter = 'all'">查看全部</button></view>
      <view class="events-panel">
        <view class="events-head" @tap="eventsOpen = !eventsOpen"><view><text>最近事件</text><small>{{ dashboard.events.length ? `${dashboard.events.length} 条 · ${dashboard.events[0]?.created_at || '时间待同步'}` : '暂无事件' }}</small></view><wd-icon :name="eventsOpen ? 'arrow-up' : 'arrow-down'" size="28rpx" /></view>
        <view v-if="eventsOpen" class="events-list"><view v-for="event in dashboard.events.slice(0,10)" :key="event.id || `${event.serial}-${event.created_at}`"><view><text>{{ event.kind || 'event' }}</text><small v-if="!event.serial || event.serial === 'system'">系统</small><MaskedSerial v-else :value="event.serial" compact /></view><text>{{ event.message || '-' }}</text><small>{{ event.created_at || '' }}</small></view><view v-if="!dashboard.events.length" class="events-empty">暂无可展示事件</view></view>
      </view>
    </main>
    <view v-if="aiLogsVisible" class="modal-mask" @tap="aiLogsVisible=false"><view class="ai-log-sheet" @tap.stop><view class="order-head"><view><text>AI 检测日志</text><small>{{ aiLogPrinterName() }}</small></view><button @tap="aiLogsVisible=false"><wd-icon name="close" size="31rpx" /></button></view><scroll-view scroll-y class="ai-log-list"><view v-if="aiLogsLoading" class="ai-loading"><wd-loading color="#146c94" /><text>正在读取日志</text></view><view v-else-if="!aiLogs.length" class="ai-empty"><wd-icon name="file-less" size="58rpx" /><text>暂无 AI 检测记录</text></view><view v-for="log in aiLogs" v-else :key="log.id || `${log.checked_at}-${log.status}`" class="ai-log-card" :class="`status-${log.status || 'unknown'}`"><view class="ai-log-head"><text>{{ aiStatusLabel(log.status) }}</text><small>{{ aiLogTime(log.checked_at || log.created_at) }}</small></view><view class="ai-log-images"><view class="ai-log-image"><text>本次请求现场帧</text><image v-if="log.frame_image_url" :src="aiImageUrl(log.frame_image_url)" mode="aspectFit" /><small v-else>现场帧未保存</small></view><view v-if="log.reference_image_url || log.reference_image_skipped_reason" class="ai-log-image"><text>任务模型参考图</text><image v-if="log.reference_image_url" :src="aiImageUrl(log.reference_image_url)" mode="aspectFit" /><small v-else>{{ log.reference_image_skipped_reason || "没有可靠匹配的任务缩略图" }}</small></view></view><text v-if="log.description">{{ log.description }}</text><text v-if="log.reason" class="ai-reason">判定：{{ log.reason }}</text><text v-if="log.confidence != null" class="ai-confidence">置信度 {{ Math.round(Number(log.confidence) * 100) }}%</text><text v-if="log.error" class="ai-error">错误：{{ log.error }}</text></view></scroll-view></view></view>
    <view v-if="orderVisible" class="modal-mask" @tap="orderVisible=false"><view class="order-sheet" @tap.stop><view class="order-head"><view><text>打印机排序</text><small>调整当前云账号下的全局顺序</small></view><button @tap="orderVisible=false"><wd-icon name="close" size="31rpx" /></button></view><scroll-view scroll-y class="order-list"><view v-for="(serial,index) in orderSerials" :key="serial"><text class="order-index">{{ index + 1 }}</text><view><text>{{ dashboard.printers.find(item=>item.serial===serial)?.name || '未命名打印机' }}</text><MaskedSerial :value="serial" compact /></view><button :disabled="index===0" @tap="moveOrder(index,-1)"><wd-icon name="arrow-up" size="28rpx" /></button><button :disabled="index===orderSerials.length-1" @tap="moveOrder(index,1)"><wd-icon name="arrow-down" size="28rpx" /></button></view></scroll-view><button class="order-save" :loading="orderSaving" @tap="saveOrder">保存打印机顺序</button></view></view>
    <AppTabBar active="home" />
  </view>
</template>

<style lang="scss" scoped>
.page-shell { min-height: 100vh; }.page-content { padding: 18rpx 24rpx 170rpx; }
.header-actions{display:flex;align-items:center;gap:8rpx}.header-actions button{width:66rpx;height:66rpx;display:grid;place-items:center;margin:0;padding:0;border:1px solid #c7d2de;border-radius:20rpx;background:#fff;color:#203044}.header-actions button.spinning{animation:spin .8s linear infinite}@keyframes spin{to{transform:rotate(360deg)}}.header-actions button.active{border-color:#6faec5;background:#dff3fa;color:#0b5e80}
.group-strip { width: 100%; }.group-row { display: flex; gap: 12rpx; padding: 4rpx 0 12rpx; white-space: nowrap; }.group-row button { height: 68rpx; flex: 0 0 auto; margin: 0; padding: 0 24rpx; border: 1px solid #c1cdd8; border-radius: 999rpx; background: #fff; color: #4c5f73; font-size: 23rpx; }.group-row button.active { border-color: #78b8d4; background: #dff3fa; color: #0c5e80; font-weight: 750; }.group-row small { margin-left: 7rpx; opacity: .72; }
.fleet-summary { display: grid; grid-template-columns: repeat(3,1fr); gap: 12rpx; margin: 12rpx 0 22rpx; }.fleet-summary button { min-height: 104rpx; display: flex; align-items: center; justify-content: space-between; margin: 0; padding: 18rpx 22rpx; border: 1px solid #bdc9d5; border-radius: 22rpx; background: #fff; color: #314457; box-shadow: 0 8rpx 20rpx rgba(27,50,72,.07); }.fleet-summary button.active { border-color: #2b85a9; background: #dff3fa; }.fleet-summary small { font-size: 21rpx; }.fleet-summary strong { font-size: 35rpx; }
.view-mode-bar{display:flex;align-items:center;justify-content:space-between;gap:16rpx;margin-top:15rpx;padding:16rpx 18rpx;border:1px solid #a9c1ce;border-radius:21rpx;background:#e7f3f7}.view-mode-bar>view:first-child{min-width:0;display:flex;flex-direction:column;gap:4rpx}.view-mode-bar text{font-size:23rpx;font-weight:800;color:#164f68}.view-mode-bar small{overflow:hidden;color:#60788a;font-size:17rpx;text-overflow:ellipsis;white-space:nowrap}.mode-switch{display:flex;flex:0 0 auto;gap:5rpx;padding:5rpx;border-radius:15rpx;background:#cbdde5}.mode-switch button{height:48rpx;margin:0;padding:0 15rpx;border-radius:12rpx;background:transparent;color:#4f6878;font-size:18rpx}.mode-switch button.active{background:#fff;color:#0c5e80;font-weight:800;box-shadow:0 3rpx 9rpx rgba(27,50,72,.1)}
.printer-list { display: grid; grid-template-columns: 1fr; gap: 22rpx; }
.loading-state,.empty-state { min-height: 420rpx; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 18rpx; color: #708093; }.empty-state strong { color: #33465a; font-size: 27rpx; }.empty-state button { padding: 12rpx 24rpx; border-radius: 999rpx; background: #dff3fa; color: #0c5e80; font-size: 22rpx; }
.events-panel{margin-top:22rpx;overflow:hidden;border:1px solid #ddb84f;border-radius:23rpx;background:#fff9e9;box-shadow:0 8rpx 20rpx rgba(105,78,15,.08)}.events-head{display:flex;align-items:center;justify-content:space-between;padding:20rpx 22rpx}.events-head>view{min-width:0;display:flex;flex-direction:column;gap:4rpx}.events-head text{font-size:24rpx;font-weight:800}.events-head small{overflow:hidden;color:#81651d;font-size:18rpx;text-overflow:ellipsis;white-space:nowrap}.events-list{padding:0 16rpx 16rpx}.events-list>view{display:grid;grid-template-columns:135rpx 1fr;gap:6rpx 12rpx;margin-top:9rpx;padding:13rpx;border:1px solid #ead89e;border-radius:16rpx;background:#fff}.events-list>view>view{display:flex;flex-direction:column}.events-list>view>view text{font-size:18rpx;font-weight:800}.events-list>view>view small,.events-list>view>small{color:#7a8793;font-size:15rpx}.events-list>view>text{min-width:0;overflow:hidden;font-size:18rpx;text-overflow:ellipsis;white-space:nowrap}.events-list>view>small{grid-column:2}.events-list .events-empty{display:block;padding:25rpx;color:#8b7a49;text-align:center}
.modal-mask{position:fixed;z-index:100;inset:0;display:flex;align-items:flex-end;background:rgba(10,18,27,.56)}.order-sheet{width:100%;max-height:84vh;display:flex;flex-direction:column;padding:25rpx 24rpx calc(30rpx + env(safe-area-inset-bottom));border-radius:32rpx 32rpx 0 0;background:#f5f8fa}.order-head{display:flex;align-items:center;justify-content:space-between}.order-head>view{display:flex;flex-direction:column;gap:4rpx}.order-head text{font-size:30rpx;font-weight:850}.order-head small{color:#697b8d;font-size:19rpx}.order-head>button{width:60rpx;height:60rpx;display:grid;place-items:center;margin:0;padding:0;border-radius:17rpx;background:#e3e9ee}.order-list{min-height:0;flex:1;margin-top:17rpx}.order-list>view{display:grid;grid-template-columns:45rpx 1fr 58rpx 58rpx;align-items:center;gap:8rpx;margin-bottom:10rpx;padding:12rpx;border:1px solid #bdc9d4;border-radius:18rpx;background:#fff}.order-index{display:grid;place-items:center;width:39rpx;height:39rpx;border-radius:50%;background:#d8e1ea;color:#3d5366;font-size:18rpx;font-weight:800}.order-list>view>view{min-width:0;display:flex;flex-direction:column;gap:4rpx}.order-list>view>view>text{overflow:hidden;font-size:21rpx;font-weight:800;text-overflow:ellipsis;white-space:nowrap}.order-list button{width:56rpx;height:56rpx;display:grid;place-items:center;margin:0;padding:0;border:1px solid #b7c5d0;border-radius:16rpx;background:#eef3f7;color:#315166}.order-list button[disabled]{opacity:.3}.order-save{width:100%;height:80rpx;margin-top:12rpx;border-radius:21rpx;background:#146c94;color:#fff;font-size:24rpx;font-weight:800}
.ai-log-sheet{width:100%;max-height:82vh;display:flex;flex-direction:column;padding:25rpx 24rpx calc(30rpx + env(safe-area-inset-bottom));border-radius:32rpx 32rpx 0 0;background:#f5f8fa}.ai-log-list{min-height:260rpx;margin-top:16rpx}.ai-loading,.ai-empty{min-height:300rpx;display:flex;align-items:center;justify-content:center;flex-direction:column;gap:14rpx;color:#718194}.ai-log-card{margin-bottom:10rpx;padding:15rpx;border:1px solid #c2ced8;border-left:6rpx solid #8ba0b0;border-radius:17rpx;background:#fff}.ai-log-card.status-normal{border-left-color:#26a47e}.ai-log-card.status-spaghetti{border-left-color:#c43d4b;background:#fff4f5}.ai-log-card.status-suspect_spaghetti{border-left-color:#b7791f;background:#fff8e8}.ai-log-head{display:flex;align-items:center;justify-content:space-between;gap:10rpx}.ai-log-head text{font-size:21rpx;font-weight:850}.ai-log-head small,.ai-log-card>text{color:#5e7081;font-size:18rpx}.ai-log-card>text{display:block;margin-top:8rpx;line-height:1.45}.ai-log-card .ai-reason{color:#3e5569}.ai-log-card .ai-confidence{color:#12634f}.ai-log-card .ai-error{color:#a62d3b}.ai-log-images{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10rpx;margin-top:10rpx}.ai-log-image{overflow:hidden;border:1px solid #d5e0e8;border-radius:12rpx;background:#f7fafc}.ai-log-image>text{display:block;padding:8rpx 10rpx;color:#334b5d;font-size:17rpx;font-weight:800}.ai-log-image image{display:block;width:100%;height:180rpx;background:#10202d}.ai-log-image small{display:block;min-height:120rpx;padding:20rpx 10rpx;color:#8393a0;font-size:16rpx;text-align:center}
@media (min-width: 760px) { .printer-list { grid-template-columns: repeat(2,minmax(0,1fr)); }.page-content { max-width: 1180px; margin: 0 auto; } }
</style>

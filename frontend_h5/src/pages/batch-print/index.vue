<script setup lang="ts">
import { schedule } from "../../../../frontend/src/dispatchQueue";
import { interruptDispatch, newDispatch, paceChoices, updateDispatch, type DispatchTarget } from "../../../../frontend/src/batchDispatch";
import { computed, onBeforeUnmount, ref } from "vue";
import { onLoad, onUnload } from "@dcloudio/uni-app";
import AppHeader from "../../components/AppHeader.vue";
import StableImage from "../../components/StableImage.vue";
import { dashboardApi, modelApi, printerSnapshot } from "../../services/farm";
import { showError } from "../../services/http";
import type { AmsOption, BatchPrintOptions, BatchPrintPrepare, BatchPrinterItem } from "../../types";

const OPTIONS_KEY = "bambuDeck.mobile.batchPrintOptions.v1";
const plateNumber=ref(0);
const versionId = ref(0);
const data = ref<BatchPrintPrepare | null>(null);
const loading = ref(false);
const submitting = ref(false);
const group = ref("");
const status = ref<"all" | "eligible" | "ineligible">("all");
const query = ref("");
const selected = ref<Record<string, boolean>>({});
const mappings = ref<Record<string, string[]>>({});
const pending = ref<Record<string, boolean>>({});
const progressVisible = ref(false);
const submittedPrinters = ref<DispatchTarget[]>([]);
const run = ref(newDispatch());
const review = computed(() => !submitting.value && !run.value.finished);
const paced = ref(true);
const seconds = ref("60");
const grouped = ref(false);
const background = ref(false);
const enqueueing = ref(false);
const plan = computed(() => schedule(submittedPrinters.value, paced.value, seconds.value, data.value?.max_start_interval_seconds, grouped.value, background.value));
const displaySteps = computed(() => review.value ? newDispatch(plan.value.ordered).steps : run.value.steps);
const options = ref<BatchPrintOptions>(readOptions());
let refreshTimer: ReturnType<typeof setTimeout> | null = null;

const requirements = computed(() => data.value?.printers?.[0]?.requirements);
const groups = computed(() => Array.from(new Set((data.value?.printers || []).map((item) => item.printer?.machine_group || "未分组"))).sort((a, b) => a.localeCompare(b, "zh-CN")));
const visiblePrinters = computed(() => (data.value?.printers || []).filter((item) => {
  const search = [item.printer?.name, item.printer?.serial, item.printer?.machine_group, item.printer?.model, item.reasons?.join(" ")].filter(Boolean).join(" ").toLowerCase();
  const groupOk = !group.value || (item.printer?.machine_group || "未分组") === group.value;
  const eligible = selectable(item);
  const statusOk = status.value === "all" || (status.value === "eligible" ? eligible : !eligible);
  return groupOk && statusOk && (!query.value.trim() || search.includes(query.value.trim().toLowerCase()));
}).sort((a, b) => Number(selectable(b)) - Number(selectable(a)) || String(a.printer?.name || "").localeCompare(String(b.printer?.name || ""), "zh-CN")));
const selectedCount = computed(() => (data.value?.printers || []).filter((item) => selected.value[keyOf(item)] && selectable(item)).length);
const allVisibleSelected = computed(() => visiblePrinters.value.some(selectable) && visiblePrinters.value.filter(selectable).every((item) => selected.value[keyOf(item)]));
const advancedDisabled = computed(() => (data.value?.printers || []).some((item) => selected.value[keyOf(item)] && /P1S/i.test(String(item.printer?.model || ""))));

onLoad(async (pageQuery) => {
  plateNumber.value=Number(pageQuery?.plate||0);
  versionId.value = Number(pageQuery?.version || 0);
  if (!versionId.value) return goBack();
  await load(true);
});
onUnload(cancelRefresh);
onBeforeUnmount(cancelRefresh);

function readOptions(): BatchPrintOptions {
  const defaults = { bed_leveling: false, flow_cali: false, vibration_cali: false, timelapse: false };
  try { return { ...defaults, ...(uni.getStorageSync(OPTIONS_KEY) || {}) }; }
  catch { return defaults; }
}
function saveOptions() {
  if (advancedDisabled.value) { options.value.flow_cali = false; options.value.vibration_cali = false; }
  uni.setStorageSync(OPTIONS_KEY, { ...options.value });
}
function goBack() { if (!submitting.value) uni.navigateBack(); }
function keyOf(item: BatchPrinterItem) { return String(item.printer?.serial || ""); }
function statusText(item: BatchPrinterItem) {
  const text = [item.printer?.print_status, item.job_status?.state, item.job_status?.label].filter(Boolean).join(" ").toLowerCase();
  if (pending.value[keyOf(item)]) return "已下发，待刷新";
  if (!item.printer?.online) return "离线";
  if (/pause|暂停/.test(text)) return "暂停中";
  if (/print|run|打印中/.test(text)) return "打印中";
  return item.eligible ? "可打印" : "不可打印";
}
function selectable(item: BatchPrinterItem) { return Boolean(item.eligible) && !["离线", "暂停中", "打印中", "已下发，待刷新"].includes(statusText(item)); }
function optionValue(option?: AmsOption) { return option?.raw_id === undefined ? "" : String(option.raw_id); }
function filamentCount(item: BatchPrinterItem) { return item.requirements?.filaments?.length || 0; }
function completeMapping(item: BatchPrinterItem) {
  const current = mappings.value[keyOf(item)] || [];
  const fallback = optionValue(item.ams_options?.[0]);
  return Array.from({ length: filamentCount(item) }, (_, index) => current[index] || fallback);
}
function pickerLabels(item: BatchPrinterItem) { return (item.ams_options || []).map((option) => [option.label || option.raw_id, option.type, option.name].filter(Boolean).join(" · ")); }
function pickerIndex(item: BatchPrinterItem, index: number) {
  const value = completeMapping(item)[index];
  return Math.max(0, (item.ams_options || []).findIndex((option) => optionValue(option) === value));
}
function setMapping(item: BatchPrinterItem, index: number, event: Event) {
  const option = (item.ams_options || [])[Number((event as CustomEvent<{ value: string | number }>).detail?.value)];
  const next = completeMapping(item);
  next[index] = optionValue(option);
  mappings.value = { ...mappings.value, [keyOf(item)]: next };
}
function toggle(item: BatchPrinterItem) {
  const serial = keyOf(item);
  if (!serial || !selectable(item)) return;
  if (!selected.value[serial]) mappings.value = { ...mappings.value, [serial]: completeMapping(item) };
  selected.value = { ...selected.value, [serial]: !selected.value[serial] };
  saveOptions();
}
function toggleVisible() {
  const target = !allVisibleSelected.value;
  const next = { ...selected.value };
  const nextMappings = { ...mappings.value };
  visiblePrinters.value.forEach((item) => {
    if (!selectable(item)) return;
    next[keyOf(item)] = target;
    if (target) nextMappings[keyOf(item)] = completeMapping(item);
  });
  selected.value = next;
  mappings.value = nextMappings;
  saveOptions();
}
function updateOption(name: keyof BatchPrintOptions, event: Event) {
  options.value[name] = Boolean((event as CustomEvent<{ value: boolean }>).detail?.value);
  saveOptions();
}
function color(value?: string) {
  const hex = String(value || "").replace("#", "").slice(0, 6);
  return /^[0-9a-f]{6}$/i.test(hex) ? `#${hex}` : "#fff";
}
function snapshot(item: BatchPrinterItem) {
  const printer = item.printer;
  return printer && item.snapshot_enabled ? printerSnapshot({ ...printer, snapshot_enabled: true }, 0) : "";
}
function bedLabel(value?: string) { return ({ supertack_plate: "冷打板", textured_plate: "纹理 PEI 板", cool_plate: "低温打印板", hot_plate: "高温打印板" } as Record<string, string>)[String(value)] || value || "打印板未知"; }

async function load(reset = false, serials?: string[]) {
  if (loading.value) return;
  loading.value = true;
  try {
    const next = await modelApi.preparePrint(versionId.value, serials, plateNumber.value||undefined);
    if (serials && data.value) {
      const updates = new Map((next.printers || []).map((item) => [keyOf(item), item]));
      data.value = { ...data.value, printers: (data.value.printers || []).map((item) => updates.get(keyOf(item)) || item) };
    } else data.value = next;
    if (reset) { selected.value = {}; mappings.value = {}; pending.value = {}; }
  } catch (error) { showError(error, "准备打印失败"); }
  finally { loading.value = false; }
}
async function refresh() { await load(false); uni.showToast({ title: "打印机信息已刷新", icon: "success" }); }
function collectPayload() {
  const values: DispatchTarget[] = [];
  for (const item of data.value?.printers || []) {
    const serial = keyOf(item);
    if (!selected.value[serial]) continue;
    if (!selectable(item)) { uni.showToast({ title: `${item.printer?.name || serial} 当前不可打印`, icon: "none" }); return []; }
    const mapping = completeMapping(item);
    if (mapping.some((value) => !value)) { uni.showToast({ title: `请完整选择 ${item.printer?.name || serial} 的耗材通道`, icon: "none" }); return []; }
    values.push({ serial, machine_group: item.printer?.machine_group, printer_name: item.printer?.name, ams_mapping: mapping });
  }
  return values;
}
function submit() {
  if (loading.value || progressVisible.value) return;
  const printers = collectPayload();
  if (!printers.length) return;
  submittedPrinters.value = printers;
  run.value = newDispatch(printers);
  grouped.value = false;
  background.value = !!data.value?.background_dispatch;
  paced.value = true;
  seconds.value = "60";
  progressVisible.value = true;
}
function setMode(key: "grouped" | "background", event: Event) {
  const on = Boolean((event as CustomEvent<{ value: boolean }>).detail.value);
  if (key === "grouped") grouped.value = on;
  else background.value = on;
}
function setPacing(event: Event) {
  grouped.value = false;
  paced.value = Boolean((event as CustomEvent<{ value: boolean }>).detail.value);
}
async function startDispatch() {
  if (!review.value || plan.value.error || !submittedPrinters.value.length) return;
  if (enqueueing.value) return;
  if (background.value) {
    enqueueing.value = true;
    try {
      const queued = await modelApi.enqueueBatch(versionId.value, submittedPrinters.value, options.value,
        plan.value.seconds, plan.value.grouped, plateNumber.value || undefined);
      progressVisible.value = false;
      selected.value = {};
      uni.redirectTo({ url: `/pages/dispatch-queue/index?id=${queued.id}` });
    } catch (error) {
      uni.showModal({ title: "请先核对下发队列", content: (error instanceof Error ? error.message : "未收到提交回执") + "。请勿重复提交。", showCancel: false });
    } finally { enqueueing.value = false; }
    return;
  }
  run.value = newDispatch(plan.value.ordered);
  submitting.value = true;
  try {
    await modelApi.batchPrint(versionId.value, submittedPrinters.value, options.value, plan.value.seconds, plan.value.grouped, event => {
      updateDispatch(run.value, event);
      if (event.event === "printer_done" && event.result.ok) {
        pending.value[event.result.serial] = true;
        selected.value[event.result.serial] = false;
      }
    }, plateNumber.value || undefined);
  } catch (error) { interruptDispatch(run.value, error); }
  finally { submitting.value = false; }
}
async function stopPending() {
  const current = run.value;
  if (!current.jobId || current.finished || current.stopping || current.started >= current.steps.length) return;
  current.stopping = true;
  try { await modelApi.stopBatch(current.jobId); }
  catch (error) {
    current.stopping = false;
    if (!current.finished) showError(error, "停止后续下发失败");
  }
}
function cancelRefresh() { if (refreshTimer) clearTimeout(refreshTimer); refreshTimer = null; }
function closeProgress() {
  if (submitting.value || enqueueing.value) return;
  progressVisible.value = false;
  if (!run.value.finished) return;
  const serials = Object.keys(pending.value);
  if (!serials.length) return;
  cancelRefresh();
  refreshTimer = setTimeout(async () => {
    refreshTimer = null;
    for (const serial of serials) await dashboardApi.refreshPrinter(serial).catch(() => undefined);
    await load(false, serials).catch(() => undefined);
    const next = { ...pending.value };
    serials.forEach((serial) => delete next[serial]);
    pending.value = next;
  }, 5000);
}
</script>

<template>
  <view class="batch-page">
    <AppHeader title="选择设备与耗材" :subtitle="data?.model?.name || '模型版本'" back :busy="loading" @back="goBack" @refresh="refresh" />
    <view v-if="data" class="batch-content">
      <view class="requirements">
        <view class="requirement-head"><view><text>{{ data.model?.name }}</text><text class="version-name">V{{ data.version?.version_no }} · <text v-if="plateNumber">第 {{ plateNumber }} 盘 · </text> {{ data.version?.display_name || data.version?.original_filename }}</text></view><text class="ready-pill">{{ selectedCount }} 台已选</text></view>
        <view class="requirement-pills"><text>{{ requirements?.printer_model?.label || requirements?.printer_model?.model || '机型未知' }}</text><text>{{ requirements?.nozzle?.label || `${requirements?.nozzle?.diameter || '?'}mm` }}</text><text>{{ bedLabel(requirements?.bed_type) }}</text><text>{{ requirements?.filaments?.map(item => item.type).filter(Boolean).join('/') || '材质未知' }}</text></view>
        <view class="print-options"><view><text>自动调平</text><switch :checked="options.bed_leveling" color="#146c94" @change="updateOption('bed_leveling',$event)" /></view><view><text>延时摄影</text><switch :checked="options.timelapse" color="#146c94" @change="updateOption('timelapse',$event)" /></view><view class="disabled"><text>流量校准</text><switch :checked="false" disabled /></view><view class="disabled"><text>振动校准</text><switch :checked="false" disabled /></view></view>
      </view>
      <view class="filter-panel">
        <view class="search-row"><wd-icon name="search" size="30rpx" /><input v-model="query" placeholder="搜索名称、分组或序列号" /><button v-if="query" @tap="query = ''">清空</button></view>
        <scroll-view scroll-x :show-scrollbar="false"><view class="chip-row"><button :class="{ active: !group }" @tap="group = ''">全部分组</button><button v-for="item in groups" :key="item" :class="{ active: group === item }" @tap="group = item">{{ item }}</button></view></scroll-view>
        <view class="status-row"><button :class="{ active: status === 'all' }" @tap="status = 'all'">全部</button><button :class="{ active: status === 'eligible' }" @tap="status = 'eligible'">可打印</button><button :class="{ active: status === 'ineligible' }" @tap="status = 'ineligible'">不可打印</button><button class="select-all" @tap="toggleVisible">{{ allVisibleSelected ? '取消当前' : '全选当前' }}</button></view>
      </view>
      <view class="printer-list">
        <view v-for="item in visiblePrinters" :key="keyOf(item)" class="printer-card" :class="{ selected: selected[keyOf(item)], disabled: !selectable(item), pending: pending[keyOf(item)] }" @tap="toggle(item)">
          <view class="printer-image"><StableImage :src="snapshot(item)"><wd-icon name="camera-off" size="48rpx" /></StableImage><text class="status-pill">{{ statusText(item) }}</text><view class="check-mark"><wd-icon v-if="selected[keyOf(item)]" name="check" size="25rpx" /></view></view>
          <view class="printer-copy"><view class="printer-title"><view><text>{{ item.printer?.name || '未命名打印机' }}</text><text class="group-pill">{{ item.printer?.machine_group || '未分组' }}</text></view><text>{{ item.printer?.model || 'P1S' }}</text></view><view v-if="item.warnings?.length" class="warning">{{ item.warnings.join('；') }}</view><view v-if="item.reasons?.length" class="reason">{{ item.reasons.join('；') }}</view>
            <view v-if="selectable(item) && filamentCount(item)" class="mapping-list"><view v-for="(filament,index) in item.requirements?.filaments || []" :key="index"><view class="filament"><view :style="{ background: color(filament.color) }"></view><text>{{ filament.type || `耗材 ${index + 1}` }}</text></view><picker :range="pickerLabels(item)" :value="pickerIndex(item,index)" @tap.stop @change="setMapping(item,index,$event)"><view class="picker-value"><view :style="{ background: color(item.ams_options?.[pickerIndex(item,index)]?.color) }"></view><text>{{ pickerLabels(item)[pickerIndex(item,index)] || '选择通道' }}</text><wd-icon name="arrow-down" size="24rpx" /></view></picker></view></view>
          </view>
        </view>
      </view>
    </view>
    <view class="batch-footer">
      <view><text>已选 {{ selectedCount }} 台</text><text>{{ selectedCount > 1 ? '可设置错峰启动' : '打印机' }}</text></view>
      <button :disabled="!selectedCount || loading || submitting" @tap="submit">下一步 · 核对下发</button>
    </view>
    <view v-if="progressVisible" class="modal-mask">
      <view class="progress-sheet" :class="{ enqueueing }">
        <view class="sheet-head">
          <view>
            <text>{{ review ? '核对下发计划' : run.finished ? '下发结果' : '下发进度' }} · {{ run.steps.length }} 台</text>
            <text>{{ data?.model?.name }} <text v-if="plateNumber">· 第 {{ plateNumber }} 盘</text></text>
          </view>
          <button v-if="!submitting" @tap="closeProgress"><wd-icon name="close" size="31rpx" /></button>
        </view>
        <view v-if="review && run.steps.length > 1" class="pace-card">
          <view class="pace-title"><text>错峰启动</text><switch :checked="paced" color="#146c94" @change="setPacing" /></view>
          <view v-if="paced" class="pace-choices">
            <button v-for="n in paceChoices" :key="n" :class="{ chosen: seconds === String(n) }" @tap="seconds = String(n)">{{ n }} 秒</button>
          </view>
          <view v-if="paced" class="pace-custom"><text>自定义间隔</text><input v-model="seconds" type="number" placeholder="1–1800" /><text>秒</text></view>
          <view v-if="data?.grouped_dispatch && plan.canGroup" class="pace-title">
            <text>按组独立错峰</text><switch :checked="grouped" color="#146c94" @change="setMode('grouped', $event)" />
          </view>
          <text v-if="data?.grouped_dispatch && plan.canGroup" class="sheet-note caution">开启即确认各组使用独立供电回路。不同组不互相等待，可能同时预热。</text>
          <text :class="{ caution: plan.error || !paced }">{{ plan.summary }}</text>
          <text v-if="paced" class="sheet-note">估算不含上传和响应时间。指令错峰不保证预热不重叠。</text>
        </view>
        <view v-else-if="!review" class="pace-card" :class="{ caution: run.finished && !run.result }">
          <text>{{ run.summary }}</text>
          <text class="sheet-note">{{ run.finished ? '已下发不代表已开始打印' : '请保持本页打开，停止后续下发不影响正在处理和已下发的设备。' }}</text>
        </view>
        <view v-if="review && data?.background_dispatch" class="pace-title background-mode">
          <view>后台排队<view class="sheet-note">{{ background ? '可关闭页面，请保持服务运行' : '前台执行，需保持页面打开' }}</view></view>
          <switch :checked="background" color="#146c94" @change="setMode('background', $event)" />
        </view>
        <view class="queue-title">下发顺序</view>
        <view class="queue-list">
          <view v-for="(item,i) in displaySteps" :key="item.serial" :class="item.status">
            <text>{{ i + 1 }}. {{ item.printer_name || item.serial }} · {{ item.machine_group || '未分组' }}</text>
            <text>{{ review ? plan.labels[i] : item.detail }}</text>
          </view>
        </view>
        <view class="sheet-actions">
          <template v-if="review">
            <button class="secondary" @tap="closeProgress">返回选机</button>
            <button :disabled="!!plan.error || enqueueing" @tap="startDispatch">{{ enqueueing ? '提交中…' : background ? '确认加入队列' : '确认前台下发' }} · {{ run.steps.length }} 台</button>
          </template>
          <button v-else-if="submitting" class="stop" :disabled="!run.jobId || run.stopping || run.started >= run.steps.length" @tap="stopPending">{{ run.stopping ? '正在停止' : '停止后续下发' }}</button>
          <button v-else @tap="closeProgress">返回设备列表</button>
        </view>
      </view>
    </view>
  </view>
</template>

<style lang="scss" scoped>
.batch-page{min-height:100vh;padding-bottom:150rpx}.batch-content{padding:20rpx 24rpx}.requirements,.filter-panel{padding:22rpx;border:1px solid #b9c6d2;border-radius:24rpx;background:#fff;box-shadow:0 8rpx 22rpx rgba(27,50,72,.07)}.requirement-head,.printer-title,.sheet-head{display:flex;align-items:flex-start;justify-content:space-between;gap:15rpx}.requirement-head>view,.sheet-head>view{min-width:0;display:flex;flex-direction:column;gap:5rpx}.requirement-head>view>text:first-child{font-size:29rpx;font-weight:850}.version-name{overflow:hidden;color:#6c7d8e;font-size:19rpx;text-overflow:ellipsis;white-space:nowrap}.ready-pill,.group-pill,.status-pill{padding:7rpx 12rpx;border-radius:999rpx;background:#dff3fa;color:#0c5e80;font-size:18rpx}.requirement-pills{display:flex;flex-wrap:wrap;gap:7rpx;margin-top:17rpx}.requirement-pills text{padding:7rpx 11rpx;border-radius:999rpx;background:#d8e1ea;color:#42596d;font-size:18rpx}.print-options{display:grid;grid-template-columns:1fr 1fr;gap:9rpx;margin-top:18rpx}.print-options>view{min-height:67rpx;display:flex;align-items:center;justify-content:space-between;padding:0 14rpx;border:1px solid #c5d0da;border-radius:17rpx;background:#f4f7f9;font-size:20rpx}.print-options .disabled{color:#9aa5af;background:#eceff2}.filter-panel{margin-top:16rpx}.search-row{height:70rpx;display:flex;align-items:center;gap:10rpx;padding:0 13rpx;border:1px solid #afbfcc;border-radius:18rpx;background:#eef3f7}.search-row input{min-width:0;flex:1;font-size:21rpx}.search-row button{margin:0;padding:7rpx 12rpx;border-radius:999rpx;background:#d8e1ea;color:#53687b;font-size:18rpx}.chip-row,.status-row{display:flex;gap:8rpx;margin-top:13rpx;white-space:nowrap}.chip-row button,.status-row button{height:56rpx;flex:0 0 auto;margin:0;padding:0 17rpx;border:1px solid #bdc9d4;border-radius:999rpx;background:#f3f6f8;color:#5b6f82;font-size:19rpx}.chip-row button.active,.status-row button.active{border-color:#75aac1;background:#dff3fa;color:#0c5e80;font-weight:750}.status-row .select-all{margin-left:auto;border-color:#d5ad4b;background:#fff2cf;color:#805b1c}.printer-list{display:grid;grid-template-columns:1fr;gap:15rpx;margin-top:16rpx}.printer-card{display:grid;grid-template-columns:190rpx 1fr;gap:16rpx;padding:14rpx;border:2px solid transparent;border-radius:23rpx;background:#d8e1ea;box-shadow:0 8rpx 20rpx rgba(27,50,72,.1)}.printer-card.selected{border-color:#1883aa;background:#dff3fa}.printer-card.disabled{filter:saturate(.55);opacity:.67}.printer-card.pending{background:#e3e7eb}.printer-image{position:relative;height:190rpx;overflow:hidden;border-radius:17rpx;background:#1c2936}.printer-image .status-pill{position:absolute;bottom:9rpx;left:9rpx;background:rgba(22,34,46,.84);color:#fff}.check-mark{position:absolute;top:9rpx;right:9rpx;width:42rpx;height:42rpx;display:grid;place-items:center;border:2px solid #fff;border-radius:50%;background:rgba(20,31,42,.55);color:#fff}.printer-card.selected .check-mark{background:#1582aa}.printer-copy{min-width:0}.printer-title>view{min-width:0;display:flex;align-items:center;gap:7rpx}.printer-title>view>text:first-child{overflow:hidden;font-size:24rpx;font-weight:850;text-overflow:ellipsis;white-space:nowrap}.printer-title>text{flex:0 0 auto;color:#5a6d80;font-size:18rpx}.group-pill{padding:4rpx 8rpx;font-size:15rpx}.warning,.reason{margin-top:8rpx;padding:8rpx 10rpx;border-radius:12rpx;background:#fff2cf;color:#805b1c;font-size:17rpx}.reason{background:#ffe7ea;color:#a62d3b}.mapping-list>view{display:grid;grid-template-columns:110rpx 1fr;align-items:center;gap:7rpx;margin-top:8rpx}.filament,.picker-value{min-width:0;display:flex;align-items:center;gap:6rpx}.filament>view,.picker-value>view{width:19rpx;height:19rpx;flex:0 0 auto;border:1px solid #17212b;border-radius:50%}.filament text{font-size:17rpx}.picker-value{height:47rpx;padding:0 9rpx;border:1px solid #afbfcc;border-radius:13rpx;background:#fff}.picker-value text{min-width:0;flex:1;overflow:hidden;font-size:16rpx;text-overflow:ellipsis;white-space:nowrap}.batch-footer{position:fixed;z-index:20;right:0;bottom:0;left:0;display:flex;align-items:center;gap:18rpx;padding:17rpx 24rpx calc(17rpx + env(safe-area-inset-bottom));border-top:1px solid #b8c5d0;background:rgba(247,249,251,.96);box-shadow:0 -8rpx 24rpx rgba(27,50,72,.1)}.batch-footer>view{width:120rpx;display:flex;flex-direction:column}.batch-footer>view>text:first-child{font-size:31rpx;font-weight:850}.batch-footer>view>text:last-child{color:#6b7c8e;font-size:17rpx}.batch-footer button{height:78rpx;display:flex;align-items:center;justify-content:center;gap:9rpx;flex:1;margin:0;border-radius:22rpx;background:#146c94;color:#fff;font-size:25rpx;font-weight:800}.batch-footer button[disabled]{background:#d1d8de;color:#909ba5}.modal-mask{position:fixed;z-index:100;inset:0;display:flex;align-items:flex-end;background:rgba(10,18,27,.58)}.progress-sheet{width:100%;max-height:88vh;overflow-y:auto;padding:26rpx 28rpx calc(34rpx + env(safe-area-inset-bottom));border-radius:32rpx 32rpx 0 0;background:#f5f8fa}.sheet-head>view>text:first-child{font-size:30rpx;font-weight:850}.sheet-head>view>text:last-child{color:#6a7c8e;font-size:20rpx}.sheet-head button{width:60rpx;height:60rpx;display:grid;place-items:center;margin:0;padding:0;border-radius:17rpx;background:#e3e9ee}@media(min-width:760px){.batch-content{max-width:1180px;margin:0 auto}.printer-list{grid-template-columns:repeat(2,minmax(0,1fr))}.batch-footer{justify-content:center}.batch-footer>view{margin-left:auto}.batch-footer button{max-width:500px;margin-right:auto}}
.progress-sheet.enqueueing { pointer-events: none; }
.progress-sheet { box-sizing: border-box; font-size: 25rpx; overflow-wrap: anywhere; }
.sheet-head > view { min-width: 0; display: grid; gap: 6rpx; }
.sheet-head button { flex-shrink: 0; }
.pace-card { display: grid; gap: 14rpx; padding: 22rpx; margin-top: 22rpx; border: 1px solid #bad6e3; border-radius: 20rpx; background: #edf7fb; color: #145f7b; font-weight: 700; }
.pace-title, .pace-custom, .queue-list > view { display: flex; align-items: center; justify-content: space-between; gap: 14rpx; }
.pace-title { font-size: 28rpx; }
.pace-choices, .sheet-actions { display: flex; gap: 12rpx; }
.pace-choices button, .sheet-actions button { flex: 1; margin: 0; padding: 0; border-radius: 16rpx; color: #145f7b; background: white; font-size: 24rpx; font-weight: 700; }
.pace-choices .chosen, .sheet-actions button { background: #146c94; color: white; }
.pace-custom input { flex: 0 0 150rpx; background: white; margin-left: auto; padding: 8rpx 14rpx; border-radius: 12rpx; text-align: right; }
.caution { color: #994509; }
.sheet-note { color: #566a7c; font-size: 22rpx; font-weight: 400; }
.background-mode { padding: 16rpx 6rpx 0; font-weight: 700; }
.queue-title { font-weight: 750; margin: 24rpx 0 12rpx; }
.queue-list { max-height: 30vh; overflow-y: auto; }
.queue-list > view { margin-bottom: 8rpx; padding: 18rpx; background: white; border-radius: 16rpx; font-weight: 650; }
.queue-list > view > text:last-child { max-width: 55%; flex-shrink: 0; text-align: right; font-size: 23rpx; }
.queue-list .running { background: #dceefb; color: #145f7b; }
.queue-list .success { color: #14634f; }
.queue-list .failed { color: #a32e3c; }
.queue-list .cancelled, .queue-list .unknown { color: #667688; }
.sheet-actions { position: sticky; bottom: 0; padding-top: 16rpx; background: #f5f8fa; }
.sheet-actions button { line-height: 80rpx; font-size: 26rpx; }
.sheet-actions .secondary { flex: 0 0 30%; background: #e3e9ee; color: #395168; }
.sheet-actions .stop { color: #a32e3c; background: #fce5e7; }
.sheet-actions button[disabled] { color: #748392; background: #dae2e9; }
</style>

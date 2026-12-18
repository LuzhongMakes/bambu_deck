<script setup lang="ts">
import { computed, ref } from "vue";
import { onLoad, onPullDownRefresh } from "@dcloudio/uni-app";
import AppHeader from "../../components/AppHeader.vue";
import StableImage from "../../components/StableImage.vue";
import { resolveApiUrl } from "../../platform/runtime";
import { chooseDocument, downloadGet } from "../../platform/files";
import { storageApi } from "../../services/farm";
import { showError } from "../../services/http";
import type { AmsOption, StorageFile } from "../../types";

const serial = ref("");
const printBlockReason = ref("");
const source = ref<"cache" | "sd">("cache");
const files = ref<StorageFile[]>([]);
const options = ref<AmsOption[]>([]);
const loading = ref(false);
const hasMore = ref(false);
const nextOffset = ref(0);
const lastError = ref("");
const printFile = ref<StorageFile | null>(null);
const useAms = ref(true);
const mappings = ref<string[]>([]);
const bedLeveling = ref(false);
const timelapse = ref(false);
const printing = ref(false);
const exportingPath = ref("");
const uploading = ref(false);
const deletingPath = ref("");
const previewImage = ref<{ url: string; title: string } | null>(null);

const amsOptions = computed(() => options.value.filter((item) => !item.external));
const externalOption = computed(() => options.value.find((item) => item.external));
const pickerLabels = computed(() => amsOptions.value.map((item) => [item.label, item.type, item.name].filter(Boolean).join(" · ")));

onLoad(async (query) => { serial.value = decodeURIComponent(String(query?.serial || "")); await load(false, false); });
onPullDownRefresh(async () => { try { await load(false, true); } finally { uni.stopPullDownRefresh(); } });

async function load(append = false, force = false) {
  if (!serial.value || loading.value) return;
  loading.value = true;
  try {
    const data = await storageApi.files(serial.value, source.value, append ? nextOffset.value : 0, force);
    printBlockReason.value = data.print_block_reason || "";
    files.value = append ? [...files.value, ...(data.files || [])] : data.files || [];
    options.value = data.ams_options || options.value;
    nextOffset.value = Number(data.next_offset || 0);
    hasMore.value = Boolean(data.has_more);
    lastError.value = data.last_error || "";
  } catch (error) { lastError.value = error instanceof Error ? error.message : "读取失败"; showError(error, "读取存储模型失败"); }
  finally { loading.value = false; }
}
async function switchSource(value: "cache" | "sd") { if (source.value === value) return; source.value = value; files.value = []; nextOffset.value = 0; await load(); }
function imageUrl(file: StorageFile) { return file.thumbnail_url ? resolveApiUrl(file.thumbnail_url) : ""; }
function previewFile(file: StorageFile) {
  const url = imageUrl(file);
  if (!url) return;
  previewImage.value = { url, title: file.name || file.path || "模型预览" };
}
function openPrint(file: StorageFile) {
  if (printBlockReason.value) return;
  if (!file.printable) return uni.showToast({ title:"当前文件不可直接打印", icon:"none" });
  printFile.value = file;
  useAms.value = Boolean(amsOptions.value.length);
  const count = Math.max(1, file.filaments?.length || 0);
  mappings.value = Array.from({ length: count }, () => String(amsOptions.value[0]?.raw_id || ""));
  bedLeveling.value = false;
  timelapse.value = false;
}
function changeMapping(index: number, event: { detail: { value: string | number } }) { const next = [...mappings.value]; next[index] = String(amsOptions.value[Number(event.detail.value)]?.raw_id || ""); mappings.value = next; }
function mappingIndex(index: number) { return Math.max(0, amsOptions.value.findIndex((item) => String(item.raw_id) === mappings.value[index])); }
function updateSwitch(target: "bed" | "timelapse", event: Event) {
  const checked = Boolean((event as CustomEvent<{ value: boolean }>).detail?.value);
  if (target === "bed") bedLeveling.value = checked;
  else timelapse.value = checked;
}
function goBack() { uni.navigateBack(); }
async function submitPrint() {
  if (printBlockReason.value || !printFile.value?.path || printing.value) return;
  if (useAms.value && mappings.value.some((item) => !item)) return uni.showToast({ title:"请选择完整 AMS 通道", icon:"none" });
  if (!useAms.value && !externalOption.value) return uni.showToast({ title:"未读取到外挂耗材", icon:"none" });
  const confirm = await uni.showModal({ title:"确认打印", content:`${printFile.value.name || printFile.value.path}\n${useAms.value ? '使用 AMS' : '使用外挂耗材'}`, confirmText:"开始打印" });
  if (!confirm.confirm) return;
  printing.value = true;
  try {
    await storageApi.print(serial.value, { path:printFile.value.path, ams_mapping:useAms.value ? mappings.value : ["__external_spool__"], use_ams:useAms.value, bed_leveling:bedLeveling.value, timelapse:timelapse.value });
    uni.showToast({ title:"打印已下发", icon:"success" });
    printFile.value = null;
  } catch (error) { showError(error, "发起打印失败"); }
  finally { printing.value = false; }
}
function bedLabel(value?: string) { return ({ supertack_plate:"冷打板", textured_plate:"纹理 PEI 板", cool_plate:"低温打印板" } as Record<string,string>)[String(value)] || value || "未知打印板"; }
async function exportFile(file: StorageFile) {
  if (!file.path || exportingPath.value) return;
  const action = await uni.showActionSheet({ itemList:["下载原始 3MF", "导入到模型库"] }).catch(() => null);
  if (!action) return;
  exportingPath.value = file.path;
  try {
    if (action.tapIndex === 0) {
      const filename = await downloadGet(`/api/printers/${encodeURIComponent(serial.value)}/storage-download?path=${encodeURIComponent(file.path)}`, file.name || "model.3mf");
      await uni.showModal({ title:"3MF 下载成功", content:`文件已保存：${filename}`, showCancel:false });
    } else {
      const data = await storageApi.importModel(serial.value, file.path);
      uni.showToast({ title:data.duplicate ? "模型库已有相同版本" : "已导入模型库", icon:"success" });
      if (data.model_id) uni.navigateTo({ url:`/pages/model-detail/index?id=${data.model_id}` });
    }
  } catch (error) { showError(error, action.tapIndex === 0 ? "下载 3MF 失败" : "导入模型库失败"); }
  finally { exportingPath.value = ""; }
}
async function uploadFile() {
  if (uploading.value) return;
  try {
    const file = await chooseDocument([".3mf", ".gcode.3mf"]);
    if (!file) return;
    uploading.value = true;
    await storageApi.upload(serial.value, file.path);
    source.value = "cache";
    files.value = [];
    nextOffset.value = 0;
    await load(false, true);
    uni.showToast({ title:"已上传到 Cache", icon:"success" });
  } catch (error) { showError(error, "上传存储模型失败"); }
  finally { uploading.value = false; }
}
async function deleteFile(file: StorageFile) {
  if (!file.path || deletingPath.value || !String(file.path).toLowerCase().startsWith("cache/")) return;
  const confirm = await uni.showModal({ title:"删除存储模型", content:`将从打印机存储卡删除「${file.name || file.path}」，此操作不可恢复。`, confirmText:"删除", confirmColor:"#c43d4b" });
  if (!confirm.confirm) return;
  deletingPath.value = file.path;
  try {
    await storageApi.remove(serial.value, file.path);
    await load(false, true);
    uni.showToast({ title:"模型已删除", icon:"success" });
  } catch (error) { showError(error, "删除存储模型失败"); }
  finally { deletingPath.value = ""; }
}
</script>

<template>
  <view class="storage-page">
    <AppHeader title="存储模型" :subtitle="source === 'cache' ? 'Cache 缓存' : 'SD 其他目录'" back :busy="loading" @back="goBack" @refresh="load(false,true)" />
    <view class="storage-content">
      <view class="storage-toolbar"><view class="source-switch"><button :class="{ active:source === 'cache' }" @tap="switchSource('cache')">Cache 缓存</button><button :class="{ active:source === 'sd' }" @tap="switchSource('sd')">SD 其他目录</button></view><button class="upload-button" :loading="uploading" @tap="uploadFile"><wd-icon v-if="!uploading" name="upload" size="27rpx" />上传 3MF</button></view>
      <view v-if="printBlockReason" class="storage-warning">{{ printBlockReason }}</view>
      <view v-if="lastError" class="storage-warning">{{ lastError }}</view>
      <view class="file-grid">
        <view v-for="file in files" :key="file.path" class="file-card">
          <view class="file-thumb" @tap.stop="previewFile(file)"><StableImage :src="imageUrl(file)" mode="aspectFit"><wd-icon name="file" size="62rpx" /></StableImage><text v-if="file.print_time?.total_label" class="time-pill">{{ file.print_time.total_label }}</text><text v-if="imageUrl(file)" class="zoom-pill"><wd-icon name="zoom-in" size="22rpx" />预览</text></view>
          <view class="file-copy"><text class="file-name">{{ file.name || file.path }}</text><view class="file-pills"><text>{{ file.nozzle?.label || (file.nozzle?.diameter ? `${file.nozzle.diameter}mm` : '未知口径') }}</text><text>{{ bedLabel(file.bed_type) }}</text><text>{{ file.filament_usage?.summary_label || '消耗未知' }}</text></view><view class="file-actions" :class="{ triple:String(file.path || '').toLowerCase().startsWith('cache/') }"><button :disabled="!!printBlockReason || !file.printable" @tap="openPrint(file)"><wd-icon name="play-circle" size="28rpx" />打印</button><button :loading="exportingPath === file.path" @tap="exportFile(file)"><wd-icon name="download" size="27rpx" />导出</button><button v-if="String(file.path || '').toLowerCase().startsWith('cache/')" class="delete-action" :loading="deletingPath === file.path" @tap="deleteFile(file)"><wd-icon v-if="deletingPath !== file.path" name="delete" size="26rpx" />删除</button></view></view>
        </view>
      </view>
      <button v-if="hasMore" class="load-more" :loading="loading" @tap="load(true)">继续加载</button>
      <view v-if="!loading && !files.length" class="empty-state"><wd-icon name="inbox" size="72rpx" /><text>当前目录没有可展示模型</text></view>
    </view>


    <view v-if="previewImage" class="preview-mask" @tap="previewImage = null">
      <view class="preview-sheet" @tap.stop>
        <view class="preview-head"><text>{{ previewImage.title }}</text><button @tap="previewImage = null"><wd-icon name="close" size="32rpx" /></button></view>
        <view class="preview-stage"><StableImage :src="previewImage.url" mode="aspectFit"><wd-icon name="file" size="84rpx" /></StableImage></view>
      </view>
    </view>

    <view v-if="printFile" class="modal-mask" @tap="printFile = null"><view class="print-sheet" @tap.stop><view class="sheet-handle"></view><view class="sheet-title"><view><text>准备打印</text><text class="sheet-subtitle">{{ printFile.name }}</text></view><button @tap="printFile = null"><wd-icon name="close" size="32rpx" /></button></view>
      <view class="source-options"><button :class="{ active:useAms }" :disabled="!amsOptions.length" @tap="useAms = true">AMS</button><button :class="{ active:!useAms }" :disabled="!externalOption" @tap="useAms = false">外挂耗材</button></view>
      <view v-if="useAms" class="mapping-list"><view v-for="(filament,index) in printFile.filaments || [{type:'耗材'}]" :key="index"><view class="filament-label"><text>{{ filament.type || `耗材 ${index+1}` }}</text><text class="filament-preset">{{ filament.preset || filament.name || '切片预设' }}</text></view><picker :range="pickerLabels" :value="mappingIndex(index)" @change="changeMapping(index,$event)"><view class="picker-value">{{ pickerLabels[mappingIndex(index)] || '选择 AMS 通道' }}<wd-icon name="arrow-down" size="26rpx" /></view></picker></view></view>
      <view v-else class="external-note"><view class="color-dot" :style="{ background:externalOption?.color || '#fff' }"></view><text>{{ externalOption?.type || '外挂耗材' }} · {{ externalOption?.name || '预设未同步' }}</text></view>
      <view class="check-list"><view><text>自动热床调平</text><switch :checked="bedLeveling" color="#146c94" @change="updateSwitch('bed',$event)" /></view><view><text>延时摄影</text><switch :checked="timelapse" color="#146c94" @change="updateSwitch('timelapse',$event)" /></view></view>
      <button class="print-submit" :loading="printing" @tap="submitPrint">开始打印</button>
    </view></view>
  </view>
</template>

<style lang="scss" scoped>
.storage-content { padding:20rpx 24rpx 70rpx; }.storage-toolbar{display:grid;grid-template-columns:1fr auto;gap:10rpx}.source-switch { display:grid; grid-template-columns:1fr 1fr; gap:8rpx; padding:8rpx; border:1px solid #b8c5d1; border-radius:22rpx; background:#d8e1ea; }.source-switch button { height:64rpx; margin:0; border-radius:17rpx; background:transparent; color:#5a6e81; font-size:22rpx; }.source-switch button.active { background:#fff; color:#0c5e80; font-weight:800; box-shadow:0 6rpx 15rpx rgba(27,50,72,.11); }.upload-button{height:80rpx;display:flex;align-items:center;gap:7rpx;margin:0;padding:0 18rpx;border:1px solid #116c8d;border-radius:21rpx;background:#146c94;color:#fff;font-size:20rpx;font-weight:800}.storage-warning { margin-top:16rpx; padding:15rpx; border:1px solid #e4b74c; border-radius:17rpx; background:#fff2cf; color:#8a601b; font-size:20rpx; }.file-grid { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:16rpx; margin-top:20rpx; }.file-card { overflow:hidden; border:1px solid #b9c6d2; border-radius:23rpx; background:#fff; box-shadow:0 8rpx 20rpx rgba(27,50,72,.07); }.file-thumb { position:relative; height:235rpx; background:#d8e1ea; }.time-pill { position:absolute; right:10rpx; bottom:10rpx; padding:6rpx 11rpx; border-radius:999rpx; background:rgba(20,32,44,.82); color:#fff; font-size:17rpx; }.zoom-pill{position:absolute;top:10rpx;left:10rpx;display:flex;align-items:center;gap:4rpx;padding:5rpx 9rpx;border:1px solid rgba(255,255,255,.7);border-radius:999rpx;background:rgba(20,32,44,.78);color:#fff;font-size:15rpx}.file-copy { padding:15rpx; }.file-name { display:block; overflow:hidden; font-size:23rpx; font-weight:800; text-overflow:ellipsis; white-space:nowrap; }.file-pills { display:flex; flex-wrap:wrap; gap:6rpx; margin-top:10rpx; }.file-pills text { padding:5rpx 8rpx; border-radius:999rpx; background:#e7eef4; color:#52677a; font-size:16rpx; }.file-copy>button { width:100%; height:58rpx; display:flex; align-items:center; justify-content:center; gap:7rpx; margin-top:13rpx; border:1px solid #4f9c7f; border-radius:16rpx; background:#dff5ed; color:#12634f; font-size:21rpx; font-weight:750; }.file-copy>button[disabled] { border-color:#ccd4dc; background:#e6eaee; color:#929da7; }.load-more { width:250rpx; height:70rpx; margin:24rpx auto 0; border:1px solid #75a9bf; border-radius:999rpx; background:#dff3fa; color:#0c5e80; font-size:22rpx; }.empty-state { min-height:450rpx; display:flex; flex-direction:column; align-items:center; justify-content:center; gap:15rpx; color:#718194; font-size:22rpx; }
.modal-mask { position:fixed; z-index:100; inset:0; display:flex; align-items:flex-end; background:rgba(10,18,27,.55); }.print-sheet { width:100%; max-height:86vh; overflow-y:auto; padding:14rpx 28rpx calc(34rpx + env(safe-area-inset-bottom)); border-radius:32rpx 32rpx 0 0; background:#f5f8fa; }.sheet-handle { width:72rpx; height:8rpx; margin:0 auto 20rpx; border-radius:999rpx; background:#b8c4ce; }.sheet-title { display:flex; align-items:center; justify-content:space-between; }.sheet-title>view { min-width:0; display:flex; flex-direction:column; gap:4rpx; }.sheet-title>view>text:first-child { font-size:30rpx; font-weight:850; }.sheet-subtitle { overflow:hidden; color:#68798b; font-size:20rpx; text-overflow:ellipsis; white-space:nowrap; }.sheet-title>button { width:62rpx; height:62rpx; display:grid; place-items:center; margin:0; padding:0; border-radius:18rpx; background:#e7edf2; }.source-options { display:grid; grid-template-columns:1fr 1fr; gap:9rpx; margin-top:22rpx; padding:7rpx; border-radius:19rpx; background:#d8e1ea; }.source-options button { height:61rpx; margin:0; border-radius:15rpx; background:transparent; color:#5d7083; font-size:22rpx; }.source-options button.active { background:#fff; color:#0c5e80; font-weight:800; }.mapping-list>view { display:grid; grid-template-columns:210rpx 1fr; align-items:center; gap:14rpx; margin-top:14rpx; padding:15rpx; border:1px solid #c2ced8; border-radius:18rpx; background:#fff; }.filament-label { min-width:0; display:flex; flex-direction:column; gap:3rpx; }.filament-label>text:first-child { font-size:22rpx; font-weight:750; }.filament-preset { overflow:hidden; color:#748394; font-size:17rpx; text-overflow:ellipsis; white-space:nowrap; }.picker-value { min-height:64rpx; display:flex; align-items:center; justify-content:space-between; gap:6rpx; padding:0 15rpx; border:1px solid #afbfcc; border-radius:14rpx; background:#eef3f7; color:#354b5e; font-size:19rpx; }.external-note { display:flex; align-items:center; gap:12rpx; margin-top:15rpx; padding:20rpx; border:1px solid #b8c6d1; border-radius:18rpx; background:#fff; font-size:22rpx; }.color-dot { width:36rpx; height:36rpx; border:2rpx solid #19232e; border-radius:50%; }.check-list { margin-top:17rpx; overflow:hidden; border:1px solid #c1cdd7; border-radius:19rpx; background:#fff; }.check-list>view { min-height:76rpx; display:flex; align-items:center; justify-content:space-between; padding:0 18rpx; border-top:1px solid #e2e7ec; }.check-list>view:first-child { border-top:0; }.check-list text { font-size:22rpx; }.print-submit { width:100%; height:84rpx; margin-top:20rpx; border-radius:21rpx; background:#146c94; color:#fff; font-size:27rpx; font-weight:800; }
.file-actions{display:grid;grid-template-columns:1fr 1fr;gap:7rpx;margin-top:13rpx}.file-actions.triple{grid-template-columns:1fr 1fr 1fr}.file-actions button{height:58rpx;display:flex;align-items:center;justify-content:center;gap:5rpx;margin:0;padding:0;border:1px solid #4f9c7f;border-radius:16rpx;background:#dff5ed;color:#12634f;font-size:18rpx;font-weight:750}.file-actions button:nth-child(2){border-color:#82aabd;background:#e5f2f7;color:#165f7b}.file-actions .delete-action{border-color:#d48d96;background:#ffe8eb;color:#a32f3d}.file-actions button[disabled]{border-color:#ccd4dc;background:#e6eaee;color:#929da7}
.preview-mask{position:fixed;z-index:120;inset:0;display:flex;align-items:center;justify-content:center;padding:32rpx;background:rgba(7,13,20,.72);backdrop-filter:blur(8rpx)}.preview-sheet{width:100%;max-width:940rpx;overflow:hidden;border:1px solid rgba(216,225,234,.5);border-radius:28rpx;background:#101b27;box-shadow:0 24rpx 70rpx rgba(0,0,0,.32)}.preview-head{height:84rpx;display:flex;align-items:center;justify-content:space-between;gap:14rpx;padding:0 18rpx 0 24rpx;color:#eef6fb}.preview-head text{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:24rpx;font-weight:800}.preview-head button{width:58rpx;height:58rpx;display:grid;place-items:center;margin:0;padding:0;border:1px solid rgba(216,225,234,.35);border-radius:18rpx;background:rgba(216,225,234,.12);color:#fff}.preview-stage{height:min(68vh,760rpx);background:#0b1420}
@media(min-width:760px){.storage-content{max-width:1180px;margin:0 auto}.file-grid{grid-template-columns:repeat(4,minmax(0,1fr))}}
</style>

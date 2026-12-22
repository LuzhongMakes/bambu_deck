<script setup lang="ts">
import { historyGroups } from "../../../../frontend/src/batchDispatch";
import { computed, ref, watch } from "vue";
import { onLoad, onShow } from "@dcloudio/uni-app";
import AppHeader from "../../components/AppHeader.vue";
import type { ModelItem } from "../../types";
import { modelApi, modelThumbnail } from "../../services/farm";
import { showError } from "../../services/http";
import { chooseDocument } from "../../platform/files";
import { useModelsStore } from "../../stores/models";

const loading = ref(true);
const model = ref<ModelItem | null>(null);
const selectedVersion = ref(0);
const modelId = ref(0);
const editVisible = ref(false);
const versionEditVisible = ref(false);
const saving = ref(false);
const uploading = ref(false);
const historyOpen = ref(false);
const loadedOnce = ref(false);
const modelsStore = useModelsStore();
const editForm = ref({ name: "", group_name: "", tags: "", collection_id:0 });
const versionForm = ref({ display_name: "", notes: "" });
const baseVersion = computed(() => model.value?.versions?.find((item) => Number(item.id) === selectedVersion.value) || model.value?.latest_version);

onLoad(async (query) => {
  modelId.value = Number(query?.id || 0);
  if (!modelId.value) return uni.navigateBack();
  await Promise.all([loadModel(), modelsStore.initialized ? Promise.resolve() : modelsStore.load("", true)]);
  loadedOnce.value = true;
});
onShow(() => { if (loadedOnce.value) loadModel(selectedVersion.value, true).catch(() => undefined); });
async function loadModel(preferredVersion = 0, silent = false) { if (!silent) loading.value = true; try { const response = await modelApi.detail(modelId.value); model.value = response.model; selectedVersion.value = preferredVersion || Number(response.model.latest_version?.id || response.model.versions?.[0]?.id || 0); } catch (error) { showError(error, "读取模型详情失败"); } finally { if (!silent) loading.value = false; } }
function back() { uni.navigateBack(); }
function bedLabel(value?: string) { return ({ supertack_plate:"冷打板", textured_plate:"纹理 PEI 板", cool_plate:"低温打印板", hot_plate:"高温打印板" } as Record<string,string>)[String(value)] || value || "未知打印板"; }
const plates=ref<import('../../types').LibraryPlate[]>([]);
const plate=ref(0);
const selected=computed(()=>plates.value.find(p=>p.index===plate.value));
const activeVersion=computed(()=>baseVersion.value?{...baseVersion.value,...selected.value}:undefined);
const plateImage=computed(()=>selected.value?.thumbnail && activeVersion.value ? modelThumbnail(activeVersion.value, plate.value) : '');
watch(()=>baseVersion.value?.id,async id=>{plates.value=[];plate.value=0;if(!id)return;try{const result=await modelApi.plates(id);if(id!==baseVersion.value?.id)return;plates.value=result.plates;plate.value=(result.plates.find(p=>p.printable)||result.plates[0])?.index||0}catch(e){showError(e,'读取盘面失败')}},{immediate:true});
function openBatchPrint() {
  if (!activeVersion.value?.id || !selected.value?.printable) return;
  uni.navigateTo({ url: `/pages/batch-print/index?version=${activeVersion.value.id}&plate=${plate.value}` });
}
function previewModel() { if (plateImage.value) { const url = plateImage.value; uni.previewImage({ current:url, urls:[url] }); } }
function openEdit() { if (!model.value) return; editForm.value = { name: model.value.name || "", group_name: model.value.group_name || "", tags: (model.value.tags || []).join("，"), collection_id:Number(model.value.collection_id || 0) }; editVisible.value = true; }
function editCollectionIndex() { return Math.max(0, modelsStore.collections.findIndex((item) => item.id === editForm.value.collection_id) + 1); }
function changeEditCollection(event: Event) { const index = Number((event as CustomEvent<{ value:string | number }>).detail?.value); editForm.value.collection_id = index ? Number(modelsStore.collections[index - 1]?.id || 0) : 0; }
function openVersionEdit() { if (!activeVersion.value) return; versionForm.value = { display_name: activeVersion.value.display_name || "", notes: activeVersion.value.notes || "" }; versionEditVisible.value = true; }
async function saveModel() { if (!model.value || saving.value) return; const name = editForm.value.name.trim(); if (!name) return uni.showToast({ title: "模型名称不能为空", icon: "none" }); saving.value = true; try { const response = await modelApi.update(model.value.id, { name, group_name: editForm.value.group_name.trim(), tags: editForm.value.tags.split(/[,，]/).map(item => item.trim()).filter(Boolean), collection_id:editForm.value.collection_id || null }); model.value = response.model; editVisible.value = false; uni.showToast({ title: "模型信息已保存", icon: "success" }); } catch (error) { showError(error, "保存模型失败"); } finally { saving.value = false; } }
async function uploadVersion() { if (!model.value || uploading.value) return; try { const file = await chooseDocument([".3mf", ".gcode.3mf"]); if (!file) return; uploading.value = true; const response = await modelApi.uploadVersion(model.value.id, file.path); uni.showToast({ title: "版本已上传", icon: "success" }); await loadModel(Number(response.version.id || 0)); } catch (error) { showError(error, "上传版本失败"); } finally { uploading.value = false; } }
async function saveVersion() { if (!activeVersion.value?.id || saving.value) return; saving.value = true; try { const response = await modelApi.updateVersion(activeVersion.value.id, versionForm.value.display_name.trim(), versionForm.value.notes.trim()); if (model.value) model.value = { ...model.value, versions: (model.value.versions || []).map(item => item.id === response.version.id ? { ...item, ...response.version } : item) }; versionEditVisible.value = false; uni.showToast({ title: "版本信息已保存", icon: "success" }); } catch (error) { showError(error, "保存版本失败"); } finally { saving.value = false; } }
async function deleteVersion() { if (!activeVersion.value?.id || saving.value) return; const confirm = await uni.showModal({ title: "删除当前版本", content: `V${activeVersion.value.version_no} 将被永久删除，模型其它版本不受影响。`, confirmText: "删除", confirmColor: "#c43d4b" }); if (!confirm.confirm) return; saving.value = true; try { await modelApi.removeVersion(activeVersion.value.id); versionEditVisible.value = false; uni.showToast({ title: "版本已删除", icon: "success" }); await loadModel(); } catch (error) { showError(error, "删除版本失败"); } finally { saving.value = false; } }
async function deleteModel() { if (!model.value || saving.value) return; const confirm = await uni.showModal({ title: "删除整个模型", content: `将删除「${model.value.name}」的全部版本文件和历史关联，此操作不可恢复。`, confirmText: "删除模型", confirmColor: "#c43d4b" }); if (!confirm.confirm) return; saving.value = true; try { await modelApi.remove(model.value.id); uni.showToast({ title: "模型已删除", icon: "success" }); setTimeout(back, 500); } catch (error) { showError(error, "删除模型失败"); } finally { saving.value = false; } }
function maskedSerial(value?: string) { const serial = String(value || ""); return serial.length > 7 ? `${serial.slice(0,3)}${"*".repeat(Math.max(4,serial.length-7))}${serial.slice(-4)}` : serial; }

function jobTime(value?: string) { const timestamp = Date.parse(String(value || "")); return Number.isFinite(timestamp) ? new Date(timestamp).toLocaleString("zh-CN", { hour12:false }) : value || "时间未记录"; }
</script>

<template>
  <view class="detail-page">
    <AppHeader :title="model?.name || '模型详情'" :subtitle="model?.group_name || '未分组'" back @back="back"><template #action><view class="header-spacer"></view></template></AppHeader>
    <view v-if="loading" class="loading-state"><wd-loading color="#146c94" /><text>正在读取模型</text></view>
    <view v-else-if="model" class="detail-content">
      <view class="model-hero" @tap="previewModel">
        <image v-if="plateImage" :src="plateImage" mode="aspectFit" />
        <wd-icon v-else name="file" size="80rpx" />
        <text v-if="plateImage" class="hero-preview"><wd-icon name="zoom-in" size="25rpx" />点击预览</text>
      </view>
      <view class="model-title"><view><text>{{ model.name }}</text><small>{{ model.version_count || model.versions?.length || 0 }} 个版本</small></view><text class="material-pill">{{ activeVersion?.filaments?.map(item => item.type).filter(Boolean).join('/') || '未知材质' }}</text></view>
      <view class="manage-actions"><button @tap="openEdit"><wd-icon name="edit" size="27rpx" />编辑模型</button><button :loading="uploading" @tap="uploadVersion"><wd-icon name="upload" size="27rpx" />上传新版本</button><button :disabled="!activeVersion" @tap="openVersionEdit"><wd-icon name="setting" size="27rpx" />版本信息</button></view>
      <scroll-view scroll-x class="plate-scroll"><button v-for="p in plates" :key="p.index" :class="{chosen:p.index===plate}" @tap="plate=p.index"><image v-if="p.thumbnail && activeVersion" mode="aspectFit" :src="modelThumbnail(activeVersion, p.index)"/><text>第 {{p.index}} 盘 · {{p.printable?'可打印':p.plate_gcode?'需检查':'未切片'}}</text></button></scroll-view>
      <view v-if="selected?.reason" class="plate-warning">{{selected.reason}}</view>
      <view class="spec-grid">
        <view><small>机型</small><text>{{ activeVersion?.printer_model?.label || activeVersion?.printer_model?.model || '未知' }}</text></view>
        <view><small>喷嘴口径</small><text>{{ activeVersion?.nozzle?.diameter ? `${activeVersion.nozzle.diameter}mm` : '未知' }}</text></view>
        <view><small>打印板</small><text>{{ bedLabel(activeVersion?.bed_type) }}</text></view>
        <view><small>预估时间</small><text>{{ activeVersion?.print_time?.total_label || '未解析' }}</text></view>
      </view>
      <view class="version-panel">
        <view class="section-head"><text>模型版本</text><small>选择查看参数</small></view>
        <scroll-view scroll-x :show-scrollbar="false"><view class="version-row"><button v-for="version in model.versions || []" :key="version.id" :class="{ active: selectedVersion === version.id }" @tap="selectedVersion = Number(version.id)"><text>V{{ version.version_no }}</text><small>{{ version.display_name || version.original_filename || '未命名版本' }}</small></button></view></scroll-view>
      </view>
      <view class="filament-panel">
        <view class="section-head"><text>切片耗材</text><small>{{ activeVersion?.filament_usage?.summary_label || '消耗未解析' }}</small></view>
        <view v-for="(filament,index) in activeVersion?.filaments || []" :key="index" class="filament-row"><view class="color-dot" :style="{ background: filament.color || '#fff' }"></view><view><text>{{ filament.type || '未知材质' }}</text><small>{{ filament.preset || filament.name || '未记录预设' }}</small></view></view>
      </view>
      <view class="history-panel">
        <view class="history-head" @tap="historyOpen=!historyOpen"><view><text>打印历史</text><small>当前版本与模型汇总</small></view><view class="history-pills"><text>{{ activeVersion?.history?.job_count || 0 }} 批</text><text class="success">成功 {{ activeVersion?.history?.success_count || 0 }}</text><text class="failed">失败 {{ activeVersion?.history?.failed_count || 0 }}</text></view><wd-icon :name="historyOpen ? 'arrow-up' : 'arrow-down'" size="27rpx" /></view>
        <view v-if="historyOpen" class="history-body"><view class="model-history-summary"><text>模型累计 {{ model.print_history?.total_jobs || model.total_print_jobs || 0 }} 批</text><text>成功 {{ model.print_history?.success_count || model.total_success_count || 0 }}</text><text>失败 {{ model.print_history?.failed_count || model.total_failed_count || 0 }}</text></view><view v-for="job in (activeVersion?.history?.jobs || []).slice(0,3)" :key="job.id" class="history-job"><view><text>批次 #{{ job.id }}</text><small>{{ jobTime(job.created_at) }}</small></view><view class="job-counts"><text>{{ job.success_count || 0 }} 成功</text><text v-if="job.failed_count" class="failed">{{ job.failed_count }} 失败</text></view><small v-for="entry in historyGroups(job.items, maskedSerial)" :key="entry.label" :class="{ 'error-line': entry.label === '失败' }">{{ entry.text }}</small></view><view v-if="!activeVersion?.history?.job_count" class="history-empty">当前版本还没有打印记录</view></view>
      </view>
      <button class="print-model" :disabled="!selected?.printable" @tap="openBatchPrint"><wd-icon name="play-circle" size="34rpx" /><text>{{ selected ? `打印第 ${selected.index} 盘` : "暂无可打印盘" }}</text><wd-icon name="arrow-right" size="28rpx" /></button>
    </view>
    <view v-if="editVisible" class="modal-mask" @tap="editVisible = false"><view class="edit-sheet" @tap.stop><view class="sheet-head"><view><text>编辑模型</text><text>合集、分组和标签均为可选项</text></view><button @tap="editVisible = false"><wd-icon name="close" size="31rpx" /></button></view><view class="form-list"><view><text>模型名称</text><input v-model="editForm.name" maxlength="120" /></view><view><text>模型合集</text><picker :range="['不加入合集',...modelsStore.collections.map(item=>item.name)]" :value="editCollectionIndex()" @change="changeEditCollection"><view class="form-picker">{{ editForm.collection_id ? modelsStore.collections.find(item=>item.id===editForm.collection_id)?.name : '不加入合集' }}<wd-icon name="arrow-down" size="25rpx" /></view></picker></view><view><text>分组</text><input v-model="editForm.group_name" placeholder="未分组" /></view><view><text>标签</text><input v-model="editForm.tags" placeholder="多个标签用逗号分隔" /></view></view><view class="sheet-actions"><button class="delete" @tap="deleteModel">删除模型</button><button class="primary" :loading="saving" @tap="saveModel">保存修改</button></view></view></view>
    <view v-if="versionEditVisible && activeVersion" class="modal-mask" @tap="versionEditVisible = false"><view class="edit-sheet" @tap.stop><view class="sheet-head"><view><text>V{{ activeVersion.version_no }} 版本信息</text><text>{{ activeVersion.original_filename }}</text></view><button @tap="versionEditVisible = false"><wd-icon name="close" size="31rpx" /></button></view><view class="form-list"><view><text>版本别名</text><input v-model="versionForm.display_name" maxlength="120" placeholder="保留 V1/V2 编号，可增加易读名称" /></view><view><text>版本备注</text><textarea v-model="versionForm.notes" maxlength="1000" placeholder="记录切片用途、参数差异或注意事项" /></view></view><view class="sheet-actions"><button class="delete" @tap="deleteVersion">删除版本</button><button class="primary" :loading="saving" @tap="saveVersion">保存版本信息</button></view></view></view>
  </view>
</template>

<style lang="scss" scoped>
.header-spacer { width:72rpx; }.detail-content { padding:20rpx 24rpx 60rpx; }.model-hero { position:relative;height:520rpx; display:grid; place-items:center; overflow:hidden; border:1px solid #b6c3cf; border-radius:28rpx; background:#d8e1ea; color:#6c7d8e; box-shadow:var(--farm-shadow); }.model-hero image { width:100%; height:100%; }.hero-preview{position:absolute;right:14rpx;bottom:14rpx;display:flex;align-items:center;gap:5rpx;padding:7rpx 12rpx;border:1px solid rgba(255,255,255,.72);border-radius:999rpx;background:rgba(20,32,44,.8);color:#fff;font-size:17rpx}.model-title { display:flex; align-items:center; justify-content:space-between; gap:18rpx; padding:26rpx 4rpx 18rpx; }.model-title>view { min-width:0; display:flex; flex-direction:column; gap:5rpx; }.model-title>view>text { overflow:hidden; font-size:34rpx; font-weight:850; text-overflow:ellipsis; white-space:nowrap; }.model-title small { color:#718194; font-size:21rpx; }.material-pill { flex:0 0 auto; padding:9rpx 16rpx; border-radius:999rpx; background:#dff5ed; color:#12634f; font-size:20rpx; font-weight:750; }
.manage-actions{display:grid;grid-template-columns:repeat(3,1fr);gap:9rpx;margin-bottom:18rpx}.manage-actions button{min-width:0;height:67rpx;display:flex;align-items:center;justify-content:center;gap:6rpx;margin:0;padding:0 8rpx;border:1px solid #afbfcc;border-radius:18rpx;background:#d8e1ea;color:#334a5e;font-size:19rpx}.spec-grid { display:grid; grid-template-columns:1fr 1fr; gap:12rpx; }.spec-grid view { padding:20rpx; border:1px solid #bdc9d5; border-radius:20rpx; background:#fff; }.spec-grid small { display:block; color:#6b7c8d; font-size:20rpx; }.spec-grid text { display:block; margin-top:7rpx; font-size:24rpx; font-weight:750; }
.version-panel,.filament-panel { margin-top:20rpx; padding:22rpx; border:1px solid #bdc9d5; border-radius:23rpx; background:#fff; }.section-head { display:flex; align-items:center; justify-content:space-between; }.section-head text { font-size:27rpx; font-weight:800; }.section-head small { color:#708093; font-size:20rpx; }.version-row { display:flex; gap:12rpx; margin-top:18rpx; white-space:nowrap; }.version-row button { width:240rpx; min-height:104rpx; flex:0 0 auto; display:flex; flex-direction:column; align-items:flex-start; justify-content:center; gap:5rpx; margin:0; padding:14rpx 18rpx; border:1px solid #c2ced9; border-radius:18rpx; background:#eef3f7; text-align:left; }.version-row button.active { border-color:#559bbb; background:#dff3fa; color:#0b5e80; }.version-row text { font-size:23rpx; font-weight:800; }.version-row small { width:100%; overflow:hidden; color:#68798a; font-size:18rpx; text-overflow:ellipsis; white-space:nowrap; }.filament-row { display:flex; align-items:center; gap:14rpx; margin-top:14rpx; padding:15rpx; border-radius:17rpx; background:#eef3f7; }.color-dot { width:38rpx; height:38rpx; flex:0 0 auto; border:2rpx solid #1a2430; border-radius:50%; }.filament-row>view:last-child { min-width:0; display:flex; flex-direction:column; gap:3rpx; }.filament-row text { font-size:23rpx; font-weight:750; }.filament-row small { overflow:hidden; color:#6b7c8d; font-size:19rpx; text-overflow:ellipsis; white-space:nowrap; }.print-model { width:100%; height:88rpx; display:flex; align-items:center; justify-content:center; gap:12rpx; margin-top:22rpx; border:1px solid #0f6284; border-radius:24rpx; background:#146c94; color:#fff; font-size:27rpx; font-weight:800; box-shadow:0 10rpx 24rpx rgba(20,108,148,.2); }.loading-state { min-height:70vh; display:flex; flex-direction:column; align-items:center; justify-content:center; gap:16rpx; color:#718194; }
.modal-mask{position:fixed;z-index:100;inset:0;display:flex;align-items:flex-end;background:rgba(10,18,27,.56)}.edit-sheet{width:100%;padding:25rpx 28rpx calc(34rpx + env(safe-area-inset-bottom));border-radius:32rpx 32rpx 0 0;background:#f5f8fa}.sheet-head{display:flex;align-items:center;justify-content:space-between;gap:15rpx}.sheet-head>view{min-width:0;display:flex;flex-direction:column;gap:4rpx}.sheet-head>view>text:first-child{font-size:30rpx;font-weight:850}.sheet-head>view>text:last-child{overflow:hidden;color:#6b7c8e;font-size:19rpx;text-overflow:ellipsis;white-space:nowrap}.sheet-head>button{width:60rpx;height:60rpx;display:grid;place-items:center;flex:0 0 auto;margin:0;padding:0;border-radius:17rpx;background:#e4eaf0}.form-list>view{margin-top:15rpx;padding:15rpx 17rpx;border:1px solid #becbd5;border-radius:18rpx;background:#fff}.form-list>view>text{display:block;color:#52677a;font-size:19rpx}.form-list input{height:58rpx;margin-top:5rpx;font-size:23rpx}.form-list textarea{width:100%;height:150rpx;margin-top:10rpx;font-size:22rpx}.sheet-actions{display:grid;grid-template-columns:1fr 2fr;gap:11rpx;margin-top:20rpx}.sheet-actions button{height:80rpx;margin:0;border-radius:20rpx;font-size:23rpx;font-weight:800}.sheet-actions .delete{border:1px solid #d37882;background:#ffe7ea;color:#a62d3b}.sheet-actions .primary{background:#146c94;color:#fff}
.form-picker{height:58rpx;display:flex;align-items:center;justify-content:space-between;margin-top:5rpx;color:#263b4e;font-size:23rpx}
.history-panel{margin-top:20rpx;padding:22rpx;border:1px solid #bdc9d5;border-radius:23rpx;background:#fff}.history-head{display:grid;grid-template-columns:1fr auto auto;align-items:center;gap:10rpx}.history-head>view:first-child{display:flex;flex-direction:column;gap:3rpx}.history-head>view:first-child text{font-size:27rpx;font-weight:800}.history-head>view:first-child small{color:#708093;font-size:18rpx}.history-pills{display:flex;flex-wrap:wrap;justify-content:flex-end;gap:5rpx}.history-pills text,.model-history-summary text,.job-counts text{padding:5rpx 8rpx;border-radius:999rpx;background:#e7eef4;color:#506579;font-size:15rpx}.history-pills .success,.model-history-summary text:nth-child(2),.job-counts text:first-child{background:#dff5ed;color:#12634f}.history-pills .failed,.model-history-summary text:nth-child(3),.job-counts .failed{background:#ffe7ea;color:#a62d3b}.history-body{margin-top:16rpx;padding-top:14rpx;border-top:1px solid #e1e7ec}.model-history-summary{display:flex;flex-wrap:wrap;gap:6rpx}.history-job{display:grid;grid-template-columns:1fr auto;gap:8rpx;margin-top:11rpx;padding:13rpx;border:1px solid #d0d9e0;border-radius:16rpx;background:#f5f8fa}.history-job>view:first-child{display:flex;flex-direction:column;gap:3rpx}.history-job>view:first-child text{font-size:20rpx;font-weight:800}.history-job small{color:#687a8b;font-size:16rpx}.history-job>small{grid-column:1/3}.history-job .error-line{color:#a53a47}.job-counts{display:flex;gap:5rpx}.history-empty{padding:25rpx 0 9rpx;color:#7b8997;font-size:19rpx;text-align:center}
.plate-scroll{white-space:nowrap;margin:16rpx 0}.plate-scroll button{display:inline-flex;align-items:center;gap:8rpx;font-size:24rpx;margin-right:12rpx;background:white;padding:8rpx 16rpx;border-radius:12rpx}.plate-scroll button.chosen{background:#dbf5ec;color:#006851}.plate-scroll image{height:68rpx;width:68rpx}.plate-warning{font-size:25rpx;color:#a35319;margin:12rpx 0}.print-model[disabled]{opacity:.5}</style>

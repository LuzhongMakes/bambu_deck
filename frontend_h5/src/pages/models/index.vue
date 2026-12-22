<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { onLoad, onPullDownRefresh, onShow } from "@dcloudio/uni-app";
import AppHeader from "../../components/AppHeader.vue";
import AppTabBar from "../../components/AppTabBar.vue";
import { modelApi, modelThumbnail } from "../../services/farm";
import { showError } from "../../services/http";
import { chooseDocument, downloadJson } from "../../platform/files";
import type { ModelImportPreview } from "../../types";
import { useAuthStore } from "../../stores/auth";
import { useModelsStore } from "../../stores/models";

function openQueue() { uni.navigateTo({ url: "/pages/dispatch-queue/index" }); }
const auth = useAuthStore();
const modelsStore = useModelsStore();
const searchText = ref("");
const activeCollection = ref<number | null>(null);
const createVisible = ref(false);
const creating = ref(false);
const createForm = ref({ name: "", group_name: "", tags: "", collection_id: 0 });
const importVisible = ref(false);
const importing = ref(false);
const importFile = ref<{ name: string; path: string } | null>(null);
const importPreview = ref<ModelImportPreview | null>(null);
const exporting = ref(false);
const exportMode = ref(false);
const selectedExportIds = ref<number[]>([]);
const collectionVisible = ref(false);
const collectionSaving = ref(false);
const collectionForm = ref({ id:0, name:"", description:"" });
const moveModel = ref<(typeof modelsStore.models)[number] | null>(null);
const activeGroup = ref("");
const activeTag = ref("");
const currentPage = ref(1);
const pageSize = 12;

const visibleModels = computed(() => modelsStore.models.filter((model) => {
  if (activeCollection.value !== null) return Number(model.collection_id) === activeCollection.value;
  return !model.collection_id;
}).filter((model) => {
  const groupMatch = !activeGroup.value || (model.group_name || "未分组") === activeGroup.value;
  const tagMatch = !activeTag.value || (model.tags || []).includes(activeTag.value);
  return groupMatch && tagMatch;
}));
const pageCount = computed(() => Math.max(1, Math.ceil(visibleModels.value.length / pageSize)));
const pagedModels = computed(() => visibleModels.value.slice((currentPage.value - 1) * pageSize, currentPage.value * pageSize));
const activeCollectionName = computed(() => modelsStore.collections.find((item) => item.id === activeCollection.value)?.name || "模型库");
watch([activeCollection, activeGroup, activeTag, () => visibleModels.value.length], () => { currentPage.value = Math.min(currentPage.value, pageCount.value); if (currentPage.value < 1) currentPage.value = 1; });

onLoad(async () => {
  try {
    if (!(await auth.check())) return uni.reLaunch({ url: "/pages/login/index" });
    await modelsStore.load();
  } catch (error) { showError(error, "读取模型库失败"); }
});
onShow(() => {
  if (modelsStore.initialized) modelsStore.load(searchText.value, true).catch(() => undefined);
});
onPullDownRefresh(async () => {
  try { await modelsStore.load(searchText.value); }
  catch (error) { showError(error); }
  finally { uni.stopPullDownRefresh(); }
});

async function search() {
  try { activeCollection.value = null; currentPage.value = 1; await modelsStore.load(searchText.value); }
  catch (error) { showError(error, "搜索失败"); }
}

function openModel(id: number) { uni.navigateTo({ url: `/pages/model-detail/index?id=${id}` }); }
function handleModelTap(id: number) {
  if (!exportMode.value) return openModel(id);
  selectedExportIds.value = selectedExportIds.value.includes(id)
    ? selectedExportIds.value.filter((item) => item !== id)
    : [...selectedExportIds.value, id];
}
function handleModelLongpress(model: (typeof modelsStore.models)[number]) { if (!exportMode.value) openMove(model); }
function materialLabel(model: (typeof modelsStore.models)[number]) {
  const values = Array.from(new Set((model.latest_version?.filaments || []).map((item) => String(item.type || "").toUpperCase()).filter(Boolean)));
  return values.slice(0, 2).join("/") || "未知材质";
}
function collectionIndex() { return Math.max(0, modelsStore.collections.findIndex((item) => item.id === createForm.value.collection_id) + 1); }
function changeCollection(event: Event) { const index = Number((event as CustomEvent<{ value: string | number }>).detail?.value); createForm.value.collection_id = index ? modelsStore.collections[index - 1]?.id || 0 : 0; }
function openCreate() { createForm.value = { name: "", group_name: "", tags: "", collection_id: activeCollection.value || 0 }; createVisible.value = true; }
async function createModel() {
  const name = createForm.value.name.trim();
  if (!name || creating.value) return uni.showToast({ title: "请填写模型名称", icon: "none" });
  creating.value = true;
  try {
    const data = await modelApi.create({ name, group_name: createForm.value.group_name.trim(), tags: createForm.value.tags.split(/[,，]/).map((item) => item.trim()).filter(Boolean), collection_id: createForm.value.collection_id || null });
    createVisible.value = false;
    await modelsStore.load(searchText.value);
    uni.showToast({ title: "模型已创建", icon: "success" });
    openModel(data.model.id);
  } catch (error) { showError(error, "创建模型失败"); }
  finally { creating.value = false; }
}
async function chooseImport() {
  try {
    const file = await chooseDocument([".zip"]);
    if (!file) return;
    importVisible.value = true;
    importing.value = true;
    importFile.value = file;
    importPreview.value = null;
    const response = await modelApi.importPreview(file.path);
    importPreview.value = response.preview || null;
  } catch (error) { importVisible.value = false; importFile.value = null; showError(error, "解析模型包失败"); }
  finally { importing.value = false; }
}
async function confirmImport() {
  if (!importFile.value || importing.value || !importPreview.value?.summary?.importable_version_count) return;
  importing.value = true;
  try {
    const response = await modelApi.importBundle(importFile.value.path);
    importVisible.value = false;
    importFile.value = null;
    importPreview.value = null;
    await modelsStore.load(searchText.value);
    await uni.showModal({ title: "模型导入完成", content: `成功导入 ${response.model_count || 0} 个模型、${response.version_count || 0} 个版本${response.skipped_count ? `，跳过重复 ${response.skipped_count} 个版本` : ""}。`, showCancel: false, confirmText: "知道了" });
  } catch (error) { showError(error, "导入模型失败"); }
  finally { importing.value = false; }
}
function closeImport() { if (importing.value) return; importVisible.value = false; importFile.value = null; importPreview.value = null; }
function toggleExportMode() {
  exportMode.value = !exportMode.value;
  selectedExportIds.value = [];
}
async function exportModels(all = false) {
  if (exporting.value) return;
  const modelIds = all ? [] : selectedExportIds.value;
  if (!all && !modelIds.length) return uni.showToast({ title:"请先选择模型", icon:"none" });
  const action = await uni.showActionSheet({ itemList: ["导出系统模型包", "导出原始 3MF 文件"] }).catch(() => null);
  if (!action) return;
  const format = action.tapIndex === 1 ? "3mf" : "bundle";
  exporting.value = true;
  try { const filename = await downloadJson("/api/models/export", { model_ids:modelIds, format }, `bambu_deck_models_${Date.now()}.zip`); exportMode.value = false; selectedExportIds.value = []; await uni.showModal({ title: "模型导出成功", content: `${all ? '已导出全部模型' : `已导出 ${modelIds.length} 个模型`}\n${filename}`, showCancel: false }); }
  catch (error) { showError(error, "导出模型失败"); }
  finally { exporting.value = false; }
}
function openCollectionForm(edit = false) {
  const current = edit ? modelsStore.collections.find((item) => item.id === activeCollection.value) : null;
  collectionForm.value = { id:current?.id || 0, name:current?.name || "", description:current?.description || "" };
  collectionVisible.value = true;
}
async function saveCollection() {
  const name = collectionForm.value.name.trim();
  if (!name || collectionSaving.value) return uni.showToast({ title:"请填写合集名称", icon:"none" });
  collectionSaving.value = true;
  try {
    const editing = Boolean(collectionForm.value.id);
    const data = editing ? await modelApi.updateCollection(collectionForm.value.id, name, collectionForm.value.description.trim()) : await modelApi.createCollection(name, collectionForm.value.description.trim());
    collectionVisible.value = false;
    activeCollection.value = data.collection.id;
    await modelsStore.load(searchText.value);
    uni.showToast({ title:editing ? "合集已更新" : "合集已创建", icon:"success" });
  } catch (error) { showError(error, "保存合集失败"); }
  finally { collectionSaving.value = false; }
}
async function removeCollection() {
  const current = modelsStore.collections.find((item) => item.id === activeCollection.value);
  if (!current || collectionSaving.value) return;
  const choice = await uni.showActionSheet({ itemList:["仅删除合集，保留模型", "删除合集及其中模型"] }).catch(() => null);
  if (!choice) return;
  const deleteModels = choice.tapIndex === 1;
  const confirm = await uni.showModal({ title:deleteModels ? "级联删除合集" : "删除合集", content:deleteModels ? `将永久删除“${current.name}”及其中 ${current.model_count || 0} 个模型，确认继续？` : `删除“${current.name}”，其中模型会回到未归类。`, confirmText:"删除", confirmColor:"#c43d4b" });
  if (!confirm.confirm) return;
  collectionSaving.value = true;
  try { await modelApi.removeCollection(current.id, deleteModels); collectionVisible.value = false; activeCollection.value = null; await modelsStore.load(searchText.value); uni.showToast({ title:"合集已删除", icon:"success" }); }
  catch (error) { showError(error, "删除合集失败"); }
  finally { collectionSaving.value = false; }
}
function openMove(model: (typeof modelsStore.models)[number]) { moveModel.value = model; }
async function setModelCollection(collectionId: number | null) {
  if (!moveModel.value) return;
  try { await modelApi.setCollection(moveModel.value.id, collectionId); moveModel.value = null; await modelsStore.load(searchText.value); uni.showToast({ title:collectionId ? "已加入合集" : "已移出合集", icon:"success" }); }
  catch (error) { showError(error, "调整合集失败"); }
}
</script>

<template>
  <view class="models-page">
    <AppHeader :title="activeCollectionName" :subtitle="`${visibleModels.length} 个模型`" :busy="modelsStore.loading" @refresh="modelsStore.load(searchText)" />
    <view class="models-content">
      <button class="dispatch-link" @tap="openQueue">后台下发队列 <wd-icon name="arrow-right" size="26rpx" /></button>
      <view class="search-bar">
        <wd-icon name="search" size="32rpx" />
        <input v-model="searchText" placeholder="搜索模型名称" confirm-type="search" @confirm="search" />
        <button v-if="searchText" aria-label="清空" @tap="searchText = ''; search()"><wd-icon name="close" size="28rpx" /></button>
        <button class="search-submit" @tap="search">搜索</button>
        <button class="create-submit" aria-label="新建模型" @tap="openCreate"><wd-icon name="add" size="30rpx" /></button>
      </view>
      <view class="library-tools"><button @tap="openCollectionForm(false)"><wd-icon name="folder-add" size="28rpx" />新建合集</button><button @tap="chooseImport"><wd-icon name="download" size="28rpx" />模型导入</button><button :class="{ active:exportMode }" :loading="exporting" @tap="toggleExportMode"><wd-icon :name="exportMode ? 'close' : 'upload'" size="28rpx" />{{ exportMode ? '退出导出' : '模型导出' }}</button></view>
      <view class="model-filter-bar"><picker :range="['全部分组',...modelsStore.groups.map(item=>item.name)]" :value="Math.max(0,modelsStore.groups.findIndex(item=>item.name===activeGroup)+1)" @change="activeGroup = Number($event.detail.value) ? modelsStore.groups[Number($event.detail.value)-1]?.name || '' : ''"><view><wd-icon name="folder" size="25rpx" /><text>{{ activeGroup || '全部分组' }}</text><wd-icon name="arrow-down" size="23rpx" /></view></picker><picker :range="['全部标签',...modelsStore.tags.map(item=>item.name)]" :value="Math.max(0,modelsStore.tags.findIndex(item=>item.name===activeTag)+1)" @change="activeTag = Number($event.detail.value) ? modelsStore.tags[Number($event.detail.value)-1]?.name || '' : ''"><view><wd-icon name="tag" size="25rpx" /><text>{{ activeTag || '全部标签' }}</text><wd-icon name="arrow-down" size="23rpx" /></view></picker><button v-if="activeGroup || activeTag" @tap="activeGroup='';activeTag=''">清空</button></view>
      <view v-if="activeCollection !== null" class="collection-toolbar"><view><wd-icon name="folder" size="31rpx" /><text>{{ activeCollectionName }}</text></view><button @tap="openCollectionForm(true)"><wd-icon name="edit" size="26rpx" />管理合集</button></view>

      <scroll-view v-if="modelsStore.collections.length" class="collection-strip" scroll-x :show-scrollbar="false">
        <view class="collection-row">
          <button class="collection-chip" :class="{ active: activeCollection === null }" @tap="activeCollection = null"><wd-icon name="apps" size="30rpx" />未归类</button>
          <button v-for="collection in modelsStore.collections" :key="collection.id" class="collection-chip" :class="{ active: activeCollection === collection.id }" @tap="activeCollection = collection.id"><wd-icon name="folder" size="30rpx" />{{ collection.name }}<small>{{ collection.model_count || 0 }}</small></button>
        </view>
      </scroll-view>

      <view v-if="activeCollection === null && modelsStore.collections.length && !searchText" class="collection-grid">
        <view v-for="collection in modelsStore.collections" :key="collection.id" class="collection-card" @tap="activeCollection = collection.id">
          <view class="collection-preview">
            <image v-for="(model,index) in (collection.preview_models || []).slice(0,4)" :key="model.id" :src="modelThumbnail(model.latest_version)" mode="aspectFill" :class="`preview-${index}`" />
            <view v-if="!collection.preview_models?.length" class="collection-empty"><wd-icon name="folder" size="58rpx" /></view>
          </view>
          <view class="collection-copy"><text>{{ collection.name }}</text><small>{{ collection.model_count || 0 }} 个模型</small></view>
        </view>
      </view>

      <view class="model-grid">
        <view v-for="model in pagedModels" :key="model.id" class="model-card" :class="{ 'export-mode':exportMode, selected:selectedExportIds.includes(model.id) }" @tap="handleModelTap(model.id)" @longpress.stop="handleModelLongpress(model)">
          <view class="model-thumb">
            <image v-if="model.latest_version?.id" :src="modelThumbnail(model.latest_version)" mode="aspectFit" />
            <wd-icon v-else name="file" size="62rpx" />
            <text class="version-pill">V{{ model.latest_version?.version_no || 0 }}</text>
            <view v-if="exportMode" class="export-check"><wd-icon v-if="selectedExportIds.includes(model.id)" name="check" size="31rpx" /></view>
          </view>
          <view class="model-copy">
            <text class="model-name">{{ model.name }}</text>
            <view class="model-meta"><text>{{ materialLabel(model) }}</text><text>{{ model.latest_version?.nozzle?.diameter ? `${model.latest_version.nozzle.diameter}mm` : '未知口径' }}</text></view>
            <view class="model-foot"><small>{{ model.group_name || '未分组' }}</small><wd-icon name="arrow-right" size="28rpx" /></view>
          </view>
        </view>
      </view>
      <view v-if="pageCount > 1" class="pagination"><button :disabled="currentPage <= 1" @tap="currentPage--"><wd-icon name="arrow-left" size="26rpx" /></button><text>{{ currentPage }} / {{ pageCount }}</text><button :disabled="currentPage >= pageCount" @tap="currentPage++"><wd-icon name="arrow-right" size="26rpx" /></button></view>
      <view v-if="modelsStore.loading && !modelsStore.initialized" class="loading-state"><wd-loading color="#146c94" /><text>正在读取模型</text></view>
      <view v-else-if="!visibleModels.length" class="empty-state"><wd-icon name="inbox" size="72rpx" /><text>当前目录没有模型</text></view>
    </view>
    <view v-if="exportMode" class="export-footer"><view><strong>{{ selectedExportIds.length }}</strong><small>已选择</small></view><button :disabled="!selectedExportIds.length || exporting" @tap="exportModels(false)">导出选中</button><button class="all" :disabled="exporting" @tap="exportModels(true)">导出全部</button></view>
    <view v-if="createVisible" class="modal-mask" @tap="createVisible = false"><view class="create-sheet" @tap.stop><view class="sheet-head"><view><text>新建模型</text><text>创建后上传 .3mf 或 .gcode.3mf 版本</text></view><button @tap="createVisible = false"><wd-icon name="close" size="31rpx" /></button></view><view class="form-list"><view><text>模型名称</text><input v-model="createForm.name" maxlength="120" placeholder="例如 P1S 风道支架" /></view><view><text>分组（可选）</text><input v-model="createForm.group_name" placeholder="输入现有或新分组" /></view><view><text>标签（可选）</text><input v-model="createForm.tags" placeholder="多个标签用逗号分隔" /></view><view><text>模型合集（可选）</text><picker :range="['不加入合集',...modelsStore.collections.map(item=>item.name)]" :value="collectionIndex()" @change="changeCollection"><view class="picker-value">{{ createForm.collection_id ? modelsStore.collections.find(item=>item.id===createForm.collection_id)?.name : '不加入合集' }}<wd-icon name="arrow-down" size="25rpx" /></view></picker></view></view><button class="create-model" :loading="creating" @tap="createModel">创建模型</button></view></view>
    <view v-if="importVisible" class="modal-mask import-mask"><view class="import-sheet"><view class="sheet-head"><view><text>模型导入预览</text><text>{{ importFile?.name || '正在解析模型包' }}</text></view><button :disabled="importing" @tap="closeImport"><wd-icon name="close" size="31rpx" /></button></view><view v-if="importing && !importPreview" class="import-loading"><wd-loading color="#146c94" /><text>正在校验模型与版本去重信息</text></view><template v-else-if="importPreview"><view class="import-summary"><text>{{ importPreview.summary?.model_count || 0 }} 个模型</text><text>{{ importPreview.summary?.importable_version_count || 0 }} 个可导入版本</text><text>{{ importPreview.summary?.duplicate_version_count || 0 }} 个重复版本</text></view><scroll-view scroll-y class="import-list"><view v-for="(item,index) in importPreview.models || []" :key="index" class="import-card"><image v-if="item.thumbnail_data_url" :src="item.thumbnail_data_url" mode="aspectFit" /><view v-else class="import-placeholder"><wd-icon name="file" size="50rpx" /></view><view><view class="import-name"><text>{{ item.name || '未命名模型' }}</text><text :class="{ duplicate: !item.importable_version_count }">{{ item.status_label || '待导入' }}</text></view><text class="import-group">{{ item.group_name || '未分组' }}</text><view class="import-counts"><text>{{ item.version_count || 0 }} 个版本</text><text>{{ item.importable_version_count || 0 }} 个新增</text><text v-if="item.duplicate_version_count">{{ item.duplicate_version_count }} 个重复</text></view><text v-if="item.warnings?.length" class="import-warning">{{ item.warnings.join('；') }}</text></view></view></scroll-view><button class="confirm-import" :disabled="!importPreview.summary?.importable_version_count" :loading="importing" @tap="confirmImport">确认导入 {{ importPreview.summary?.importable_version_count || 0 }} 个版本</button></template></view></view>
    <view v-if="collectionVisible" class="modal-mask" @tap="collectionVisible=false"><view class="create-sheet" @tap.stop><view class="sheet-head"><view><text>{{ collectionForm.id ? '管理模型合集' : '新建模型合集' }}</text><text>一个模型只能属于一个合集</text></view><button @tap="collectionVisible=false"><wd-icon name="close" size="31rpx" /></button></view><view class="form-list"><view><text>合集名称</text><input v-model="collectionForm.name" maxlength="80" placeholder="例如 客户定制件" /></view><view><text>备注（可选）</text><textarea v-model="collectionForm.description" maxlength="300" placeholder="记录用途或归档说明" /></view></view><view class="collection-sheet-actions"><button v-if="collectionForm.id" class="delete" @tap="removeCollection">删除合集</button><button class="save" :loading="collectionSaving" @tap="saveCollection">保存合集</button></view></view></view>
    <view v-if="moveModel" class="modal-mask" @tap="moveModel=null"><view class="create-sheet" @tap.stop><view class="sheet-head"><view><text>调整模型合集</text><text>{{ moveModel.name }}</text></view><button @tap="moveModel=null"><wd-icon name="close" size="31rpx" /></button></view><view class="move-list"><button :class="{ active:!moveModel.collection_id }" @tap="setModelCollection(null)"><wd-icon name="apps" size="28rpx" />移出合集，回到未归类</button><button v-for="collection in modelsStore.collections" :key="collection.id" :class="{ active:moveModel.collection_id === collection.id }" @tap="setModelCollection(collection.id)"><wd-icon name="folder" size="28rpx" />{{ collection.name }}<small>{{ collection.model_count || 0 }} 个</small></button></view></view></view>
    <AppTabBar active="models" />
  </view>
</template>

<style lang="scss" scoped>
.models-content { padding:20rpx 24rpx 170rpx; }.search-bar { display:flex; align-items:center; gap:10rpx; min-height:82rpx; padding:10rpx 10rpx 10rpx 20rpx; border:1px solid #b9c6d2; border-radius:22rpx; background:#fff; box-shadow:0 8rpx 20rpx rgba(27,50,72,.07); }.search-bar input { min-width:80rpx; flex:1; font-size:23rpx; }.search-bar button { width:58rpx; height:58rpx; display:grid; place-items:center; flex:0 0 auto; margin:0; padding:0; border-radius:17rpx; background:#edf2f6; color:#475b6e; }.search-bar .search-submit { width:auto; padding:0 18rpx; border:1px solid #2b82a5; border-radius:18rpx; background:#dff3fa; color:#0c5e80; font-size:21rpx; font-weight:750; }.search-bar .create-submit{border-color:#d5ad4b;background:#fff2cf;color:#805b1c}
.collection-strip { margin:20rpx 0; }.collection-row { display:flex; gap:12rpx; white-space:nowrap; }.collection-chip { height:66rpx; display:flex; align-items:center; gap:9rpx; flex:0 0 auto; margin:0; padding:0 20rpx; border:1px solid #c0ccd7; border-radius:999rpx; background:#fff; color:#4b5e72; font-size:22rpx; }.collection-chip.active { border-color:#6eaec9; background:#dff3fa; color:#0c5e80; font-weight:750; }.collection-chip small { opacity:.7; }
.library-tools{display:flex;flex-wrap:wrap;justify-content:flex-end;gap:9rpx;margin-top:12rpx}.library-tools button{height:58rpx;display:flex;align-items:center;gap:7rpx;margin:0;padding:0 17rpx;border:1px solid #aebfcc;border-radius:999rpx;background:#d8e1ea;color:#3f566a;font-size:19rpx}.library-tools button:last-child{border-color:#d5ad4b;background:#fff2cf;color:#805b1c}.library-tools button.active{border-color:#d38945;background:#ffe5c7;color:#7b4518;font-weight:800}.model-filter-bar{display:grid;grid-template-columns:1fr 1fr auto;gap:8rpx;margin-top:13rpx}.model-filter-bar picker>view{height:61rpx;display:flex;align-items:center;gap:7rpx;padding:0 13rpx;border:1px solid #b5c4cf;border-radius:999rpx;background:#fff;color:#41576a}.model-filter-bar picker text{min-width:0;flex:1;overflow:hidden;font-size:18rpx;text-overflow:ellipsis;white-space:nowrap}.model-filter-bar>button{height:61rpx;margin:0;padding:0 14rpx;border:1px solid #c2ccd5;border-radius:999rpx;background:#e8edf1;color:#5a6c7d;font-size:18rpx}
.collection-grid { display:grid; grid-template-columns:repeat(2,1fr); gap:16rpx; margin-bottom:22rpx; }.collection-card { overflow:hidden; border:1px solid #b9c6d2; border-radius:23rpx; background:#fff; box-shadow:0 8rpx 20rpx rgba(27,50,72,.07); }.collection-preview { height:190rpx; display:grid; grid-template-columns:1fr 1fr; grid-template-rows:1fr 1fr; gap:4rpx; padding:4rpx; background:#d8e1ea; }.collection-preview image { width:100%; height:100%; border-radius:8rpx; background:#fff; }.collection-empty { grid-area:1/1/3/3; display:grid; place-items:center; color:#6e7f90; }.collection-copy { display:flex; align-items:center; justify-content:space-between; gap:8rpx; padding:16rpx; }.collection-copy text { min-width:0; overflow:hidden; font-size:24rpx; font-weight:750; text-overflow:ellipsis; white-space:nowrap; }.collection-copy small { flex:0 0 auto; color:#738292; font-size:19rpx; }
.sync-loading{min-height:430rpx;display:flex;align-items:center;justify-content:center;flex-direction:column;gap:14rpx;color:#6f8090}.sync-switch{display:flex;align-items:center;justify-content:space-between;gap:14rpx;margin-top:18rpx;padding:18rpx;border:1px solid #98c3d2;border-radius:19rpx;background:#e4f3f8}.sync-switch>view{display:flex;flex-direction:column;gap:4rpx}.sync-switch text{font-size:23rpx;font-weight:800;color:#16546b}.sync-switch small{color:#607789;font-size:18rpx}
.model-grid { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:16rpx; }.model-card { overflow:hidden; border:1px solid #b9c6d2; border-radius:23rpx; background:#fff; box-shadow:0 8rpx 20rpx rgba(27,50,72,.07); }.model-thumb { position:relative; height:220rpx; display:grid; place-items:center; background:#d8e1ea; color:#66788a; }.model-thumb image { width:100%; height:100%; }.version-pill { position:absolute; top:12rpx; right:12rpx; padding:6rpx 12rpx; border:1px solid rgba(255,255,255,.7); border-radius:999rpx; background:rgba(24,35,48,.78); color:#fff; font-size:18rpx; }.model-copy { padding:16rpx; }.model-name { display:block; overflow:hidden; color:#182635; font-size:25rpx; font-weight:800; text-overflow:ellipsis; white-space:nowrap; }.model-meta { display:flex; flex-wrap:wrap; gap:7rpx; margin-top:11rpx; }.model-meta text { padding:6rpx 10rpx; border-radius:999rpx; background:#e7eef4; color:#52677a; font-size:18rpx; }.model-foot { display:flex; align-items:center; justify-content:space-between; margin-top:13rpx; color:#708092; }.model-foot small { overflow:hidden; font-size:19rpx; text-overflow:ellipsis; white-space:nowrap; }
.model-card.export-mode{position:relative;border-color:#8ca6b8}.model-card.export-mode::after{content:"";position:absolute;z-index:2;inset:0;background:rgba(224,233,240,.36);pointer-events:none}.model-card.export-mode.selected{border:3rpx solid #1883aa;box-shadow:0 0 0 3rpx rgba(24,131,170,.14)}.export-check{position:absolute;z-index:4;top:12rpx;left:12rpx;width:50rpx;height:50rpx;display:grid;place-items:center;border:2rpx solid #fff;border-radius:50%;background:rgba(23,35,47,.74);color:#fff}.selected .export-check{background:#1684a9}.export-footer{position:fixed;z-index:60;right:20rpx;bottom:150rpx;left:20rpx;display:grid;grid-template-columns:95rpx 1fr 1fr;align-items:center;gap:9rpx;padding:12rpx;border:1px solid #9fb2c1;border-radius:27rpx;background:rgba(245,248,250,.97);box-shadow:0 15rpx 40rpx rgba(18,36,52,.22)}.export-footer>view{display:flex;align-items:center;flex-direction:column}.export-footer strong{font-size:28rpx}.export-footer small{color:#6f7f8e;font-size:16rpx}.export-footer button{height:68rpx;margin:0;border-radius:19rpx;background:#146c94;color:#fff;font-size:20rpx;font-weight:800}.export-footer button.all{border:1px solid #d1a843;background:#fff0c9;color:#745513}.export-footer button[disabled]{opacity:.45}
.loading-state,.empty-state { min-height:360rpx; display:flex; flex-direction:column; align-items:center; justify-content:center; gap:16rpx; color:#718194; font-size:23rpx; }
.modal-mask{position:fixed;z-index:100;inset:0;display:flex;align-items:flex-end;background:rgba(10,18,27,.56)}.create-sheet{width:100%;padding:25rpx 28rpx calc(34rpx + env(safe-area-inset-bottom));border-radius:32rpx 32rpx 0 0;background:#f5f8fa}.sheet-head{display:flex;align-items:center;justify-content:space-between}.sheet-head>view{min-width:0;display:flex;flex-direction:column;gap:4rpx}.sheet-head>view>text:first-child{font-size:30rpx;font-weight:850}.sheet-head>view>text:last-child{color:#6b7c8e;font-size:19rpx}.sheet-head>button{width:60rpx;height:60rpx;display:grid;place-items:center;margin:0;padding:0;border-radius:17rpx;background:#e4eaf0}.form-list>view{margin-top:15rpx;padding:15rpx 17rpx;border:1px solid #becbd5;border-radius:18rpx;background:#fff}.form-list>view>text{display:block;color:#52677a;font-size:19rpx}.form-list input,.picker-value{height:58rpx;display:flex;align-items:center;margin-top:5rpx;font-size:23rpx}.picker-value{justify-content:space-between;color:#263b4e}.create-model{width:100%;height:84rpx;margin-top:20rpx;border-radius:21rpx;background:#146c94;color:#fff;font-size:26rpx;font-weight:800}
.import-mask{align-items:stretch}.import-sheet{width:100%;display:flex;flex-direction:column;padding:calc(25rpx + env(safe-area-inset-top)) 24rpx calc(30rpx + env(safe-area-inset-bottom));background:#f5f8fa}.import-loading{flex:1;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:14rpx;color:#647689}.import-summary{display:grid;grid-template-columns:repeat(3,1fr);gap:8rpx;margin-top:18rpx}.import-summary text{padding:13rpx 7rpx;border-radius:16rpx;background:#d8e1ea;color:#435a6e;font-size:18rpx;text-align:center}.import-list{min-height:0;flex:1;margin-top:15rpx}.import-card{display:grid;grid-template-columns:135rpx 1fr;gap:13rpx;margin-bottom:12rpx;padding:12rpx;border:1px solid #bdc9d4;border-radius:19rpx;background:#fff}.import-card>image,.import-placeholder{width:135rpx;height:135rpx;border-radius:14rpx;background:#d8e1ea}.import-placeholder{display:grid;place-items:center;color:#687b8e}.import-card>view:last-child{min-width:0}.import-name{display:flex;align-items:center;justify-content:space-between;gap:9rpx}.import-name>text:first-child{min-width:0;overflow:hidden;font-size:22rpx;font-weight:800;text-overflow:ellipsis;white-space:nowrap}.import-name>text:last-child{flex:0 0 auto;padding:5rpx 8rpx;border-radius:999rpx;background:#dff5ed;color:#12634f;font-size:15rpx}.import-name>text.duplicate{background:#e8edf1;color:#778593}.import-group{display:block;margin-top:4rpx;color:#718194;font-size:17rpx}.import-counts{display:flex;flex-wrap:wrap;gap:5rpx;margin-top:9rpx}.import-counts text{padding:4rpx 7rpx;border-radius:999rpx;background:#eef3f7;color:#52677a;font-size:15rpx}.import-warning{display:block;margin-top:7rpx;color:#8a611d;font-size:16rpx}.confirm-import{width:100%;height:82rpx;margin-top:14rpx;border-radius:21rpx;background:#146c94;color:#fff;font-size:25rpx;font-weight:800}.confirm-import[disabled]{background:#d2d9df;color:#909ba5}
.collection-toolbar{display:flex;align-items:center;justify-content:space-between;gap:12rpx;margin-top:17rpx;padding:14rpx 16rpx;border:1px solid #9fbecb;border-radius:20rpx;background:#e4f3f8}.collection-toolbar>view{min-width:0;display:flex;align-items:center;gap:9rpx;color:#155f7a}.collection-toolbar text{overflow:hidden;font-size:23rpx;font-weight:800;text-overflow:ellipsis;white-space:nowrap}.collection-toolbar button{height:53rpx;display:flex;align-items:center;gap:6rpx;flex:0 0 auto;margin:0;padding:0 14rpx;border:1px solid #73abc0;border-radius:999rpx;background:#fff;color:#155f7a;font-size:18rpx}.form-list textarea{box-sizing:border-box;width:100%;height:130rpx;margin-top:9rpx;font-size:22rpx}.collection-sheet-actions{display:grid;grid-template-columns:1fr 2fr;gap:11rpx;margin-top:19rpx}.collection-sheet-actions button{height:79rpx;margin:0;border-radius:20rpx;font-size:22rpx;font-weight:800}.collection-sheet-actions .delete{border:1px solid #d77f88;background:#ffe7ea;color:#a52d3b}.collection-sheet-actions .save{background:#146c94;color:#fff}.move-list{display:grid;gap:10rpx;margin-top:19rpx}.move-list button{min-height:70rpx;display:flex;align-items:center;gap:10rpx;margin:0;padding:12rpx 16rpx;border:1px solid #b8c6d1;border-radius:18rpx;background:#fff;color:#3d5366;font-size:21rpx;text-align:left}.move-list button.active{border-color:#6baec8;background:#dff3fa;color:#0d607f;font-weight:800}.move-list small{margin-left:auto;color:#748494;font-size:17rpx}.pagination{display:flex;align-items:center;justify-content:center;gap:15rpx;margin-top:22rpx}.pagination button{width:62rpx;height:52rpx;display:grid;place-items:center;margin:0;padding:0;border:1px solid #9eb3c2;border-radius:999rpx;background:#d8e1ea;color:#2e5066}.pagination button[disabled]{opacity:.38}.pagination text{min-width:100rpx;padding:8rpx 15rpx;border:1px solid #bfd0da;border-radius:999rpx;background:#fff;color:#41576a;font-size:19rpx;font-weight:750;text-align:center}
@media (min-width:760px) { .models-content { max-width:1180px; margin:0 auto; }.model-grid { grid-template-columns:repeat(4,minmax(0,1fr)); }.collection-grid { grid-template-columns:repeat(4,1fr); } }
.dispatch-link { display:flex;align-items:center;justify-content:space-between;background:#e6f4f9;color:#145f7b;border:1px solid #bad6e3;border-radius:18rpx;font-size:26rpx;font-weight:750;line-height:74rpx;margin-bottom:16rpx; }
</style>

<script setup lang="ts">
import { computed, ref, onMounted } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import { labelOrigin, labelURL, qrImage, type Label } from '../printerLabels';

const props = defineProps<{ request: <T>(url: string, init?: RequestInit) => Promise<T> }>();
const key = 'bambuDeck.labels.origin';
const address = ref(localStorage.getItem(key) || labelOrigin(location.origin));
const origin = computed(() => labelOrigin(address.value));
const items = ref<Label[]>([]);
const filter = ref('');
const active = ref('');
const target = ref('');
const selected = ref<Label[]>([]);
const busy = ref(false);
const error = ref('');
const visible = computed(() => items.value.filter(row => `${row.group} ${row.name}`.toLowerCase().includes(filter.value.trim().toLowerCase())));
const current = computed(() => items.value.find(row => row.serial === active.value));
const url = computed(() => labelURL(origin.value, current.value?.code || ''));
const image = computed(() => qrImage(url.value));
const available = computed(() => items.value.filter(row => !row.code));
const printable = computed(() => selected.value.filter(row => row.code && !row.detached));
const missing = computed(() => selected.value.filter(row => !row.code));
const link = ref<HTMLInputElement>();
function focus(row: Label) { active.value = row.serial; target.value = ''; }
function save() {
  if (origin.value) localStorage.setItem(key, origin.value);
  else localStorage.removeItem(key);
}
async function load(change?: object, focusSerial = active.value) {
  if (busy.value) return;
  busy.value = true;
  try {
    const result = await props.request<{items: Label[]}>('/api/printer-labels', change ? {
      method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(change)
    } : undefined);
    error.value = '';
    items.value = result.items;
    selected.value = [];
    active.value = items.value.find(row => row.serial === focusSerial)?.serial || items.value[0]?.serial || '';
    target.value = '';
    if (change) ElMessage.success('标签已更新');
  } catch (e) { error.value = e instanceof Error ? e.message : '操作失败，请刷新后重试'; }
  finally { busy.value = false; }
}
onMounted(() => load());
function create(rows: Label[]) {
  if (rows.length) void load({ action:'create', serials:rows.map(row => row.serial) }, rows[0].serial);
}
async function change(action: 'move'|'revoke') {
  const row = current.value;
  const dest = available.value.find(item => item.serial === target.value);
  if (!row?.code || (action === 'move' && !dest)) return;
  const moving = action === 'move';
  const text = moving ? `原标签将打开「${dest?.name}」，请同步更换铭牌文字。` : `「${row.name}」的 NFC 和二维码将同时失效，无法恢复。`;
  try { await ElMessageBox.confirm(text, moving ? '确认换绑' : '确认作废', { type:'warning' }); } catch { return; }
  await load({action, code:row.code, previous:row.serial, serials:moving ? [dest!.serial] : []}, moving ? dest!.serial : row.serial);
}
async function copy() {
  try { await navigator.clipboard.writeText(url.value); }
  catch {
    link.value?.select();
    if (!document.execCommand('copy')) return ElMessage.info('请手动复制已选中的网址');
  }
  ElMessage.success('已复制 NFC 网址');
}
function printLabels(rows: Label[]) {
  const page = window.open('', '_blank');
  if (!page) return ElMessage.warning('请允许打开打印预览窗口');
  page.opener = null;
  const doc = page.document;
  doc.title = 'Bambu Deck · 设备标签';
  const style = doc.createElement('style');
  style.textContent = `body{font:14px sans-serif;margin:0}article{display:inline-flex;align-items:center;width:86mm;min-height:36mm;border:1px dashed #aaa;margin:1mm;break-inside:avoid;vertical-align:top}img{width:34mm;height:34mm}strong{font-size:18px}div{overflow-wrap:anywhere;padding:2mm}p{margin:5px 0}button{display:block;padding:10px;margin:10px}@media print{button{display:none}}`;
  doc.head.append(style);
  const button = doc.createElement('button');
  button.textContent = '打印或另存为 PDF'; button.onclick = () => page.print(); doc.body.append(button);
  for (const row of rows) {
    const card = doc.createElement('article'); const img = doc.createElement('img');
    img.src = qrImage(labelURL(origin.value,row.code));
    const caption = doc.createElement('div'); const name = doc.createElement('strong'); const group = doc.createElement('p');
    name.textContent = row.name; group.textContent = row.group || '未分组';
    caption.append(name,group,'Bambu Deck · 扫码查看'); card.append(img,caption); doc.body.append(card);
  }
}
</script>
<template>
  <div v-loading="busy" class="labels">
    <div class="origin"><strong>手机访问地址</strong><el-input v-model="address" placeholder="例如 http://192.168.1.100:8020" @change="save" /><el-button @click="load()">刷新</el-button></div>
    <small :class="{warn:!origin}">{{ origin ? '请先用手机验证地址。地址变更后需重新写卡和打印；换绑设备不用改网址。' : '请输入手机能访问的固定 HTTP(S) 地址，含端口，不带路径、账号或密码。不能用 localhost 或 127.0.0.1。' }}</small>
    <el-alert v-if="error" :title="error" type="error" :closable="false" />
    <div class="layout">
      <section>
        <div class="tools"><el-input v-model="filter" placeholder="搜索设备或分组" clearable/><el-button :disabled="!missing.length || !!error" @click="create(missing)">生成 {{ missing.length }} 张</el-button><el-button :disabled="!origin || !printable.length || !!error" @click="printLabels(printable)">打印 {{ printable.length }} 张</el-button></div>
        <el-table :data="visible" row-key="serial" height="min(430px, 49vh)" highlight-current-row :current-row-key="active" @row-click="focus" @selection-change="(rows: Label[]) => selected = rows">
          <el-table-column type="selection" width="42" />
          <el-table-column prop="name" label="设备" min-width="125" show-overflow-tooltip />
          <el-table-column prop="group" label="分组" min-width="88" show-overflow-tooltip />
          <el-table-column label="标签" width="94"><template #default="{ row }"><el-tag :type="row.detached ? 'warning' : row.code ? 'success' : 'info'">{{row.detached ? '待换绑' : row.code ? '已生成' : '未生成'}}</el-tag></template></el-table-column>
        </el-table>
      </section>
      <section v-if="current && !error" class="preview">
        <strong>{{current.name}}</strong><small>{{current.group}} · {{current.serial.slice(-4)}}</small>
        <el-button v-if="!current.code" type="primary" @click="create([current])">生成设备标签</el-button>
        <template v-else>
          <template v-if="!current.detached && url">
            <img :src="image" alt="设备二维码" width="150" height="150" />
            <input ref="link" :value="url" aria-label="NFC 写卡地址" readonly @focus="link?.select()" />
            <div><el-button type="primary" @click="copy">复制 NFC 网址</el-button><el-button @click="printLabels([current!])">打印标签</el-button></div>
            <a :href="image" :download="`BambuDeck-${current.code}.svg`">下载二维码 SVG</a>
            <small>在安卓写卡工具选择「网址 / URI」，粘贴后写入。碰一碰只打开设备页面，不会发出打印指令。</small>
          </template>
          <small v-else>{{current.detached ? '设备已移除，请换绑或作废。' : '请先设置手机访问地址。'}}</small>
          <div class="tools"><el-select v-model="target" placeholder="换到未贴标的设备" filterable><el-option v-for="item in available" :key="item.serial" :value="item.serial" :label="`${item.group} · ${item.name} · ${item.serial.slice(-4)}`" /></el-select><el-button :disabled="!target" @click="change('move')">换绑</el-button></div>
          <el-button link type="danger" @click="change('revoke')">作废当前标签</el-button>
        </template>
      </section>
    </div>
  </div>
</template>
<style scoped>
.labels,.preview {display:grid;gap:12px;min-width:0;overflow-wrap:anywhere}
.origin,.tools {display:flex;align-items:center;gap:8px;white-space:nowrap}
.tools {margin-bottom:6px;width:100%}.tools .el-button {margin:0}
.layout {display:grid;grid-template-columns:minmax(0,1.65fr) minmax(295px,1fr);gap:18px;max-height:65vh;overflow:auto}
.preview {align-content:start;justify-items:center;border:1px solid #d9e5ee;border-radius:14px;padding:16px;background:#f7fafc}
.preview strong {font-size:18px}.preview a {color:#1666a0}.preview input {width:100%;padding:7px;border:1px solid #ccd9e4;border-radius:6px;background:white;box-sizing:border-box}
small {line-height:1.5;color:#53687b}.warn{color:#a94a00}
@media(max-width:780px){.layout{grid-template-columns:minmax(0,1fr)}}
</style>

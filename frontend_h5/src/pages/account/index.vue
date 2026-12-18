<script setup lang="ts">
import { ref } from "vue";
import { onLoad } from "@dcloudio/uni-app";
import AppHeader from "../../components/AppHeader.vue";
import AppTabBar from "../../components/AppTabBar.vue";
import MaskedSerial from "../../components/MaskedSerial.vue";
import { apiBaseUrl, runtimePlatform, saveApiBaseUrl } from "../../platform/runtime";
import { cloudApi, dashboardApi, printerDebugApi } from "../../services/farm";
import { showError } from "../../services/http";
import { useAuthStore } from "../../stores/auth";
import { useDashboardStore } from "../../stores/dashboard";
import type { CloudAccount, CloudAccountPayload, CloudPrinter } from "../../types";

const auth = useAuthStore();
const dashboard = useDashboardStore();
const accounts = ref<CloudAccount[]>([]);
const loading = ref(false);
const switching = ref<string | number | null>(null);
const apiBase = ref(apiBaseUrl());
const loginVisible = ref(false);
const loginStep = ref<"account" | "code">("account");
const cloudAccount = ref("");
const cloudCode = ref("");
const cloudSession = ref<CloudAccountPayload["session"]>(null);
const cloudPrinters = ref<CloudPrinter[]>([]);
const selectedSerials = ref<string[]>([]);
const cloudRefreshing = ref(false);
const importing = ref(false);
const removingSerial = ref("");
const codeSending = ref(false);
const codeLoggingIn = ref(false);
const cloudRefreshedAt = ref("");
const cloudError = ref("");
const manualVisible = ref(false);
const manualSaving = ref(false);
const manualForm = ref({ serial:"", name:"", host:"", access_code:"", machine_group:"未分组" });
const aliasVisible = ref(false);
const aliasSaving = ref(false);
const aliasAccount = ref<CloudAccount | null>(null);
const aliasDraft = ref("");
const printerDebugEnabled = ref(false);
const printerDebugSaving = ref(false);
const printerDebugSerial = ref("");
const printerDebugLogs = ref<Array<Record<string, unknown>>>([]);
const printerDebugLoading = ref(false);

onLoad(async () => {
  try {
    if (!(await auth.check())) return uni.reLaunch({ url: "/pages/login/index" });
    await loadAccounts();
  } catch (error) { showError(error); }
});
async function loadAccounts() {
  loading.value = true;
  try {
    const [data, debug] = await Promise.all([cloudApi.accounts(), printerDebugApi.settings()]);
    applyCloudPayload(data);
    printerDebugEnabled.value = Boolean(debug.enabled);
  }
  catch (error) { showError(error, "读取云账号失败"); }
  finally { loading.value = false; }
}
async function togglePrinterDebug() {
  if (printerDebugSaving.value) return;
  printerDebugSaving.value = true;
  try {
    const data = await printerDebugApi.save(!printerDebugEnabled.value);
    printerDebugEnabled.value = Boolean(data.enabled);
    uni.showToast({ title: printerDebugEnabled.value ? "诊断已开启" : "诊断已关闭", icon:"success" });
  } catch (error) { showError(error, "保存诊断配置失败"); }
  finally { printerDebugSaving.value = false; }
}
async function choosePrinterDebugLogs() {
  const devices = cloudPrinters.value.filter((printer) => printer.imported);
  if (!devices.length) return uni.showToast({ title:"当前账号没有已导入打印机", icon:"none" });
  const result = await uni.showActionSheet({ itemList: devices.map((printer) => printer.cloud_name || printer.name || printer.serial) });
  const printer = devices[result.tapIndex];
  if (!printer) return;
  printerDebugSerial.value = printer.serial;
  printerDebugLoading.value = true;
  try {
    const data = await printerDebugApi.logs(printer.serial);
    printerDebugLogs.value = data.logs || [];
  } catch (error) { showError(error, "读取诊断日志失败"); }
  finally { printerDebugLoading.value = false; }
}
function copyPrinterDebugLogs() {
  if (!printerDebugLogs.value.length) return;
  uni.setClipboardData({ data:JSON.stringify({ serial:printerDebugSerial.value, logs:printerDebugLogs.value }, null, 2), success:() => uni.showToast({ title:"诊断 JSON 已复制", icon:"success" }) });
}
function applyCloudPayload(data: CloudAccountPayload) {
  accounts.value = data.accounts || data.cloud_accounts || [];
  cloudSession.value = data.session || null;
  if (data.cloud_printer_cache) {
    cloudPrinters.value = data.cloud_printer_cache.printers || [];
    cloudRefreshedAt.value = data.cloud_printer_cache.refreshed_at || "";
    cloudError.value = data.cloud_printer_cache.last_error || "";
    selectedSerials.value = cloudPrinters.value.filter((item) => !item.imported).map((item) => item.serial);
  }
}
async function switchAccount(account: CloudAccount) {
  if (account.active || account.uid == null || switching.value != null) return;
  const result = await uni.showModal({ title:"切换拓竹云账号", content:`切换到 ${account.username || account.uid} 后，群控页只展示该账号下打印机。`, confirmText:"切换" });
  if (!result.confirm) return;
  switching.value = account.uid;
  try { const data = await cloudApi.switchAccount(account.uid); applyCloudPayload(data); dashboard.setGroup("__all__"); await dashboard.load(); await loadCloudPrinters(); uni.showToast({ title:"账号已切换", icon:"success" }); }
  catch (error) { showError(error, "切换失败"); }
  finally { switching.value = null; }
}
function openAlias(account: CloudAccount) { aliasAccount.value = account; aliasDraft.value = account.display_name || account.username || ""; aliasVisible.value = true; }
async function saveAlias() {
  if (!aliasAccount.value?.uid || aliasSaving.value) return;
  aliasSaving.value = true;
  try { const data = await cloudApi.renameAccount(aliasAccount.value.uid, aliasDraft.value.trim()); applyCloudPayload(data); aliasVisible.value = false; await loadAccounts(); uni.showToast({ title:"账号备注已保存", icon:"success" }); }
  catch (error) { showError(error, "保存账号备注失败"); }
  finally { aliasSaving.value = false; }
}
function startCloudLogin() {
  loginStep.value = "account";
  cloudCode.value = "";
  loginVisible.value = true;
}
async function sendCloudCode() {
  const account = cloudAccount.value.trim();
  if (!account) return uni.showToast({ title:"请填写手机号或邮箱", icon:"none" });
  codeSending.value = true;
  try {
    await cloudApi.sendCode(account);
    loginStep.value = "code";
    uni.showToast({ title:"验证码已发送", icon:"success" });
  } catch (error) { showError(error, "验证码发送失败"); }
  finally { codeSending.value = false; }
}
async function loginCloud() {
  const account = cloudAccount.value.trim();
  const code = cloudCode.value.trim();
  if (!account || !code) return uni.showToast({ title:"请填写账号和验证码", icon:"none" });
  codeLoggingIn.value = true;
  try {
    const data = await cloudApi.loginCode(account, code);
    applyCloudPayload(data);
    loginVisible.value = false;
    loginStep.value = "account";
    await loadCloudPrinters();
    uni.showToast({ title:"拓竹云登录成功", icon:"success" });
  } catch (error) { showError(error, "拓竹云登录失败"); }
  finally { codeLoggingIn.value = false; }
}
async function loadCloudPrinters() {
  if (!cloudSession.value?.has_access_token) return startCloudLogin();
  cloudRefreshing.value = true;
  try {
    const data = await cloudApi.printers();
    cloudPrinters.value = data.printers || [];
    cloudRefreshedAt.value = data.refreshed_at || "";
    cloudError.value = data.last_error || data.error || "";
    selectedSerials.value = selectedSerials.value.filter((serial) => cloudPrinters.value.some((item) => item.serial === serial && !item.imported));
  } catch (error) { showError(error, "读取云端打印机失败"); }
  finally { cloudRefreshing.value = false; }
}
function toggleCloudPrinter(printer: CloudPrinter) {
  if (printer.imported) return;
  selectedSerials.value = selectedSerials.value.includes(printer.serial)
    ? selectedSerials.value.filter((serial) => serial !== printer.serial)
    : [...selectedSerials.value, printer.serial];
}
function toggleAllCloudPrinters() {
  const available = cloudPrinters.value.filter((item) => !item.imported).map((item) => item.serial);
  selectedSerials.value = available.length && available.every((serial) => selectedSerials.value.includes(serial)) ? [] : available;
}
async function importCloudPrinters(all = false) {
  const serials = all ? cloudPrinters.value.filter((item) => !item.imported).map((item) => item.serial) : selectedSerials.value;
  if (!serials.length) return uni.showToast({ title:"没有可导入的打印机", icon:"none" });
  importing.value = true;
  try {
    const data = await cloudApi.importSelected(serials);
    await loadCloudPrinters();
    await loadAccounts();
    await dashboard.load(true);
    uni.showToast({ title:`已导入 ${data.count || 0} 台`, icon:"success" });
  } catch (error) { showError(error, "导入失败"); }
  finally { importing.value = false; }
}
async function removeCloudPrinter(printer: CloudPrinter) {
  const name = printer.cloud_name || printer.name || printer.serial;
  const result = await uni.showModal({
    title:"移除打印机",
    content:`将「${name}」从当前拓竹云账号移除。只解除账号绑定，不会删除云端设备、本地设备记录或历史数据。`,
    confirmText:"解除绑定",
    confirmColor:"#bd3542"
  });
  if (!result.confirm || removingSerial.value) return;
  removingSerial.value = printer.serial;
  try {
    await cloudApi.unbindPrinter(printer.serial);
    selectedSerials.value = selectedSerials.value.filter((serial) => serial !== printer.serial);
    await loadCloudPrinters();
    await loadAccounts();
    await dashboard.load(true);
    uni.showToast({ title:"已从当前账号移除", icon:"success" });
  } catch (error) { showError(error, "移除打印机失败"); }
  finally { removingSerial.value = ""; }
}
function openManualPrinter() {
  manualForm.value = { serial:"", name:"", host:"", access_code:"", machine_group:"未分组" };
  manualVisible.value = true;
}
async function saveManualPrinter() {
  if (manualSaving.value) return;
  const values = {
    serial:manualForm.value.serial.trim().toUpperCase(),
    name:manualForm.value.name.trim(),
    host:manualForm.value.host.trim(),
    access_code:manualForm.value.access_code.trim(),
    machine_group:manualForm.value.machine_group.trim() || "未分组"
  };
  if (!values.serial || !values.name || !values.host || !values.access_code) return uni.showToast({ title:"请完整填写设备信息", icon:"none" });
  manualSaving.value = true;
  try {
    await dashboardApi.addManual(values);
    manualVisible.value = false;
    manualForm.value.access_code = "";
    await dashboard.load(true);
    await loadAccounts();
    uni.showToast({ title:"P1S 已添加", icon:"success" });
  } catch (error) { showError(error, "手动添加打印机失败"); }
  finally { manualSaving.value = false; }
}
function saveEndpoint() { saveApiBaseUrl(apiBase.value); uni.showToast({ title:"连接地址已保存", icon:"success" }); }
async function logout() { const result = await uni.showModal({ title:"退出系统", content:"需要重新输入系统账号和密码。", confirmText:"退出" }); if (!result.confirm) return; try { await auth.logout(); uni.reLaunch({ url:"/pages/login/index" }); } catch (error) { showError(error); } }
</script>

<template>
  <view class="account-page">
    <AppHeader title="账号与连接" :subtitle="auth.username || '系统用户'" :busy="loading" @refresh="loadAccounts" />
    <view class="account-content">
      <view class="identity-band"><image src="/static/bambu-deck-logo.png" mode="aspectFit" /><view><text>{{ auth.username || 'admin' }}</text><small>系统账号 · {{ runtimePlatform() }}</small></view><text class="session-pill">已登录</text></view>

      <view class="account-section">
        <view class="section-head"><view><text>拓竹云账号</text><small>中国区 · 登录状态会保存在本机</small></view><button class="text-action" @tap="startCloudLogin">{{ cloudSession ? '添加账号' : '登录' }}</button></view>
        <view v-if="cloudSession" class="cloud-session"><view><text>{{ cloudSession.display_name || cloudSession.username || '当前云账号' }}</text><small>{{ cloudSession.display_name ? `账号 ${cloudSession.username || '拓竹云'}` : '已保存登录状态，无需重复验证' }}</small></view><text class="active-pill">已连接</text></view>
        <view v-if="accounts.length" class="cloud-list">
          <view v-for="account in accounts" :key="String(account.uid)" class="cloud-row" :class="{ active: account.active }" @tap="switchAccount(account)">
            <view class="cloud-avatar">{{ (account.username || '云').slice(0,1).toUpperCase() }}</view>
            <view class="cloud-copy"><text>{{ account.display_name || account.username || `u_${account.uid}` }}</text><small>{{ account.display_name ? `账号 ${account.username || `u_${account.uid}`} · ` : '' }}已绑定 {{ account.printer_count || 0 }} 台打印机</small></view><button class="alias-button" @tap.stop="openAlias(account)">备注</button>
            <text v-if="account.active" class="active-pill">当前</text><wd-loading v-else-if="switching === account.uid" size="32rpx" /><wd-icon v-else name="arrow-right" size="30rpx" />
          </view>
        </view>
        <view v-else class="account-empty">尚未保存拓竹云账号</view>
      </view>

      <view v-if="cloudSession" class="account-section">
        <view class="section-head"><view><text>导入打印机</text><small>{{ cloudRefreshedAt ? `同步于 ${cloudRefreshedAt}` : '读取当前账号下的 P1S' }}</small></view><view class="head-actions"><button class="manual-add" @tap="openManualPrinter"><wd-icon name="add" size="27rpx" />手动添加</button><button @tap="loadCloudPrinters"><wd-loading v-if="cloudRefreshing" size="28rpx" /><wd-icon v-else name="refresh" size="30rpx" /></button></view></view>
        <view v-if="cloudError" class="cloud-warning">{{ cloudError }}</view>
        <view class="import-actions"><button @tap="toggleAllCloudPrinters">全选 / 取消</button><button :disabled="!selectedSerials.length || importing" class="primary" @tap="importCloudPrinters(false)">导入选中 {{ selectedSerials.length ? `(${selectedSerials.length})` : '' }}</button><button :disabled="importing" @tap="importCloudPrinters(true)">全部导入</button></view>
        <view v-if="cloudPrinters.length" class="printer-import-list">
          <view v-for="printer in cloudPrinters" :key="printer.serial" class="printer-import-card" :class="{ selected:selectedSerials.includes(printer.serial), imported:printer.imported }" @tap="toggleCloudPrinter(printer)">
            <view class="printer-illustration"><view class="printer-window"><i></i></view><small>P1S</small></view>
            <view class="printer-import-copy"><text>{{ printer.cloud_name || printer.name || '未命名打印机' }}</text><view class="cloud-device-meta"><small>{{ printer.model || 'P1S' }}</small><MaskedSerial :value="printer.serial" compact /></view><view><i :class="{ online:printer.online }"></i>{{ printer.online ? '在线' : '未知 / 离线' }}</view></view>
            <view class="check-circle"><wd-icon v-if="printer.imported || selectedSerials.includes(printer.serial)" name="check" size="25rpx" /></view>
            <text v-if="printer.imported" class="imported-pill">已导入</text>
            <button v-if="printer.imported" class="remove-printer-button" :disabled="removingSerial === printer.serial" @tap.stop="removeCloudPrinter(printer)">
              <wd-loading v-if="removingSerial === printer.serial" size="22rpx" />
              <text v-else>移除</text>
            </button>
          </view>
        </view>
        <view v-else-if="!cloudRefreshing" class="account-empty">暂未读取到云端打印机</view>
      </view>

      <view class="account-section debug-section">
        <view class="section-head"><view><text>打印机诊断模式</text><small>记录 API、MQTT、存储、摄像头和 AI 操作结果，不保存请求正文与凭据</small></view><switch :checked="printerDebugEnabled" :disabled="printerDebugSaving" color="#147d64" @change="togglePrinterDebug" /></view>
        <view class="debug-actions"><button :disabled="!printerDebugEnabled || printerDebugLoading" @tap="choosePrinterDebugLogs">{{ printerDebugLoading ? '读取中…' : '选择设备并读取日志' }}</button><button :disabled="!printerDebugLogs.length" @tap="copyPrinterDebugLogs">复制 JSON</button></view>
        <small v-if="printerDebugLogs.length" class="debug-count">{{ printerDebugSerial }} · {{ printerDebugLogs.length }} 条记录</small>
      </view>

      <view class="account-section">
        <view class="section-head"><view><text>后端连接</text><small>H5 同源可留空，小程序与 App 填写 HTTPS 地址</small></view></view>
        <view class="endpoint-row"><input v-model="apiBase" placeholder="https://farm.example.com" /><button @tap="saveEndpoint">保存</button></view>
      </view>

      <button class="logout-button" @tap="logout"><wd-icon name="logout" size="32rpx" /><text>退出系统登录</text></button>
    </view>
    <view v-if="loginVisible" class="modal-mask" @tap.self="loginVisible=false">
      <view class="login-sheet">
        <view class="login-sheet-head"><view><text>连接拓竹云</text><small>中国区短信验证码登录</small></view><button @tap="loginVisible=false"><wd-icon name="close" size="32rpx" /></button></view>
        <label><text>账号</text><input v-model="cloudAccount" :disabled="loginStep === 'code'" placeholder="手机号或邮箱" /></label>
        <label v-if="loginStep === 'code'"><text>短信验证码</text><input v-model="cloudCode" maxlength="8" type="number" placeholder="填写收到的验证码" /></label>
        <view class="sheet-actions"><button v-if="loginStep === 'code'" @tap="loginStep='account'">返回修改</button><button class="primary" :disabled="codeSending || codeLoggingIn" @tap="loginStep === 'account' ? sendCloudCode() : loginCloud()"><wd-loading v-if="codeSending || codeLoggingIn" size="27rpx" color="#fff" />{{ loginStep === 'account' ? '发送验证码' : '登录并读取打印机' }}</button></view>
      </view>
    </view>
    <view v-if="manualVisible" class="modal-mask" @tap.self="manualVisible=false">
      <view class="login-sheet manual-sheet">
        <view class="login-sheet-head"><view><text>手动添加 P1S</text><small>用于局域网设备或云列表未同步场景</small></view><button @tap="manualVisible=false"><wd-icon name="close" size="32rpx" /></button></view>
        <view class="manual-grid"><label><text>打印机名称</text><input v-model="manualForm.name" maxlength="80" placeholder="例如 北京一号机" /></label><label><text>设备序列号</text><input v-model="manualForm.serial" maxlength="32" placeholder="01P..." /></label><label><text>局域网 IP</text><input v-model="manualForm.host" maxlength="64" placeholder="192.168.1.100" /></label><label><text>Access Code</text><input v-model="manualForm.access_code" password maxlength="64" placeholder="仅提交到当前后端" /></label><label class="wide"><text>打印机分组</text><input v-model="manualForm.machine_group" maxlength="80" placeholder="未分组" /></label></view>
        <view class="manual-note"><wd-icon name="lock-on" size="27rpx" /><text>机型固定为 P1S；敏感字段不会保存在浏览器本地。</text></view>
        <view class="sheet-actions"><button @tap="manualVisible=false">取消</button><button class="primary" :loading="manualSaving" @tap="saveManualPrinter">添加打印机</button></view>
      </view>
    </view>
    <view v-if="aliasVisible && aliasAccount" class="modal-mask" @tap.self="aliasVisible=false"><view class="login-sheet"><view class="login-sheet-head"><view><text>账号备注</text><small>{{ aliasAccount.username || aliasAccount.uid }}</small></view><button @tap="aliasVisible=false"><wd-icon name="close" size="32rpx" /></button></view><label><text>导航与群控中显示的别名</text><input v-model="aliasDraft" maxlength="80" confirm-type="done" placeholder="例如 北京账号" @confirm="saveAlias" /></label><view class="sheet-actions"><button @tap="aliasVisible=false">取消</button><button class="primary" :loading="aliasSaving" @tap="saveAlias">保存备注</button></view></view></view>
    <AppTabBar active="account" />
  </view>
</template>

<style lang="scss" scoped>
.account-content { padding:20rpx 24rpx 170rpx; }.identity-band { display:flex; align-items:center; gap:18rpx; padding:24rpx; border:1px solid #aebdca; border-radius:25rpx; background:#172331; color:#fff; box-shadow:var(--farm-shadow); }.identity-band image { width:80rpx; height:80rpx; border-radius:20rpx; background:#101923; }.identity-band>view { min-width:0; flex:1; display:flex; flex-direction:column; gap:5rpx; }.identity-band>view text { font-size:29rpx; font-weight:800; }.identity-band small { color:#aebdca; font-size:20rpx; }.session-pill { padding:8rpx 14rpx; border-radius:999rpx; background:#dff5ed; color:#12634f; font-size:19rpx; font-weight:750; }
.account-section { margin-top:20rpx; padding:23rpx; border:1px solid #bdc9d5; border-radius:24rpx; background:#fff; box-shadow:0 8rpx 22rpx rgba(27,50,72,.07); }.section-head { display:flex; align-items:center; justify-content:space-between; gap:12rpx; }.section-head>view { min-width:0; display:flex; flex-direction:column; gap:5rpx; }.section-head text { font-size:27rpx; font-weight:800; }.section-head small { color:#6b7d8f; font-size:20rpx; }.section-head button { width:62rpx; height:62rpx; display:grid; place-items:center; margin:0; padding:0; border:1px solid #c2ced9; border-radius:18rpx; background:#eef3f7; }
.head-actions{display:flex!important;align-items:center;flex-direction:row!important;gap:8rpx!important;flex:0 0 auto}.head-actions .manual-add{width:auto;display:flex;padding:0 15rpx;border-radius:999rpx;color:#145f7b;font-size:18rpx;font-weight:750}
.section-head .text-action { width:auto; padding:0 20rpx; border-radius:999rpx; color:#0f6686; font-size:21rpx; font-weight:750; }.cloud-session { display:flex; align-items:center; justify-content:space-between; margin-top:16rpx; padding:18rpx; border:1px solid #91c5d7; border-radius:20rpx; background:#e5f5fa; }.cloud-session>view { display:flex; flex-direction:column; gap:4rpx; }.cloud-session text { font-size:24rpx; font-weight:800; }.cloud-session small { color:#587285; font-size:19rpx; }
.cloud-list { margin-top:16rpx; }.cloud-row { display:flex; align-items:center; gap:14rpx; padding:17rpx 8rpx; border-top:1px solid #e1e7ec; }.cloud-row:first-child { border-top:0; }.cloud-row.active { margin:6rpx 0; padding:17rpx 14rpx; border:1px solid #83b9cf; border-radius:19rpx; background:#dff3fa; }.cloud-avatar { width:64rpx; height:64rpx; display:grid; place-items:center; flex:0 0 auto; border-radius:19rpx; background:#2d485e; color:#fff; font-size:25rpx; font-weight:800; }.cloud-copy { min-width:0; flex:1; display:flex; flex-direction:column; gap:4rpx; }.cloud-copy text { overflow:hidden; font-size:24rpx; font-weight:750; text-overflow:ellipsis; white-space:nowrap; }.cloud-copy small { color:#6b7d8f; font-size:19rpx; }.alias-button{height:48rpx;flex:0 0 auto;margin:0;padding:0 10rpx;border:1px solid #9bb6c4;border-radius:999rpx;background:#eef5f8;color:#195f79;font-size:17rpx}.active-pill { padding:7rpx 13rpx; border-radius:999rpx; background:#147d64; color:#fff; font-size:18rpx; }.account-empty { padding:34rpx 0 12rpx; color:#798897; font-size:22rpx; text-align:center; }
.endpoint-row { display:flex; gap:12rpx; margin-top:18rpx; }.endpoint-row input { min-width:0; height:76rpx; flex:1; padding:0 18rpx; border:1px solid #bdc9d5; border-radius:18rpx; background:#eef3f7; font-size:22rpx; }.endpoint-row button { width:126rpx; height:76rpx; margin:0; padding:0; border-radius:18rpx; background:#146c94; color:#fff; font-size:22rpx; font-weight:750; }.logout-button { width:100%; height:82rpx; display:flex; align-items:center; justify-content:center; gap:12rpx; margin-top:26rpx; border:1px solid #e1a3aa; border-radius:21rpx; background:#ffe7ea; color:#a92e3c; font-size:24rpx; font-weight:750; }
.cloud-warning { margin-top:14rpx; padding:14rpx 17rpx; border:1px solid #e6bd72; border-radius:16rpx; background:#fff4dc; color:#825a12; font-size:19rpx; }.import-actions { display:flex; gap:10rpx; margin-top:16rpx; overflow-x:auto; }.import-actions button { height:62rpx; flex:0 0 auto; margin:0; padding:0 18rpx; border:1px solid #adbdca; border-radius:999rpx; background:#f1f5f8; color:#31495c; font-size:19rpx; font-weight:750; }.import-actions .primary,.sheet-actions .primary { border-color:#0c6d8e; background:#0c6d8e; color:#fff; }.import-actions button[disabled] { opacity:.45; }.printer-import-list { display:grid; gap:13rpx; margin-top:18rpx; }.printer-import-card { position:relative; display:grid; grid-template-columns:92rpx 1fr 42rpx; align-items:center; gap:14rpx; padding:16rpx; border:1px solid #c3ced8; border-radius:21rpx; background:#f7fafc; }.printer-import-card.selected { border-color:#1686a9; background:#e5f5fa; box-shadow:0 0 0 2rpx rgba(22,134,169,.13); }.printer-import-card.imported { opacity:.62; }.printer-illustration { height:86rpx; display:flex; align-items:center; justify-content:center; flex-direction:column; border-radius:15rpx; background:#1d2b38; color:#fff; }.printer-window { width:48rpx; height:48rpx; display:grid; place-items:center; border:2rpx solid #96a9b8; border-radius:4rpx; background:#0c151d; }.printer-window i { width:22rpx; height:18rpx; border:2rpx solid #f4bb3b; border-top:0; }.printer-illustration small { margin-top:3rpx; font-size:15rpx; }.printer-import-copy { min-width:0; display:flex; flex-direction:column; gap:4rpx; }.printer-import-copy>text { overflow:hidden; font-size:23rpx; font-weight:800; text-overflow:ellipsis; white-space:nowrap; }.printer-import-copy small { color:#637789; font-size:18rpx; }.printer-import-copy>view { display:flex; align-items:center; gap:7rpx; color:#667889; font-size:18rpx; }.printer-import-copy i { width:13rpx; height:13rpx; border-radius:50%; background:#8d9aa5; }.printer-import-copy i.online { background:#16a172; }.check-circle { width:36rpx; height:36rpx; display:grid; place-items:center; border:2rpx solid #9bacb9; border-radius:50%; color:#fff; }.selected .check-circle { border-color:#1485a8; background:#1485a8; }.imported-pill { position:absolute; top:8rpx; right:8rpx; padding:5rpx 9rpx; border-radius:999rpx; background:#dce5eb; color:#526676; font-size:15rpx; }.remove-printer-button { grid-column:2 / 4; justify-self:end; height:48rpx; margin:0; padding:0 16rpx; border:1px solid #e0a6ac; border-radius:14rpx; background:#fff0f1; color:#a52f3c; font-size:18rpx; font-weight:750; }
.cloud-device-meta{display:flex;align-items:center;gap:6rpx}
.debug-actions{display:flex;gap:10rpx;margin-top:15rpx}.debug-actions button{height:60rpx;margin:0;padding:0 16rpx;border:1px solid #b7c5d0;border-radius:14rpx;background:#f1f5f8;color:#365267;font-size:18rpx;font-weight:700}.debug-actions button[disabled]{opacity:.45}.debug-count{display:block;margin-top:10rpx;color:#66798a;font-size:18rpx}
.modal-mask { position:fixed; z-index:80; inset:0; display:flex; align-items:flex-end; background:rgba(8,17,25,.58); backdrop-filter:blur(6px); }.login-sheet { width:100%; padding:26rpx 25rpx calc(28rpx + env(safe-area-inset-bottom)); border:1px solid #9fb2c2; border-bottom:0; border-radius:32rpx 32rpx 0 0; background:#f7fafc; box-shadow:0 -20rpx 60rpx rgba(5,16,26,.25); }.login-sheet-head { display:flex; align-items:center; justify-content:space-between; margin-bottom:22rpx; }.login-sheet-head>view { display:flex; flex-direction:column; gap:4rpx; }.login-sheet-head text { font-size:30rpx; font-weight:850; }.login-sheet-head small { color:#6b7d8f; font-size:20rpx; }.login-sheet-head button { width:62rpx; height:62rpx; display:grid; place-items:center; margin:0; padding:0; border:1px solid #c4cfd9; border-radius:50%; background:#e7edf2; }.login-sheet label { display:block; margin-top:14rpx; }.login-sheet label>text { display:block; margin:0 0 8rpx 5rpx; color:#52697a; font-size:20rpx; font-weight:750; }.login-sheet input { box-sizing:border-box; width:100%; height:82rpx; padding:0 18rpx; border:1px solid #aebfcd; border-radius:19rpx; background:#fff; font-size:24rpx; }.sheet-actions { display:flex; justify-content:flex-end; gap:12rpx; margin-top:22rpx; }.sheet-actions button { min-width:150rpx; height:72rpx; display:flex; align-items:center; justify-content:center; gap:8rpx; margin:0; padding:0 19rpx; border:1px solid #adbdca; border-radius:999rpx; background:#eef3f7; font-size:21rpx; font-weight:800; }
.manual-sheet{max-height:88vh;overflow-y:auto}.manual-grid{display:grid;grid-template-columns:1fr 1fr;gap:0 13rpx}.manual-grid label.wide{grid-column:1/3}.manual-note{display:flex;align-items:center;gap:9rpx;margin-top:17rpx;padding:14rpx 16rpx;border:1px solid #b8cad5;border-radius:17rpx;background:#e7f2f7;color:#486274;font-size:18rpx}@media(max-width:390px){.manual-grid{grid-template-columns:1fr}.manual-grid label.wide{grid-column:auto}.head-actions .manual-add{width:62rpx;padding:0;font-size:0}.head-actions .manual-add :deep(.wd-icon){margin:0}}
</style>

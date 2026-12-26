<script setup>
import { ref, computed, onUnmounted } from 'vue'
const props = defineProps({ state:Object, request:Function })
const visible=ref(false), offer=ref(null), working=ref(''), error=ref('')
const preview=ref(false), digest=ref(''), destination=ref(''), savedPackage=ref(''), agreed=ref(false)
const progress=ref(null)
const ready=computed(()=>props.state.State==='stopped')
const current=computed(()=>props.state.Version || '')
const progressPercent=computed(()=>{
  const p=progress.value
  if (!p || typeof p.percent !== 'number' || p.percent < 0) return null
  return Math.max(0, Math.min(100, Math.round(p.percent)))
})
let progressTimer=null
function formatBytes(value) {
  const n=Number(value)||0
  if (n >= 1073741824) return `${(n/1073741824).toFixed(2)} GB`
  return `${(n/1048576).toFixed(1)} MB`
}
async function pollProgress() {
  try {
    const p=JSON.parse(await props.request('update-progress',{}))
    if (p && typeof p==='object') progress.value=p.action ? p : null
  } catch {}
}
function stopProgress() {
  if (progressTimer) { clearInterval(progressTimer); progressTimer=null }
}
function startProgress() {
  stopProgress()
  void pollProgress()
  progressTimer=setInterval(pollProgress,200)
}
async function run(action, label) {
  if (working.value) return
  error.value=''
  working.value=label
  const tracked=action==='update-download' || action==='update-install'
  if (tracked) { progress.value=null; startProgress() }
  if (action==='update') {
    offer.value=null; agreed.value=false; digest.value=''; destination.value=''; savedPackage.value=''
  }
  try {
    const result=await props.request(action,{tag:offer.value?.tag,preview:preview.value,confirm:agreed.value})
    if (action==='update') offer.value=JSON.parse(result)
    if (action==='update-download') {
      if (offer.value?.save_and_open) {
        if (result) savedPackage.value=result
      } else {
        digest.value=result
      }
    }
    if (action==='update-install') destination.value=result
  } catch (e) { error.value=e.message }
  finally {
    if (tracked) {
      await pollProgress()
      stopProgress()
      progress.value=null
    }
    working.value=''
  }
}
function check() { return run('update','正在读取版本清单…') }
function open() {
  visible.value=true
  if (!offer.value && !working.value) {
    preview.value=current.value.includes('-')
    check()
  }
}
onUnmounted(stopProgress)
</script>
<template>
  <button @click="open">{{ destination ? '新版已就绪' : digest ? '继续升级' : '检查更新' }}</button>
  <Teleport to="body">
    <div v-if="visible" class="veil">
      <div class="upgrade" role="dialog" aria-modal="true" aria-label="版本升级">
        <div class="row"><strong>版本升级</strong><div class="space"></div><button :disabled="!!working" @click="visible=false">关闭</button></div>
        <div class="muted">当前 v{{ current }} · {{ offer?.custom ? '自定义版本源（只检查）' : 'GitHub Releases · LuzhongMakes/bambu_deck' }}</div>
        <div v-if="!digest" class="row">
          <div class="segment"><button v-for="mode in [false,true]" :key="String(mode)" :aria-pressed="mode===preview" :disabled="!!working" @click="preview=mode; check()">{{mode?'包含预发布版':'仅正式版'}}</button></div>
          <div class="space"></div><button :disabled="!!working" @click="check">重新检查</button>
        </div>
        <template v-if="offer">
          <div class="row"><strong>{{ offer.newer ? `发现新版本 ${offer.tag}` : '该渠道暂无更高版本' }}</strong><span v-if="offer.preview" class="badge">预发布</span><div class="space"></div><button v-if="!offer.custom" :disabled="!!working" @click="run('update-release','打开发布页…')">查看发布页</button></div>
          <div v-if="offer.newer && offer.notes && !digest" class="notes">{{ offer.notes }}</div>
          <div v-if="offer.problem" class="warning">{{ offer.problem }}</div>
          <template v-else-if="offer.newer">
            <div class="muted">{{offer.filename}} · {{(offer.size / 1048576).toFixed(1)}} MB</div>
            <template v-if="offer.save_and_open">
              <template v-if="savedPackage">
                <strong>安装包已保存并自动打开</strong>
                <div class="notes">{{savedPackage}}</div>
                <div class="install-guide">
                  <div class="guide-title">请按以下步骤完成更新</div>
                  <ol>
                    <li>在菜单栏托盘选择「停止服务并退出」，完全关闭当前 Bambu Deck。</li>
                    <li>在已打开的 DMG 窗口中，把 <code>BambuDeckLauncher.app</code> 拖到右侧的 <code>Applications</code> 文件夹。</li>
                    <li>如果提示应用已存在，选择「替换」；完成后从「应用程序」重新打开 Bambu Deck。</li>
                  </ol>
                  <small>安装版数据保存在 ~/Library/Application Support/Bambu Deck，替换应用不会修改数据。</small>
                </div>
                <div class="row package-actions">
                  <button :disabled="!!working" @click="run('update-folder','正在打开安装包位置…')">打开所在目录</button>
                  <button :disabled="!!working" @click="run('update-download','正在重新保存并打开…')">重新保存</button>
                </div>
              </template>
              <template v-else>
                <div>点击后会弹出保存位置选择窗口。下载并校验完成后会自动打开 DMG 安装镜像，请先退出旧版应用，再把应用拖拽到 Applications。</div>
                <button class="green" :disabled="!!working" @click="run('update-download','正在准备保存安装包…')">下载并保存安装包</button>
              </template>
            </template>
            <template v-else-if="destination">
              <strong>{{ offer.installed ? '新版已准备好，旧版已备份' : '新版已准备好，旧版保留在原处' }}</strong>
              <div class="notes">{{destination}}</div>
              <div v-if="offer.installed">请从托盘退出旧启动器，再打开新版应用。原应用已保存在应用目录的备份中，数据目录保持不变。</div>
              <div v-else>请从托盘退出旧启动器，再打开新目录中的程序。不要同时启动两版。回退时使用原目录，两个目录的数据不会自动同步。</div>
              <button class="green" :disabled="!!working" @click="run('update-folder','打开新版位置…')">{{ offer.installed ? '打开应用目录' : '打开新版目录' }}</button>
            </template>
            <template v-else-if="digest">
              <div class="hash">已核对 SHA-256 · {{digest}}</div>
              <div v-if="!ready" class="warning">先确认下发队列和切片任务已结束。关闭此窗口，在控制台停止服务后点击「继续升级」。下载会保留至退出启动器。</div>
              <template v-else>
                <div>将在原安装目录旁完整解压，复制 data 和 logs（含账号配置），不会覆盖或启动程序。请预留足够空间，不要把新目录对外分享。</div>
                <label><input type="checkbox" v-model="agreed" :disabled="!!working"/>我已备份，并同意在本机新目录复制数据和日志</label>
                <button class="green" :disabled="!!working || !agreed" @click="run('update-install','正在复核、解压并复制本机数据…')">在新目录安装</button>
              </template>
              <button :disabled="!!working" @click="check">放弃下载并重新检查</button>
            </template>
            <template v-else>
              <div>仅从项目发布页下载对应平台的 ZIP，校验通过后再确认安装。下载不会停止服务。</div>
              <button class="green" :disabled="!!working" @click="run('update-download','正在下载并校验 SHA-256…')">下载并校验</button>
            </template>
          </template>
        </template>
        <div
          v-if="working && progress && progress.action && progress.label"
          class="progress"
          :class="{ indeterminate: progressPercent === null }"
          role="progressbar"
          aria-valuemin="0"
          aria-valuemax="100"
          :aria-valuenow="progressPercent === null ? undefined : progressPercent"
        >
          <div class="progress-head">
            <span class="progress-title">{{ progress.label }}</span>
            <span v-if="progressPercent !== null">{{ progressPercent }}%</span>
          </div>
          <div class="progress-track"><div class="progress-fill" :style="progressPercent !== null ? { width: progressPercent + '%' } : {}"></div></div>
          <div v-if="progress.total > 0" class="progress-detail">{{ formatBytes(progress.current) }} / {{ formatBytes(progress.total) }}</div>
        </div>
        <div v-if="working && !(progress && progress.action && progress.label)" role="status">{{ working }}</div>
        <div v-if="error" role="alert" class="warning">{{error}}</div>
      </div>
    </div>
  </Teleport>
</template>
<style scoped>
.veil{position:fixed;inset:0;z-index:10;display:grid;place-items:center;background:#10221b66}
.upgrade{width:min(520px,92vw);background:white;border-radius:14px;box-shadow:0 18px 55px #10221b33;max-height:94vh;overflow:auto;display:grid;gap:13px;padding:22px;font-size:14px;line-height:1.55;overflow-wrap:anywhere}
.upgrade strong{font-size:17px}.muted{color:#526860;font-size:13px}.notes,.warning,.hash{padding:10px 12px;border-radius:7px;user-select:text}
.notes{white-space:pre-wrap;max-height:144px;overflow:auto;background:#f0f4f3}.warning{background:#fff2d9;color:#875316}.hash,.badge{background:#e3f6eb;color:#086742;font-size:12px}.badge{padding:2px 6px;border-radius:5px}
label{margin:0;cursor:pointer}input[type=checkbox]{width:16px;height:16px;accent-color:#087b50}
.progress{display:grid;gap:7px;padding:11px 12px;border:1px solid #cfe0d8;border-radius:8px;background:#f2f8f5}
.progress-head{display:flex;align-items:center;justify-content:space-between;gap:10px;font-size:13px;color:#173c2f}
.progress-title{min-width:0;font-weight:800;overflow-wrap:anywhere}.progress-head>span:last-child{flex:none;color:#087348;font-weight:800;font-variant-numeric:tabular-nums}
.progress-track{height:8px;overflow:hidden;border-radius:999px;background:#d9e8e1}
.progress-fill{width:0;height:100%;border-radius:inherit;background:linear-gradient(90deg,#087b50,#0ea5e9);transition:width .18s ease}
.progress.indeterminate .progress-fill{width:35%;animation:update-indeterminate 1.1s ease-in-out infinite}
.progress-detail{color:#5d746a;font-size:12px;font-variant-numeric:tabular-nums}
@keyframes update-indeterminate{0%{transform:translateX(-120%)}100%{transform:translateX(320%)}}
.install-guide{display:grid;gap:8px;padding:12px;border:1px solid #cfe0d8;border-radius:8px;background:#f2f8f5}
.guide-title{color:#173c2f;font-weight:800}.install-guide ol{display:grid;gap:6px;margin:0;padding-left:20px}
.install-guide li{color:#27463a;font-size:13px;line-height:1.5}.install-guide small{color:#5d746a;font-size:12px;line-height:1.5}
.install-guide code{padding:1px 5px;border-radius:4px;background:#e2eee8;color:#173c2f;font:12px Menlo,Consolas,monospace;overflow-wrap:anywhere}
.package-actions{flex-wrap:wrap;justify-content:flex-start;gap:8px}
</style>

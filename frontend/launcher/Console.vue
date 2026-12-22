<script setup>
import ReleaseUpdate from './ReleaseUpdate.vue'
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { Connection, CopyDocument, Delete, FolderOpened, Link, Monitor, Refresh, SwitchButton, VideoPause, VideoPlay } from '@element-plus/icons-vue'

const status = { starting: '启动中', running: '运行中', stopped: '已停止', stopping: '停止中', failed: '启动失败' }
const state = ref({}), form = ref(null), busy = ref(false), message = ref(''), fault = ref('')
const output = ref(null), lines = ref([]), paused = ref(false)
const running = computed(() => state.value.State === 'running')
const pending = computed(() => busy.value || ['starting','stopping'].includes(state.value.State))
const changed = computed(() => form.value && (form.value.Mode !== state.value.Network.Mode || form.value.Port !== state.value.Network.Port))
function submitNetwork() {
  if (!form.value || pending.value) return
  if (changed.value) return act('apply', { ...form.value })
  if (!running.value) return act('start')
}
const elapsed = computed(() => {
  const t = state.value.Uptime || 0
  return [Math.floor(t/3600), Math.floor(t/60)%60, t%60].map(n=>String(n).padStart(2,'0')).join(':')
})
let revision = -1, cleared = 0, timer, noticeTimer, disposed = false
async function request(path, data) {
  const res = await fetch('/control/'+path, { method:'POST',headers:{'X-Bambu-Deck':'launcher','Content-Type':'application/json'},body:JSON.stringify(data) })
  const text = await res.text()
  if (!res.ok) throw new Error(text || `操作失败 (${res.status})`)
  return text
}
async function poll() {
  try {
    const s = JSON.parse(await request('state?rev='+revision))
    state.value = s
    fault.value = ''
    if (!form.value) form.value = {...s.Network}
    if (!paused.value && s.Lines) {
      const box = output.value
      const follow = !box || box.scrollHeight - box.scrollTop - box.clientHeight < 35
      revision = s.Revision
      lines.value = s.Lines.slice(Math.max(0, s.Lines.length - (revision - cleared)))
      await nextTick()
      if (follow && box) box.scrollTop = box.scrollHeight
    }
  } catch(e) { fault.value = `控制台连接异常：${e.message}` }
  finally { if (!disposed) timer = setTimeout(poll, 800) }
}
async function act(name, data) {
  const control = ['start','stop','restart','apply'].includes(name)
  if (control) busy.value = true
  try {
    message.value = (await request(name,data)) || (name==='copy'?'已复制日志':'')
  } catch(e) { message.value = e.message }
  finally {
    if (control) busy.value = false
    clearTimeout(noticeTimer)
    noticeTimer = setTimeout(()=>message.value='',5000)
  }
}
onMounted(poll)
onUnmounted(()=>{disposed=true;clearTimeout(timer);clearTimeout(noticeTimer)})
</script>

<template>
  <header>
    <img :src="'/favicon.png'" alt="" width="32" height="32" />
    <strong>Bambu Deck</strong><span class="divider"></span>服务控制台
    <div class="space"></div>
    <button @click="act('data')"><FolderOpened/>数据目录</button>
    <button @click="act('logs')"><FolderOpened/>日志目录</button>
  </header>
  <main>
    <section class="summary">
      <div class="space">
        <div class="row"><b :class="state.State">{{ status[state.State] || '连接中' }}</b><span v-if="running" class="time">{{ elapsed }}</span></div>
        <div class="address">{{ running && state.Address ? `http://${state.Address}/ui` : '本地管理服务' }}</div>
      </div>
      <button v-if="running" class="stop" :disabled="pending" @click="act('stop')"><SwitchButton/>停止</button>
      <button v-else type="submit" form="network" :disabled="pending || !form" class="green"><VideoPlay/>启动服务</button>
      <button v-if="running && changed" type="submit" form="network" :disabled="pending"><Refresh/>应用并重启</button>
      <button v-else-if="running" :disabled="pending" @click="act('restart')"><Refresh/>重启</button>
      <button class="green" :disabled="pending || !running" @click="act('open')"><Link/>打开管理页面</button>
    </section>
    <p v-if="fault || state.Error" role="alert">{{ fault || state.Error }}</p>
    <form v-if="form" id="network" @submit.prevent="submitNetwork">
      访问范围
      <div class="segment">
        <button type="button" :aria-pressed="form.Mode==='local'" @click="form.Mode='local'"><Monitor/>仅本机</button>
        <button type="button" :aria-pressed="form.Mode==='lan'" @click="form.Mode='lan'"><Connection/>局域网</button>
      </div>
      <label>端口 <input v-model.number="form.Port" type="number" required min="1" max="65535"/></label>
      <div class="space"></div>
      <small v-if="changed" role="status">{{ running ? '重启后生效' : '启动时自动保存并应用' }}</small>
    </form>
    <div class="row tools">
      <strong>运行日志</strong><small v-if="paused">已暂停显示</small><div class="space"></div>
      <button @click="paused=!paused"><VideoPlay v-if="paused"/><VideoPause v-else/>{{ paused?'继续':'暂停' }}</button>
      <button :disabled="!lines.length" @click="act('copy',lines.join('\n'))"><CopyDocument/>复制</button>
      <button :disabled="!lines.length" title="仅清空当前窗口" @click="cleared=state.Revision;lines=[]"><Delete/>清空</button>
    </div>
    <pre ref="output" tabindex="0"><span v-if="!lines.length">暂无日志</span>{{ lines.join('\n') }}</pre>
  </main>
  <footer><span>v{{ state.Version || '...' }}</span><span v-if="state.Built">构建于 {{ new Date(state.Built).toLocaleString('zh-CN') }}</span><div class="space"></div><ReleaseUpdate :request="request" :state="state" /></footer>
  <aside v-if="message" role="status" @click="message=''">{{ message }}</aside>
</template>

<style>
*{box-sizing:border-box;letter-spacing:0}
body{margin:0;color:#263431;background:#f5f7f7;font:14px -apple-system,BlinkMacSystemFont,"Microsoft YaHei",sans-serif}
#app{height:100vh;display:flex;flex-direction:column}
header,footer,.row,.summary,form,button,.segment,label{display:flex;align-items:center;gap:10px}
header,footer{background:white;padding:0 24px;flex:none}
header{height:64px;border-bottom:1px solid #dce3e1;color:#566660}
header strong{font-size:19px;color:#15251e}
.divider{height:17px;width:1px;background:#dce3e1;margin:0 4px}
.space{flex:1}
button,input{font:inherit;font-size:13px;padding:0 12px;height:34px;color:inherit;background:white;border:1px solid #d4ddda;border-radius:6px;gap:6px}
button{cursor:pointer;white-space:nowrap;justify-content:center}
button:hover:not(:disabled){background:#e9f4ef;color:#087348}
button:disabled{opacity:.48;cursor:default}
svg{width:16px;height:16px}
button.green:not(:disabled){color:white;background:#087b50;border-color:#087b50}
button.green:hover:not(:disabled){background:#056741}
.stop,.failed,p{color:#b73a32}
main{display:flex;flex-direction:column;padding:0 24px 16px;flex:1;min-height:0}
.summary{padding:20px 0}
b{font-size:20px;display:flex;align-items:center;gap:10px}
b:before{content:'';width:10px;height:10px;border-radius:50%;background:#99a5a0;box-shadow:0 0 0 4px #e6eae9;margin-left:4px}
b.running:before{background:#12975b;box-shadow:0 0 0 4px #d5f2e5}
b.failed:before{background:#c44;box-shadow:0 0 0 4px #f6dedb}
.time,.address{font:13px Menlo,Consolas,monospace;color:#576862}
.address{margin-top:7px;user-select:all}
p{margin:0 0 12px;max-height:52px;overflow:auto;overflow-wrap:anywhere}
form{border-block:1px solid #dce3e1;padding:12px 0;font-size:13px}
.segment{gap:0;background:#e5ebe9;padding:3px;border-radius:7px}
.segment button{height:29px;background:transparent;border:0}
.segment [aria-pressed=true]{background:white;color:#087348;box-shadow:0 1px 3px #13261b20;font-weight:600}
label{margin-left:10px}input{width:88px}
.tools{padding:10px 0 7px;gap:4px}
.tools button,footer button{border:0;background:none;padding:0 8px}
small{color:#99621c;margin-left:8px}
pre{flex:1;overflow:auto;margin:0;padding:14px 16px;color:#d5e2de;background:#182321;border-radius:7px;font:12px/1.75 Menlo,Consolas,monospace;white-space:pre-wrap;overflow-wrap:anywhere;user-select:text}
pre span{color:#93a8a0}
footer{font-size:12px;color:#697671;height:42px;border-top:1px solid #dce3e1}
footer button{color:#087348}
aside{position:fixed;bottom:54px;left:50%;transform:translateX(-50%);padding:10px 18px;border-radius:6px;background:white;box-shadow:0 3px 16px #0003;overflow-wrap:anywhere}
@media(max-width:730px){header,main,footer{padding-inline:16px}button{padding-inline:8px}.address{font-size:12px}}
</style>

<script setup lang="ts">
import { ref, onUnmounted } from 'vue';
import { Bell, Refresh } from '@element-plus/icons-vue';
import { ElMessage } from 'element-plus';

type Row = {id:string;event:string;created_at:string;attempts:number;state:string;result:string};
const visible=ref(false),busy=ref(false),ready=ref(false),error=ref(''),host=ref(''),hasSecret=ref(false);
const form=ref({enabled:false,endpoint:'',secret:'',completion:true,faults:true,clear_secret:false,clear_endpoint:false});
const history=ref<Row[]>([]);
const names:Record<string,string>={'webhook.test':'测试','print.completed':'打印完成','printer.error':'设备报错'};
const states:Record<string,string>={pending:'等待投递',cancelled:'已取消',sent:'已送达',failed:'失败'};
let timer:number|undefined;
function stop(){window.clearTimeout(timer)}
onUnmounted(stop);
async function request(method='GET') {
  const res=await fetch('/api/webhook',{method,headers:{'X-Bambu-Deck':'webhook','Content-Type':'application/json'},cache:'no-store',body:method==='PUT'?JSON.stringify(form.value):undefined});
  const data=await res.json();if(!res.ok||!data.ok)throw new Error(data.detail||data.error||'通知服务不可用');return data;
}
async function load(init=false){
  stop();error.value='';
  try{const data=await request();if(!visible.value)return;
    if(init){form.value={...data.config,endpoint:'',secret:'',clear_endpoint:false,clear_secret:false};host.value=data.host;hasSecret.value=data.has_secret;ready.value=true}
    history.value=data.history;
    if(history.value.some(r=>r.state==='pending'))timer=window.setTimeout(()=>load(),3000);
  }catch(e){error.value=(e as Error).message}
}
function open(){visible.value=true;ready.value=false;history.value=[];void load(true)}
async function submit(test=false){
  busy.value=true;error.value='';stop();
  try{await request(test?'POST':'PUT');ElMessage.success(test?'测试已排队，请查看投递记录':'通知设置已保存');await load(!test)}
  catch(e){error.value=(e as Error).message}finally{busy.value=false}
}
</script>
<template>
  <el-button round plain :icon="Bell" @click="open">事件通知</el-button>
  <el-dialog v-model="visible" title="事件通知 · Webhook" append-to-body width="min(590px,94vw)" top="6vh" :close-on-click-modal="false" @closed="stop();form.endpoint='';form.secret=''">
    <el-alert v-if="error" :title="error" type="error" :closable="false" />
    <div v-if="ready" class="hook-content">
      <div class="hook-row"><strong>自动发送通知</strong><el-switch v-model="form.enabled" aria-label="自动发送通知" :disabled="form.clear_endpoint" /></div>
      <p>后台将所有已接入设备的事件以 JSON 发到同一地址，包含设备名、任务名和错误码。接收服务负责转发到微信或其他渠道。</p>
      <div><el-checkbox v-model="form.completion">打印完成</el-checkbox><el-checkbox v-model="form.faults">设备报错（含 HMS）</el-checkbox></div>
      <label>回调地址 {{host ? '· 已保存 '+host : ''}}</label>
      <el-input v-model="form.endpoint" :disabled="form.clear_endpoint" type="password" show-password autocomplete="off" :placeholder="host?'留空保留已保存地址':'https://example.com/hooks/print'" aria-label="回调地址" />
      <label>签名密钥（可选）</label>
      <el-input v-model="form.secret" type="password" show-password autocomplete="new-password" :disabled="form.clear_secret||form.clear_endpoint" :placeholder="hasSecret?'已配置，留空保留':'双方约定的 HMAC-SHA256 密钥'" aria-label="签名密钥" />
      <div v-if="host"><el-checkbox v-if="hasSecret" v-model="form.clear_secret">清除密钥</el-checkbox><el-checkbox v-model="form.clear_endpoint">移除地址并停用</el-checkbox></div>
      <p>先保存再测试。关闭或更换地址、密钥会取消待发事件。接收端返回 HTTP 2xx 表示送达。</p>
      <div class="hook-row"><strong>最近投递</strong><el-button :icon="Refresh" text @click="load()">刷新记录</el-button></div>
      <p v-if="!history.length">暂无投递记录</p>
      <div v-for="item in history" :key="item.id" class="hook-row delivery" :title="item.id"><span>{{new Date(item.created_at).toLocaleString()}} · {{names[item.event]}}</span><span>{{item.result || '待发送'}} · {{item.attempts}} 次</span><el-tag :type="item.state==='sent'?'success':item.state==='failed'?'danger':'info'">{{states[item.state]}}</el-tag></div>
    </div>
    <template #footer><el-button :disabled="!ready||!host||!!form.endpoint||!!form.secret||form.clear_endpoint||form.clear_secret||busy" @click="submit(true)">发送测试</el-button><el-button type="primary" :loading="busy" :disabled="!ready" @click="submit()">保存设置</el-button></template>
  </el-dialog>
</template>
<style scoped>
.hook-content{display:grid;gap:10px;max-height:65vh;overflow:auto;padding-right:6px;line-height:1.6}
.hook-content p{margin:0;color:var(--el-text-color-regular)}
.hook-row{display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap}
.delivery{font-size:13px;border-top:1px solid var(--el-border-color-lighter);padding-top:8px}
</style>

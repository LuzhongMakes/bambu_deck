<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue';
import { ElMessage } from 'element-plus';
import { queueFeed, queueState, queueCreated, queueMode, queueSummary, itemState, canStop, inQueue, type QueueJob, type QueueResponse } from '../dispatchQueue';

const props = defineProps<{ load: () => Promise<QueueResponse>; cancel: (id: number) => Promise<unknown>; focus: number }>();
const jobs = ref<QueueJob[]>([]);
const expanded = ref<number[]>([]);
const error = ref('');
const busy = ref(0);
const loaded = ref(false);
const feed = queueFeed(props.load, next => {
  if (!loaded.value) expanded.value = [props.focus || next.find(inQueue)?.id || next[0]?.id || 0];
  jobs.value = next;
  loaded.value = true;
  error.value = '';
}, message => { error.value = message; });
let mounted = true;
onMounted(feed.refresh);
onBeforeUnmount(() => { mounted = false; feed.stop(); });
async function stop(id: number) {
  if (busy.value) return;
  busy.value = id;
  try { await props.cancel(id); }
  catch (e) { ElMessage.error(e instanceof Error ? e.message : '停止失败'); }
  finally { busy.value = 0; if (mounted) void feed.refresh(); }
}
</script>
<template>
  <div class="queue-head">
    <strong>进行中 {{ jobs.filter(inQueue).length }} 批</strong>
    <el-button text type="primary" @click="feed.refresh">刷新</el-button>
  </div>
  <p>按提交顺序执行，关闭页面后继续。停止只影响该批尚未开始处理的设备。</p>
  <el-alert v-if="error" :title="error + '，显示的是上次读取结果'" type="warning" :closable="false" />
  <el-empty v-else-if="!jobs.length" :description="loaded ? '暂无后台下发记录' : '正在读取队列'" />
  <el-collapse v-model="expanded">
    <el-collapse-item v-for="job in jobs" :key="job.id" :name="job.id">
      <template #title>
        <div class="queue-copy">
          <strong>#{{ job.id }} · {{ job.model_name }}</strong>
          <small>{{ queueMode(job) }}</small>
          <span>{{ queueSummary(job) }}</span>
        </div>
        <el-tag :type="inQueue(job) ? 'primary' : job.status === 'completed' && !job.items.some(i => i.status === 'failed') ? 'success' : 'warning'">{{ queueState(job) }}</el-tag>
      </template>
      <small>{{ queueCreated(job) }}</small>
      <div class="queue-items">
        <div v-for="(item, index) in job.items" :key="item.serial" :class="item.status">
          <span>{{ index + 1 }}. {{ item.printer_name || '未命名设备' }} · {{ item.machine_group || '未分组' }}</span>
          <span>{{ itemState(job, index) }}</span>
        </div>
      </div>
      <div class="queue-head">
        <small>已下发不代表已开印</small>
        <el-button v-if="canStop(job)" type="danger" plain size="small" :disabled="!!busy" :loading="busy === job.id" @click="stop(job.id)">
          {{ job.status === 'queued' ? '取消排队' : '停止后续下发' }}
        </el-button>
      </div>
    </el-collapse-item>
  </el-collapse>
</template>
<style scoped>
.queue-head, .queue-items > div { display:flex;align-items:center;justify-content:space-between;gap:12px; }
p,small { color:#64748b; font-size:13px; }
p { margin:0 0 14px; }
:deep(.el-collapse-item__header) { height:auto; min-height:96px; line-height:1.5; gap:10px; padding:12px 0; }
.queue-copy { display:grid;flex:1;gap:3px;min-width:0;text-align:left;overflow-wrap:anywhere;color:#1d4ed8; }
.queue-copy strong { font-size:15px;color:#0f172a; }
.queue-items { background:#f8fafc; border-radius:8px; padding:4px 12px;margin-bottom:10px; }
.queue-items > div { padding:8px 0;overflow-wrap:anywhere; }
.queue-items > div + div { border-top:1px solid #e2e8f0; }
.queue-items span:last-child { text-align:right;max-width:54%; }
.ok { color:#166534; }
.failed,.interrupted { color:#b45309; }
</style>

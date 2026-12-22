<script setup lang="ts">
import { onLoad, onShow, onHide, onUnload } from '@dcloudio/uni-app';
import { ref } from 'vue';
import AppHeader from '../../components/AppHeader.vue';
import { modelApi } from '../../services/farm';
import { showError } from '../../services/http';
import { queueFeed, queueState, queueCreated, queueMode, queueSummary, itemState, canStop, inQueue, type QueueJob } from '../../../../frontend/src/dispatchQueue';

const jobs = ref<QueueJob[]>([]);
const expanded = ref(0);
const busy = ref(0);
const error = ref('');
const loaded = ref(false);
let visible = false;
const feed = queueFeed(modelApi.dispatchQueue, next => {
  if (!loaded.value && !expanded.value) expanded.value = next.find(inQueue)?.id || next[0]?.id || 0;
  jobs.value = next;
  loaded.value = true;
  error.value = '';
}, message => { error.value = message; });
onLoad(query => { expanded.value = Number(query?.id || 0); });
onShow(() => { visible = true; void feed.refresh(); });
function hide() { visible = false; feed.stop(); }
onHide(hide);
onUnload(hide);
function back() {
  if (getCurrentPages().length > 1) uni.navigateBack();
  else uni.reLaunch({ url: '/pages/models/index' });
}
async function stop(id: number) {
  if (busy.value) return;
  busy.value = id;
  try { await modelApi.stopBatch(id); }
  catch (e) { showError(e, '停止失败'); }
  finally { busy.value = 0; if (visible) void feed.refresh(); }
}
</script>
<template>
  <view class="queue-page">
    <AppHeader title="后台下发队列" :subtitle="`进行中 ${jobs.filter(inQueue).length} 批`" back @back="back" @refresh="feed.refresh" />
    <view class="note">按提交顺序执行，关闭页面后继续。停止只影响该批尚未开始处理的设备。</view>
    <view v-if="error" class="note warn">{{ error }}，显示的是上次读取结果</view>
    <view v-else-if="!jobs.length" class="note">{{ loaded ? '暂无后台下发记录' : '正在读取队列' }}</view>
    <view v-for="job in jobs" :key="job.id" class="job" :class="{ active: inQueue(job) }">
      <view class="summary" @tap="expanded = expanded === job.id ? 0 : job.id">
        <view class="line"><text>#{{ job.id }} · {{ job.model_name }}</text><text>{{ queueState(job) }}</text></view>
        <text class="mode">{{ queueMode(job) }}</text>
        <view class="line progress"><text>{{ queueSummary(job) }}</text><wd-icon :name="expanded === job.id ? 'arrow-up' : 'arrow-down'" size="28rpx" /></view>
      </view>
      <view v-if="expanded === job.id" class="items">
        <view class="mode">{{ queueCreated(job) }}</view>
        <view v-for="(item, index) in job.items" :key="item.serial" class="line" :class="item.status">
          <text>{{ index + 1 }}. {{ item.printer_name || '未命名设备' }} · {{ item.machine_group || '未分组' }}</text>
          <text>{{ itemState(job, index) }}</text>
        </view>
        <view class="mode">已下发不代表已开印</view>
        <button v-if="canStop(job)" :disabled="!!busy" @tap="stop(job.id)">{{ job.status === 'queued' ? '取消排队' : '停止后续下发' }}</button>
      </view>
    </view>
  </view>
</template>
<style lang="scss" scoped>
.queue-page { padding-bottom: 70rpx; font-size: 26rpx; overflow-wrap: anywhere; }
.note, .job { margin: 22rpx 24rpx; }
.note, .mode { color: #53687b; font-size: 23rpx; line-height: 1.6; }
.job { border: 1px solid #cbd5df; border-radius: 24rpx; background: white; }
.job.active { border-color: #5b98b2; }
.summary { display: grid; gap: 12rpx; font-weight: 750; padding: 26rpx; }
.line { display: flex; align-items: center; justify-content: space-between; gap: 18rpx; }
.line text:last-child { flex-shrink: 0; max-width: 53%; text-align: right; }
.progress { font-size: 24rpx; color: #146c94; }
.items { padding: 0 26rpx 24rpx; }
.items .line { padding: 20rpx 0; border-top: 1px solid #e1e9ef; font-size: 24rpx; }
.items button { margin-top: 14rpx; background: #fce5e7; color: #a32e3c; font-size: 26rpx; }
.ok { color: #14634f; }
.failed, .interrupted, .warn { color: #994509; }
</style>

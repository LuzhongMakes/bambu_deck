import { dispatchPlan, duration, offsetLabel, type DispatchTarget } from './batchDispatch.ts';

// Match the server's stable ordering: first target in each group, then second, etc.
export function schedule<T extends DispatchTarget>(targets: T[], paced: boolean, value: string, max: number | undefined, independent: boolean, background: boolean) {
  const plan = dispatchPlan(targets.length, paced, value, max);
  const sizes = new Map<string, number>();
  const rows = targets.map((target, index) => {
    const group = target.machine_group?.trim() || '未分组';
    const rank = sizes.get(group) || 0;
    sizes.set(group, rank + 1);
    return { target, rank, index };
  });
  const canGroup = paced && sizes.size > 1 && !sizes.has('未分组');
  const grouped = independent && canGroup;
  let error = plan.error;
  if (paced && independent && !canGroup) error = '分组已变化，请重新核对设备';
  let summary = background && targets.length === 1 ? '轮到本批后处理' : plan.summary;
  if (grouped) {
    rows.sort((a, b) => a.rank - b.rank);
    const last = rows[rows.length - 1].rank;
    summary = `${sizes.size} 组独立计时 · ${last ? `末台预计 +${duration(last * plan.seconds)}` : '每组仅一台，不额外等待'}`;
  } else if (background && paced && targets.length > 1) {
    summary = `轮到本批后 · 末台预计 +${duration((targets.length - 1) * plan.seconds)}`;
  }
  const labels = rows.map(({ rank, index }) => {
    if (error) return '待设置';
    if (grouped && !rank) return '组内首台';
    if (!index && background) return '批次首台';
    return offsetLabel(grouped ? rank : index, plan);
  });
  return { ...plan, labels, canGroup, grouped, error, summary: error || summary, ordered: rows.map(r => r.target) };
}

export type QueueItem = {
  serial: string; printer_name: string; machine_group: string; status: string; error?: string;
};
export type QueueJob = {
  id: number; model_name: string; plate: number; transport: string; created_at: string;
  status: string; stage?: string; current?: number; remaining_seconds?: number; stopping?: boolean;
  start_interval_seconds: number; grouped: boolean; items: QueueItem[];
};
export type QueueResponse = { jobs: QueueJob[] };
export const inQueue = (job: QueueJob) => job.status === 'queued' || job.status === 'running';
export function canStop(job: QueueJob) {
  return inQueue(job) && !job.stopping && (job.stage === 'printer_wait' || (job.current || 0) < job.items.length);
}
export function queueState(job: QueueJob) {
  if (job.stopping) return '正在停止';
  if (job.status === 'completed' && job.items.some(item => item.status === 'failed')) return '有设备失败';
  const labels: Record<string,string> = { queued: '排队中', running: '执行中', completed: '已结束', cancelled: '已停止', interrupted: '已中断，待核对' };
  return labels[job.status] || '未知';
}
export function itemState(job: QueueJob, index: number) {
  const item = job.items[index];
  if (item.status !== 'pending') return item.status === 'ok' ? '已下发' : item.error || '未确认';
  if (job.status !== 'running' || job.current !== index + 1) return '等待处理';
  const stages: Record<string,string> = { printer_start: '校验设备', printer_upload: '上传文件', printer_dispatch: '下发指令', printer_wait: `错峰等待 ${job.remaining_seconds || 0} 秒` };
  return stages[job.stage || ''] || '处理中';
}
export function queueSummary(job: QueueJob) {
  const count = (status: string) => job.items.filter(item => item.status === status).length;
  const labels = [`已下发 ${count('ok')}/${job.items.length} 台`];
  if (count('failed')) labels.push(`失败 ${count('failed')}`);
  if (count('cancelled')) labels.push(`已取消 ${count('cancelled')}`);
  if (job.current && job.status === 'running' && job.items[job.current - 1]?.status === 'pending') {
    labels.push(`第 ${job.current} 台 · ${itemState(job, job.current - 1)}`);
  }
  return labels.join(' · ');
}
export function queueCreated(job: QueueJob) {
  const created = new Date(job.created_at);
  return Number.isNaN(created.getTime()) ? '' : `提交于 ${created.toLocaleString()}`;
}
export function queueMode(job: QueueJob) {
  const mode = job.grouped ? '分组错峰' : '全局错峰';
  const seconds = job.start_interval_seconds;
  return `${job.transport === 'cloud' ? '云打印' : '本地打印'} · 第 ${job.plate} 盘 · ${seconds ? `${mode} ${seconds} 秒` : job.items.length === 1 ? '单台' : '连续下发'}`;
}

// Poll after the previous response. Ignore stale results after a manual refresh or close.
export function queueFeed(load: () => Promise<QueueResponse>, receive: (jobs: QueueJob[]) => void, fail: (message: string) => void) {
  let generation = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  function stop() { generation++; clearTimeout(timer); }
  async function refresh() {
    stop();
    const current = generation;
    let delay = 5000;
    try {
      const { jobs } = await load();
      if (current !== generation) return;
      if (jobs.some(inQueue)) delay = 1000;
      receive(jobs);
    } catch (e) {
      if (current === generation) fail(e instanceof Error ? e.message : '读取队列失败');
    }
    if (current === generation) timer = setTimeout(refresh, delay);
  }
  return { refresh, stop };
}

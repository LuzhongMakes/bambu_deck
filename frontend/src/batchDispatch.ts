// Shared by the desktop and H5 confirmation screens. No timers on the client:
// the server decides when a target becomes eligible for dispatch.
export const paceChoices = [30, 60, 90, 120];

export function duration(seconds: number) {
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor(seconds / 60) % 60;
  const rest = seconds % 60;
  return [hours && `${hours} 小时`, minutes && `${minutes} 分`, rest && `${rest} 秒`].filter(Boolean).join(" ") || "0 秒";
}

export function dispatchPlan(count: number, enabled: boolean, value: string, max?: number) {
  const single = count < 2;
  const seconds = single || !enabled ? 0 : Number(value);
  let error = "";
  if (!single && enabled) {
    if (!max) error = "当前服务不支持错峰启动，请先升级服务端。";
    else if (!/^\d+$/.test(value) || seconds < 1 || seconds > max) error = `请输入 1–${max} 之间的整数秒`;
  }
  const summary = single ? "单台直接下发" : !enabled ? "连续下发，多台设备可能同时预热" :
    `首台立即处理 · 末台预计 +${duration(seconds * (count - 1))}`;
  return { seconds, error, summary: error || summary };
}

export function offsetLabel(index: number, plan: ReturnType<typeof dispatchPlan>) {
  if (!index) return "立即处理";
  if (plan.error) return "待设置";
  return plan.seconds ? `+${duration(index * plan.seconds)}` : "依次下发";
}

export type DispatchItem = { serial: string; printer_name?: string; ok?: boolean; cancelled?: boolean; error?: string; result?: { error?: string } };
export type DispatchResult = {
  ok: boolean; status: string; success_count: number; failed_count: number; cancelled_count?: number; results: DispatchItem[];
};
export type DispatchEvent =
  | { event: "job_created"; job: { id: number }; total: number }
  | { event: "file_ready"; filename: string }
  | { event: "printer_wait"; serial: string; index: number; remaining_seconds: number }
  | { event: "printer_start" | "printer_upload" | "printer_dispatch"; serial: string; index: number; print_file?: string }
  | { event: "printer_done"; index: number; result: DispatchItem }
  | { event: "complete"; result: DispatchResult }
  | { event: "error"; error: string };

export function resultSummary(result: DispatchResult) {
  return `已下发 ${result.success_count} 台 · 失败 ${result.failed_count} 台` +
    (result.cancelled_count ? ` · 已取消 ${result.cancelled_count} 台` : "");
}

export async function streamDispatch(url: string, payload: object, receive: (event: DispatchEvent) => void, unauthorized: (loginUrl?: string) => void) {
  if (typeof fetch !== "function" || typeof Response === "undefined" || !("body" in Response.prototype) ||
      typeof ReadableStream === "undefined" || !ReadableStream.prototype.getReader || typeof TextDecoder === "undefined") {
    throw new Error("当前浏览器不支持实时下发进度，请使用新版浏览器");
  }
  const response = await fetch(url, {
    method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload)
  });
  if (!response.ok) {
    const data = await response.json().catch(() => ({}));
    if (response.status === 401) unauthorized(data.login_url);
    throw new Error(data.error || data.detail || `下发请求失败 (${response.status})`);
  }
  if (!response.body) throw new Error("未收到下发进度，请核对设备状态");
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  try {
    while (true) {
      const { done, value } = await reader.read();
      buffer += decoder.decode(value, { stream: !done });
      const lines = buffer.split("\n");
      buffer = done ? "" : lines.pop() || "";
      for (const line of lines) {
        if (!line.trim()) continue;
        const event = JSON.parse(line) as DispatchEvent;
        if (event.event === "error") throw new Error(event.error || "下发中断");
        receive(event);
        if (event.event === "complete") return;
      }
      if (done) throw new Error("进度连接已中断");
    }
  } finally {
    await reader.cancel().catch(() => undefined);
  }
}

export type DispatchTarget = { serial: string; machine_group?: string; printer_name?: string; ams_mapping: string[] };
export type DispatchStep = DispatchTarget & {
  status: "pending" | "running" | "success" | "failed" | "cancelled" | "unknown";
  detail: string;
};

export function newDispatch(targets: DispatchTarget[] = []) {
  return {
    steps: targets.map((target): DispatchStep => ({ ...target, status: "pending", detail: "等待处理" })),
    jobId: 0, started: 0, stopping: false, finished: false, summary: "正在创建下发任务",
    result: null as DispatchResult | null
  };
}
type Run = ReturnType<typeof newDispatch>;

function applyResult(run: Run, item: DispatchItem) {
  const step = run.steps.find(row => row.serial === item.serial);
  if (!step) return;
  step.status = item.cancelled ? "cancelled" : item.ok ? "success" : "failed";
  step.detail = item.cancelled ? "已取消，未下发" : item.ok ? "已下发" : item.error || item.result?.error || "下发失败";
}

export function updateDispatch(run: Run, event: DispatchEvent) {
  switch (event.event) {
    case "job_created":
      run.jobId = event.job.id;
      run.summary = "正在读取模型文件";
      return;
    case "file_ready": run.summary = "文件就绪，准备下发"; return;
    case "complete":
      run.result = event.result;
      event.result.results.forEach(item => applyResult(run, item));
      run.summary = resultSummary(event.result);
      run.finished = true;
      return;
    case "error": throw new Error(event.error);
    case "printer_done":
      applyResult(run, event.result);
      run.summary = `已处理 ${event.index} / ${run.steps.length} 台`;
      return;
  }
  const step = run.steps[event.index - 1];
  if (!step) return;
  if (event.event !== "printer_wait") run.started = event.index;
  step.status = "running";
  step.detail = event.event === "printer_wait" ? `错峰等待 · 剩余 ${event.remaining_seconds} 秒` :
    event.event === "printer_start" ? "校验设备和耗材" : event.event === "printer_upload" ? "上传文件" : "下发打印指令";
  run.summary = `第 ${event.index} / ${run.steps.length} 台 · ${step.detail}`;
}

export function interruptDispatch(run: Run, error: unknown) {
  if (run.finished) return;
  run.finished = true;
  run.summary = (error instanceof Error ? error.message : "下发中断") + "。请核对设备状态后再试。";
  for (const step of run.steps) {
    if (step.status !== "pending" && step.status !== "running") continue;
    step.status = "unknown";
    step.detail = "未收到结果";
  }
}

export function historyGroups(items: { serial?: string; printer_name?: string; status?: string }[] = [], mask: (serial?: string) => string) {
  const labels: Record<string, string> = {
    ok: "已下发", failed: "失败", error: "失败", cancelled: "已取消", interrupted: "已中断，待核对", pending: "待处理"
  };
  const groups = new Map<string, string[]>();
  for (const item of items || []) {
    const label = labels[item.status || ""] || "未知";
    if (!groups.has(label)) groups.set(label, []);
    groups.get(label)!.push(item.printer_name || mask(item.serial) || "未命名设备");
  }
  return Array.from(groups, ([label, names]) => ({ label, text: `${label}：${names.join("、")}` }));
}

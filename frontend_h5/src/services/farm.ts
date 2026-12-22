import type { QueueResponse } from "../../../frontend/src/dispatchQueue";
import { streamDispatch, type DispatchTarget, type DispatchEvent } from "../../../frontend/src/batchDispatch";
import type { AIDetectionLog, AIDetectionState, BatchPrintOptions, BatchPrintPrepare, CloudAccountPayload, CloudPrinter, CloudReprintPreview, CloudTask, Dashboard, ModelImportPreview, ModelItem, ModelsPayload, ModelVersion, Printer, StorageFile, StoragePayload } from "../types";
import { resolveApiUrl } from "../platform/runtime";
import { formData, formEncoded, request, upload } from "./http";

export type AuthSession = { ok: boolean; authenticated: boolean; user?: { username?: string } | null; expires_at?: number | null };

export const authApi = {
  session: () => request<AuthSession>("/api/auth/session"),
  login: (username: string, password: string) =>
    request<{ ok: boolean; redirect?: string }>("/api/auth/login", {
      method: "POST",
      header: { "Content-Type": "application/json" },
      data: { username, password, next: "/h5" }
    }),
  logout: () => request<{ ok: boolean }>("/api/auth/logout", { method: "POST" })
};

export const dashboardApi = {
  load: (group = "__all__") => request<Dashboard>(`/api/ui/dashboard?group=${encodeURIComponent(group)}`),
  refresh: (group = "__all__", force = false) => request(`/api/dashboard/refresh?group=${encodeURIComponent(group)}${force ? "&force=1" : ""}`, { method: "POST" }),
  refreshPrinter: (serial: string) => request(`/api/printers/${encodeURIComponent(serial)}/refresh`, { method: "POST" }),
  command: (serial: string, command: string) => request(`/api/printers/${encodeURIComponent(serial)}/command/${command}`, { method: "POST" }),
  speed: (serial: string, level: number) => request(`/api/printers/${encodeURIComponent(serial)}/speed/${level}`, { method: "POST" }),
  fan: (serial: string, fan: string, percent: number) => request(`/api/printers/${encodeURIComponent(serial)}/fan`, {
    method: "POST",
    header: { "Content-Type": "application/x-www-form-urlencoded" },
    data: formData({ fan, percent })
  }),
  temperature: (serial: string, nozzle: number | null, bed: number | null) =>
    request(`/api/printers/${encodeURIComponent(serial)}/temperature`, {
      method: "POST",
      header: { "Content-Type": "application/x-www-form-urlencoded" },
      data: formData({ nozzle_temp: nozzle, bed_temp: bed })
    }),
  axis: (serial: string, axis: "X" | "Y" | "Z" | "HOME", distance?: number) =>
    request(`/api/printers/${encodeURIComponent(serial)}/axis-control`, {
      method: "POST",
      header: { "Content-Type": "application/json" },
      data: axis === "HOME" ? { axis } : { axis, distance }
    }),
  group: (serial: string, machineGroup: string) => request<{ ok?: boolean; serial?: string; group?: string }>(`/api/printers/${encodeURIComponent(serial)}/group`, {
    method: "POST",
    header: { "Content-Type": "application/x-www-form-urlencoded" },
    data: formData({ machine_group: machineGroup })
  }),
  bedType: (serial: string, bedType: string) => request<{ ok?: boolean; serial?: string; bed_type?: string }>(`/api/printers/${encodeURIComponent(serial)}/bed-type`, {
    method: "POST",
    header: { "Content-Type": "application/x-www-form-urlencoded" },
    data: formData({ bed_type: bedType })
  }),
  addManual: (values: { serial: string; name: string; host: string; access_code: string; machine_group: string }) => request<{ ok?: boolean; printer?: Printer }>("/api/printers/manual", {
    method:"POST",
    header:{ "Content-Type":"application/x-www-form-urlencoded" },
    data:formData({ ...values, model:"P1S" })
  }),
  order: (serials:string[]) => request<{ ok?:boolean; updated?:number; serials?:string[] }>("/api/printers/order", {
    method:"POST",
    header:{ "Content-Type":"application/json" },
    data:serials
  })
};

export const aiApi = {
  status: () => request<{ printers?: AIDetectionState[] }>("/api/ai-detection/status"),
  logs: (serial: string, limit = 50) => request<{ logs?: AIDetectionLog[] }>(`/api/ai-detection/logs?serial=${encodeURIComponent(serial)}&limit=${limit}`)
};

export const hmsApi = {
  saveMapping: (payload: { hms_code: string; title: string; description: string; suggestion: string }) =>
    request<{ ok?: boolean; mapping?: { hms_code?: string; title?: string; description?: string; suggestion?: string } }>("/api/hms-message-mappings", {
      method: "POST",
      header: { "Content-Type": "application/json" },
      data: payload
    })
};

export const colorMappingApi = {
  list: () => request<{ ok?: boolean; mappings?: Record<string,string>; items?: Array<{ rgb_code?: string; label?: string }> }>("/api/filament-color-mappings"),
  save: (rgbCode: string, label: string) => request<{ ok?: boolean; mapping?: { rgb_code?: string; label?: string }; mappings?: Record<string,string> }>("/api/filament-color-mappings", { method:"POST", header:{ "Content-Type":"application/json" }, data:{ rgb_code:rgbCode, label } })
};

export const modelApi = {
  list: (query = "") => request<ModelsPayload>(`/api/models?query=${encodeURIComponent(query)}`),
  detail: (id: number) => request<{ ok?: boolean; model: ModelItem }>(`/api/models/${id}`),
  plates: (versionId:number) => request<{plates:import('../types').LibraryPlate[]}>('/api/model-versions/'+versionId+'/plates'),
  preparePrint: (versionId: number, serials?: string[], plate?: number) =>
    request<BatchPrintPrepare>(`/api/model-versions/${versionId}/prepare-print`, {
      method: "POST",
      header: { "Content-Type": "application/json" },
      data: { ...(serials ? { serials } : {}), plate }
    }),
  dispatchQueue: () => request<QueueResponse>("/api/model-print-jobs"),
  enqueueBatch: (versionId: number, printers: DispatchTarget[], options: BatchPrintOptions, seconds: number, grouped: boolean, plate?: number) =>
    request<{ id: number }>(`/api/model-versions/${versionId}/batch-print-queue`, {
      method: "POST", header: { "Content-Type": "application/json" },
      data: { printers, options, plate, grouped, start_interval_seconds: seconds }
    }),
  batchPrint: (versionId: number, printers: DispatchTarget[], options: BatchPrintOptions, seconds: number, grouped: boolean, receive: (event: DispatchEvent) => void, plate?: number) =>
    streamDispatch(resolveApiUrl(`/api/model-versions/${versionId}/batch-print-stream`),
      { printers, options, plate, grouped, start_interval_seconds: seconds }, receive, () => uni.reLaunch({ url: "/pages/login/index" })),
  stopBatch: (jobId: number) => request(`/api/model-print-jobs/${jobId}/stop-pending`, { method: "POST" }),
  create: (values: { name: string; group_name?: string; tags?: string[]; collection_id?: number | null }) => request<{ ok?: boolean; model: ModelItem }>("/api/models", { method: "POST", header: { "Content-Type": "application/json" }, data: values }),
  update: (id: number, values: { name: string; group_name?: string; tags?: string[]; collection_id?: number | null }) => request<{ ok?: boolean; model: ModelItem }>(`/api/models/${id}`, { method: "PATCH", header: { "Content-Type": "application/json" }, data: values }),
  remove: (id: number) => request(`/api/models/${id}?confirm=true`, { method: "DELETE" }),
  uploadVersion: (id: number, filePath: string) => upload<{ ok?: boolean; version: import("../types").ModelVersion }>(`/api/models/${id}/versions`, filePath, "model_file"),
  updateVersion: (id: number, displayName: string, notes: string) => request<{ ok?: boolean; version: import("../types").ModelVersion }>(`/api/model-versions/${id}`, { method: "PATCH", header: { "Content-Type": "application/json" }, data: { display_name: displayName, notes } }),
  removeVersion: (id: number) => request(`/api/model-versions/${id}`, { method: "DELETE" }),
  importPreview: (filePath: string) => upload<{ ok?: boolean; filename?: string; preview?: ModelImportPreview }>("/api/models/import-preview", filePath, "bundle_file"),
  importBundle: (filePath: string) => upload<{ ok?: boolean; model_count?: number; version_count?: number; skipped_count?: number; warnings?: string[] }>("/api/models/import", filePath, "bundle_file"),
  createCollection: (name: string, description = "") => request<{ ok?: boolean; collection: import("../types").ModelCollection }>("/api/model-collections", { method:"POST", header:{ "Content-Type":"application/json" }, data:{ name, description } }),
  updateCollection: (id: number, name: string, description = "") => request<{ ok?: boolean; collection: import("../types").ModelCollection }>(`/api/model-collections/${id}`, { method:"PATCH", header:{ "Content-Type":"application/json" }, data:{ name, description } }),
  removeCollection: (id: number, deleteModels: boolean) => request(`/api/model-collections/${id}?delete_models=${deleteModels ? "true" : "false"}`, { method:"DELETE" }),
  setCollection: (modelId: number, collectionId: number | null) => request<{ ok?: boolean; model: ModelItem }>(`/api/models/${modelId}/collection`, { method:"POST", header:{ "Content-Type":"application/json" }, data:{ collection_id:collectionId } })
};


export const cloudApi = {
  accounts: () => request<CloudAccountPayload>("/api/cloud/accounts"),
  sendCode: (account: string) => request<{ ok?: boolean; message?: string }>("/api/cloud/send-code", {
    method: "POST",
    header: { "Content-Type": "application/x-www-form-urlencoded" },
    data: formData({ account })
  }),
  loginCode: (account: string, code: string) => request<CloudAccountPayload>("/api/cloud/login-code", {
    method: "POST",
    header: { "Content-Type": "application/x-www-form-urlencoded" },
    data: formData({ account, code })
  }),
  printers: () => request<{ ok?: boolean; printers?: CloudPrinter[]; refreshed_at?: string; last_error?: string; error?: string }>("/api/cloud/printers"),
  importSelected: (serials: string[]) => request<{ ok?: boolean; count?: number; printers?: CloudPrinter[] }>("/api/cloud/import-selected-printers", {
    method: "POST",
    header: { "Content-Type": "application/json" },
    data: { serials }
  }),
  unbindPrinter: (serial: string) => request<{ ok?: boolean; serial?: string }>(`/api/cloud/printers/${encodeURIComponent(serial)}/binding`, { method:"DELETE" }),
  switchAccount: (uid: string | number) =>
    request<CloudAccountPayload>(`/api/cloud/accounts/${encodeURIComponent(String(uid))}/switch`, { method: "POST" }),
  renameAccount: (uid: string | number, displayName: string) =>
    request<CloudAccountPayload>(`/api/cloud/accounts/${encodeURIComponent(String(uid))}`, { method:"PATCH", header:{ "Content-Type":"application/json" }, data:{ display_name:displayName } }),
  tasks: (serial: string, page = 1, limit = 20) => request<{ ok?: boolean; print_block_reason?: string; tasks?: CloudTask[]; total?: number; page?: number; page_size?: number; page_count?: number }>(`/api/cloud/tasks?serial=${encodeURIComponent(serial)}&limit=${limit}&page=${page}`),
  reprintPreview: (serial: string, taskId: string) => request<{ ok?: boolean; preview: CloudReprintPreview }>(`/api/cloud/tasks/${encodeURIComponent(taskId)}/reprint?serial=${encodeURIComponent(serial)}`),
  reprint: (serial: string, taskId: string, options: { use_ams: boolean; ams_mapping: number[]; bed_leveling: boolean; timelapse: boolean }) =>
    request(`/api/cloud/tasks/${encodeURIComponent(taskId)}/reprint?serial=${encodeURIComponent(serial)}`, {
      method: "POST",
      header: { "Content-Type": "application/json" },
      data: options
    })
};

export const printerDebugApi = {
  settings: () => request<{ ok?: boolean; enabled?: boolean }>("/api/printer-debug/settings"),
  save: (enabled: boolean) => request<{ ok?: boolean; enabled?: boolean }>("/api/printer-debug/settings", { method:"PUT", header:{ "Content-Type":"application/json" }, data:{ enabled } }),
  logs: (serial: string, limit = 3000) => request<{ ok?: boolean; serial?: string; logs?: Array<Record<string, unknown>> }>(`/api/printer-debug/printers/${encodeURIComponent(serial)}?limit=${limit}`)
};

export const storageApi = {
  files: (serial: string, source: "cache" | "sd", offset = 0, force = false) =>
    request<StoragePayload>(`/api/printers/${encodeURIComponent(serial)}/storage-files?source=${source}&offset=${offset}&limit=12${force ? "&force=1" : ""}`),
  print: (serial: string, values: { path: string; ams_mapping: string[]; use_ams: boolean; bed_leveling: boolean; timelapse: boolean }) =>
    request(`/api/printers/${encodeURIComponent(serial)}/print-storage-file`, {
      method: "POST",
      header: { "Content-Type": "application/x-www-form-urlencoded" },
      data: formEncoded({ ...values, plate: 1, flow_cali: false, vibration_cali: false, print_transport: "auto" })
    }),
  importModel: (serial: string, path: string) => request<{ ok?: boolean; duplicate?: boolean; model_id?: number; version_id?: number; model_name?: string }>(`/api/printers/${encodeURIComponent(serial)}/storage-import-model`, { method:"POST", header:{ "Content-Type":"application/json" }, data:{ path } }),
  upload: (serial: string, filePath: string) => upload<{ ok?: boolean; file?: StorageFile }>(`/api/printers/${encodeURIComponent(serial)}/storage-upload`, filePath, "model_file"),
  remove: (serial: string, path: string) => request<{ ok?: boolean; path?: string }>(`/api/printers/${encodeURIComponent(serial)}/storage-delete`, {
    method:"POST",
    header:{ "Content-Type":"application/x-www-form-urlencoded" },
    data:formData({ path })
  })
};

export function printerSnapshot(printer: Printer, revision = 0) {
  if (!printer.snapshot_enabled || !printer.online) return "";
  return resolveApiUrl(`/api/printers/${encodeURIComponent(printer.serial)}/snapshot?v=${revision}`);
}

export function printerFrame(printer: Printer, revision = 0) {
  if (!printer.online) return "";
  if (printer.connection?.source === "cloud") {
    return resolveApiUrl(`/api/cloud/printers/${encodeURIComponent(printer.serial)}/camera-frame.jpg?t=${revision || Date.now()}`);
  }
  return printerSnapshot(printer, revision);
}

export function printerStream(printer: Printer) {
  const serial = encodeURIComponent(printer.serial);
  return printer.connection?.source === "cloud"
    ? resolveApiUrl(`/api/cloud/printers/${serial}/camera-stream.mjpeg`)
    : resolveApiUrl(`/api/printers/${serial}/stream.mjpeg`);
}

export function modelThumbnail(version?: number | Pick<ModelVersion, "id" | "version_no"> | null, plate?: number) {
  const versionId = typeof version === "number" ? version : Number(version?.id || 0);
  if (!versionId) return "";
  const revision = typeof version === "number" ? versionId : Number(version?.version_no || versionId);
  return resolveApiUrl(`/api/model-versions/${versionId}/thumbnail?v=${encodeURIComponent(String(revision))}${plate ? `&plate=${plate}` : ""}`);
}

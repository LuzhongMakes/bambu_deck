import { resolveApiUrl } from "../platform/runtime";

export type ApiErrorPayload = {
  ok?: boolean;
  error?: string;
  detail?: string | Array<{ msg?: string; detail?: string }>;
  login_url?: string;
};

export class ApiError extends Error {
  status: number;
  payload: ApiErrorPayload;

  constructor(message: string, status: number, payload: ApiErrorPayload) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.payload = payload;
  }
}

let redirectingToLogin = false;

function handleUnauthorized(path: string, status: number) {
  if (status !== 401 || path.startsWith("/api/auth/")) return;
  if (redirectingToLogin) return;
  redirectingToLogin = true;
  const tag = /^\/api\/printer-labels\/([\w-]{22})$/.exec(path)?.[1];
  setTimeout(() => {
    uni.reLaunch({
      url: tag ? `/pages/login/index?tag=${tag}` : "/pages/login/index",
      complete: () => { redirectingToLogin = false; }
    });
  }, 0);
}

function messageOf(payload: ApiErrorPayload, fallback: string) {
  if (typeof payload.detail === "string" && payload.detail.trim()) return payload.detail;
  if (Array.isArray(payload.detail)) {
    const message = payload.detail.map((item) => item.msg || item.detail || "").filter(Boolean).join("；");
    if (message) return message;
  }
  return payload.error || fallback;
}

type FarmRequestOptions = Omit<UniApp.RequestOptions, "url" | "method"> & { method?: UniApp.RequestOptions["method"] | "PATCH" };

export function request<T>(path: string, options: FarmRequestOptions = {}): Promise<T> {
  return new Promise((resolve, reject) => {
    uni.request({
      ...options,
      method: options.method as UniApp.RequestOptions["method"],
      url: resolveApiUrl(path),
      withCredentials: true,
      header: {
        Accept: "application/json",
        ...(options.header || {})
      },
      success(response) {
        const payload = (response.data || {}) as ApiErrorPayload;
        if (response.statusCode < 200 || response.statusCode >= 300 || payload.ok === false) {
          handleUnauthorized(path, response.statusCode);
          reject(new ApiError(messageOf(payload, `请求失败 HTTP ${response.statusCode}`), response.statusCode, payload));
          return;
        }
        resolve(payload as T);
      },
      fail(error) {
        reject(new ApiError(error.errMsg || "网络连接失败", 0, { error: error.errMsg }));
      }
    });
  });
}

export function upload<T>(path: string, filePath: string, fieldName: string): Promise<T> {
  return new Promise((resolve, reject) => {
    uni.uploadFile({
      url: resolveApiUrl(path),
      filePath,
      name: fieldName,
      header: { Accept: "application/json" },
      success(response) {
        let payload: ApiErrorPayload = {};
        try { payload = JSON.parse(String(response.data || "{}")) as ApiErrorPayload; }
        catch { payload = { error: "服务端返回了无效响应" }; }
        if (response.statusCode < 200 || response.statusCode >= 300 || payload.ok === false) {
          handleUnauthorized(path, response.statusCode);
          reject(new ApiError(messageOf(payload, `上传失败 HTTP ${response.statusCode}`), response.statusCode, payload));
          return;
        }
        resolve(payload as T);
      },
      fail(error) { reject(new ApiError(error.errMsg || "文件上传失败", 0, { error: error.errMsg })); }
    });
  });
}

export function formData(values: Record<string, string | number | boolean | null | undefined>) {
  const body: Record<string, string> = {};
  Object.entries(values).forEach(([key, value]) => {
    if (value !== null && value !== undefined && String(value) !== "") body[key] = String(value);
  });
  return body;
}

export function formEncoded(values: Record<string, string | number | boolean | Array<string | number> | null | undefined>) {
  const parts: string[] = [];
  Object.entries(values).forEach(([key, value]) => {
    if (value === null || value === undefined || value === "") return;
    const items = Array.isArray(value) ? value : [value];
    items.forEach((item) => parts.push(`${encodeURIComponent(key)}=${encodeURIComponent(String(item))}`));
  });
  return parts.join("&");
}

export function showError(error: unknown, fallback = "操作失败") {
  const message = error instanceof Error ? error.message : fallback;
  uni.showToast({ title: message, icon: "none", duration: 2600 });
}

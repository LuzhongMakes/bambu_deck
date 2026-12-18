const API_BASE_KEY = "bambu_deck_mobile_api_base";

export type RuntimePlatform = "h5" | "mp-weixin" | "app" | "other";

export function runtimePlatform(): RuntimePlatform {
  // #ifdef H5
  return "h5";
  // #endif
  // #ifdef MP-WEIXIN
  return "mp-weixin";
  // #endif
  // #ifdef APP-PLUS
  return "app";
  // #endif
  return "other";
}

export function apiBaseUrl() {
  const stored = normalizeApiBaseUrl(String(uni.getStorageSync(API_BASE_KEY) || ""));
  if (stored) return stored;
  // #ifdef H5
  return "";
  // #endif
  return "http://127.0.0.1:8020";
}

export function saveApiBaseUrl(value: string) {
  const clean = normalizeApiBaseUrl(value);
  if (clean) uni.setStorageSync(API_BASE_KEY, clean);
  else uni.removeStorageSync(API_BASE_KEY);
  return clean;
}

function normalizeApiBaseUrl(value: string) {
  let clean = value.trim().replace(/\/$/, "");
  clean = clean.replace(/\/h5$/i, "");
  return clean === "/" ? "" : clean;
}

export function resolveApiUrl(path: string) {
  if (/^https?:\/\//i.test(path)) return path;
  const normalizedPath = path.startsWith("/") ? path : `/${path}`;
  const base = apiBaseUrl();
  if (base) return `${base}${normalizedPath}`;
  if (runtimePlatform() === "h5" && typeof window !== "undefined" && window.location?.origin) {
    return `${window.location.origin}${normalizedPath}`;
  }
  return normalizedPath;
}

export function supportsMjpeg() {
  return runtimePlatform() === "h5";
}

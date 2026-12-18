export type PickedFile = { name: string; path: string; size?: number };

export function chooseDocument(extensions: string[]): Promise<PickedFile | null> {
  return new Promise((resolve, reject) => {
    const accept = extensions.map((item) => item.replace(/^\./, "").toLowerCase());
    const done = (name: string, path: string, size?: number) => {
      const lower = name.toLowerCase();
      if (!accept.some((extension) => lower.endsWith(`.${extension}`))) {
        reject(new Error(`请选择 ${extensions.join(" / ")} 文件`));
        return;
      }
      resolve({ name, path, size });
    };
    // #ifdef MP-WEIXIN
    const weixin = (globalThis as unknown as { wx: { chooseMessageFile(options: { count: number; type: "file"; extension: string[]; success(result: { tempFiles: Array<{ name: string; path: string; size?: number }> }): void; fail(error: { errMsg?: string }): void }): void } }).wx;
    weixin.chooseMessageFile({
      count: 1,
      type: "file",
      extension: accept,
      success(result) { const file = result.tempFiles[0]; done(file.name, file.path, file.size); },
      fail(error) { if (/cancel/i.test(error.errMsg || "")) resolve(null); else reject(new Error(error.errMsg || "选择文件失败")); }
    });
    // #endif
    // #ifndef MP-WEIXIN
    uni.chooseFile({
      count: 1,
      extension: accept,
      success(result) {
        const files = Array.isArray(result.tempFiles) ? result.tempFiles : [result.tempFiles];
        const file = files[0] as { name?: string; path?: string; size?: number } | File | undefined;
        const path = result.tempFilePaths?.[0] || (file && "path" in file ? String(file.path || "") : "");
        const name = file?.name || path.split("/").pop() || "selected-file";
        done(name, path, "size" in (file || {}) ? Number((file as { size?: number }).size || 0) : undefined);
      },
      fail(error) { if (/cancel/i.test(error.errMsg || "")) resolve(null); else reject(new Error(error.errMsg || "选择文件失败")); }
    });
    // #endif
  });
}

export async function downloadJson(path: string, payload: Record<string, unknown>, fallbackName: string) {
  // #ifndef H5
  throw new Error("当前平台暂不支持保存导出文件，请使用 H5 页面导出");
  // #endif
  // #ifdef H5
  const { resolveApiUrl } = await import("./runtime");
  const response = await fetch(resolveApiUrl(path), {
    method: "POST",
    credentials: "include",
    headers: { Accept: "application/octet-stream", "Content-Type": "application/json" },
    body: JSON.stringify(payload)
  });
  if (!response.ok) {
    const error = await response.json().catch(() => ({})) as { detail?: string; error?: string };
    throw new Error(error.detail || error.error || `导出失败 HTTP ${response.status}`);
  }
  const disposition = response.headers.get("Content-Disposition") || "";
  const encoded = disposition.match(/filename\*=UTF-8''([^;]+)/i)?.[1];
  const plain = disposition.match(/filename="?([^";]+)"?/i)?.[1];
  const filename = encoded ? decodeURIComponent(String(encoded)) : plain || fallbackName;
  const url = URL.createObjectURL(await response.blob());
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
  return filename;
  // #endif
}

export async function downloadGet(path: string, fallbackName: string) {
  // #ifndef H5
  throw new Error("当前平台暂不支持保存导出文件，请使用 H5 页面下载");
  // #endif
  // #ifdef H5
  const { resolveApiUrl } = await import("./runtime");
  const response = await fetch(resolveApiUrl(path), { credentials: "include", headers: { Accept: "application/octet-stream" } });
  if (!response.ok) {
    const error = await response.json().catch(() => ({})) as { detail?: string; error?: string };
    throw new Error(error.detail || error.error || `下载失败 HTTP ${response.status}`);
  }
  const disposition = response.headers.get("Content-Disposition") || "";
  const encoded = disposition.match(/filename\*=UTF-8''([^;]+)/i)?.[1];
  const plain = disposition.match(/filename="?([^";]+)"?/i)?.[1];
  const filename = encoded ? decodeURIComponent(String(encoded)) : plain || fallbackName;
  const url = URL.createObjectURL(await response.blob());
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
  return filename;
  // #endif
}

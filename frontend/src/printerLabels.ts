import QRCode from 'qrcode-terminal/vendor/QRCode/index.js';

export type Label = { serial: string; name: string; group: string; code: string; detached: boolean };

// This address will be read on a different device. Do not write a loopback
// address, credentials or a dashboard path into an entire roll of stickers.
export function labelOrigin(input: string) {
  try {
    const url = new URL(input.trim());
    const host = url.hostname.toLowerCase().replace(/\.$/, '');
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash || url.pathname !== '/') return '';
    if (/^(127\.|0\.|localhost$|\[::(?:1|ffff:7f[\da-f]{2}:[\da-f]+)?\]$)/.test(host) || host.endsWith('.localhost')) return '';
    return url.origin.length <= 104 ? url.origin : '';
  } catch { return ''; }
}

export function labelURL(origin: string, code: string) {
  const base = labelOrigin(origin);
  return base && /^[\w-]{22}$/.test(code) ? `${base}/t/${code}` : '';
}

// Local encoding only: URLs are ASCII after URL normalization. Four modules
// of white quiet zone on each side; M error correction.
export function labelMatrix(url: string) {
  const qr = new QRCode(-1, 0);
  qr.addData(url);
  qr.make();
  const n = qr.getModuleCount();
  return Array.from({ length: n + 8 }, (_, y) => Array.from({ length: n + 8 }, (_, x) =>
    x >= 4 && x < n+4 && y >= 4 && y < n+4 && qr.isDark(y-4, x-4)));
}

export function qrImage(url: string) {
  if (!url) return '';
  const rows = labelMatrix(url);
  const path = rows.map((row, y) => row.map((dark, x) => dark ? `M${x} ${y}h1v1h-1z` : '').join('')).join('');
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${rows.length} ${rows.length}" shape-rendering="crispEdges"><rect width="100%" height="100%" fill="white"/><path d="${path}"/></svg>`;
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg);
}

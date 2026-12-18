import { Unzip, UnzipInflate } from 'fflate';
import { parsePaths } from './toolpath';

// Stop the response after the selected member, without retaining other plates or meshes.
async function readPlate(version: number, path: string) {
  const response = await fetch('/api/model-versions/' + version + '/source');
  if (!response.ok || !response.body) throw Error('读取版本失败，请检查登录状态和版本文件');
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  const parts: string[] = [];
  let ready = false, size = 0;
  const archive = new Unzip(file => {
    if (file.name !== path) return;
    file.ondata = (err, bytes, last) => {
      if (err) throw Error('切片文件解压失败');
      size += bytes.length;
      if (size > 96 * 1024 * 1024) throw Error('该盘 G-code 超过 96 MB，请在切片软件中预览');
      parts.push(decoder.decode(bytes, { stream: !last }));
      ready = last;
    };
    file.start();
  });
  archive.register(UnzipInflate);
  try {
    while (!ready) {
      const { value, done } = await reader.read();
      if (done) break;
      for (let i=0; i<value.length && !ready; i+=32768) archive.push(value.subarray(i,i+32768));
    }
  } finally { await reader.cancel(); }
  if (!ready) throw Error('未找到该盘的完整路径，请重新解析版本');
  return parts.join('');
}
self.onmessage = async ({data}) => {
  try {
    const paths = parsePaths(await readPlate(data.version, data.path));
    self.postMessage({ paths }, { transfer: [paths.positions.buffer, paths.kinds.buffer] });
  } catch (err) {
    self.postMessage({ error: err instanceof Error ? err.message : '路径解析失败' });
  }
};

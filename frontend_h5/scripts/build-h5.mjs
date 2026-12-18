import { cpSync, existsSync, mkdirSync, rmSync } from "node:fs";
import { spawnSync } from "node:child_process";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const binary = resolve(root, "node_modules", ".bin", process.platform === "win32" ? "uni.cmd" : "uni");
const result = spawnSync(binary, ["build", "-p", "h5"], {
  cwd: root,
  env: process.env,
  stdio: "inherit",
  shell: process.platform === "win32"
});
if (result.status !== 0) process.exit(result.status || 1);

const source = resolve(root, "dist", "build", "h5");
const target = resolve(root, "..", "static", "h5");
if (!existsSync(source)) throw new Error(`H5 build output not found: ${source}`);
rmSync(target, { recursive: true, force: true });
mkdirSync(target, { recursive: true });
cpSync(source, target, { recursive: true });
console.log(`H5 static assets synced to ${target}`);

# macOS 安装包、数据目录与升级

## 选择安装包

每个 macOS 架构同时提供三种格式：

| 文件 | 使用方式 |
| --- | --- |
| `bambu-deck-darwin-arm64.dmg` / `bambu-deck-darwin-amd64.dmg` | 推荐。打开后将 `BambuDeckLauncher.app` 拖入「应用程序」 |
| `bambu-deck-darwin-arm64.pkg` / `bambu-deck-darwin-amd64.pkg` | 双击按安装器提示安装到 `/Applications` |
| `bambu-deck-darwin-arm64.zip` / `bambu-deck-darwin-amd64.zip` | 便携包，也供旧版启动器在线更新使用 |

Apple Silicon（M 系列）选择 `arm64`，Intel Mac 选择 `amd64`。当前公开包使用本机临时签名，未使用 Developer ID 签名或 Apple 公证；首次打开如被系统拦截，请在 Finder 中右键 `BambuDeckLauncher.app` 选择「打开」。

## 自包含应用

`BambuDeckLauncher.app/Contents/Resources` 内包含：

- `static/element-ui/` 和 `static/h5/`
- `slicer/slicer_worker.py` 和 `slicer/bambu_studio_slice.py`
- `hms/hms-zh.json`
- `AppIcon.icns` 与依赖许可文本

应用启动时直接从自己的 Bundle 读取这些资源，所以放在 `/Applications`、DMG 挂载卷或 AppTranslocation 临时只读位置都能工作，不再弹出「选择可信安装目录」窗口。

## 数据目录

- **DMG / PKG 安装版**：数据固定保存在 `~/Library/Application Support/Bambu Deck/`。`data/` 包含 SQLite、模型库、云账号、草稿与配置；`logs/` 保存日志。
- **ZIP 便携版**：完整解压后，如果 `.app` 同级的 `static/`、`static/h5/` 和 `slicer/` 完整且目录可写，则继续使用解压目录里的 `data/`、`logs/`，兼容旧便携安装。
- **显式覆盖**：设置 `BAMBU_DECK_APP_ROOT=/path/to/data-root` 时使用该目录作为数据根目录；`.app` 仍从 Bundle `Contents/Resources` 读取资源。

从旧 ZIP 便携安装切换到 DMG / PKG 安装版时，先退出旧服务并备份旧目录。若要把原数据带到安装版，将旧目录的 `data/` 和 `logs/` 复制到 `~/Library/Application Support/Bambu Deck/`：

```sh
mkdir -p "$HOME/Library/Application Support/Bambu Deck"
cp -Rp "/path/to/old/bambu-deck-darwin-amd64/data" "$HOME/Library/Application Support/Bambu Deck/"
cp -Rp "/path/to/old/bambu-deck-darwin-amd64/logs" "$HOME/Library/Application Support/Bambu Deck/"
```

不要覆盖正在运行服务的数据库；复制前先退出旧服务，并在完成后核对控制台「数据目录」。

## 在线升级

在「服务控制台 → 检查更新」手动检查 GitHub Releases 清单，下载当前平台 ZIP 并校验 SHA-256；下载、校验与安装阶段会在控制台显示进度条和当前操作说明：

- 安装版（`/Applications/BambuDeckLauncher.app` 或其他可写独立位置）停止服务后，把更新包里的自包含 `BambuDeckLauncher.app` 解到应用目录的暂存目录，再将当前应用重命名为 `BambuDeckLauncher.previous-<版本>.app`，把新应用移动到原位置。数据目录不变，退出旧启动器后重新打开应用即可。
- 便携版保持并排升级：在旧目录旁创建新目录，解压新版本并复制 `data/`、`logs/`，原目录保留用于回退。
- 应用位于只读 DMG、AppTranslocation 临时目录或当前用户不可写的目录时不能原地替换，会提示改为下载 DMG / PKG 手动安装。

所有下载包在安装前复核 SHA-256；校验失败不会替换应用或复制数据。

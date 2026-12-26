# 发布

桌面版由同一个 Go 可执行文件负责控制台与服务。无参数启动时显示 Wails 窗口；传入监听参数或设置 BAMBU_DECK_NO_BROWSER=1 则仅运行后端。完整构建需 Go 1.26+，macOS 启用 CGO，Windows 使用 WebView2。控制台内置页面与服务端口独立。

## 生成可升级的发布包

正式出包时从根目录运行 `go run ./tools/release --version vX.Y.Z`，把版本号替换成与 GitHub Release **完全一致**的标签（预发布例如 `v1.0.0-rc.7`）。构建器会将完整版本注入启动器并校验 `hms/hms-zh.json` 的版本与发布标签一致；省略时使用源码默认值。将两套 macOS 的 `.dmg`、`.pkg`、`.zip`，`bambu-deck-windows-amd64.zip`，`bambu-deck-hms-zh.json`、`bambu-deck-source.zip` 和各自的 `.sha256` 作为 Release 附件上传，勿改名。只有 Git 标签不够。不要用源码 ZIP 替代安装包。

首次缺少依赖时自动执行 npm ci。macOS 主机同时构建 Apple Silicon（arm64）与 Intel（amd64）两套自包含 `.app` 及 Windows x64 包，其他平台构建 Windows x64 包。自包含应用的网页、H5、HMS 清单和切片脚本位于 `Contents/Resources`；DMG 内含应用与「应用程序」快捷方式，PKG 安装到 `/Applications`。ZIP 保留旧版可识别的目录布局并携带同一个自包含应用，用于兼容在线升级和便携使用。macOS 使用系统 codesign 进行临时签名，DMG / PKG 未使用 Developer ID 签名或 Apple 公证。各平台仅一个 Go 入口。输出在 release，构建不会触碰现有安装数据。

仅界面使用 --ui-only；仅源码使用 --source-only。源码包按目录与文件类型筛选并检查敏感数据，不包含 Git 历史、构建缓存、账号和运行数据。发布前核对第三方授权及 DEPENDENCY_LICENSES.txt 中的 REVIEW 项。使用全新目录解压，检查 /healthz、登录、/ui 和 /h5/。

## 从启动器升级

1. 仅本机桌面控制台提供升级入口，不向 Web/H5、MCP 或局域网提供安装接口。点击「检查更新」才匿名查询 `LuzhongMakes/bambu_deck` 的 GitHub Releases（最近 100 项）。不发送系统登录信息、拓竹凭据或设备信息。正式版默认只查正式版；预发布版默认包含预发布版，可切换。跳过草稿和无效版本，按 SemVer 比较。若设置进程变量 `BAMBU_DECK_UPDATE_URL`，仅检查指定的 HTTPS JSON 版本源（兼容 `{"tag_name":"v1.0.1"}`），禁止从自定义源下载或安装。
2. 核对发布说明并点击下载。macOS 会弹出保存位置选择窗口下载 DMG 安装镜像；Windows 下载 ZIP。仅接收当前平台安装包，最大 512 MiB。控制台会显示下载百分比、已下载字节和 SHA-256 校验进度。优先使用 GitHub 的 SHA-256 摘要，缺失时要求同名 `.sha256` 附件。摘要只校验完整性，不是独立的发布者数字签名；缺少有效校验信息或校验失败不会留下安装包。
3. macOS 保存并校验完成后自动打开 DMG。先在菜单栏「停止服务并退出」关闭旧版应用，再把 DMG 中的 `BambuDeckLauncher.app` 拖入「应用程序」，提示已存在时选择「替换」，最后从「应用程序」重新打开；`~/Library/Application Support/Bambu Deck/` 中的数据和日志保持不变。Windows 版等待下发、切片任务完成并停止服务后，按原 ZIP 流程并排准备新版。取消 macOS 保存窗口不会下载或改动应用。
4. 检查版本、设备、模型、标签及切片设置。不会自动执行下载的代码；原应用外的私有扩展或自定义路径需另外核对。回退时退出新版，使用升级前的应用和 `data/`、`logs/` 备份。便携 ZIP 仍按原流程在旧目录旁解压并复制 `data/`、`logs/`，两份便携数据不会自动同步。

## 手动升级与恢复

1. 退出旧服务，完整备份数据目录下的 data 和 logs。安装版默认位于 `~/Library/Application Support/Bambu Deck/`，便携版位于解压目录；备份包括账号和凭据，不要作为发布附件。
2. DMG 打开后把 `BambuDeckLauncher.app` 拖入「应用程序」，或双击 PKG 安装到 `/Applications`。此前使用 ZIP 便携版时，退出旧服务后将旧 `data/`、`logs/` 复制到 `~/Library/Application Support/Bambu Deck/`，保留旧目录备份；或继续使用完整解压的 ZIP 便携目录。不要混用不同版本的资源目录。
3. 启动后核对设备、模型版本和草稿。需要回退时退出新版，使用旧应用及升级前的备份。旧版 WebDAV 配置即使仍在数据库中也不会触发模型同步。
4. 仅迁移模型时用模型库的本地导出和导入，不需要迁移账号。已存在于远端但不在本机的文件请先独立取回。

每个 ZIP、DMG、PKG 和 HMS 清单旁附同名 `.sha256` 文件。在 release 目录用 `shasum -a 256 -c 文件名.sha256` 检查，Windows 可用 `Get-FileHash` 对照摘要。详细安装和数据路径见[macOS 安装包、数据目录与升级](macos.md)。

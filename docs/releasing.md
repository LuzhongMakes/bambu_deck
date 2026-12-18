# 发布

桌面版由同一个 Go 可执行文件负责控制台与服务。无参数启动时显示 Wails 窗口；传入监听参数或设置 BAMBU_DECK_NO_BROWSER=1 则仅运行后端。完整构建需 Go 1.26+，macOS 启用 CGO，Windows 使用 WebView2。控制台内置页面与服务端口独立。手动检查更新可通过进程环境变量 BAMBU_DECK_UPDATE_URL 指定 HTTPS 版本接口，响应格式为 {"tag_name":"v1.0.1"}，未配置时不发送请求。

在根目录运行 go run ./tools/release。首次缺少依赖时自动执行 npm ci。macOS 构建本机应用及 Windows x64 包，其他平台构建 Windows x64 包。macOS 使用系统 codesign 进行本机签名。各平台仅一个 Go 入口。输出在 release，构建不会触碰现有安装数据。

仅界面使用 --ui-only；仅源码使用 --source-only。源码包按目录与文件类型筛选并检查敏感数据，不包含 Git 历史、构建缓存、账号和运行数据。发布前核对第三方授权及 DEPENDENCY_LICENSES.txt 中的 REVIEW 项。使用全新目录解压，检查 /healthz、登录、/ui 和 /h5/。

## 本地升级与恢复

1. 退出旧服务，完整备份安装目录下的 data 和 logs。备份包括账号和凭据，不要作为发布附件。
2. 在新目录完整解压匹配平台的压缩包。将原 data、logs 复制到新版同级目录，保留旧版备份。不要混用不同版本的 static 和可执行程序。
3. 启动后核对设备、模型版本和草稿。需要回退时退出新版，使用旧程序及升级前的备份。旧版 WebDAV 配置即使仍在数据库中也不会触发模型同步。
4. 仅迁移模型时用模型库的本地导出和导入，不需要迁移账号。已存在于远端但不在本机的文件请先独立取回。

每个 ZIP 旁附同名 .sha256 文件。在 release 目录用 shasum -a 256 -c 文件名.zip.sha256 检查，Windows 可用 Get-FileHash 对照摘要。README 和 docs/screenshots 需要保持相对位置。

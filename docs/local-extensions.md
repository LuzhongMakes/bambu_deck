# 本机构建扩展

公开包中只有构建工具和说明。必须另有可信的本地自研桥接源码。官方网络插件不是桥接源码，脚本不会从动态库提取实现、下载代码或修改 Bambu Studio。运行构建脚本不需要账号、令牌、打印机或网络连接。仅在你有权使用的环境中构建和运行。

## 准备材料

- 两个平台均需本机 Go 工具链。macOS 使用 Xcode 命令行工具；Windows x64 请在 Visual Studio x64 Native Tools 环境运行。编译器、插件和应用应匹配本机架构。
- 云打印：源码目录含 cloud_print_bridge.cpp。先在本机 Bambu Studio 安装官方网络插件。macOS 使用用户的 BambuStudio/plugins/libbambu_networking.dylib，Windows 使用 BambuStudio/plugins/bambu_networking.dll 或 Studio 安装目录下的插件。非默认路径可设置 CLOUD_PRINT_PLUGIN_PATH，启动服务时也应使用同一路径。运行时还需本机 Studio 配置目录。
- 云摄像头：源码目录含 cloud_camera_native_bridge.py 和完整的 cloud_camera_native 子目录（包括 dtls_pipe.c 和相关 Python 模块）。使用安装有 PyInstaller 及自研模块所需包的 Python，可用 PYTHON_BIN 指定解释器。需要 OpenSSL 3 头文件、链接库与运行库，可设置 OPENSSL_ROOT_DIR。macOS 默认检查 Homebrew 路径；Windows 需将 OpenSSL 的 bin 目录加入系统 PATH。保留本机 OpenSSL 安装。

## 在已解压的应用目录运行

先停止服务。把示例路径换成本机源码目录（也可指向其上一级，工具会查找 scripts 子目录）。如果从源码仓库运行，请增加 -app 参数指向已解压且含启动器的目标目录。

~~~sh
go run ./tools/extensions/main.go -src "/path/to/local/scripts" -check
go run ./tools/extensions/main.go -src "/path/to/local/scripts" -kind print
go run ./tools/extensions/main.go -src "/path/to/local/scripts" -kind camera
~~~

Windows 路径示例：

~~~powershell
go run ./tools/extensions/main.go -src "D:/local/scripts" -kind all
~~~

可用 BAMBU_DECK_EXTENSION_SOURCE 代替 -src。默认 all 同时生成两项。-check 只做初检，最终以本机编译和加载结果为准。脚本使用临时目录，全部编译成功才安装到启动器同级的 cloud-print/ 和 cloud-camera/，后者包含 dtls-pipe。安装后重启服务。如曾配置 CLOUD_CAMERA_BRIDGE_COMMAND 或 CLOUD_PRINT_BRIDGE_COMMAND，检查其是否仍指向旧版本。

再次安装时加 -replace 只替换带 .deck-local 标记的目录，原目录保存在安装路径下的 .extensions-backup-*。手动回退时先停止服务，将当前扩展移出，再从该备份恢复同名目录。遇到未标记目录，先自行备份并移出。卸载时停止服务并移走相应扩展目录。

## 发布边界

构建结果仅供当前机器使用。用 go run ./tools/release 生成公开压缩包，不要直接压缩已使用的应用目录。扩展生成物、历史备份、私有源码和官方插件均不属于公开包。第三方使用条件见[第三方声明](../THIRD_PARTY_NOTICES.md)。

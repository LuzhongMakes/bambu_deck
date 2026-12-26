# Bambu Deck

这是独立的个人非商业学习版。请使用本项目自己的数据目录和 8020 端口。不要从其他项目复制账号、数据库、私有插件或 Git 历史。

使用 go run ./tools/release 构建桌面 Web、H5、Go 后端、macOS（Apple Silicon arm64 与 Intel amd64）和 Windows 包、HMS 中文说明清单及源码包。仅保留一个 Go 程序入口。macOS 使用 release/bambu-deck-darwin-arm64/BambuDeckLauncher.app 和 release/bambu-deck-darwin-amd64/BambuDeckLauncher.app，保留 data、logs。隔离验证 /healthz、登录、/ui 和 /h5/。

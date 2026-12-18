# Go 主服务

入口 cmd/bambu-deck/main.go。使用 go run ./cmd/bambu-deck --env=local 启动。配置来源为环境变量和 data/.env。默认服务端口 8020，桌面端 /ui，移动端 /h5/，健康检查 /healthz。

internal/server 负责 API、认证及任务调度；internal/storage 维护 SQLite；internal/threemf 处理分盘和切片元数据。切片任务按需启动 slicer/slicer_worker.py，它使用同目录的 bambu_studio_slice.py 调用外部 CLI。没有额外常驻服务。

# 桌面端与 H5

桌面 Vue / Element Plus 应用位于 frontend，移动端 uni-app 位于 frontend_h5。二者使用同一后端和登录态。分别通过 /ui 和 /h5/ 访问。切片工作台只在桌面端提供。

从根目录执行 go run ./tools/release --ui-only，依次构建桌面端和 H5。首次安装依赖使用 npm ci，重新安装可在各目录执行 npm ci。产物写入 static/element-ui 和 static/h5，不手工修改或提交。开发服务器命令分别是 npm run dev 和 npm run dev:h5，在各自目录执行。

模型库的几何预览和切片走线为不同视图。路径解析在 Worker 中执行；在 frontend 中运行 npm run test:toolpath 验证层与路径解析。修改共享接口时对照 [接口文档](api-reference.md) 验证两端。

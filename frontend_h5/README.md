# Bambu Deck移动前端

独立于桌面 `frontend` 的跨端客户端，首要交付 H5，并保持同一份业务源码可编译到微信小程序和 uni-app App。

## 技术栈

- uni-app + Vue 3 + TypeScript
- Pinia
- Wot Design Uni
- Vite 5

`@dcloudio/*` 依赖使用同一精确版本，避免编译器与运行时不一致。当前依赖和构建脚本兼容项目已使用的 Node.js 22+。

## 开发与构建

```bash
cd frontend_h5
npm ci
npm run typecheck
npm run build:h5
npm run build:mp-weixin
npm run build:app
```

- H5 构建输出：`dist/build/h5`
- H5 同步部署目录：`../static/h5`
- 微信小程序输出：`dist/build/mp-weixin`
- App 前端资源输出：`dist/build/app`
- H5 后端入口：`/h5`

H5 本地开发可使用 `npm run dev:h5`，默认把 `/api` 代理到 `http://127.0.0.1:8020`。项目服务由使用者自行启动。

## 分层

- `src/platform`：运行平台、文件选择、下载和摄像头能力适配
- `src/services`：统一 HTTP、上传和业务 API
- `src/stores`：鉴权、dashboard、模型库状态与局部刷新
- `src/components`：跨页面稳定图片、实时流、导航组件
- `src/pages`：移动工作流页面，不复制桌面抽屉布局

## 平台边界

- H5 使用后端同源 HttpOnly JWT Cookie，不在前端持久化系统密码或 Access Code。
- 小程序与 App 需在账号页配置可访问的 HTTPS 后端地址；正式跨公网发布前应补充可撤销的移动端 Bearer token，不能长期保存系统密码。
- MJPEG 与 Canvas 插帧当前只在 H5 开放。微信小程序和 App 回退静态快照，后续应通过 WebSocket/FLV 中继或原生适配实现实时视频。
- `build:app` 只编译 uni-app 前端资源；Android/iOS 安装包、签名和应用权限仍需 HBuilderX 或对应 DCloud 原生打包工具链。
- 浏览器文件下载当前只在 H5 开放。小程序/App 可上传、导入模型，但导出保存需要平台文件系统适配。

## 安全约束

- 只支持中国区拓竹账号与 P1S。
- 不引入 Home Assistant。
- 不在前端拼接已验证的温控或 3MF 打印 MQTT payload，统一调用 Python/Go 对齐的后端 API。
- 不提交或打包 `data`、模型缓存、Access Code、token 和真实打印机序列号。

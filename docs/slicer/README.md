# 切片工作台设计文档

本目录用于沉淀「切片工作台」模块的产品、交互、技术和实施设计。当前已进入阶段化开发，文档同时记录已确认边界、实现策略和后续验收口径。

## 文档索引

- [01-product-requirements.md](01-product-requirements.md)：产品需求、范围、角色、核心流程。
- [02-ux-design.md](02-ux-design.md)：桌面端页面结构、工作台布局、关键交互、状态设计。
- [03-technical-design.md](03-technical-design.md)：总体架构、Bambu Studio CLI 调用、草稿与切片队列设计。
- [04-api-data-model.md](04-api-data-model.md)：SQLite 表、文件目录、API 草案、上传到模型库流程。
- [05-reference-research.md](05-reference-research.md)：OrcaSlicer、OrcaSlicer-bambulab、现有脚本和 CLI 参考结论。
- [06-acceptance-and-roadmap.md](06-acceptance-and-roadmap.md)：验收标准、风险、阶段路线图和暂不做事项。

## 已确认的 V1 边界

- 支持输入 `3MF`、`STL`、`OBJ`。
- `STEP/STP` 第一版不做。
- H5 页面不提供切片工作台入口。
- 切片工作台只在桌面 Web 中出现。
- 一次切片或导出只针对一个盘。
- 支持多盘 3MF 打开、编辑、移动模型到目标盘。
- 草稿持久化，切片成功后默认保留草稿。
- 需要本机安装 Bambu Studio，系统只做自动探测和路径配置，不随包分发 Bambu Studio。
- 输出支持下载 `.gcode.3mf` 和导入模型库，不在 V1 直接下发打印。

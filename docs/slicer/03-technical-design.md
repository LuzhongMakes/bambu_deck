# 切片工作台技术设计

## 总体架构

切片工作台采用「前端 Three.js 编辑 + 后端草稿/队列 + 独立切片执行器」的结构。

```mermaid
flowchart LR
    UI["桌面 Web 切片工作台"] --> API["Go 后端 API"]
    API --> DB["SQLite"]
    API --> FS["data/slicer 文件区"]
    API --> Queue["切片任务队列"]
    Queue --> Executor["共享切片执行器"]
    Executor --> Bambu["Bambu Studio CLI"]
    Executor --> Output[".gcode.3mf 输出"]
    Output --> Library["模型库版本"]
```

Python 和 Go 后端都通过同一个执行器协议调用切片能力，避免在两个技术栈里重复实现复杂的 CLI 参数拼装和 `.gcode.3mf` 打包逻辑。V1 推荐先复用并增强 `slicer/bambu_studio_slice.py`，让 Python/Go 都以子进程方式调用它，输入 manifest JSON，输出结构化 JSON。

## 核心模块

### 前端编辑器

前端负责：
- 上传文件。
- Three.js 加载 STL/OBJ/3MF 的可视模型。
- 维护用户编辑态。
- 拖拽模型到盘。
- 修改位置、旋转、缩放。
- 调用保存和切片 API。

前端不直接调用 Bambu Studio，也不直接修改 `.gcode.3mf`。

### 后端草稿服务

后端负责：
- 接收源文件并保存。
- 创建草稿。
- 保存 manifest。
- 生成缩略图缓存。
- 提供草稿列表、打开、复制、删除、恢复。
- 将切片任务入队。

### 切片执行器

执行器负责：
- 探测 Bambu Studio CLI。
- 读取草稿 manifest。
- 根据 `target_plate_id` 只选择目标盘上的实例，并拒绝空盘切片。
- 生成 Bambu Studio 可消费的临时工作目录。
- 调用 Bambu Studio CLI。
- 收集日志。
- 生成 `.gcode.3mf`。
- 输出结果 JSON。

## Bambu Studio CLI 策略

当前项目已有 `slicer/bambu_studio_slice.py`，已经支持：
- 自动探测 Bambu Studio。
- 指定打印机、工艺、耗材预设。
- 指定层高。
- 自动摆盘、自动朝向。
- 导出 3MF 与 `.gcode.3mf` 打包。

V1 不建议从零实现切片算法。系统只做参数管理、工作文件生成、任务编排和结果归档。

预设传递规则：
- manifest 中的 `presets.printer`、`presets.process`、`presets.filaments` 会由 `slicer/slicer_worker.py` 传给 `slicer/bambu_studio_slice.py`。
- 这些字段既可以填写 Bambu Studio 预设 JSON 路径，也可以填写预设名称。
- CLI 包装脚本会在 `BAMBU_STUDIO_CONFIG_ROOT` 或 Bambu Studio 默认配置目录下搜索 `system`、`user` 配置。
- 找不到预设时真实切片失败并返回结构化错误，避免悄悄用默认参数切错。

基础参数覆盖规则：
- manifest 中的 `slice_params.layer_height` 会写入 `layer_height` 和 `initial_layer_print_height`。
- `slice_params.bed_type` 会映射为 `curr_bed_type`。
- `slice_params.infill_sparse_density` 会同时写入 `infill_sparse_density` 和 `sparse_infill_density`，兼容不同配置命名。
- `slice_params.support_enable`、`slice_params.brim_type`、`slice_params.print_sequence` 会通过临时 settings JSON 追加到 Bambu Studio CLI 的 `--load-settings`。
- 预设先加载，当前草稿参数覆盖 settings 后加载，确保 UI 中的本次调整优先级更高。

## 多盘与待摆区实现

后端 manifest 是唯一可信草稿状态。推荐结构：

```json
{
  "version": 1,
  "name": "example",
  "sources": [],
  "plates": [],
  "staging": [],
  "presets": {},
  "slice_params": {},
  "updated_at": "2026-07-30T00:00:00+08:00"
}
```

每个对象实例保存：
- `source_id`。
- `object_id`。
- `instance_id`。
- `plate_id` 或 `staging`。
- `name`。
- `transform`，包含位置、旋转、缩放。
- `filament_index`。
- `locked`。
- `visible`。

一次切片只选择一个 `plate_id`。切片执行器只把目标盘上的对象写入本次临时工作目录。

执行器的目标盘选择规则：
- 优先读取 `plates[].objects` 中声明的实例 ID。
- 同时兼容 `instances[instance_id].plate_id`，避免前后端保存时字段不同步。
- 隐藏对象不参与切片。
- 如果目标盘不存在、目标盘没有实例、实例源文件缺失，任务失败并返回中文错误。
- STL/OBJ 目标盘会生成临时模型和 `assemble_list.json`，把缩放、旋转、位置和耗材索引交给 Bambu/Orca CLI。
- 3MF 目标盘暂时继续走普通 input 路径，避免 assemble-list 对 3MF 源格式支持不完整导致失败。

## assemble-list 使用建议

OrcaSlicer 的 `--load-assemble-list` 逻辑支持从 JSON 中声明：
- `plates`。
- 盘名称。
- 是否需要自动摆盘。
- 盘参数。
- 对象路径。
- 对象数量。
- 耗材分配。
- `pos_x`、`pos_y`、`pos_z`。
- 对象打印参数。
- 高度范围参数。
- 组装索引。

代码参考 `/private/tmp/orca-slicer-prd-reference/src/OrcaSlicer.cpp`。已确认该路径清晰支持位置和耗材。旋转与缩放在已检查的 `load_assemble_plate_list` 分支中没有看到等价 JSON 字段，因此 V1 设计应采用双层策略：

- manifest 永久保存完整 transform。
- 切片前将旋转、缩放落地到临时 mesh 或临时 3MF。
- 再用 assemble-list 负责盘、对象、位置和耗材。

这样可以避免手动拼复杂 3MF XML，同时不丢失用户编辑态。

当前实现状态：
- `slicer/slicer_worker.py` 会为 STL/OBJ 目标盘生成 `data/slicer/jobs/<job_id>/assemble_list.json`。
- STL/OBJ 的缩放和 XYZ 旋转会在切片前写入 `data/slicer/jobs/<job_id>/transformed/` 下的临时 mesh。
- `slicer/bambu_studio_slice.py` 通过临时 `load_assemble_list` settings JSON 把 assemble-list 传给 CLI。
- assemble-list 模式不会同时传普通 input 文件，符合 Orca/Bambu CLI 对 `load_assemble_list` 的互斥约束。
- 无 3MF 模板时，包装脚本会合成最小 `.gcode.3mf` 元数据，保证 STL/OBJ 切片结果可以进入模型库闭环。
- 多盘 3MF 作为打包模板时，只保留目标盘的 `Metadata/plate_N.*` 元数据和新生成的目标盘 gcode，避免非目标盘缩略图或 plate json 混入单盘导出结果。
- 3MF 工程会解析 `Metadata/model_settings.config` 中的盘信息、`model_instance` 对象归属和 `assemble_item` 变换矩阵，并据此初始化 manifest；多盘工程首次打开时会保留原始盘名、打印板类型、对象名称和所在盘。
- inspect 还会读取 `Metadata/project_settings.config` 的 `printable_area`、打印高度、机型、喷嘴和默认工艺，并读取根 3MF 的 build item；manifest 使用打印板中心为 X/Y 原点，同时以 `source_transform` 保留原始 build matrix，避免直接使用 `assemble_item` 的近似位置导致预览偏移。
- Three.js 预览按 `source_build_index` 提取当前 manifest 实例，不再为每个实例重复展示整套 3MF；同一源文件在组件生命周期内只下载和解析一次。
- 预览坐标层统一执行切片器 Z-up 到 Three.js Y-up 的转换，保持模型毫米尺寸，只做平面居中和落板；打印板宽度、深度来自 3MF `printable_area`，不再固定假设为 256 mm。
- 编辑器已接入 Three.js `TransformControls`，支持视图内移动、旋转、缩放、聚焦和重置；移动使用 world space，旋转与缩放使用 local space，拖动 gizmo 时会暂时禁用 OrbitControls。
- 视图变换与 manifest 的切片器 X/Y/Z 坐标会双向转换，右侧参数面板同步提供位置、旋转、缩放三轴数值编辑，并沿用草稿自动保存机制。
- manifest 会保留 3MF 对象的原始变换矩阵及平移量；切片任务按源 3MF 生成目标盘临时副本，仅保留选中 build item，并把编辑后的平移、旋转、缩放同步写入根 build 与 `model_settings.config` assemble 矩阵。原始上传文件不会被改写。
- 临时 3MF 会固定保留 core/production 标准命名空间前缀，避免 `requiredextensions="p"` 与 XML 序列化前缀不一致导致 Bambu Studio 拒绝解析。
- 3MF 的层高、打印板、支撑、裙边和打印顺序会直接覆盖临时副本的 `Metadata/project_settings.config`；STL/OBJ 才使用临时 process profile，避免 3MF 原工程被误判为切换到不兼容工艺。

## 任务队列

V1 串行执行切片任务。原因：
- Bambu Studio CLI 启动成本高。
- 多任务并发容易争抢配置目录和临时目录。
- 用户更关心稳定输出。

队列规则：
- 同一时刻只有一个 `running` 任务。
- 等待中任务可以取消。
- 运行中任务可以请求取消，Python/Go 后端会轮询 `slicer_jobs.status`，发现 `cancelled` 后终止 worker 子进程并保留 `result.json` 与 `slicer.log`。
- 真实切片任务支持超时保护。Python/Go 后端读取 `slice_timeout_seconds`，外层负责终止共享 worker；worker 会继续把 `--timeout` 传给 `slicer/bambu_studio_slice.py`，让 Bambu Studio CLI 包装器也具备内层超时。
- 浏览器关闭不影响任务。
- 任务日志实时落盘。

日志规则：
- 每个任务目录固定写入 `slicer.log` 和 `result.json`。
- `slicer.log` 记录任务开始、执行命令、worker stdout/stderr、返回码、输出文件和错误摘要。
- 前端「日志」按钮读取 `/api/slicer/jobs/{job_id}/log`，优先返回 `slicer.log`，没有日志时回退到 `result.json`。
- 日志用于排查 CLI 路径、预设解析、assemble-list、Bambu Studio stderr 和打包失败。

## 调度

Go 负责切片队列和任务管理，按需调用 slicer/slicer_worker.py。

## 文件锁与单进程所有权

如果用户同时启动 Python 和 Go，两边可能同时调度任务。需要在 `data/slicer/queue.lock` 上做跨进程锁。

规则：
- 任一后端调度任务前必须获得锁。
- 获得锁后扫描 `queued` 任务并领取一个。
- 领取任务时写入 `owner_runtime`、`owner_pid`、`started_at`。
- 如果 owner 进程已不存在，任务可被恢复为 `queued` 或 `failed`。

## 错误处理

必须结构化返回：
- Bambu Studio 未安装。
- CLI 路径不可执行。
- 源文件丢失。
- 模型解析失败。
- 参数不兼容。
- 目标盘为空。
- 切片进程超时。
- 输出文件缺失。
- 导入模型库失败。

前端展示用户可理解的中文信息，同时保留日志下载入口。

## 诊断脚本

使用 Go 测试及切片工作台验证切片执行环境。

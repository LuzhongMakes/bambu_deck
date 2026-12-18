# 切片工作台验收与路线图

## V1 验收标准

### 草稿

- 可以上传 3MF/STL/OBJ 创建草稿。
- 草稿列表显示预览图、名称、盘数量、最近保存时间、机型和层高。
- 草稿可以打开、重命名、复制、删除到回收站、恢复。
- 编辑 2 秒左右后自动保存。
- 浏览器刷新后恢复到最近一次保存状态。

### 编辑器

- 3D 视图区可以显示模型和打印板。
- 左侧可以看到待摆区和所有盘。
- 底部可以切换盘。
- 模型可以在盘和待摆区之间移动。
- 多盘 3MF 可以只选择一个盘导出。
- 模型可以调整位置、旋转、缩放。
- 模型可以分配耗材预设。

### 参数

- 可以选择 Bambu Studio 路径。
- 可以读取机型、耗材、工艺预设。
- 可以设置打印板、层高、填充、支撑、裙边、打印顺序。
- 不支持的参数组合要给出明确提示。

### 切片

- 点击切片后生成后台任务。
- 同一时间只运行一个切片任务。
- 任务可查看状态和日志。
- 浏览器关闭不取消任务。
- 任务可以取消。
- 成功后可下载 `.gcode.3mf`。
- 成功后可导入模型库。
- 成功后询问是否保留草稿，默认保留。
- 失败或取消不会删除草稿。

### 双后端

- Python 后端和 Go 后端 API 表现一致。
- 同一个 SQLite 和 `data/slicer/` 目录下，不能重复领取同一切片任务。
- Go 发布包需要包含脚本执行器和必要静态资源，但不包含 Bambu Studio。
- Go 发布包需要包含 `slicer/slicer_worker.py`、`slicer/bambu_studio_slice.py`、使用 Go 测试及切片工作台验证切片执行环境。

## 主要风险

### Bambu Studio CLI 差异

不同平台、不同版本 Bambu Studio 的 CLI 参数和输出可能不同。应在设置页展示当前检测到的版本，并在日志中保存完整 CLI 命令和 stdout/stderr。

### 3MF 私有字段兼容

Bambu/Orca 3MF 包含大量私有元数据。V1 不能承诺完整保留所有外部工程语义。解决方式是保留原始文件，并让 manifest 成为本系统编辑态来源。

### OBJ 兼容性

本机测试 OBJ 可被 CLI 解析，但官方帮助对 OBJ 支持不如 3MF/STL 明确。V1 支持 OBJ，同时在解析失败时提示用户转换为 STL 或 3MF。

### Three.js 与 CLI 坐标差异

前端坐标、旋转方向、单位和 CLI/切片器可能有差异。必须建立转换层，并用小方块、非对称模型、旋转模型做回归样例。

### 并发与双后端

用户可能同时启动 Python 和 Go。必须做跨进程锁，避免两个后端同时执行切片任务。

## 阶段路线图

### 当前实现进度

- Phase 0/1 已具备可验证地基：共享切片 worker、CLI 包装、SQLite schema、Python/Go API、跨后端队列锁和 dry-run 诊断脚本已落地。
- Phase 2 已进入桌面 Web 可用态：导航入口、草稿上传/列表、回收站、CLI 路径配置和最近切片任务面板已落地。
- Phase 3/4 已完成首版功能链路：编辑器 MVP、目标盘选择、后台切片任务、日志查看、取消、下载 `.gcode.3mf` 和导入模型库已接入。
- 单盘 `.gcode.3mf` 打包已补强：多盘 3MF 模板会过滤非目标盘 plate 元数据，避免目标盘导出后缩略图、plate json 被其他盘污染。
- Bambu Studio 预设读取已落地：Python/Go 后端提供 `/api/slicer/presets`，桌面端基础参数支持机型、工艺、耗材预设搜索选择，并保留手动输入兜底。
- 切片基础参数下发已补强：层高、打印板、填充、支撑、裙边和打印顺序会通过临时 settings JSON 进入 Bambu Studio CLI，不再只停留在草稿 UI。
- 诊断脚本已增强：dry-run 使用不可导出的内部诊断包验证合成链路；只有 real-run 生成可下载、可打印的 `.gcode.3mf` 正式产物。
- 真实切片超时保护已对齐：Python service、Go 后端、共享 worker 和诊断脚本都会传递/执行 `slice_timeout_seconds`，避免 Bambu Studio CLI 异常卡死。
- 多盘 3MF 草稿初始化已对齐：Python/Go 会读取 `model_settings.config` 中的盘、对象归属和 `assemble_item` 变换矩阵；即使工程尚未生成 `Metadata/plate_N.*` 衍生文件，也能按 XML 中的盘号恢复草稿结构。
- 3MF 实际摆放与打印板尺寸已补全：Python/Go 会读取根 build item 和 `project_settings.config#printable_area`，以打印板中心初始化编辑坐标，并保留原始 build matrix。
- Three.js 预览正确性已补强：模型保持毫米比例、统一 Z-up/Y-up 坐标转换、按 `source_build_index` 提取当前对象，并对同一源文件复用下载与解析结果；坐标输入不再触发模型重新下载。
- Three.js 直接编辑已落地：`TransformControls` 支持移动、旋转和缩放，移动使用 world space，旋转与缩放使用 local space；变换会回写 manifest，并可在右侧三轴数值面板继续精确调整。
- 3MF 编辑后切片已闭环：共享 worker 会生成目标盘临时 3MF，过滤非目标 build item，并同步更新 build/assemble 变换和盘归属；Python/Go 后端复用同一实现。
- Bambu CLI 参数映射已按真实配置修正：manifest 的 `support_enable` 映射为 `enable_support=0/1`，`auto` 映射为 `auto_brim`，打印顺序映射为 `by layer`/`by object`；3MF 参数直接写入临时 `project_settings.config`。
- Phase 5 自动摆盘已升级为基于模型真实 AABB footprint 的 shelf packing；摆放后由前端校验打印板越界、打印高度、低于打印板和模型重叠，整盘放不下时不会写入半成品位置。
- 自动朝向已从“重置角度并交给 CLI”升级为前端真实几何评估：逐个比较模型正交朝向，选择能放入当前打印板且高度最低的方向，重新落板并写回 manifest，避免切片阶段再次改变用户已确认的朝向。
- 多盘整理已支持桌面端拖拽：当前盘或待摆区模型可投放到左侧/底部任意盘，也可拖回待摆区；每次移动都会同步重建 manifest 的 `plate.objects`、`instance.plate_id` 和 `staging`。
- 参数校验已形成双层保护：桌面端即时校验层高、填充和缩放，共享 worker 再校验枚举、耗材索引及三轴变换的有限值和正缩放，Python/Go 后端共享同一执行结果。
- Go 发布包已包含共享切片脚本和一键环境诊断入口；Go 后端按平台自动探测 Python 3，并保留 `PYTHON` 环境变量最高优先级。
- macOS 真实样例验证通过：对 `6通，五进一出管道.3mf` 施加 10 mm 位移、15 度 Z 旋转和 1.05 倍缩放后，Bambu Studio 02.07.01.62 成功生成 21,990,089 字节 gcode，并打包出 6,851,874 字节 `.gcode.3mf`；gcode MD5、目标盘元数据、标准命名空间和最终矩阵均校验通过。
- 当前保留风险：Windows Bambu Studio CLI 和更多复杂多盘/多组件 3MF 样例仍需发布环境实机验证；当前自动摆盘使用矩形 AABB footprint，不等同于切片器基于网格轮廓的紧密排版，自动朝向也仍未落地。

### Phase 0：验证脚本与样例

- 增强 `slicer/bambu_studio_slice.py` 为 manifest 输入。
- 准备 3MF/STL/OBJ 样例。
- 验证机型、耗材、层高、打印板参数。
- 验证单盘输出 `.gcode.3mf`。

### Phase 1：后端草稿与队列

- SQLite 表迁移。
- 文件目录管理。
- 草稿 CRUD。
- 上传和 inspect API。
- 切片任务队列。
- 执行器调用。

### Phase 2：桌面 Web 草稿管理

- 顶部导航新增「切片工作台」。
- 草稿列表。
- 新建草稿上传。
- Bambu Studio 路径配置。
- 切片队列查看。
- 回收站。

### Phase 3：编辑器 MVP

- Three.js 打印板。
- STL/OBJ/3MF 预览。
- 左侧模型树。
- 底部盘条。
- 右侧基础参数。
- 保存与自动保存。

### Phase 4：切片结果闭环

- 发起切片。
- 任务状态。
- 日志查看。
- 下载 `.gcode.3mf`。
- 导入模型库。
- 成功后保留/删除草稿确认。

### Phase 5：体验增强

- 自动摆盘。
- 自动朝向。
- 多盘 3MF 拖拽整理。
- 预览图优化。
- 参数校验增强。
- 跨平台发布验证。
- 发布包切片环境诊断脚本。

## 暂不做清单

- STEP/STP。
- H5 切片入口。
- 直接发起打印。
- 支撑绘制。
- 接缝绘制。
- 涂色。
- 切割。
- 局部修改器。
- 原始 JSON 参数编辑。
- 内置 Bambu Studio。

## 开发前检查清单

- 用户确认本设计文档。
- 明确第一批样例文件。
- 确认 Bambu Studio 最低支持版本。
- 确认 Windows 发布包对 Python 执行器的打包方式。
- 确认模型库导入时新建模型和追加版本的默认策略。

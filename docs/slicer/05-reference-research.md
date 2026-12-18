# 切片工作台参考调研

## 本项目现状

现有脚本：

```text
slicer/bambu_studio_slice.py
```

该脚本已经具备较多可复用能力：
- 查找 Bambu Studio CLI。
- 调用 CLI 进行切片。
- 支持机型、工艺、耗材预设。
- 支持层高。
- 支持自动摆盘和自动朝向。
- 支持导出 3MF 与 `.gcode.3mf`。
- 会检查模板 3MF 的关键元数据。

本机已确认 Bambu Studio 路径：

```text
/Applications/BambuStudio.app/Contents/MacOS/BambuStudio
```

版本：

```text
BambuStudio-02.07.01.62
```

Bambu Studio CLI 官方帮助更明确写出 3MF/STL，但实际测试 `BambuStudio --info tests/data/20mm_cube.obj` 可以正常解析 OBJ，返回尺寸、面数、流形状态和体积，因此 V1 可以支持 OBJ，但文档中要保留兼容性提示。

## 参考项目

已拉取完整参考源码：

```text
/private/tmp/orca-slicer-prd-reference
/private/tmp/orca-bambu-prd-reference
```

重要参考文件：

```text
src/OrcaSlicer.cpp
src/slic3r/GUI/PartPlate.hpp
src/slic3r/GUI/PartPlate.cpp
src/slic3r/GUI/Jobs/ArrangeJob.cpp
src/slic3r/GUI/Jobs/OrientJob.cpp
src/slic3r/GUI/Gizmos/GizmoObjectManipulation.cpp
src/libslic3r/Format/bbs_3mf.cpp
src/libslic3r/PrintConfig.cpp
```

## Orca 多盘模型

`PartPlateList` / `PartPlate` 体系提供了可参考的产品模型：
- 多盘列表。
- 当前盘。
- 不可打印或待处理区域。
- 创建、删除、选择、重排盘。
- 对象实例加入或移出盘。
- 对象跨盘移动。

这与本系统要做的「底部盘条 + 待摆区 + 当前盘切片」一致。

## 自动摆盘与自动朝向

Orca 将自动摆盘和自动朝向作为独立后台 Job，而不是 UI 直接阻塞执行。这对本系统有两个启发：

- 前端点击自动摆盘后应进入短暂任务态，完成后更新 manifest。
- 切片前也可以通过 CLI 参数或 assemble-list 的 `need_arrange` 做最终摆盘校正。

V1 设计中，前端可以先做基础拖拽和手动调整，自动摆盘优先交给 Bambu Studio CLI 或执行器。

## 3MF 保留策略

Orca/Bambu 的 BBS 3MF 中包含模型、盘、缩略图、配置、组装等私有扩展。直接手写完整 3MF 风险较高。V1 不建议直接拼所有 XML，而是采用：

- 原始 3MF 保留。
- manifest 记录我们的编辑态。
- 切片时生成临时工作目录。
- 必要时生成临时 mesh 或临时 3MF。
- 交给 Bambu Studio CLI 输出最终 `.gcode.3mf`。

## assemble-list 结论

`src/OrcaSlicer.cpp` 中 `load_assemble_plate_list` 和 `construct_assemble_list` 说明 CLI 可以读取一份 JSON 组装清单。已确认字段能力包括：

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

已检查代码片段中没有看到旋转和缩放字段。因此设计上不能只依赖 assemble-list 保存完整编辑态。旋转和缩放应由 manifest 保存，并在切片前通过临时模型转换落地。

## 对本系统的建议

1. 继续复用 Bambu Studio CLI，不做切片算法。
2. 用 manifest 作为草稿主格式。
3. 用执行器统一封装 CLI，Python/Go 都调用同一协议。
4. 使用 SQLite 保存草稿、任务和设置索引。
5. 使用文件系统保存源文件、manifest、缩略图、输出和日志。
6. 第一版严格控制参数规模，先做好高频路径。

## 代理记录

如果后续拉取参考项目或 Git 网络失败，可在临时命令中加载本地代理：

```bash
export https_proxy=http://127.0.0.1:7890
export http_proxy=http://127.0.0.1:7890
export all_proxy=socks5://127.0.0.1:7890
```

这些代理设置只用于开发时命令，不写入项目配置、发布包或运行时环境。


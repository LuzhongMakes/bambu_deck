# 切片工作台 API 与数据模型

## 文件目录

推荐目录：

```text
data/
  slicer/
    sources/
      <source_id>/
        original.3mf
        original.stl
        original.obj
        meta.json
    drafts/
      <draft_id>/
        manifest.json
        autosave.json
        thumbnails/
        working/
    jobs/
      <job_id>/
        request.json
        result.json
        slicer.log
        output.gcode.3mf
    recycle/
      drafts/
```

源文件不跟随草稿删除而立刻删除，只有确认没有任何草稿引用后才允许清理。

## SQLite 表

### slicer_sources

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer primary key | 源文件 ID |
| filename | text | 原始文件名 |
| file_ext | text | 3mf/stl/obj |
| sha256 | text | 去重校验 |
| size_bytes | integer | 文件大小 |
| path | text | 本地保存路径 |
| created_at | text | 创建时间 |

### slicer_drafts

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer primary key | 草稿 ID |
| name | text | 草稿名 |
| status | text | active/deleted |
| manifest_path | text | manifest 路径 |
| thumbnail_path | text | 封面 |
| plate_count | integer | 盘数量 |
| object_count | integer | 对象数量 |
| printer_preset | text | 机型预设 |
| process_preset | text | 工艺预设 |
| layer_height | text | 层高 |
| last_job_id | integer | 最近切片任务 |
| deleted_at | text nullable | 删除时间 |
| created_at | text | 创建时间 |
| updated_at | text | 更新时间 |

### slicer_jobs

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer primary key | 任务 ID |
| draft_id | integer | 草稿 ID |
| target_plate_id | text | 目标盘 |
| status | text | queued/running/succeeded/failed/cancelled |
| progress | integer | 0-100 |
| owner_runtime | text | python/go |
| owner_pid | integer | 领取任务的进程 |
| request_path | text | 请求 JSON |
| result_path | text | 结果 JSON |
| output_path | text | `.gcode.3mf` |
| log_path | text | 日志 |
| error_message | text | 错误摘要 |
| created_at | text | 创建时间 |
| started_at | text | 开始时间 |
| finished_at | text | 结束时间 |

### slicer_settings

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| key | text primary key | 配置键 |
| value | text | 配置值 |
| updated_at | text | 更新时间 |

示例配置：
- `bambu_studio_bin`。
- `auto_save_delay_ms`。
- `slice_timeout_seconds`。

## Manifest 草案

```json
{
  "schema": "bambu-deck.slicer-draft.v1",
  "name": "五进一出管道",
  "sources": [
    {
      "id": "src_1",
      "db_id": 1,
      "filename": "五进一出管道.3mf",
      "path": "data/slicer/sources/1/original.3mf",
      "sha256": "..."
    }
  ],
  "plates": [
    {
      "id": "plate_1",
      "name": "盘 1",
      "bed_type": "textured_plate",
      "objects": ["inst_1"]
    }
  ],
  "staging": ["inst_2"],
  "instances": {
    "inst_1": {
      "source_id": "src_1",
      "object_ref": "object_1",
      "name": "管道主体",
      "plate_id": "plate_1",
      "filament_index": 0,
      "transform": {
        "position": [0, 0, 0],
        "rotation": [0, 0, 0],
        "scale": [1, 1, 1]
      },
      "locked": false,
      "visible": true
    }
  },
  "presets": {
    "printer": "Bambu Lab P1S 0.4 - FAST",
    "process": "0.20mm Standard @BBL P1S",
    "filaments": ["PLA Basic-黑色-JD"]
  },
  "slice_params": {
    "layer_height": "0.20",
    "infill_sparse_density": "15%",
    "support_enable": false,
    "brim_type": "auto"
  }
}
```

## API 草案

### 设置

- `GET /api/slicer/settings`
- `PUT /api/slicer/settings`
- `POST /api/slicer/bambu-studio/detect`
- `GET /api/slicer/presets`

### 草稿

- `GET /api/slicer/drafts`
- `POST /api/slicer/drafts`
- `GET /api/slicer/drafts/{draft_id}`
- `PUT /api/slicer/drafts/{draft_id}`
- `POST /api/slicer/drafts/{draft_id}/autosave`
- `POST /api/slicer/drafts/{draft_id}/duplicate`
- `DELETE /api/slicer/drafts/{draft_id}`
- `POST /api/slicer/drafts/{draft_id}/restore`

### 文件上传与解析

- `POST /api/slicer/sources`
- `GET /api/slicer/sources/{source_id}/thumbnail`
- `POST /api/slicer/sources/{source_id}/inspect`

### 切片任务

- `POST /api/slicer/jobs`
- `GET /api/slicer/jobs`
- `GET /api/slicer/jobs/{job_id}`
- `POST /api/slicer/jobs/{job_id}/cancel`
- `GET /api/slicer/jobs/{job_id}/download`
- `POST /api/slicer/jobs/{job_id}/import-model-library`

## 上传模型库和版本流程

1. 用户上传 3MF/STL/OBJ，创建草稿。
2. 用户在编辑器完成摆盘和参数配置。
3. 用户点击切片，后端创建 `slicer_jobs`。
4. 执行器生成 `.gcode.3mf`。
5. 用户点击导入模型库。
6. 后端调用现有模型库创建或版本创建逻辑：
   - 如果用户选择新建模型，模型名默认使用草稿名。
   - 如果用户选择追加版本，版本备注默认写入切片参数摘要。
   - 缩略图优先使用切片输出中的 plate 图，其次使用草稿缩略图。
7. 导入完成后，返回模型库模型 ID 和版本 ID。

## 安全和校验

- 上传文件限制扩展名和最大体积。
- 解压 3MF 时必须防止路径穿越。
- 所有任务目录使用系统生成 ID。
- 下载接口必须校验任务归属和文件存在。
- 切片日志不要输出用户云账号 token 或密码。
- Bambu Studio 路径只能保存本地可执行文件路径。

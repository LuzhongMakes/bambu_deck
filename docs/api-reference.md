# Bambu Deck API Reference

更新时间：2026-07-28 Asia/Shanghai

当前运行时为 Go。涉及本机扩展的接口需要对应组件。

## 基础约定

默认服务地址：

```text
http://127.0.0.1:8020
```

局域网模式启动后，以启动日志中打印的局域网 IP 为准，例如：

```text
http://192.168.31.100:8020
```

系统鉴权默认开启。先调用登录接口，后续请求带同一个 Cookie 即可：

```bash
curl -i -c cookies.txt \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"<YOUR_PASSWORD>"}' \
  http://127.0.0.1:8020/api/auth/login
```

后续接口：

```bash
curl -b cookies.txt http://127.0.0.1:8020/api/ui/dashboard
```

常见响应结构：

```json
{"ok": true}
```

错误响应通常为：

```json
{"ok": false, "detail": "错误说明"}
```

## 页面与健康检查

| Method | Path | 说明 | 鉴权 |
|---|---|---|---|
| GET | `/` | 跳转或展示主页面 | 是 |
| GET | `/ui` | Element Plus Web UI | 是 |
| GET | `/h5`、`/h5/` | H5 页面入口 | Go 端通常放行页面资源，业务 API 仍需登录 |
| GET | `/models` | 旧模型库页面入口/跳转 | 是 |
| GET | `/login` | 登录页面 | 否 |
| GET | `/healthz` | 健康检查 | 否 |
| GET | `/api/go/health` | Go 后端健康检查，含 API contract | 否，仅 Go |

## 系统鉴权

| Method | Path | 请求 | 说明 |
|---|---|---|---|
| POST | `/api/auth/login` | JSON `username,password,next?` | 登录，写入 HttpOnly Cookie |
| POST | `/api/auth/logout` | 无 | 登出，清除 Cookie |
| GET | `/api/auth/session` | 无 | 查询当前登录态 |

登录示例：

```bash
curl -c cookies.txt \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"<YOUR_PASSWORD>","next":"/ui"}' \
  http://127.0.0.1:8020/api/auth/login
```

## Dashboard 与通用维护

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| GET | `/api/ui/dashboard` | Query `group?` | 首页聚合数据：打印机、分组、云账号、事件等 |
| POST | `/api/dashboard/refresh` | JSON `group?`、`serials?` | 后台刷新打印机状态 |
| GET | `/api/filament-color-mappings` | 无 | 查询耗材颜色 RGB 到中文注释映射 |
| POST | `/api/filament-color-mappings` | JSON `rgb,label` | 保存颜色映射 |
| GET | `/api/hms-message-mappings` | 无 | 查询合并后的 HMS 中文说明（发布词库 + 本地手工，本地优先） |
| POST | `/api/hms-message-mappings` | JSON `hms_code,title,description?,suggestion?` | 保存 HMS 错误码说明 |

`GET /api/hms-message-mappings` 返回合并后的 `mappings`、`items` 和 `sync`。`sync` 包含被动更新记住的 `requested_version`、`applied_version`、更新时间、清单 SHA-256 与 `last_error`。

刷新示例：

```bash
curl -b cookies.txt -X POST \
  -H "Content-Type: application/json" \
  -d '{"group":"北京","serials":["01PXXXX"]}' \
  http://127.0.0.1:8020/api/dashboard/refresh
```

## 模型库

### 模型列表与模型 CRUD

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| GET | `/api/models` | Query `query?`,`group?`,`groups?`,`tag?`,`tags?`,`page?`,`page_size?` | 模型列表、筛选项、分页信息 |
| POST | `/api/models` | JSON `name,group_name?,tags?,collection_id?` | 新建模型 |
| GET | `/api/models/{model_id}` | 无 | 模型详情，含版本和打印历史 |
| PATCH | `/api/models/{model_id}` | JSON `name?`,`group_name?`,`tags?`,`collection_id?` | 修改模型信息 |
| POST | `/api/models/{model_id}/collection` | JSON `collection_id:null|number` | 移动到合集或移出合集 |
| DELETE | `/api/models/{model_id}?confirm=true` | Query `confirm=true` | 删除模型及版本 |

新建模型示例：

```bash
curl -b cookies.txt \
  -H "Content-Type: application/json" \
  -d '{"name":"拼豆笔","group_name":"文具","tags":["PETG","量产"],"collection_id":null}' \
  http://127.0.0.1:8020/api/models
```

### 模型版本

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| POST | `/api/models/{model_id}/versions` | Multipart `model_file=@xxx.gcode.3mf` | 上传一个新版本；后端解析喷嘴、打印板、耗材、缩略图、预估时长、耗材用量等 |
| GET | `/api/model-versions/{version_id}/plates` | `refresh=1` 可选 | 读取分盘参数与打印资格，传 refresh 时重建缓存 |
| GET | `/api/model-versions/{version_id}/source` | 无 | 读取原始 3MF，用于模型预览或切片草稿 |
| GET | `/api/model-versions/{version_id}/thumbnail` | `plate=N` 可选 | 读取版本缩略图，优先从 3MF 内提取高清图 |
| PATCH | `/api/model-versions/{version_id}` | JSON `display_name?`,`notes?` | 修改版本别名/备注 |
| DELETE | `/api/model-versions/{version_id}` | 无 | 删除版本 |

上传版本示例：

```bash
curl -b cookies.txt \
  -F "model_file=@/path/to/哑光-拼豆笔.gcode.3mf" \
  http://127.0.0.1:8020/api/models/2/versions
```

成功后返回的 `version.id` 就是后续准备打印和发起打印用的 `version_id`。

### 模型合集

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| GET | `/api/model-collections` | 无 | 合集列表 |
| POST | `/api/model-collections` | JSON `name,description?` | 新建合集 |
| PATCH | `/api/model-collections/{collection_id}` | JSON `name?,description?` | 修改合集 |
| DELETE | `/api/model-collections/{collection_id}` | Query `delete_models=true|false` | 删除合集；可选择级联删除模型 |

### 模型导入导出

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| POST | `/api/models/export` | JSON `model_ids?`,`format?` | 导出模型包；`format=bundle` 默认 zip，`format=3mf` 导出 3MF 文件 |
| POST | `/api/models/import-preview` | Multipart `bundle_file=@xxx.zip` | 导入预览，识别重复模型/版本 |
| POST | `/api/models/import` | Multipart `bundle_file=@xxx.zip` | 执行导入，按 SHA1 去重 |

导出指定模型示例：

```bash
curl -b cookies.txt \
  -H "Content-Type: application/json" \
  -d '{"model_ids":[2,3],"format":"bundle"}' \
  -o bambu_models.zip \
  http://127.0.0.1:8020/api/models/export
```

## 模型库发起打印

### 准备打印

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| POST | `/api/model-versions/{version_id}/prepare-print` | JSON `plate?,serials?,transport?` | 按本地或云传输条件筛选打印机，返回喷嘴、机型、耗材通道、忙碌状态和打印板警告 |

先读取 `GET /api/model-versions/{version_id}/plates`。`plates[]` 按真实盘号 `index` 排序，盘号可能不连续。`printable` 表示文件校验结果，`reason` 说明限制，`has_mesh` 表示模型预览能力。机型、喷嘴、耗材、时间、用量和参数均以该盘为准。

例如选第 7 盘，准备请求为 `{"plate":7,"transport":"cloud"}`；定向刷新与两个批量提交接口也要传相同的整数 `plate`。只有恰好一盘可打印时才允许省略盘号。提交时重新检查文件和设备兼容性。一次请求只打印一盘。

请求示例：

```bash
curl -b cookies.txt \
  -H "Content-Type: application/json" \
  -d '{"serials":["EXAMPLE00000001"],"transport":"cloud"}' \
  http://127.0.0.1:8020/api/model-versions/2/prepare-print
```

返回中关键字段：

| 字段 | 说明 |
|---|---|
| `model` | 模型信息 |
| `version` | 版本信息 |
| `printers[].printer` | 打印机基础信息 |
| `printers[].eligible` | 是否可发起打印 |
| `printers[].reasons` | 不可用原因，例如离线、忙碌、本地 MQTT 未连接、喷嘴/机型不匹配 |
| `printers[].warnings` | 非强制警告，例如打印板类型不一致 |
| `printers[].ams_options` | 可选择的 AMS/外挂耗材通道 |
| `printers[].requirements` | 该 3MF 解析出的打印要求 |

`ams_options` 中常见字段：

```json
{
  "raw_id": "1",
  "type": "PLA",
  "external": false
}
```

外挂耗材使用特殊 ID：

```text
__external_spool__
```

### 设备标签

- `GET /t/{code}` 只做 303 跳转至固定 H5 路由，不查设备、不接受自定义跳转或操作参数。随机编号为 22 位 URL 安全字符。
- `GET /api/printer-labels` 返回当前账号的设备标签 `items`（`serial,name,group,code,detached`）。未贴标时 `code` 为空；已移除的设备标签可作废或换绑。
- `POST /api/printer-labels` 需要 JSON。创建：`{"action":"create","serials":["DEMO-A","DEMO-B"]}`，一次 1–100 台，冲突整批回滚。换绑：`{"action":"move","code":"…","previous":"DEMO-A","serials":["DEMO-C"]}`。作废使用 `action:revoke`、原编号和 `previous`，省略 `serials`。冲突返回 409。
- `GET /api/printer-labels/{code}` 仅返回当前可见的目标 `serial`，不可用时 404。三个 API 均沿用系统登录和当前设备范围；标签不授予设备控制权。

### 批量打印

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| POST | `/api/model-versions/{version_id}/batch-print-queue` | 下方 JSON | 后台排队，桌面和 H5 默认使用，HTTP 202 返回 `{"ok":true,"id":42}` |
| GET | `/api/model-print-jobs` | 无 | 后台队列及最近结果，按执行顺序列出活跃批次，再按 ID 倒序列出历史，总计最多 32 批，不缓存 |
| POST | `/api/model-versions/{version_id}/batch-print` | 下方 JSON | 前台同步执行本地或云批量打印，完成后一次性返回结果 |
| POST | `/api/model-versions/{version_id}/batch-print-stream` | 下方 JSON | 前台 NDJSON 流式返回每一步进度 |
| POST | `/api/model-print-jobs/{id}/stop-pending` | 无请求体 | 取消排队或停止该批次后续下发；不发送打印机停止指令 |

请求体：

```json
{
  "transport": "cloud",
  "start_interval_seconds": 60,
  "printers": [
    {
      "serial": "EXAMPLE00000001",
      "ams_mapping": ["3"]
    },
    {
      "serial": "EXAMPLE00000002",
      "ams_mapping": ["1"]
    }
  ],
  "options": {
    "bed_leveling": true,
    "flow_cali": false,
    "vibration_cali": false,
    "timelapse": false
  }
}
```

说明：

- `printers` 至少一台，序列号不可重复。`plate` 可指定盘号。`prepare-print` 返回 `max_start_interval_seconds`（当前为 1800）、`background_dispatch` 和 `grouped_dispatch`。缺少相应能力时，客户端不应提交依赖该能力的请求。
- `start_interval_seconds` 必须是 0–1800 的整数，省略或 0 表示不额外等待；单台按 0 处理。桌面和 H5 在多选时默认提交 60。默认全局错峰，按数组顺序处理。
- 仅确认各组使用独立供电回路后才传 `grouped:true`。此时要求正数间隔、至少两组，每个 `printers[]` 需带与设备匹配的 `machine_group`，空组、未分组或不符返回 409。按组内序号稳定排序，先处理每组第一台，再处理每组第二台，依此类推。同一轮保持原数组顺序。各组使用相同间隔、独立计时，仍串行上传和发送，不同组可能同时预热。
- 从局域网发送指令或云打印调用返回后计时，即使回执报错也保留间隔；仅校验失败或本地上传失败不新增等待。等待后重新读取设备信息并校验。计时不代表实际开印时间，不涉及其他来源的打印指令或电流监测。
- `transport` 取值为 `local` 或 `cloud`；缺省为兼容旧调用的 `local`，不会自动回退。
- `ams_mapping` 数组顺序对应模型中的耗材槽顺序。
- AMS 使用全局通道编号：第一套 AMS 为 `0-3`，第二套为 `4-7`；第一套 AMS 第四槽应传 `3`。
- 无 AMS 或选择外挂耗材时可以传 `ams_mapping:["__external_spool__"]`；后端会把 `use_ams` 置为 false。
- `bed_leveling` 默认 `true`。
- `flow_cali`、`vibration_cali`、`timelapse` 默认 `false`。
- P1S 不支持的校准项后端会按打印机能力处理。
- 本地打印校验在线、本地 MQTT、IP、Access Code、非忙碌、喷嘴口径、机型和耗材材质。
- 云打印不要求本地 MQTT/IP/Access Code，但校验云打印运行环境、在线状态、非忙碌、喷嘴口径、机型和耗材材质。
- 打印板类型不一致只作为警告，不强制阻断；下发成功后会回写打印机打印板类型。

#### 后台队列

- HTTP 202 只确认已接收。服务会在客户端离开后继续处理。单个实例最多接收 12 个活跃后台批次（含执行中），按提交顺序逐批执行。下一后台批次不会早于上一后台批次最后一次指令的间隔截止时间开始。队列已满、设备与活跃批次重复、前后台批次冲突或两个前台批次冲突均返回 409。
- `GET /api/model-print-jobs` 返回 `{"ok":true,"jobs":[...]}`。每批含 `id,model_name,plate,transport,created_at,grouped,start_interval_seconds,status,items`。`status` 为 `queued`、`running`、`completed`、`cancelled` 或 `interrupted`。`completed` 表示处理完毕，不代表全部成功。`items` 按实际顺序返回 `serial,printer_name,machine_group,status,error?`，状态为 `pending`、`ok`、`failed`、`cancelled` 或 `interrupted`。
- 执行中可含 `stage`（同流式事件名）、`current`（从 1 开始）、`remaining_seconds`（正在等待时）及 `stopping`。`stop-pending` 可取消尚未开始的整批，或仅停止正在执行批次的后续设备，不影响其他批次。
- 活跃批次引用的模型或版本不可删除（409）。执行前校验版本文件，逐台核对账号与设备绑定，分组错峰时还核对分组。服务重启不会重放未完成批次：已记录的结果保留，未确认项标记为 `interrupted`。若未收到提交回执，先查队列和设备状态，切勿自动重试。

#### 前台执行

同步打印示例：

```bash
curl -b cookies.txt \
  -H "Content-Type: application/json" \
  -d '{
    "printers":[{"serial":"EXAMPLE00000001","ams_mapping":["1"]}],
    "options":{"bed_leveling":true,"flow_cali":false,"vibration_cali":false,"timelapse":false}
  }' \
  http://127.0.0.1:8020/api/model-versions/2/batch-print
```

流式打印示例：

```bash
curl -N -b cookies.txt \
  -H "Content-Type: application/json" \
  -d '{
    "printers":[{"serial":"EXAMPLE00000001","ams_mapping":["__external_spool__"]}],
    "options":{"bed_leveling":false}
  }' \
  http://127.0.0.1:8020/api/model-versions/2/batch-print-stream
```

流式事件顺序通常为：

```text
job_created
file_ready
printer_wait     # 仅在需要等待下一台时，每秒一次
printer_start
printer_upload
printer_dispatch
printer_done
complete
```

`job_created` 返回 `job.id`、`total` 和实际 `start_interval_seconds`。每台重复 `printer_start` 至 `printer_done`，校验失败会跳过上传和发送。等待期间示例：

```json
{"event":"printer_wait","index":2,"total":2,"serial":"EXAMPLE00000002","printer_name":"演示机 2","remaining_seconds":42}
```

向 `stop-pending` 提交当前 `job.id`，正在处理的设备继续，不再开始处理后续设备。批次不存在或已结束返回 HTTP 409。以 `complete.result` 为准：有取消时 `status` 为 `cancelled`，`cancelled_count` 不计入 `failed_count`；对应 `results` 条目含 `cancelled:true`，不单独发送 `printer_done`。`success_count` 只代表下发成功，不保证已经开始打印。

两个前台接口都需要保持连接；使用流式接口时请关闭代理缓冲。需要离开页面时请选择后台队列。服务器检测到连接中断后不再处理后续设备，未确认的记录标为 `interrupted`。未收到 `complete` 时请先核对设备状态，不要自动重试。

### 上传切片文件云打印

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| GET | `/api/cloud-print/capability` | 无 | 检查 bridge、Bambu Studio 网络插件和登录配置 |
| POST | `/api/cloud-print/uploads` | Multipart `model_file=@xxx.gcode.3mf` | 暂存并解析切片文件，返回 token、盘号、打印板和耗材信息 |
| POST | `/api/cloud-print/uploads/{token}/dispatch` | JSON | 对指定打印机下发切片文件；token 有效期 1 天 |

```json
{
  "serial": "EXAMPLE00000001",
  "plate": 2,
  "project_name": "测试模型",
  "bed_type": "supertack_plate",
  "use_ams": true,
  "ams_mapping": [3],
  "options": {
    "bed_leveling": false,
    "flow_cali": false,
    "vibration_cali": false,
    "timelapse": false
  }
}
```

同一台打印机同一时间只允许一个云打印请求。bridge 返回成功后，后端等待约 12 秒并刷新状态，确认设备进入准备、打印或暂停状态。

## 打印机管理与控制

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| GET | `/api/printers` | 无 | 打印机列表 |
| POST | `/api/printers/manual` | JSON/Form `serial,name?,model?,host?,access_code?` | 手动添加打印机 |
| POST | `/api/printers/order` | JSON `serials:[...]` | 保存卡片排序 |
| POST | `/api/printers/{serial}/group` | JSON `group_name` | 修改分组 |
| POST | `/api/printers/{serial}/bed-type` | JSON `bed_type` | 维护打印板类型 |
| POST | `/api/printers/{serial}/cloud-status` | 无 | 通过云 MQTT 获取状态 |
| POST | `/api/printers/{serial}/local-status` | 无 | 通过本地 MQTT 获取状态 |
| POST | `/api/printers/{serial}/refresh` | 无 | 自动刷新，优先本地 MQTT，失败回退云 MQTT |
| POST | `/api/printers/{serial}/temperature` | JSON `nozzle?,bed?` | 设置喷嘴/热床目标温度 |
| POST | `/api/printers/{serial}/command/{command}` | Path command | 控制命令：灯、暂停、继续、停止等 |
| POST | `/api/printers/{serial}/axis-control` | JSON `axis,distance` 或具体动作 | X/Y/Z/回中控制 |
| POST | `/api/printers/{serial}/fan` | JSON `fan,speed` | 风扇百分比控制 |
| POST | `/api/printers/{serial}/speed/{level}` | Path `1..4` | 设置打印速度档位 |

常见 `command` 以当前后端实现为准，页面已使用的包括灯光、暂停、继续、停止等控制。仅云连接场景下，后端会优先走云 MQTT 能力；本地控制需要 IP、Access Code 和本地 MQTT 可用。

## 存储卡模型

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| GET | `/api/printers/{serial}/storage-files` | Query `source=cache|sd`,`offset?`,`limit?`,`force?` | 读取存储卡/缓存模型列表，最多每页 12 条 |
| GET | `/api/printers/{serial}/storage-thumbnail` | Query `path` | 读取存储卡模型缩略图 |
| GET | `/api/printers/{serial}/storage-download` | Query `path` | 下载存储卡中的 3MF 文件 |
| POST | `/api/printers/{serial}/storage-import-model` | JSON `path` | 将存储卡 3MF 导入模型库 |
| POST | `/api/printers/{serial}/storage-upload` | Multipart `model_file=@xxx.3mf` | 上传 3MF 到打印机 cache |
| POST | `/api/printers/{serial}/storage-delete` | Form `path` | 删除 cache 中的模型 |
| POST | `/api/printers/{serial}/print-storage-file` | Form `path,use_ams?,ams_mapping?,bed_leveling?,flow_cali?,vibration_cali?,timelapse?` | 直接打印存储卡模型 |

读取 cache 示例：

```bash
curl -b cookies.txt \
  'http://127.0.0.1:8020/api/printers/EXAMPLE00000001/storage-files?source=cache&offset=0&limit=12&force=true'
```

上传到打印机 cache 示例：

```bash
curl -b cookies.txt \
  -F "model_file=@/path/to/demo.gcode.3mf" \
  http://127.0.0.1:8020/api/printers/EXAMPLE00000001/storage-upload
```

## 摄像头与图片

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| GET | `/api/printers/{serial}/snapshot` | Query `after?` | 获取当前摄像头静态帧 |
| GET | `/api/printers/{serial}/stream.mjpeg` | 无 | MJPEG 实时流 |
| GET | `/api/printers/{serial}/model-image` | 无 | 当前任务模型图，优先模型库映射/云缩略图/本地 3MF/占位图 |
| GET | `/api/cameras/status` | 无 | 摄像头 worker 状态 |


## 拓竹云账号与云能力

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| POST | `/api/cloud/send-code` | Form `account` | 发送拓竹云验证码 |
| POST | `/api/cloud/login-code` | Form `account,code` | 验证码登录拓竹云 |
| POST | `/api/cloud/login` | Form `account,password` | 密码登录兼容接口 |
| GET | `/api/cloud/accounts` | 无 | 云账号列表及当前账号 |
| POST | `/api/cloud/accounts/{uid}/switch` | 无 | 切换当前云账号 |
| GET | `/api/cloud/printers` | 无 | 当前云账号打印机列表 |
| POST | `/api/cloud/import-printers` | 无 | 导入当前云账号全部打印机 |
| POST | `/api/cloud/import-selected-printers` | JSON `serials:[...]` | 导入选中的打印机 |
| PATCH | `/api/cloud/printers/{serial}/name` | JSON `name` | 修改云端/本地展示名称 |
| GET | `/api/cloud/printers/{serial}/firmware` | 无 | 查询固件信息 |
| GET | `/api/cloud/printers/{serial}/device-info` | 无 | 查询设备信息 |
| GET | `/api/cloud/printers/{serial}/camera-credentials` | 无 | 查询云端摄像头凭据相关信息，只返回脱敏摘要 |
| GET | `/api/cloud/printers/{serial}/camera-stream-status` | 无 | 实验性 only 云摄像头诊断，返回 TUTK 凭据摘要和 bridge 可播放状态 |
| GET | `/api/cloud/printers/{serial}/camera-stream.mjpeg` | 无 | 实验性云摄像头 MJPEG 流；需要配置 `CLOUD_CAMERA_BRIDGE_COMMAND` |
| GET | `/api/cloud/notifications` | Query 可选 | 查询云通知 |
| GET | `/api/cloud/slicer-settings` | Query 可选 | 查询切片设置资源 |
| GET | `/api/cloud/slicer-resources` | Query 可选 | 查询切片资源 |

实验性云摄像头说明：`camera-stream-status` 会在后端读取完整 TUTK 凭据，但响应只返回脱敏摘要。`camera-stream.mjpeg` 会调用本地 bridge，把 TUTK 视频转换成浏览器可播放的 MJPEG。macOS 下如果检测到 `scripts/cloud_camera_tutk_bridge.py` 和 Bambu Studio 的 `libBambuSource.dylib`，Python 后端会自动启用默认 bridge；也可以用 `data/.env` 或环境变量中的 `CLOUD_CAMERA_BRIDGE_COMMAND` 覆盖。bridge 命令需要从 stdin 读取 JSON 凭据并向 stdout 输出 MJPEG multipart 数据；stdin 中包含 `serial/protocol/region/ttcode/authkey/password/stream_key/stream_salt/streams/peers/camera_credentials`，其中 `camera_credentials` 是后端获取到的原始云视频凭据对象，只传给本地 bridge，不返回浏览器。若 TUTK 返回 H264，默认 bridge 会尝试调用 `ffmpeg` 转成 MJPEG。

验证码登录示例：

```bash
curl -b cookies.txt -X POST -F "account=13800000000" http://127.0.0.1:8020/api/cloud/send-code
curl -b cookies.txt -X POST -F "account=13800000000" -F "code=123456" http://127.0.0.1:8020/api/cloud/login-code
```

## 云历史任务

| Method | Path | 请求/参数 | 说明 |
|---|---|---|---|
| GET | `/api/cloud/tasks` | Query `serial?`,`page?`,`limit?`,`after?` | 云历史任务分页列表，默认每页 20，最大 100 |
| GET | `/api/cloud/tasks/{task_id}/reprint` | Query `serial` | 预览云历史重打，校验打印机状态和耗材 |
| POST | `/api/cloud/tasks/{task_id}/reprint` | Query `serial`，JSON options | 从云历史任务发起重打 |
| GET | `/api/cloud/tasks/{task_id}/makerworld-3mf` | Query `serial` | 下载 MakerWorld 工程文件；仅任务支持时可用 |

云历史列表示例：

```bash
curl -b cookies.txt \
  'http://127.0.0.1:8020/api/cloud/tasks?serial=EXAMPLE00000001&page=1&limit=20'
```

云历史重打预览：

```bash
curl -b cookies.txt \
  'http://127.0.0.1:8020/api/cloud/tasks/234072732/reprint?serial=EXAMPLE00000001'
```

云历史重打提交：

```bash
curl -b cookies.txt -X POST \
  -H "Content-Type: application/json" \
  -d '{"bed_leveling":false,"timelapse":false}' \
  'http://127.0.0.1:8020/api/cloud/tasks/234072732/reprint?serial=EXAMPLE00000001'
```

## 完整流程：上传到模型库并发起打印

下面是外部程序调用 API 的推荐流程。

### 1. 登录系统

```bash
BASE=http://127.0.0.1:8020
curl -c cookies.txt \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"<YOUR_PASSWORD>"}' \
  "$BASE/api/auth/login"
```

### 2. 创建模型

```bash
MODEL_JSON=$(curl -s -b cookies.txt \
  -H "Content-Type: application/json" \
  -d '{"name":"拼豆笔","group_name":"文具","tags":["PETG"],"collection_id":null}' \
  "$BASE/api/models")
```

从响应里取：

```text
model.id
```

### 3. 上传 3MF 作为新版本

```bash
curl -s -b cookies.txt \
  -F "model_file=@/path/to/哑光-拼豆笔.gcode.3mf" \
  "$BASE/api/models/2/versions"
```

从响应里取：

```text
version.id
```

后端会自动解析：

- 真实 plate gcode，例如 `Metadata/plate_4.gcode`
- 喷嘴口径
- 打印机机型
- 打印板类型
- 耗材类型、预设、颜色
- 预估打印时长
- 耗材重量 g、长度 m
- 缩略图

### 4. 准备打印并选择打印机/耗材通道

```bash
curl -s -b cookies.txt \
  -H "Content-Type: application/json" \
  -d '{}' \
  "$BASE/api/model-versions/2/prepare-print"
```

筛选 `printers[].eligible == true` 的打印机。

如果模型有耗材要求，从对应打印机的 `ams_options` 中选择：

```json
{"raw_id":"1","type":"PETG","external":false}
```

则打印请求中传：

```json
"ams_mapping": ["1"]
```

如果选择外挂耗材：

```json
"ams_mapping": ["__external_spool__"]
```

### 5. 发起打印

同步方式：

```bash
curl -b cookies.txt \
  -H "Content-Type: application/json" \
  -d '{
    "printers":[
      {"serial":"EXAMPLE00000001","ams_mapping":["1"]}
    ],
    "options":{
      "bed_leveling":true,
      "flow_cali":false,
      "vibration_cali":false,
      "timelapse":false
    }
  }' \
  "$BASE/api/model-versions/2/batch-print"
```

流式方式，推荐给前端或自动化工具使用：

```bash
curl -N -b cookies.txt \
  -H "Content-Type: application/json" \
  -d '{
    "printers":[
      {"serial":"EXAMPLE00000001","ams_mapping":["1"]}
    ],
    "options":{
      "bed_leveling":true,
      "flow_cali":false,
      "vibration_cali":false,
      "timelapse":false
    }
  }' \
  "$BASE/api/model-versions/2/batch-print-stream"
```

### 6. 查看结果

同步接口会直接返回：

```json
{
  "ok": true,
  "status": "completed",
  "success_count": 1,
  "failed_count": 0,
  "results": []
}
```

流式接口最后一行 `event=complete` 中包含同样的 `result`。

### 7. 防重复下发建议

外部程序建议按下面顺序做：

1. 调用 `POST /api/dashboard/refresh` 或指定 `serials` 刷新目标打印机。
2. 调用 `POST /api/model-versions/{version_id}/prepare-print`。
3. 只选择 `eligible=true` 的打印机。
4. 发起 `batch-print-stream`。
5. 成功后等待几秒，再刷新成功下发的打印机状态。

这样能最大程度避免打印机已经在打印中但缓存状态未更新导致重复下发。

## 视觉服务配置

AI 检测设置新增 vision_provider（xiaomi 或 qwen），分别使用 xiaomi_api_key、xiaomi_model 和 qwen_api_key、qwen_model。百炼模型支持 qwen3-vl-flash、qwen3-vl-plus。密钥留空保留，显式传 clear_qwen_api_key 或 clear_xiaomi_api_key 为 true 清除。开启自动检测前必须配置当前服务商的密钥及飞书 Webhook。

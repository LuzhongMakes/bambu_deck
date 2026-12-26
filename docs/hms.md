# HMS 中文说明与被动更新

`hms/hms-zh.json` 是本项目维护的 HMS 中文说明词库。安装包携带该文件；完整发布时构建器还会在 `release/` 生成 `bambu-deck-hms-zh.json` 与 `bambu-deck-hms-zh.json.sha256`，两者应与平台 ZIP 一起上传到 GitHub Release。

## 清单格式

```json
{
  "schema": 1,
  "version": "v1.0.0-rc.6",
  "updated_at": "2026-12-26",
  "mappings": {
    "HMS_0300_1000_0002_0001": {
      "title": "X 轴共振频率偏低",
      "description": "X 轴共振校准发现频率偏低，通常与同步带预紧力下降有关。",
      "suggestion": "关闭并断电后检查 X 轴同步带张紧力，重新张紧后执行自动校准。"
    }
  }
}
```

`schema` 固定为 `1`，`version` 必须是带 `v` 前缀的完整语义化版本，并与所属 Release 的 tag 完全一致。HMS 代码统一为 `HMS_XXXX_XXXX_XXXX_XXXX`，校验时会把连字符和空格归一化为下划线。每条说明需要非空 `title`，可选 `description` 与 `suggestion`。

维护流程：

1. 修改 `hms/hms-zh.json` 并同步 `version` 与 `updated_at`。
2. 发版前同步 `cmd/bambu-deck/controller.go` 的 `releaseVersion`、`tools/release/Info.plist` 的 build 号与 `CHANGELOG.md`。
3. 运行 `go run ./tools/release --version vX.Y.Z`，确认版本一致且生成 `release/bambu-deck-hms-zh.json` 及其 `.sha256`。
4. 将 HMS 清单、校验文件和全部平台包一并上传到 GitHub Release。

## 运行时优先级

服务启动时读取安装目录的 `hms/hms-zh.json`，在新版本或首次运行时导入发布词库表。显示 HMS 说明时：

1. 本地手工维护的 `hms_message_mappings` 优先。
2. 其次是发布词库（安装包内置或从 GitHub Release 更新）。
3. 都没有时显示「未知 HMS 异常」，界面仍可通过「维护 HMS 说明」写入本地数据库。

`GET /api/hms-message-mappings` 返回合并后的映射和同步状态，`sync.requested_version` 是最后一次请求的发布标签，`sync.applied_version` 是当前已应用的清单版本。

## 被动更新

默认开启。后台生成设备视图时若发现有 `known=false` 的 HMS 说明：

1. 每个未知 HMS 代码在一个服务进程内只触发一次检查；多个代码并发出现时只会有一个在途请求。
2. 请求配置的 GitHub Releases 清单，选择最高有效版本的非草稿 Release，不区分预发布与正式版。
3. 先持久化记住本次请求的发布版本 `requested_version`。若 `applied_version` 已等于该标签，直接跳过 `bambu-deck-hms-zh.json` 下载，避免重复下载同一清单。
4. 版本变化时从 Release 下载 `bambu-deck-hms-zh.json`，优先用 GitHub 资产摘要、缺失时读取同名 `.sha256`，校验 SHA-256、清单结构及 `version == tag` 后才替换发布词库。
5. 请求、应用时间、清单 SHA-256 与最后错误保存在本地 SQLite 的 `hms_update_state`；网络失败不影响 HMS 告警展示，也不会阻断打印控制。

默认地址：

- Release 清单：`https://api.github.com/repos/LuzhongMakes/bambu_deck/releases?per_page=30`
- 下载基础地址：`https://github.com/LuzhongMakes/bambu_deck/releases/download`

不发送 Git 凭据、拓竹账号或设备信息，只带固定的 User-Agent；下载重定向只允许 GitHub 的发布资源域名。需要离线或完全关闭时设置 `HMS_UPDATE_ENABLED=0`（也支持写入 `data/.env`）。测试或镜像环境可用 `HMS_RELEASE_API_URL`、`HMS_DOWNLOAD_BASE_URL` 覆盖，地址必须是 HTTPS。

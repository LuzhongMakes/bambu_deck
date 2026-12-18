# 事件通知 Webhook

使用运行 Bambu Deck 的电脑登录本机页面，在群控预览右上角打开「事件通知」。配置一个回调地址，勾选事件，保存后点击「发送测试」。测试使用已保存的地址，即使自动发送关闭也能单独测试。设置和签名密钥保存在本机 SQLite 中。管理接口仅允许本机访问，地址不会完整回显。

- 接收端提供 HTTPS POST 接口。本机 localhost、回环或内网 IP 也可以使用 HTTP。不要将地址指向会修改打印机状态的接口。
- 订阅适用于此服务采集到的全部设备，不按当前页面分组或云账号过滤。无需 MCP、AI 检测或打开浏览器。只处理开启后收到的设备状态，不回放云历史。服务未运行或设备失联期间的事件可能缺失。
- print.completed：准备、运行或暂停后明确报告 FINISH、FINISHED 或 SUCCESS。首次看到已完成、离线和进度达到 100% 不触发。
- printer.error：进入 FAILED 或 ERROR、出现新的非零 print_error、msg 或 HMS 代码。同一份报告的多个故障合并发出，持续不变不重复发送。故障解除后再次出现可再次通知。
- webhook.test：仅携带示例消息，data 为 {"message":"Bambu Deck 测试通知"}。

## 接收示例

~~~json
{"version":1,"id":"9ff1157b-c11b-42a7-9303-b7d77656c32e","event":"printer.error","observed_at":"2026-12-18T12:00:00Z","data":{"printer":{"id":"1234567890abcdef","name":"工作室 01","model":"P1S","group":"工作室"},"previous_state":"RUNNING","state":"PAUSE","task":"桌面分格盒","print_error":50364420,"msg":0,"hms_codes":[]}}
~~~

发送 Content-Type: application/json，头部 X-Deck-ID 和 X-Deck-Event 对应消息中的 id 和 event。observed_at 是服务观测到状态变化的 UTC 时间。设备 ID 是序列号摘要，与 MCP 一致。设备和任务名称可能包含个人信息。完成通知使用相同结构。

设置共享密钥后，接收方按下列方式校验。timestamp 取 X-Deck-Timestamp 原始秒数字符串，raw_body 是原始请求字节，不能重新序列化。建议限制时间偏差为五分钟，并按事件 ID 幂等处理。

~~~python
import hashlib, hmac, time

def valid(secret, timestamp, raw_body, signature):
    if not timestamp.isdecimal() or abs(time.time() - int(timestamp)) > 300:
        return False
    signed = timestamp.encode() + b'.' + raw_body
    expected = 'sha256=' + hmac.new(secret.encode(), signed, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, signature)  # X-Deck-Signature
~~~

## 投递行为

接收端先持久化事件，尽快返回 2xx，然后按需推送到机器人。HTTP 成功不代表用户已读。单次超时 8 秒，不跟随重定向。连接失败、408、429、5xx 最多再试三次，间隔约 10 秒、60 秒、300 秒；测试只发一次。重试沿用 ID 和请求体，签名时间重新生成。排队记录跨重启保留，不保证顺序或仅收到一次。关闭、更换地址或密钥会取消待发送事件，已发出的请求无法撤回。弹窗列出最近 20 条记录，后台保留最近 100 条结束记录。

# BarkServer 迁移到 MiPush 设计文档

## 目标

将当前 BarkServer 分支从 Apple APNS 推送迁移为 Xiaomi MiPush 推送，同时保持现有 Bark 风格服务端 API 不变，并把代码改动尽量收敛到少量文件，降低未来与 Bark 上游持续合并时的冲突成本。

## 约束

- 必须保持对外 API 兼容。
  - 保留 `/register`、`/push`、`/mcp`
  - 保留现有参数名
  - 保留当前 JSON 返回结构
  - 保留 `device_key` 和 `device_keys` 语义
  - 注册接口继续接收 `device_token`，但其含义改为 MiPush 的 `registration_id`
- 必须尽量少改代码，尽量降低未来合并 Bark 上游代码时的冲突面。
- 本次只服务一个小米应用。
  - 一个 `APP_SECRET`
  - 一个 `restricted_package_name`
- 尽可能保留 Bark 现有消息语义。
- 不修改数据库结构。
- 不主动提交代码或文档，除非用户明确要求。

## 非目标

- 本次不做通用多推送平台抽象层。
- 本次不支持多个小米应用或按请求动态切换包名。
- 本次不增加 Xiaomi 专用数据库字段。
- 本次不实现 Xiaomi 消息撤回、撤销等完整服务端流程。
- 本次不做路由层大重构。

## 推荐方案

保留现有 `apns` 包对外接口，把它当作兼容壳，只替换其内部 APNS 传输实现为 MiPush HTTP 调用。

这是本次最合适的方案，因为：

- 改动面最小
- 路由层和数据库层基本不用动
- 更有利于后续持续合并 Bark 上游
- 可以最大程度保留当前 `/register` 和 `/push` 调用链

## 备选方案对比

### 方案一：直接替换 `apns` 包内部实现

推荐采用。

优点：

- 改动最小
- 上游合并冲突风险最低
- 可保留当前注册与推送主流程
- 不需要改数据库设计

缺点：

- 包名和部分内部命名仍然是 APNS 风格，但实际底层变成 MiPush
- 某些小米语义只能通过 payload 透传给客户端处理，不能在服务端做成强语义能力

### 方案二：新增 `mipush` 包，再修改调用方切换

本次不推荐。

优点：

- 命名更准确
- 结构更直观

缺点：

- 需要修改更多调用点
- 更容易和 Bark 上游冲突
- 对当前“单平台、最小改动”的目标帮助有限

### 方案三：做通用 Push Provider 抽象层

本次不采用。

优点：

- 长期更通用

缺点：

- 明显超出当前范围
- 重构成本高
- 最容易引入未来合并冲突

## 现状总结

当前系统主流程如下：

1. 客户端调用 `/register`
2. 服务端保存 `device_key -> token`
3. 调用方请求 `/push`
4. `route_push.go` 将请求参数解析为 `apns.PushMessage`
5. 服务端通过 `device_key` 查到存储的 token
6. `apns.Push()` 完成真实推送

迁移后，这条主流程保持不变，变化点只有两个：

- 数据库里保存的 token 含义变了
- `apns.Push()` 的底层发送渠道从 APNS 变成 MiPush

## 目标架构

### 保持不变的层

以下部分应尽量保持功能和结构不变：

- `route_register.go`
- `route_push.go`
- `route_mcp.go`
- `database/*`
- 通用响应结构和 router wiring

### 迁移承载层

`apns` 包仍然作为路由层可见的兼容层，继续暴露以下接口：

- `type PushMessage`
- `func Push(*PushMessage) (int, error)`
- `func ReCreateAPNS(int) error`

其内部含义调整为：

- `PushMessage.DeviceToken` 实际承载 Xiaomi `registration_id`
- `Push()` 内部不再调用 APNS，而是调用 MiPush HTTP API
- `ReCreateAPNS()` 不再初始化 APNS client pool，而是初始化 MiPush HTTP client 或并发池

保留这些公开签名的原因只有一个：尽量不改路由层调用点，降低未来上游合并冲突。

### 可新增的内部文件

为了降低 `apns/apns.go` 的复杂度，并减少未来同文件冲突，可以在 `apns/` 目录下新增内部实现文件，例如：

- `apns/mipush.go`
- `apns/mipush_types.go`

这样可以把 MiPush 请求构建、响应解析等逻辑拆出去，而不影响外部导入路径。

## 数据模型设计

本次不修改数据库结构。

现有设备记录仍然是：

- `key`：Bark device key
- `token`：设备注册值

迁移前后变化如下：

- 迁移前：`token` 表示 APNS device token
- 迁移后：`token` 表示 MiPush `registration_id`

这样可以完全复用现有存储实现：

- bbolt
- MySQL
- envbase
- membase

## API 兼容设计

### 注册接口

保留当前 `/register` 的行为和请求结构不变。

继续接受：

- `device_key`
- `device_token`
- 兼容旧参数：`key`、`devicetoken`

行为定义：

- 服务端仍然原样保存 `device_token`
- 只是从业务语义上，把它解释为 MiPush `registration_id`
- 响应结构保持不变

### 推送接口

保留当前 `/push` 行为以及所有兼容路径形式不变。

继续保留：

- `device_key` 单设备推送
- `device_keys` 批量推送
- GET/POST 兼容形式
- JSON V2 请求体

请求解析逻辑仍留在 `route_push.go`，不在本次迁移里重写。

## 字段映射策略

核心原则：

- 服务端只映射最少的 MiPush 可见字段
- Bark 的大部分语义通过 payload 原样下发给客户端解释

这样服务端最薄，兼容性反而最高，也最有利于减少代码改动。

### 直接映射到 MiPush 可见字段

- Bark `title` -> MiPush `title`
- Bark `body` -> MiPush `description`
- 解析得到的 `device_token` -> MiPush `registration_id`

### 保留到 payload 的字段

以下字段不强行做服务端语义实现，而是保留在 MiPush payload JSON 中，由 Android 客户端自己解释：

- `subtitle`
- `sound`
- `icon`
- `badge`
- `group`
- `url`
- `ciphertext`
- `level`
- `volume`
- `copy`
- `autocopy`
- `isarchive`
- `delete`
- `id`
- 其他未识别的 Bark 扩展字段

### 特殊字段说明

#### `subtitle`

MiPush 没有与 Bark/iOS `subtitle` 完全对等的展示位，因此不做服务端强映射，只放入 payload。

#### `delete`

本次不实现小米服务端撤回或撤销能力。

原因：

- Xiaomi 撤回依赖 `msg_id` 或 `notify_id`
- Bark 当前请求模型并没有为这类生命周期管理做持久化设计
- 如果服务端强行接入，会引入额外状态、映射关系和更多代码改动

因此第一版处理方式是：

- 服务端保留 `delete` 字段到 payload
- 客户端收到后自行执行清理通知或删除语义

#### `id`

第一版先把 `id` 当作 payload 元数据保留。

如果后续验证发现可以在不扩大改动面的前提下，将合法整数 `id` 安全映射到 Xiaomi `notify_id`，可以作为小范围增强，但不是本次迁移必需项。

## MiPush 请求设计

### 鉴权

使用 Xiaomi 服务端 API 约定的 Header：

- `Authorization: key=<APP_SECRET>`

### 固定必填参数

每次 MiPush 请求都需要包含：

- `restricted_package_name`

由于本次是单应用部署，该值作为服务端全局配置即可。

### 目标设备定位方式

使用基于 `registration_id` 的 MiPush 推送方式。

原因：

- 与当前 `device_key -> token` 的数据库模型天然一致
- 不需要增加 alias、user_account 等额外映射层

运行时请求参数需要按小米服务端接口兼容处理：

- 代码中保留 `registration_id` 语义
- 实际 HTTP 请求同时携带 `regid` 与 `registration_id`

这样既保留服务端内部命名一致性，也兼容小米接口在真实联调时对目标参数名的识别差异。

### payload 编码

服务端应构造一个结构化 JSON payload，把客户端需要的 Bark 语义打进去。

payload 至少应包含：

- `device_key`
- `title`
- `subtitle`
- `body`
- `sound`
- `url`
- `group`
- `icon`
- `badge`
- `ciphertext`
- `delete`
- `id`
- 其他扩展字段

必要时可以再包一层统一 envelope，便于客户端做稳定解析。

### 批量发送策略

继续沿用 `route_push.go` 里现有的“逐设备 fan-out 并发发送”逻辑。

本次不切换到小米的批量消息接口。

原因：

- 当前实现已经稳定存在
- 如果改批量实现，会扩大 diff
- 保留逐条发送更贴近 Bark 当前行为，也更容易验证

## 配置设计

本次只增加最少的运行时配置项，并沿用当前 `main.go` 的 flags/env 体系。

### 新增配置项

- `BARK_SERVER_MIPUSH_APP_SECRET`
- `BARK_SERVER_MIPUSH_PACKAGE_NAME`
- 可选：`BARK_SERVER_MIPUSH_BASE_URL`

推荐默认值：

- `https://api.xmpush.xiaomi.com`

### 复用现有配置项

保留现有：

- `max-apns-client-count`
- `BARK_SERVER_MAX_APNS_CLIENT_COUNT`

新的实际语义：

- 仍使用这组配置名
- 但内部把它当作 MiPush HTTP client 并发池大小

这样做虽然命名不准确，但能显著减少 `main.go` 和调用链上的改动。

### 运行说明

部署本分支时，对外接口仍保持 Bark 风格的 `/register`、`/push`、`/mcp`，不额外引入新的路由入口。

其中运行语义需要明确为：

- `/register` 上传的 `device_token` 在本分支中表示 Xiaomi MiPush `registration_id`
- 必填环境变量为 `BARK_SERVER_MIPUSH_APP_SECRET` 与 `BARK_SERVER_MIPUSH_PACKAGE_NAME`
- 可选环境变量为 `BARK_SERVER_MIPUSH_BASE_URL`，默认值为 `https://api.xmpush.xiaomi.com`
- `BARK_SERVER_MAX_APNS_CLIENT_COUNT` 在本分支继续沿用旧命名，但语义改为 MiPush HTTP client pool size

这样可以在保持 Bark 接口兼容的前提下，把迁移影响收敛在底层推送通道与运行时配置层。

## 错误处理设计

### 注册路径

除 token 的业务含义变化外，注册接口现有校验逻辑保持不变。

### 推送路径

保留当前路由层错误包装方式不变。

预期行为：

- `device_key` 缺失仍返回 `400`
- 数据库查不到 token 仍返回 `400`
- MiPush 请求失败时，仍走当前 push failed 响应路径

### 无效 token 处理

第一版不自动删除已保存的 token。

原因：

- APNS 的无效 token 判断逻辑不适合直接照搬到 MiPush
- 错误删除注册值的风险高于暂时保留失效值
- Xiaomi 错误码需要在真实验证后再决定是否做自动清理

因此第一版策略是：

- 返回失败
- 记录 MiPush 上游错误信息
- 不做自动删除

## 日志策略

只增加必要的传输层日志：

- MiPush 初始化失败
- MiPush HTTP 请求失败
- Xiaomi 返回非成功状态

正常成功发送不增加过多噪声日志。

## 安全要求

- 不在接口响应里暴露 `APP_SECRET`
- 不完整打印鉴权头
- 如果开发阶段临时加 payload 日志，必须排除敏感信息

## 测试策略

### 测试重点

仍以现有稳定接口为中心验证迁移是否成功。

建议覆盖：

1. `/register` 继续接受现有参数名与返回结构
2. `/push` 继续接受当前 Bark 请求格式
3. Bark 参数到 MiPush 请求字段映射正确
4. payload JSON 正确保留扩展 Bark 字段
5. 批量推送仍按当前逻辑逐设备 fan-out
6. MiPush 错误时正确返回失败且不自动删除 token

### Mock 策略

优先在 MiPush HTTP 传输层做 mock，而不是重写整套路由层测试。

这样可以最小化测试改动，同时验证新的底层发送逻辑。

## 文件改动边界

### 预期允许修改的文件

- `apns/apns.go`
- `main.go`
- `apns/` 下新增少量 MiPush 内部实现文件
- 相关文档

### 预期不修改的文件

- `route_push.go`
- `route_register.go`
- `route_mcp.go`
- `database/*`
- `router.go`

这不是实现时的临时建议，而是本次设计的正式边界。

## 实施顺序

1. 在 `main.go` 增加 MiPush 配置项
2. 在 `apns` 包中替换 APNS 初始化逻辑为 MiPush HTTP client 初始化
3. 在 `apns.Push()` 后面接入 MiPush 请求构建与响应解析
4. 保留 Bark 扩展字段到 payload
5. 如有必要，移除 `route_push.go` 中 APNS 专属的失效 token 清理逻辑
6. 补充字段映射与传输层测试
7. 更新部署文档

## 风险与缓解

### 风险一：小米通知展示语义与 iOS Bark 不完全一致

缓解方式：

- 服务端尽量透传完整 Bark 元数据
- 客户端负责最终展示解释

### 风险二：APNS 命名残留导致理解成本增加

缓解方式：

- 在文档中明确“兼容壳”设计
- 只为了减少改动而保留外部签名，不继续扩散这种命名

### 风险三：未来 Bark 上游修改 `apns` 内部实现

缓解方式：

- MiPush 逻辑尽量拆到 `apns/` 新文件
- 路由层和数据库层尽量不改

### 风险四：失效 `registration_id` 长期积累

缓解方式：

- 第一版不自动删
- 后续在真实错误码验证后，再增加安全的清理策略

## 验收标准

- 现有 Bark 风格 `/register`、`/push` 接口在调用方无改动前提下继续可用
- 注册保存的 `device_token` 被当作 Xiaomi `registration_id`
- 实际推送链路改为 Xiaomi MiPush 服务端 API
- Bark 扩展字段通过 payload 保留下发给 Android 客户端
- 代码改动主要集中在 `apns/` 和少量配置注入
- 未来继续合并 Bark 上游时，冲突面保持可控

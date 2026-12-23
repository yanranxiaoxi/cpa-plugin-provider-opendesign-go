# OpenDesign Go · CPA 原生提供商

适用于 OpenDesign Go 系列订阅套餐，模型与额度以当前工作区实际权益为准。

在 CPAMC 的 **OAuth 登录 → OpenDesign Go** 发起浏览器设备授权。插件不读取本机客户端登录态，不要求手动粘贴 Cookie 或 API Key，不额外启动管理服务。适配 CLIProxyAPI v8 SDK `v8.0.58`，需要启用原生插件的 CPA 和支持插件授权、额度的 CPAMC。此项目不是 OpenDesign 官方客户端。

## 接入

1. 在插件商店安装并启用 `provider-opendesign-go`，或将发行包中的动态库放入 CPA 插件目录对应平台的子目录（例如 `linux/amd64/`）。避免同时启用其他注册了提供商 ID `opendesign-go` 的插件。
2. 手动安装时，在现有 CPA 配置中合并下列片段并重新加载：

   ```yaml
   plugins:
     enabled: true
     configs:
       provider-opendesign-go:
         enabled: true
   ```

3. 打开 **OAuth 登录 → OpenDesign Go**，只在 OpenDesign 官方域名确认刚刚由本人发起的设备授权；若还未完成，请保持管理页打开。拒绝、授权过期或插件重启后需重新发起。
4. **认证文件** 中应出现独立的账号记录，可查看模型、设置模型别名和排除规则。插件从 `/v1/models` 动态筛选对话模型，不硬编码套餐模型，CPA 负责规则和路由。凭据刷新只重新验证模型目录；凭据被撤销后请重新登录。
5. 在凭据详情或 **额度管理** 刷新，按控制面当前活跃工作区查询 `billing/funding-check`，展示返回的套餐、余额、各窗口剩余比例和上游提供的重置时间。没有返回的窗口和重置时间不会被推算，多个账号可能共用同一工作区余额。

**安全和计费**：认证文件含此次授权产生的推理和控制凭据，应限制文件及管理端访问，勿提交、分享或写入日志。删除本地记录不等于撤销上游授权。插件只读查询额度，不执行充值或重置。推理可能在订阅额度不足时继续扣除钱包余额，请核对[平台计费规则](https://open-design.ai/help/billing/)。

## 能力与限制

- 优先读取 `architecture.input_modalities` 和 `output_modalities`，缺少时参考 `modality`（如 `text+image->text`）。保留视觉等多模态输入；明确不输出文本的模型不注册。缺少输出声明的旧条目仍按对话模型接入，实际能力以工作区为准。
- 仅声明对话和文本输出。即使模型同时支持图片输出，也不提供独立生图接口。上下文和输出上限分别优先取 `context_length`、`max_completion_tokens`，缺失或非正时各自回退到 `metadata.context_limit`、`metadata.output_budget`。
- 将 `supported_parameters` 原样提供给 CPA。模型说明展示 `metadata` 中的能力（`capability`）、成本档次（`cost`，不是单价）和默认思考强度（`reasoning_effort`）。未提供默认强度但 `supports_reasoning` 为真时显示“支持思考”。插件不把默认值当作唯一可选档位，也不按目录过滤或改写请求参数。
- 仅向 CPA 注册 Chat Completions 作为执行格式，支持 JSON 和 SSE，保留工具调用等请求字段。其他入口依赖宿主协议转换。不提供独立的词元计数接口。
- 网络请求通过 CPA 的 HTTP 回调发出。需可达 `amr-api.open-design.ai`（授权及账单）和 `amr-link.open-design.ai`（模型及推理）。如果出现 401/403，检查授权和套餐权限；429 请等待平台窗口恢复。
- 设备授权和计费接口参考社区实现，可能随平台更新变化。离线测试使用模拟回调，不替代真实工作区的授权、流式对话和控制台额度对账。

## 本地构建

正式版提供 Linux、macOS（12 及以上）和 Windows 的 amd64 与 arm64 安装包，Nightly 只提供 Linux amd64。Linux 包需要 glibc 2.17 及以上，不支持 Alpine 等 musl 系统。

需要 Go 1.26.12、CGO 和兼容的 C 编译器。Linux 示例：

```sh
go test -mod=readonly ./...
mkdir -p dist
CGO_ENABLED=1 go build -mod=readonly -trimpath -buildmode=c-shared \
  -ldflags '-s -w -X main.version=0.1.0' -o dist/provider-opendesign-go.so .
```

主分支推送构建 Nightly；标签构建正式包并创建 GitLab Release。二进制再分发请保留 `NOTICE` 中的许可。C ABI 桥接改编自 [berry-shake/cpa-opendesign-plugin](https://github.com/berry-shake/cpa-opendesign-plugin)，设备授权及工作区协议另参考 [yumusb/dsh-opendesign-plus](https://github.com/yumusb/dsh-opendesign-plus)。

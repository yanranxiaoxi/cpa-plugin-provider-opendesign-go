[English](./README.md) | [简体中文](#)

# OpenDesign Go Provider

[CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)（CPA）v8 原生插件，通过设备授权接入
[OpenDesign Go](https://open-design.ai/) 订阅。模型与额度以当前活跃工作区的实际权益为准。

本项目为非官方插件，与 OpenDesign 无隶属关系。

## 特性

| | |
|---|---|
| **设备授权** | 在浏览器中确认即可，无需粘贴 Cookie 或 API Key，也不读取本机客户端登录态 |
| **动态模型目录** | 从 `/v1/models` 读取对话模型，不硬编码 |
| **按工作区查询额度** | 显示套餐、余额、5 小时及每周窗口，上游提供重置时间时一并显示 |
| **协议** | Chat Completions，支持 JSON、SSE 与工具调用，其他协议由 CPA 转换 |

## 快速开始

需要支持插件的 CPA v8 及其管理面板 CPAMC。

### 1. 安装

在 CPA 配置中加入插件源，然后在插件商店安装并启用 `provider-opendesign-go`：

```yaml
plugins:
  enabled: true
  store-sources:
    - https://cpa.registry.soraharu.com/registry.json
```

<details>
<summary>手动安装</summary>

从 [Releases](https://gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-opendesign-go/-/releases) 下载对应平台的安装包，将动态库放入相应的插件目录，例如
`plugins/linux/amd64/provider-opendesign-go.so`（macOS 为 `.dylib`，Windows 为 `.dll`）。合并以下配置并重启 CPA：

```yaml
plugins:
  enabled: true
  configs:
    provider-opendesign-go:
      enabled: true
```

</details>

| 通道 | 平台 | 插件源 |
|---|---|---|
| 正式版 | Linux、macOS 12+、Windows，amd64 与 arm64 | `https://cpa.registry.soraharu.com/registry.json` |
| Nightly | Linux amd64 | `https://cpa.registry.soraharu.com/nightly/registry.json` |

两个通道请二选一。Linux 包需要 glibc 2.17 及以上，不支持 Alpine 等 musl 系统。

### 2. 接入账号

在 CPAMC 打开 **OAuth 登录 → OpenDesign Go**，在 OpenDesign 官方域名确认本人发起的请求。完成前请保持管理页打开；
拒绝、过期或插件重启后需要重新发起。账号类型为 `opendesign-go`，不要同时启用其他占用它的插件。

### 3. 确认结果

账号会出现在**认证文件**中，可在此查看模型、设置别名和排除规则。在**额度管理**中刷新即可查看余额。

## 模型

- 输入与输出模态优先取自 `architecture`，缺少时参考 `modality`。明确不输出文本的模型不注册；没有输出声明的旧条目按对话模型处理。
- 上下文和输出上限优先取 `context_length`、`max_completion_tokens`，其次取 `metadata.context_limit`、`metadata.output_budget`。
- `supported_parameters` 原样提供给 CPA。模型说明会展示能力、成本档次（不是单价）和默认思考强度。
- 不提供独立的生图接口和词元计数接口。

## 额度

余额来自当前活跃工作区的 `billing/funding-check`。未返回的窗口和重置时间不会被推算。多个账号可能共用同一工作区余额，请勿相加。

额度使用独立的控制密钥。「续期」只校验模型访问，不会轮换密钥。额度密钥缺失或认证失败（401）时，请重新进行设备授权；403 请检查工作区账单权限。额度错误不会禁用模型密钥。

> [!NOTE]
> 订阅额度用完后，推理可能继续扣除钱包余额，请核对[计费规则](https://open-design.ai/help/billing/)。

## 排障

| 症状 | 检查 |
|---|---|
| 401 / 403 | 检查授权和套餐权限；授权被撤销后需重新登录 |
| 429 | 等待平台窗口恢复 |
| 无法连接 | 需可达 `amr-api.open-design.ai`（授权、账单）和 `amr-link.open-design.ai`（模型、推理） |

## 安全

- 认证文件等同于账号访问权限。请限制认证文件和管理面板的访问，切勿提交、分享或写入日志。
- 不要分享登录链接。CPA 可从公网访问时，请使用 HTTPS。
- 删除本地记录不等于撤销上游授权。
- 插件只读查询额度，不执行充值或重置。
- 上游接口与条款可能变化，请确认你的使用方式符合平台规定。

## 开发

需要 Go 1.26.12、CGO 和 C 编译器。以 Linux 为例：

```sh
go test -mod=readonly ./...
mkdir -p dist
CGO_ENABLED=1 go build -mod=readonly -trimpath -buildmode=c-shared \
  -ldflags '-s -w -X main.version=0.1.0-dev' \
  -o dist/provider-opendesign-go.so .
```

| 触发 | 发布内容 |
|---|---|
| 推送 `main` | Linux amd64 Nightly，只保留最新一个 |
| `vX.Y.Z` 标签 | 6 个平台的正式包，并创建 GitLab Release |

两者都会刷新[插件注册表](https://gitlab.soraharu.com/XiaoXi/cpa-plugins-registry)，旧包的保留规则也见该仓库。

## 许可证

[MIT](LICENSE)。再分发时请保留 [NOTICE](NOTICE)。服务商名称与图标仅用于标识。

C ABI 桥接改编自 [berry-shake/cpa-opendesign-plugin](https://github.com/berry-shake/cpa-opendesign-plugin)，设备授权及工作区协议另参考 [yumusb/dsh-opendesign-plus](https://github.com/yumusb/dsh-opendesign-plus)。

# res-downloader 开发建议文档

## 一、架构层面

### 1.1 Resource 结构体职责过重

**现状**：`resource.go` 超过 1000 行，同时处理：
- 微信候选者管理（Candidate）
- 回放流匹配（Playback）
- 通用下载调度
- 视频解密
- 进度通知

**建议**：拆分为独立模块

```
WxCaptureManager   → 候选者 + 回放流匹配逻辑（recordWxCandidate, selectWxTarget, markWxTarget）
DownloadManager    → FileDownloader 调度 + 进度回调
DecryptService     → 解密逻辑（XOR + Node.js 调用）
```

### 1.2 JS 注入机制脆弱

**现状**：用正则匹配具体函数名（`get media(){`、`async finderGetCommentDetail`），微信任何 JS 混淆/更新都会导致注入失效。

**建议**：
- 短期：维护多个注入模式的 fallback 列表，按版本号选择
- 中期：基于 URL 模式或响应体特征匹配，而非函数签名
- 长期：考虑用 Chrome DevTools Protocol 做 Runtime.evaluate 注入，绕过 JS 内容匹配

### 1.3 系统代理守卫 CPU 开销

**现状**：`startSystemProxyGuard` 每秒轮询调用系统 API。

**建议**：
- Windows：改用 `RegNotifyChangeKeyValue` 监听注册表 `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings` 变更
- macOS：使用 `SCDynamicStore` 回调
- Linux：监听 `gsettings` 或 `network-manager` 信号
- 降级方案：轮询间隔从 1s 改为 5s，减少 CPU 消耗

### 1.4 Node.js 外部依赖

**现状**：解密功能依赖系统安装 Node.js，无 Node 时静默失败。

**建议**：
- 优先方案：用 Go 实现解密逻辑（XOR 数组是固定的，可硬编码或从 JS 提取）
- 备选方案：在 `init()` 时检测 Node.js 可用性，不可用时在 UI 显示明确提示
- 极端方案：内嵌 Node.js 二进制（增大包体积但消除外部依赖）

### 1.5 CA 私钥硬编码（有意设计）

**现状**：`app.go:63-114` 直接内嵌自签 CA 证书和私钥。这是本地 MITM 代理工具的标准做法，证书仅用于解密本地 HTTPS 流量，不涉及外部服务认证，不存在密钥泄露风险。

**可选优化**：
- 支持首次运行时动态生成 CA（用 `crypto/x509` + `crypto/ecdsa`），避免所有用户共享同一证书
- 证书存储在 `UserDir` 下，持久化复用
- 提供"重新生成证书"功能，应对证书过期场景

## 二、代码质量

### 2.1 测试覆盖不足

**现状**：仅有 3 个测试文件：
- `rule_test.go`
- `resource_playback_test.go`
- `plugin_qq_test.go`

**建议优先补充**：
- `downloader_test.go`：分片下载、重试降级、取消
- `proxy_test.go`：MITM 域名匹配、插件路由
- `config_test.go`：配置合并、默认值、类型转换
- `resource_test.go`：候选者匹配打分、去重逻辑

### 2.2 配置管理的 get/set 模式

**现状**：`Config.getConfig` 用 switch-case 逐字段返回，`setConfig` 逐字段赋值。新增配置项需要改两处。

**建议**：
- `getConfig` 改为反射或 map 查找
- `setConfig` 使用 `json.Unmarshal` 的 partial merge（已有部分逻辑，可统一）
- 或直接暴露 `globalConfig` 给前端（通过 JSON tag 控制序列化）

### 2.3 单例初始化顺序

**现状**：`GetApp` 中按固定顺序调用 `initLogger → initConfig → initProxy → initResource → initHttpServer → initSystem → initRule`，各模块间有隐式依赖。

**建议**：
- 显式声明依赖关系（如 `initProxy` 依赖 `initConfig`）
- 考虑使用 `sync.Once` 替代 nil-check 模式，更安全
- 将初始化顺序写入注释或文档

## 三、运行时问题

### 3.1 并发安全（当前分支主题）

**现状**：`fix-res-downloader-concurrent-map` 分支正在修复并发 map 访问问题。

**建议**：
- `Resource` 中的 `sync.Map` 使用正确，但 `resType`（普通 map）需要 `resTypeMux` 保护——已实现
- 关注 `wxCandidates` 的 Range + Store 组合操作，可能在并发场景下产生不一致
- 考虑用 `sync.RWMutex` 包裹需要原子性读写的多步操作

## 四、功能增强建议

### 4.1 代理端口冲突检测

**现状**：端口被占用时显示错误弹窗。

**建议**：
- 启动时自动扫描可用端口（8899 → 8900 → ...）
- 或提供端口配置 UI

### 4.2 下载队列管理

**现状**：`DownNumber` 配置存在但实际并发控制不明显。

**建议**：
- 实现全局下载信号量（`chan struct{}` 容量为 DownNumber）
- 支持排队、优先级、暂停/恢复

### 4.3 资源预览

**现状**：有 `/api/preview` 端点做代理转发。

**建议**：
- 前端集成视频播放器（如 ArtPlayer），支持在线预览
- 预览时自动使用代理，无需用户手动配置

### 4.4 国际化

**现状**：前端有 `i18n.ts`，但后端错误消息中英混杂。

**建议**：
- 后端错误消息统一用英文 key，前端翻译
- 或后端也引入 i18n 支持

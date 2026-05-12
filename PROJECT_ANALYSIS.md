# res-downloader 项目分析文档

## 一、项目定位

基于 **本地 MITM 代理 + JS 注入** 技术的跨平台媒体资源嗅探与下载工具。核心场景是微信视频号视频下载，兼支持抖音、小红书、酷狗音乐、QQ 音乐等平台。

## 二、技术栈

| 层 | 技术 |
|---|---|
| 桌面框架 | Go + Wails v2（Go 后端 + WebView 前端） |
| 代理引擎 | github.com/elazarl/goproxy（HTTPS MITM） |
| 前端 | Vue 3 + TypeScript + Vite + Naive UI + Pinia |
| 日志 | zerolog |
| 存储 | 本地 JSON 文件（config.json） |
| 运行时依赖 | Node.js（解密微信视频用） |

## 三、核心架构

```
用户浏览器 / 微信 Web
        ↓ 系统代理 127.0.0.1:8899
┌─────────────────────────────────────────────┐
│              HttpServer (port 8899)          │
│   ┌──────────────┐   ┌────────────────────┐ │
│   │  Local API   │   │   goproxy MITM     │ │
│   │  (REST/JSON) │   │  (HTTP+HTTPS 拦截) │ │
│   └──────┬───────┘   └─────────┬──────────┘ │
└──────────┼─────────────────────┼────────────┘
           │                     │
    ┌──────▼───────┐    ┌────────▼─────────┐
    │  Wails 事件  │    │   RuleSet 决策    │
    │  (前端通信)  │    │  (域名 MITM 白名单)│
    └──────┬───────┘    └────────┬─────────┘
           │                     │
    ┌──────▼──────────────────────▼──────────┐
    │         Plugin 路由分发                 │
    │  QqPlugin (qq.com)                     │
    │    ├─ JS 注入 (res.wx.qq.com)          │
    │    ├─ 视频流拦截 (finder.video.qq.com) │
    │    └─ 候选者回调 (wxapp.tc.qq.com)     │
    │  DefaultPlugin (其他平台通用)          │
    └──────────────────┬─────────────────────┘
                       │
              ┌────────▼─────────┐
              │  Resource 管理   │
              │  候选者 + 回放流  │
              │  匹配打分 + 去重 │
              └────────┬─────────┘
                       │
              ┌────────▼─────────┐
              │  FileDownloader  │
              │  多分片并发下载  │
              │  + XOR 解密      │
              └──────────────────┘
```

## 四、关键模块说明

### 4.1 代理层（proxy.go + rule.go）

- 基于 goproxy 实现 HTTPS MITM，通过自签 CA 证书解密流量
- RuleSet 控制哪些域名做 MITM，默认白名单：
  - `finder.video.qq.com`
  - `res.wx.qq.com`
  - `wxapp.tc.qq.com`
  - `channels.weixin.qq.com`
  - `mp.weixin.qq.com`
- 支持用户自定义规则（`*` 通配、`!` 排除）

### 4.2 插件系统（plugins/）

采用 Bridge 模式，插件通过 `shared.Bridge` 回调解耦核心模块：

- **QqPlugin**：处理 qq.com 域名
  - JS 注入：拦截 `res.wx.qq.com` 的 JS 文件，注入 fetch 回调，将视频元数据 POST 到本地 `wxapp.tc.qq.com/res-downloader/wechat`
  - 视频流拦截：`finder.video.qq.com` 的视频流响应通过 `RecordPlayback` 上报
  - 候选者回调：`wxapp.tc.qq.com` 的 POST 请求通过 `handleMedia` 解析并记录候选者
- **DefaultPlugin**：通用资源嗅探，根据 Content-Type 匹配图片/音频/视频/文档等

### 4.3 资源管理（resource.go）

微信视频号的抓取涉及两套数据的匹配：

- **候选者（Candidate）**：从 JS 注入拿到的视频元数据（URL、封面、描述、objectId 等）
- **回放流（Playback）**：用户实际播放时产生的真实 CDN 流地址

匹配逻辑（`wxMediaMatchScore`）：
- 比较 URL 的 hostname、path
- 比较 `encfilekey` 和 `token` 参数值
- 分数排序：URL 完全一致 1000 > encfilekey 完全匹配 500 > token 匹配 300

### 4.4 下载器（downloader.go）

1. HEAD 请求探测文件大小和 Range 支持
2. 若支持分片（文件 >1MB），按 CPU 核数切分为多个 goroutine 并发下载
3. 每个分片独立重试（最多 3 次），失败后降级为单线程
4. 写入同一文件的不同 offset

### 4.5 视频解密

- 加密视频用 XOR 解密（`decodeWxFile`）
- 密钥由 Node.js 执行 `frontend/src/assets/js/decrypt.js` 生成
- 解密脚本包含微信客户端的解密数组逻辑

### 4.6 系统代理守卫（app.go）

- `startSystemProxyGuard`：每秒轮询检查系统代理状态，被第三方关闭时自动恢复
- `OnExit` 时自动恢复原始代理设置

### 4.7 Pipeline 集成（pipeline.go）

- 支持配置外部 API（`PipelineAPIURL`）
- 下载完成后自动 POST 材料信息到外部系统
- 用于工作流集成（如内容管理平台）

## 五、数据流总结

### 微信视频号完整流程

```
1. 用户启动代理 → 系统代理设为 127.0.0.1:8899
2. 用户在微信 Web 端浏览视频号
3. 浏览器请求经过 goproxy → MITM 解密 HTTPS
4. QqPlugin 拦截 res.wx.qq.com 的 JS 文件 → 注入 fetch 回调代码
5. 浏览器执行注入的 JS → 向 wxapp.tc.qq.com 发送 POST（视频元数据）
6. handleMedia 解析元数据 → 记录为候选者（Candidate）
7. 用户播放视频 → 请求 finder.video.qq.com 的 CDN 流
8. QqPlugin 拦截视频流响应 → 记录回放流（Playback）
9. selectWxTarget 做匹配打分 → 标记目标视频
10. 用户点击下载 → FileDownloader 分片并发下载
11. 若为加密视频 → Node.js 生成解密密钥 → XOR 解密
12. 下载完成 → 通知 Pipeline API（可选）
```

## 六、关键配置项

| 配置 | 说明 |
|---|---|
| Port | 代理端口，默认 8899 |
| SaveDirectory | 下载保存目录 |
| UpstreamProxy | 上游代理地址 |
| TaskNumber | 并发下载分片数，默认 CPU*2 |
| ExactPlaybackOnly | 仅展示精确匹配的视频流 |
| AutoDownloadWxVideo | 自动下载微信视频 |
| PipelineAPIURL | 外部 Pipeline API 地址 |
| Rule | MITM 域名规则 |

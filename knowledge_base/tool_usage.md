# 知识库 Win32 工具使用说明

## 功能

`cmd/kbwin` 是一个轻量级 Go Win32 UI，用来维护本项目的公开科技知识库。

当前 UI 是卡片式配置面板，不需要从下拉框里选择某个 AI。每个 AI 服务都有自己的配置卡：

- 模型名
- 多个 API Key，一行一个
- 服务说明

顶部还有代理服务器输入框。留空表示直连，填写后更新、刷新模型、翻译都会走该代理。

示例：

```text
http://127.0.0.1:7890
socks5://127.0.0.1:1080
```

主按钮：

- `保存配置`：保存所有已填写的服务、模型和 API Key。
- `刷新模型`：自动探测公开/账号可访问的最新模型，并填入模型下拉选项。
- `更新知识库`：抓取公开来源，生成待审阅更新候选。
- `自动翻译`：按知识库领域自动选择更合适的 AI，并生成中英文对照文件。

后台任务会在工作线程运行，UI 状态更新会回到主窗口线程处理；连续点击时只允许一个任务运行，避免窗口卡死或重复启动翻译。

## 多 Key 自动切换

每个服务的 API Key 输入框支持多行：

```text
key_1
key_2
key_3
```

翻译时如果遇到限额、限流或额度不足错误，例如 HTTP 429、quota、rate limit、余额不足等，工具会自动尝试同一服务的下一把 key。

如果同一服务所有 key 都不可用，会继续尝试该领域的下一个推荐服务。

## 领域自动路由

点击 `自动翻译` 时不需要选择 AI。工具会按文件所属领域自动排序：

- 生物医学：Gemini -> 通义千问 -> 智谱 -> OpenRouter
- 可控核聚变：Gemini -> 通义千问 -> OpenRouter -> 智谱
- 人工智能：通义千问 -> Gemini -> OpenRouter -> 智谱
- 通用文件：通义千问 -> Gemini -> 智谱 -> OpenRouter

这只是一个可维护的默认策略：偏英文、医学和长文本优先 Gemini；中文技术文档优先通义千问；OpenRouter 用作免费模型兜底。

## 默认模型预设

默认模型名会尽量跟进较新的公开 API 模型。模型字段是可编辑下拉框：

- 通义千问 / 阿里百炼：`qwen3.6-plus`
- 智谱 GLM Flash：`glm-5.1-flash`
- OpenRouter 免费模型：`openrouter/free`
- Google Gemini 免费额度：`gemini-3.1-flash-lite`

点击 `刷新模型` 后，工具会尝试调用各服务的模型列表接口：

- OpenRouter：公开 `/models`
- Gemini：`models` 列表接口，需要 Gemini API Key
- 通义/智谱：OpenAI-compatible `/models`，通常需要对应 API Key

刷新时会先放入一组内置公开候选模型，再用接口返回结果增量补充。因此即使某个服务没有 API Key、模型列表接口受账号权限限制，或官方接口只返回账号可用模型，UI 下拉框里也会有多个候选项。

刷新结果会保存到：

```text
knowledge_base/model_catalog.json
```

如果厂商下线、改名，或模型接口暂时不可用，直接在 UI 的模型框里手动修改即可。

## 本地配置

配置保存到：

```text
knowledge_base/ai_config.json
```

这个文件会明文保存 API Key，已经加入 `.gitignore`，不要提交到公开仓库。

配置格式示例：

```json
{
  "providers": {
    "dashscope": {
      "keys": ["sk-xxx", "sk-yyy"],
      "model": "qwen-plus"
    },
    "gemini": {
      "keys": ["AIza..."],
      "model": "gemini-2.5-flash"
    }
  },
  "proxy_url": "http://127.0.0.1:7890"
}
```

## 输出位置

更新候选：

```text
knowledge_base/updates/
```

中英文对照翻译：

```text
knowledge_base/translations/
```

## 构建

构建 GUI：

```powershell
go build -ldflags="-H=windowsgui" -o kbwin.exe ./cmd/kbwin
```

调试构建：

```powershell
go build -o kbwin-debug.exe ./cmd/kbwin
```

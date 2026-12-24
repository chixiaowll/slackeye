# slackeye

给 AI Agent(Claude Code 等)用的 Slack 命令行工具,Go 单二进制,以**你本人的登录态**操作 Slack。

定位:补齐 Slack 官方 MCP 做不到的部分 —— 实时监听(`listen`)、未读、省 token 的输出。日常读写优先用官方 MCP,本工具尽量缩小会话 token 的使用面。

## 特性

- **单二进制**,无运行时依赖;macOS / Linux / Windows(amd64、arm64)
- **自动取凭据**:从 Slack 桌面端、Chrome、Brave、Firefox 读取 `xoxc` token + `d` cookie,无需建 Slack App
- **像真客户端**:uTLS 模拟 Chrome/Firefox 的 TLS 指纹,配套浏览器/Electron 请求头
- **Enterprise Grid**:遇 `enterprise_is_restricted` 自动切换到工作区 URL
- **实时监听**:`listen` 走 RTM websocket,按行输出 JSON,断线自动重连
- **JSON 输出**,面向 Agent 调用

## 安装(一条命令)

前提:装了 Go 1.26+,并且 Slack 桌面端(或浏览器里的 Slack)已登录。

```bash
git clone https://github.com/chixiaowll/slackeye && cd slackeye
make setup
```

`make setup` 会依次:编译 → 安装到 `~/.local/bin`(`BINDIR=...` 可改)→ 安装 agent skill → 导入并验证 Slack 凭据。可重复执行,升级也用它。macOS 可能弹出钥匙串授权,点「允许」。

凭据不用手动管:第一次使用时自动从桌面端 / Chrome / Brave / Firefox 导入;token 过期时自动重新导入并重试。

其它 make 目标:`make build`、`make install`、`make uninstall`、`make test`、`make cross`(交叉编译全部平台到 `dist/`)。

## 快速开始

```bash
slackeye auth whoami             # 看已导入的工作区
slackeye message unread          # 看未读
slackeye message list general --limit 20
slackeye search messages "部署 失败"
slackeye listen --mentions-or-dms   # 实时看 @我 和私信
```

## 命令

```
slackeye
├── auth      whoami | test | add | import-desktop | import-chrome | import-brave
│             | import-firefox | parse-curl | set-default | remove
├── message   get | list | unread | saved | send | edit | delete | react add|remove
├── channel   list | new | invite | mark
├── search    messages | files
├── user      list | get
├── file      upload | download | list | info | delete
├── canvas    get
└── listen    实时事件流(JSON Lines)
```

全局参数:`--workspace <URL 或唯一子串>` 选工作区,`-V` 打开调试日志,`--attachments` 输出附件标题和正文。

## listen 实时监听

调 `rtm.connect` 拿一次性 wss 地址,用和 API 请求相同的 TLS 指纹、cookie、UA 建立 websocket,每个事件一行 JSON 输出到 stdout,诊断信息走 stderr。只读,不会发消息、标已读或加 reaction。

| 参数 | 默认 | 说明 |
|---|---|---|
| `--types` | `message` | 逗号分隔的事件类型;空字符串表示全部 |
| `--mentions-or-dms` | `false` | 只输出私信、群私聊,以及精确 @你 的消息 |
| `--include-bots` | `true` | 是否包含 bot 消息 |
| `--all-subtypes` | `false` | 同时输出编辑、删除、进出频道等子类型 |
| `--include-self` | `false` | 配合 `--mentions-or-dms`,也输出你自己在频道 / 线程里的消息,便于跟踪你的回复 |
| `--resolve-names` | `true` | 附加 `user_name` / `channel_name` / `text_plain`(提及和链接换成可读文字) |
| `--download-dir` | — | 自动下载消息里的图片 / 文件到该目录,`files[].path` 给出本地路径 |
| `--max-download-size` | `20MB` | 超过的不下载,`files[].error` 说明原因 |
| `--exec` | — | 每输出一行执行一次该命令:行内容在 stdin,常用字段在 `SLACK_*` 环境变量 |
| `--exec-timeout` | `1m` | `--exec` 命令超时后杀掉整个进程组 |

- 消息行带 `permalink`(在 Slack 中打开该消息的链接)。
- 接入其它程序(如 CC Desk)见 [docs/integration.md](docs/integration.md)。
- 过滤在本地进行:RTM 无法按频道订阅,过滤只减少输出、不减少流量。
- 控制行:`_connected`(首次 hello)、`_reconnected`(断线重连后,期间事件不补发,需要用 `message list` 回填)、`_auth_error` / `_connect_error`(凭据失效或 Slack 拒绝连接,进程以非 0 退出)。
- 每 20 秒 ping/pong 保活;断线按 1s、2s、4s… 指数退避,上限 60s。
- **不支持** Enterprise Grid 组织级会话(`*.enterprise.slack.com`),Slack 会以 `enterprise_is_restricted` 拒绝。

长期运行时,只在非 0 退出时重启,遇到 `_auth_error` 先重新导入凭据:

```bash
until slackeye listen >> events.jsonl; do
  tail -n1 events.jsonl | grep -qE '"_(auth|connect)_error"' && break
  sleep 5
done
```

## 环境变量

| 变量 | 说明 |
|---|---|
| `SLACK_TOKEN` | Slack token(xoxb- / xoxp- / xoxc-),优先级高于已存凭据 |
| `SLACK_COOKIE_D` | 浏览器 cookie `d`(xoxc token 必需) |
| `SLACK_WORKSPACE_URL` | 工作区 URL(浏览器凭据必需) |
| `SLACKEYE_DEBUG` | 非空时打开调试日志 |

## 凭据存储

存在 `~/.config/agent-slack/credentials.json`(权限 0600),与 [agent-slack](https://github.com/stablyai/agent-slack) 共用同一文件格式。

## Agent skill

`skills/slackeye/` 是给 Claude Code、Codex 等用的 skill,安装:

```bash
bash scripts/install-skill.sh   # 装到 ~/.claude/skills 和 ~/.agents/skills
```

## 风险提示

本工具使用你的浏览器/桌面端会话凭据调用 Slack 内部 Web API,等同完整登录态;请确认符合所在组织的安全政策。

这不是 Slack 官方支持的接入方式,可能不符合 [Slack API 条款](https://slack.com/terms-of-service/api)(例如禁止规避其技术措施),账号可能因此受限,使用风险自负。能用官方 Slack App 或 MCP 时优先用官方的。本项目与 Slack 无关。

反馈问题时可以附 `SLACKEYE_DEBUG` 日志:令牌和 cookie 会打码,但**日志里可能有消息内容**,贴出前请自己检查。

Enterprise Grid 上会话 token 可能数小时内轮换失效,需要重新导入。

## 致谢与许可

基于 [cluas/slackctl](https://github.com/cluas/slackctl)(MIT)改造,部分设计参考 [stablyai/agent-slack](https://github.com/stablyai/agent-slack)(MIT)。本项目以 [MIT](LICENSE) 许可发布。

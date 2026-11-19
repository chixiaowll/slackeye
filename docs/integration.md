# 对接说明:用 `slackctl listen` 实时接收 Slack 事件

给要接入 Slack 实时事件的程序(例如 CC Desk)看。slackctl 负责「连上 Slack、收事件、过滤、输出」;收到之后怎么处理(通知、收件箱、唤醒会话)由接入方决定。

## 安装与凭据

```bash
git clone https://github.com/chixiaowll/slackctl && cd slackctl && make setup
```

- 二进制装在 `~/.local/bin/slackctl`。接入方启动它时**不要依赖 PATH**(GUI 应用的 PATH 通常不含 `~/.local/bin`),用绝对路径,或先用 `command -v slackctl` 找。
- 凭据自动管理:首次使用自动从 Slack 桌面端 / Chrome / Brave / Firefox 导入;token 失效时自动重新导入并重试。重新导入时 macOS 最多弹一次钥匙串授权(用户点过「始终允许」后不再弹)。
- **Enterprise Grid**:组织级 URL(`*.enterprise.slack.com`)不能做实时监听。要用组织下的成员工作区,本机默认已设为 `https://myteam.slack.com`(用户 `U0123SELF`,能看到 org 级频道与私信)。需要显式指定时加 `--workspace myteam`。

## 两种接法

**A. 直接读 stdout(推荐给常驻 App)**:接入方自己 spawn 进程,逐行读 stdout,每行一个 JSON。

```bash
slackctl listen --mentions-or-dms
```

**B. `--exec` 回调(适合脚本 / 不想写解析的场景)**:每输出一行就执行一次命令,行内容在 stdin,常用字段在环境变量。

```bash
slackctl listen --mentions-or-dms \
  --exec '~/.cc-desk/bin/ccdesk notify "Slack: $SLACK_USER" "$SLACK_TEXT" --link "$SLACK_PERMALINK"'
```

- 命令用 `/bin/sh -c` 执行,按事件顺序**逐条串行**,不阻塞监听;排队上限 256 条,超出丢弃并在 stderr 记录。
- `--exec-timeout`(默认 `1m`)超时会杀掉整个进程组。
- 命令自己的 stdout/stderr 都写到 slackctl 的 stderr,slackctl 的 stdout 始终只有 JSON。
- **控制行也会触发 `--exec`**(见下),回调里用 `$SLACK_EVENT_TYPE` 区分。
- 环境变量:`SLACK_EVENT_TYPE` `SLACK_SUBTYPE` `SLACK_CHANNEL` `SLACK_USER` `SLACK_USER_NAME` `SLACK_CHANNEL_NAME` `SLACK_TS` `SLACK_THREAD_TS` `SLACK_TEXT` `SLACK_TEXT_PLAIN` `SLACK_PERMALINK` `SLACK_IS_DM` `SLACK_IS_MENTION` `SLACK_FROM_SELF` `SLACK_ERROR`(布尔值是 `true` / `false`)。

## 过滤参数

| 参数 | 默认 | 说明 |
|---|---|---|
| `--mentions-or-dms` | `false` | 只要私信、群私聊、以及正文精确 @我(`<@U…>`)的消息 |
| `--types` | `message` | 事件类型,逗号分隔;空字符串 = 全部 |
| `--include-bots` | `true` | 是否包含机器人消息 |
| `--all-subtypes` | `false` | 是否包含编辑、删除、进出频道等 |
| `--resolve-names` | `true` | 是否附加 `user_name` / `channel_name` / `text_plain`(每个 ID 只查一次并缓存) |

过滤都在本地做,Slack 仍会推送账号能看到的全部事件。

## 输出格式(每行一个 JSON)

### 消息事件 `type: "message"`

```json
{"type":"message","channel":"D0123ABCD","ts":"1795072184.663759","user":"U0123ABCD",
 "text":"hi <@U0123SELF>","from_self":false,"is_mention":true,"is_dm":true,
 "event_ts":"1795072184.663759",
 "permalink":"https://myteam.slack.com/archives/D0123ABCD/p1795072184663759"}
```

| 字段 | 说明 |
|---|---|
| `channel` | 频道 / 私信 ID(`D…` 私信,`C…`/`G…` 频道) |
| `ts` | 消息时间戳,和 `channel` 一起唯一标识一条消息;**去重键建议 `slack:<channel>:<ts>`**(与 slack-watch 收件箱 ID 同格式) |
| `thread_ts` | 线程根消息的 ts;线程回复才有 |
| `user` / `bot_id` | 发送者 |
| `text` | 正文,Slack mrkdwn 原文(`<@U…>` 提及、`<url\|label>` 链接),最长 2000 字 |
| `user_name` | 可选。发送者显示名(资料里的显示名 → 真实姓名 → 用户名);机器人取其自带名字。查不到时不出现 |
| `channel_name` | 可选。频道名,不带 `#`;私信 / 群私聊不给 |
| `text_plain` | 可选。把 `text` 里的 `<@U…>`→`@名字`、`<#C…>`→`#频道`、`<url\|label>`→`label`、`<!here>`→`@here`,并还原 `&lt; &gt; &amp;` |
| `is_dm` | 私信或群私聊 |
| `is_mention` | 正文 @了我 |
| `from_self` | 我自己发的。**注意**:slack-watch 把「我发给自己的私信」当命令处理,接入方别默认丢掉自己的消息 |
| `permalink` | 在 Slack 中打开该消息的链接;线程回复带 `thread_ts` 参数 |
| `attachments` / `blocks` | 原样透传(机器人消息的按钮链接常在这里) |
| `subtype` / `deleted_ts` | 只在 `--all-subtypes` 时出现编辑 / 删除等 |

### 控制行(`type` 以 `_` 开头)

| `type` | 含义 | 接入方建议 |
|---|---|---|
| `_connected` | 首次连上,带 `self`(我的 ID、名字、工作区) | 标记「Slack 实时:在线」 |
| `_reconnected` | 断线后重连成功;断线期间的消息**不会补发** | 需要的话用 `slackctl message list <channel>` 回填 |
| `_auth_error` | 凭据失效,且自动重新导入也失败;随后进程以非 0 退出 | 提醒用户登录 Slack 桌面端后重启,**不要自动无限重启** |
| `_connect_error` | Slack 拒绝连接且重试无用(如用了组织级 URL);随后非 0 退出 | 提示配置问题,不要重启 |

## 升级二进制

`make setup` / `make install` 用「写临时文件再 `mv` 替换」安装,正在运行的 `listen` 不受影响,但**要重启 `listen` 才会用上新版本**。不要用 `cp` 直接覆盖 `~/.local/bin/slackctl`:macOS 上覆盖正在运行的二进制后,新启动的进程会因代码签名失效被 SIGKILL(退出码 137)。

## 进程生命周期

- 正常运行不会自己退出;断网、Slack 断开会以 1s、2s、4s… 最长 60s 退避自动重连。保活为每 20 秒一次 ping。
- `SIGINT` / `SIGTERM`:干净退出,退出码 0;`--exec` 已排队的命令会执行完再退出。
- 非 0 退出:看最后一行是不是 `_auth_error` / `_connect_error`;都不是(例如 stdout 写失败)时可以延迟几秒后重启。
- 只读:不会发消息、标已读或加 reaction。

## 已验证(2026-11-19,本机)

- `myteam` 与 `otherteam` 均能连上;给自己发私信约 2 秒收到,`is_dm` / `from_self` 正确。
- `--exec` 真实触发:stdin 收到整行 JSON,`SLACK_PERMALINK` 等环境变量正确。
- 尚未实测「别人在频道里 @我」(无法代他人发消息),判定逻辑是匹配正文中的 `<@U0123SELF>`。

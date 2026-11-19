# Targets: URL vs channel (reference)

`slackeye` accepts either a **Slack message URL** (preferred) or a **channel reference**.

## Preferred: Slack message URL

Use the message permalink whenever you have it:

```text
https://<workspace>.slack.com/archives/<channel_id>/p<digits>[?thread_ts=...]
```

Examples:

- `slackeye message get "<url>"`
- `slackeye message list "<url>"`
- `slackeye message send "<url>" "reply text"`
- `slackeye message edit "<url>" <ts> "updated text"`
- `slackeye message delete "<url>"`
- `slackeye message react add "<url>" <ts> "eyes"`

## Channel targets (when you don't have a URL)

Channel references can be:

- channel name: `general` (bare name, without `#` prefix)
- channel id: `C...` (or `G...`/`D...`)
- user id: `U...` (opens DM automatically for `message send`)

### `message get` by channel + timestamp

```bash
slackeye message get "general" "1770165109.628379"
```

### `message list` by channel (history)

```bash
slackeye message list "general" --limit 20
slackeye message list "general" --thread-ts "1770165109.000001"
```

### Send to channel or DM

```bash
slackeye message send "general" "hello everyone"
slackeye message send U01AAAA "hello via DM"
slackeye message send "general" "threaded reply" --thread-ts "1770165109.000001"
```

### Edit/delete by channel + timestamp

```bash
slackeye message edit "general" "1770165109.628379" "updated text"
slackeye message delete "general" "1770165109.628379"
```

### Reactions by channel + timestamp

```bash
slackeye message react add "general" "1770165109.628379" "eyes"
slackeye message react remove "general" "1770165109.628379" "eyes"
```

### Mark as read

```bash
slackeye channel mark "general" "1770165109.628379"
```

## Multi-workspace ambiguity (channel names only)

If you have multiple workspaces configured and your target is a channel **name**, disambiguate with:

```bash
slackeye message list "general" --workspace "myteam" --limit 10
```

Channel IDs (`C...`/`G...`/`D...`) do not require `--workspace`.

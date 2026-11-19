---
name: slackeye
description: |
  Slack automation CLI for AI agents. Use when:
  - Reading a Slack message or thread (given a URL or channel+ts)
  - Browsing recent channel messages / channel history
  - Getting all unread messages across channels
  - Listing saved-for-later messages (Slack "Later" list)
  - Searching Slack messages or files
  - Sending, editing, or deleting a message; adding/removing reactions
  - Uploading files/images to channels or threads (including stdin piping)
  - Downloading Slack files and attachments to local paths
  - Listing, inspecting, or deleting files
  - Listing channels/conversations; creating channels and inviting users
  - Fetching a Slack canvas as markdown
  - Looking up Slack users
  - Marking channels/DMs as read
  - Opening DM or group DM channels
  - Listening for new messages in real time (waiting for a reply, watching for mentions/DMs)
  Triggers: "slack message", "slack thread", "slack URL", "read slack", "reply on slack", "search slack", "channel history", "recent messages", "mark as read", "unread messages", "unread", "what did I miss", "saved messages", "saved for later", "later list", "upload file", "send image", "download file", "slack file", "attach file", "listen", "watch slack", "wait for a reply", "notify me when"
---

# Slack automation with `slackeye`

`slackeye` is a single-binary CLI on `$PATH`. Invoke directly (e.g. `slackeye user get @alice`).

## Installation

If `slackeye` is not found on `$PATH`, install it (requires Go 1.25+):

```bash
go install github.com/chixiaowll/slackeye/cmd/slackeye@latest
```

Or download an archive from the [releases page](https://github.com/chixiaowll/slackeye/releases) and put `slackeye` on your `PATH`.

## CRITICAL: Bash command formatting rules

Claude Code's permission checker has security heuristics that force manual approval prompts. Avoid these patterns to keep commands auto-allowed.

1. **No `#` anywhere in the command string.** Use bare channel names (`general` not `#general`).
2. **No `''` (consecutive single quotes) or `""` (consecutive double quotes).** Triggers "potential obfuscation" check.
3. **Only `| jq` for filtering — no python3, no other commands.** `jq` with single-quote-only expressions (no `"` inside) is safe:
   - RIGHT: `slackeye search messages "query" | jq '.messages[] | .ts'`
4. **No `||` or `&&` chains.** Run multiple slackeye commands as separate Bash tool calls.
5. **No file redirects (`>`, `>>`).** Process JSON output directly, don't write to files.

## Quick start (auth)

Auth auto-detection works on **macOS, Linux, and Windows**. It reads credentials
straight from local apps (no browser automation), trying Slack Desktop first,
then Chrome, then Firefox. Cookie decryption is handled per-platform: macOS
Keychain, Linux Secret Service (`secret-tool`), and Windows DPAPI.

Per-source platform support:

| Source (`auth import-*`) | macOS | Linux | Windows |
|--------------------------|-------|-------|---------|
| `import-desktop` (Slack Desktop) | ✅ | ✅ | ✅ |
| `import-chrome` | ✅ | ✅ | ✅ |
| `import-brave` | ✅ | ✅ | ✅ |
| `import-firefox` | ✅ | ✅ | ✅ |

Notes: On Linux, Chrome/Brave/Slack cookie decryption reads the key from the
desktop keyring via `secret-tool` (install `libsecret-tools` / `libsecret`),
falling back to the default `peanuts` password when no keyring is configured.
Firefox `cookies.sqlite` is plaintext on every platform.

If credentials aren't available, run one of:

- Slack Desktop import (macOS/Linux/Windows):

```bash
slackeye auth import-desktop
slackeye auth test
```

- Firefox fallback (macOS/Linux/Windows):

```bash
slackeye auth import-firefox
slackeye auth test
```

- Chrome fallback (macOS/Linux/Windows):

```bash
slackeye auth import-chrome
slackeye auth test
```

- Or set env vars:

```bash
export SLACK_TOKEN="xoxc-..."
export SLACK_COOKIE_D="xoxd-..."
export SLACK_WORKSPACE_URL="https://myteam.slack.com"
slackeye auth test
```

- Or add manually:

```bash
slackeye auth add --workspace-url https://myteam.slack.com --xoxc xoxc-... --xoxd xoxd-...
slackeye auth test
```

Check configured workspaces:

```bash
slackeye auth whoami
```

## Canonical workflow (given a Slack message URL)

1. Fetch a single message:

```bash
slackeye message get "https://workspace.slack.com/archives/C123/p1700000000000000"
```

2. If you need the full thread:

```bash
slackeye message list "https://workspace.slack.com/archives/C123/p1700000000000000" --thread-ts 1700000000.000000
```

## Browse recent channel messages

```bash
slackeye message list "general" --limit 20
slackeye message list "C0123ABC" --limit 10
slackeye --attachments message list "general" --limit 20
```

`--attachments` is off by default. Pass it when the message body lives in
attachments rather than `text`.

## Get unread messages

List all channels with unread messages:

```bash
slackeye message unread --limit 20
```

Also fetch the actual unread message content:

```bash
slackeye message unread --fetch --max-per-channel 5
```

Note: For Enterprise Grid, use `--workspace` with the enterprise URL for unread counts:

```bash
slackeye message unread --workspace myorg --fetch
```

## Get saved-for-later messages (Later)

List the user's saved messages (Slack's "Later" list):

```bash
slackeye message saved --limit 20
```

Also fetch the actual saved message content:

```bash
slackeye message saved --fetch
```

Filter by state (`saved` = in progress, `completed`, `archived`; default is all):

```bash
slackeye message saved --filter saved --fetch
```

For Enterprise Grid, the enterprise workspace is used automatically when needed.

## Send, edit, delete, or react

```bash
slackeye message send "general" "here is the report"
slackeye message send U01AAAA "hello via DM"
slackeye message send "general" "threaded reply" --thread-ts 1700000000.000000
slackeye message edit "general" 1700000000.000000 "updated text"
slackeye message delete "general" 1700000000.000000
slackeye message react add "general" 1700000000.000000 "eyes"
slackeye message react remove "general" 1700000000.000000 "eyes"
```

Send to a user ID opens a DM automatically.

## List channels + create/invite

```bash
slackeye channel list
slackeye channel list --limit 50
slackeye channel new "incident-war-room"
slackeye channel new "incident-leads" --private
slackeye channel invite "incident-war-room" "U01AAAA,U02BBBB"
```

## Files (upload, download, list, info, delete)

Upload a file to a channel or thread:

```bash
slackeye file upload ./report.pdf "general" --title "Weekly Report" --message "Here is this week's report"
slackeye file upload ./screenshot.png "general" --thread-ts 1700000000.000000
slackeye file upload ./photo.jpg U01AAAA --message "Check this out"
```

Upload from stdin (pipe):

```bash
cat output.log | slackeye file upload - "general" --filename "build.log" --title "Build Log"
```

Download a file:

```bash
slackeye file download F0123ABCDEF --output ./downloaded.png
slackeye file download F0123ABCDEF --url-only
```

List, inspect, delete files:

```bash
slackeye file list --channel "general" --limit 10
slackeye file list --types images --limit 20
slackeye file info F0123ABCDEF
slackeye file delete F0123ABCDEF
```

## Search (messages + files)

```bash
slackeye search messages "deploy failed" --limit 10
slackeye search files "report" --limit 5
```

## Mark as read

```bash
slackeye channel mark "general" 1700000000.000000
```

## Canvas

Fetch a Slack canvas and convert to Markdown:

```bash
slackeye canvas get "https://workspace.slack.com/docs/T123/F456"
slackeye canvas get F0123ABCDEF
```

## Users

```bash
slackeye user list --limit 100
slackeye user get "@alice"
slackeye user get U01AAAA
```

## Listen for new messages (real time)

`slackeye listen` holds a websocket open and prints one JSON object per line as
events arrive. It never exits on its own, so it is a **background** task:

1. Start it with your harness's background mode (Claude Code: Bash with
   `run_in_background: true`), using the narrowest flags for the goal:

```bash
slackeye listen --mentions-or-dms
```

   - Someone pinging or DMing you: `--mentions-or-dms`
   - Replies in one thread: plain `slackeye listen`, then match `channel` and
     `thread_ts` with `jq --arg` (keeps the command free of double quotes):

```bash
slackeye listen | jq -c --unbuffered --arg ts 1700000000.000100 'select(.thread_ts==$ts)'
```

2. Ready when the first line is `{"type":"_connected",...}`; `self.id` is your
   user id. Read new lines from the task output as they arrive.
3. Handle control lines:
   - `_reconnected`: events during the gap are not replayed. Backfill with
     `message list` (thread: `--thread-ts`) or `message unread --fetch`.
   - `_auth_error`: the process has exited. Run `slackeye auth import-desktop`
     (or another `auth import-*`), `slackeye auth test`, then start again.
   - `_connect_error`: the process has exited and retrying will not help
     (Enterprise Grid org-level sessions are not supported). Fall back to
     polling with `message list` / `message unread`.
4. Act on events with the regular commands (`message send --thread-ts`,
   `message react add`, ...); `listen` itself is read-only.
5. Done when the awaited event has arrived or the user stops watching: stop the
   background task.

Messages from you are included with `"from_self": true`; skip them when waiting
for someone else. Filters run locally (Slack streams every event the account
can see), so they cut output, not traffic. Flags: [commands.md](references/commands.md#listen);
line shapes: [output.md](references/output.md#listen-shapes).

## Multi-workspace

If you have multiple workspaces, pass `--workspace` to disambiguate:

```bash
slackeye message list "general" --workspace "myteam" --limit 10
slackeye auth set-default https://myteam.slack.com
```

## All output is JSON

All commands output JSON to stdout (`listen`: one JSON object per line). Use `| jq` for filtering:

```bash
slackeye user get U01AAAA | jq '.email'
slackeye message list "general" --limit 5 | jq '.[].text'
```

## References

- [references/commands.md](references/commands.md): full command map + all flags
- [references/targets.md](references/targets.md): URL vs channel targeting rules
- [references/output.md](references/output.md): JSON output shapes

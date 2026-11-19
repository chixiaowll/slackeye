# `slackeye` command map (reference)

Run `slackeye --help` (or `slackeye <command> --help`) for the full option list.

## Auth

- `slackeye auth whoami` — show configured workspaces + token sources (secrets redacted)
- `slackeye auth test [--workspace <url-or-unique-substring>]` — verify credentials (`auth.test`)
- `slackeye auth import-desktop` — import browser-style creds from Slack Desktop (macOS)
- `slackeye auth import-chrome` — import creds from Chrome (macOS)
- `slackeye auth import-brave` — import creds from Brave (macOS)
- `slackeye auth import-firefox` — import creds from Firefox profile storage (macOS/Linux)
- `slackeye auth parse-curl` — read a copied Slack cURL command from stdin and save creds
- `slackeye auth add --workspace-url <url> [--token <xoxb/xoxp> | --xoxc <xoxc> --xoxd <xoxd>]`
- `slackeye auth set-default <workspace-url>`
- `slackeye auth remove <workspace-url>`

## Messages / threads

- `slackeye message get <url-or-channel> [timestamp]`
  - Fetch a single message by URL or channel + ts.

- `slackeye message list <url-or-channel> [timestamp]`
  - Lists recent channel messages (channel history), or fetches thread replies.
  - Options:
    - `--thread-ts <seconds>.<micros>` (switches to thread mode; fetches replies)
    - `--limit <n>` (default `20`)
    - `--attachments` (global; include attachment title and text)

- `slackeye message unread`
  - Lists channels with unread messages using `client.counts` API.
  - Options:
    - `--limit <n>` (default `50`)
    - `--fetch` (also retrieve unread message content)
    - `--max-per-channel <n>` (default `10`, with `--fetch`)

- `slackeye message send <channel-or-url> <text>`
  - Posts a message. If target is a user ID (`U...`), opens a DM automatically.
  - Options:
    - `--thread-ts <seconds>.<micros>` (reply in thread)

- `slackeye message edit <url-or-channel> <timestamp> <text>`
  - Edit a message's text.

- `slackeye message delete <url-or-channel> [timestamp]`
  - Delete a message.

- `slackeye message react add <url-or-channel> <timestamp> <emoji>`
- `slackeye message react remove <url-or-channel> <timestamp> <emoji>`

## Channels

- `slackeye channel list [--limit <n>] [--types <types>]`
  - Default types: `public_channel,private_channel`
- `slackeye channel new <name> [--private]`
- `slackeye channel invite <channel> <user1,user2,...>`
- `slackeye channel mark <channel> <timestamp>` — mark as read

## Files

- `slackeye file upload <file-or-dash> <channel>`
  - Upload a file to a channel or thread. Use `-` to read from stdin.
  - If target is a user ID (`U...`), opens a DM automatically.
  - Options:
    - `--thread-ts <seconds>.<micros>` (reply in thread)
    - `--title <text>` (file title)
    - `--message <text>` (initial comment posted with the file)
    - `--filename <name>` (override filename; required when reading from stdin)

- `slackeye file download <file-id>`
  - Download a file to local disk, or show its URL.
  - Options:
    - `--output <path>` (destination file path; default: current dir with original filename)
    - `--url-only` (output file info JSON with URL instead of downloading)

- `slackeye file list`
  - List files accessible to the authenticated user.
  - Options:
    - `--channel <id-or-name>` (filter by channel)
    - `--user <user-id>` (filter by user)
    - `--types <types>` (comma-separated: images, pdfs, snippets, gdocs, zips, etc.)
    - `--limit <n>` (default `20`)

- `slackeye file info <file-id>` — get detailed file metadata
- `slackeye file delete <file-id>` — delete a file

## Search

- `slackeye search messages <query> [--limit <n>]`
- `slackeye search files <query> [--limit <n>]`

## Canvas

- `slackeye canvas get <canvas-url-or-id> [--max-chars <n>]`
  - Fetches a Slack canvas and converts HTML to Markdown.
  - Default `--max-chars 20000`, use `-1` for unlimited.

## Users

- `slackeye user list [--limit <n>] [--include-bots]`
- `slackeye user get <U...|@handle|handle>`

## Listen

- `slackeye listen` — stream real-time events as JSON Lines over the RTM websocket; runs until interrupted (exit 0), auth fails (`_auth_error`, non-zero exit), Slack refuses the connection for good (`_connect_error`, non-zero exit; Enterprise Grid org-level sessions are not supported), or writing stdout fails (non-zero exit). Read-only.
  - Options:
    - `--types <t1,t2>` (default `message`; empty string = every event type; non-message types print the raw Slack payload)
    - `--mentions-or-dms` (only DMs, group DMs, or exact `<@your-id>` mentions; applies to `message` events)
    - `--include-bots` (default `true`; `false` drops messages with a `bot_id` or subtype `bot_message`)
    - `--all-subtypes` (also emit `message_changed`, `message_deleted`, joins, ...; default keeps plain, `bot_message`, `thread_broadcast`, `file_share`, `me_message`)
  - No channel/thread flag: filter by `channel` / `thread_ts` with `jq --arg`.

## Global flags

- `--workspace <url-or-unique-substring>` — select workspace (needed when multiple workspaces configured and using channel names)
- `--attachments` — include message attachment `title` and `text` (off by default; applies to `message get`, `message list`, `message unread --fetch`, and `search messages`)

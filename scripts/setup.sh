#!/usr/bin/env bash
# 一条命令装好 slackeye:编译 → 安装到 BINDIR → 安装 agent skill → 导入并验证凭据。
# 可重复执行;用法: make setup  或  BINDIR=/usr/local/bin bash scripts/setup.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BINDIR="${BINDIR:-$HOME/.local/bin}"
BIN="${BINDIR}/slackeye"

step() { printf '\n\033[1m==> %s\033[0m\n' "$*"; }
warn() { printf '\033[33m!! %s\033[0m\n' "$*" >&2; }

step "检查 Go"
if ! command -v go >/dev/null 2>&1; then
  warn "没找到 go。先安装 Go 1.25+(macOS: brew install go)再重试。"
  exit 1
fi
go version

step "编译并安装到 ${BIN}"
mkdir -p "${BINDIR}"
VERSION="$(git -C "${ROOT}" describe --tags --always --dirty 2>/dev/null || echo dev)"
(cd "${ROOT}" && CGO_ENABLED=0 go build \
  -ldflags "-s -w -X github.com/chixiaowll/slackeye/internal/cli.version=${VERSION}" \
  -o "${BINDIR}/.slackeye.new" ./cmd/slackeye/)
# 原子替换:直接覆盖正在运行的二进制(例如 CC Desk 托管的 listen),
# macOS 会让之后启动的进程因代码签名失效被 SIGKILL。
mv -f "${BINDIR}/.slackeye.new" "${BIN}"
"${BIN}" --version
case ":${PATH}:" in
  *":${BINDIR}:"*) ;;
  *) warn "${BINDIR} 不在 PATH 里,请把这行加进 ~/.zshrc:  export PATH=\"${BINDIR}:\$PATH\"" ;;
esac

step "安装 agent skill"
bash "${ROOT}/scripts/install-skill.sh"

step "导入并验证 Slack 凭据"
# 没有凭据时 slackeye 会自动依次尝试 Slack 桌面端、Chrome、Brave、Firefox;
# 凭据过期时会自动重新导入。macOS 可能弹出钥匙串授权,请点「允许」。
if "${BIN}" auth test >/dev/null; then
  "${BIN}" auth whoami
  printf '\n\033[32m✓ 安装完成。\033[0m 试试:\n'
  echo "    slackeye message unread"
  echo "    slackeye listen --mentions-or-dms"
  echo "  在 Claude Code 里重开会话后,直接说「看看 Slack 有没有人找我」即可。"
else
  warn "凭据验证失败。请先登录 Slack 桌面端(或浏览器里的 Slack),然后重新运行 make setup。"
  warn "也可以手动添加: slackeye auth add --workspace-url https://xxx.slack.com --xoxc xoxc-... --xoxd xoxd-..."
  exit 1
fi

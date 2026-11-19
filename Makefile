BINARY := slackctl
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS := -s -w -X github.com/chixiaowll/slackctl/internal/cli.version=$(VERSION)
DIST := dist
BINDIR ?= $(HOME)/.local/bin

# Target platforms for cross-compilation (GOOS/GOARCH)
PLATFORMS := linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/amd64 darwin/arm64

.PHONY: setup build install uninstall clean test cross

# 一条命令装好:编译、安装、装 skill、导入并验证凭据
setup:
	BINDIR=$(BINDIR) bash scripts/setup.sh

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/slackctl/

install: build
	@# 先拷到临时文件再 mv 原子替换:直接 cp 覆盖正在运行的二进制,
	@# macOS 会让之后启动的进程因代码签名失效被 SIGKILL。
	mkdir -p $(BINDIR) && cp $(BINARY) $(BINDIR)/.$(BINARY).new && mv -f $(BINDIR)/.$(BINARY).new $(BINDIR)/$(BINARY)
	@echo "installed -> $(BINDIR)/$(BINARY)"

uninstall:
	rm -f $(BINDIR)/$(BINARY)

# Cross-compile a binary for every platform in $(PLATFORMS) into $(DIST)/.
# Windows builds get a .exe suffix; each binary is named slackctl_<os>_<arch>.
cross:
	@rm -rf $(DIST) && mkdir -p $(DIST)
	@for platform in $(PLATFORMS); do \
		os=$${platform%/*}; arch=$${platform#*/}; \
		ext=""; [ "$$os" = "windows" ] && ext=".exe"; \
		out=$(DIST)/$(BINARY)_$${os}_$${arch}$$ext; \
		echo "building $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			go build -ldflags "$(LDFLAGS)" -o $$out ./cmd/slackctl/ || exit 1; \
	done
	@echo "done -> $(DIST)/"

clean:
	rm -f $(BINARY)
	rm -rf $(DIST)

test:
	go test ./...

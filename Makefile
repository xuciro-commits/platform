SHELL := bash
.DEFAULT_GOAL := help
GO ?= go
CHECK_CROSS ?= 0
PNPM ?= pnpm
AIR ?= $(shell command -v air 2>/dev/null || printf '%s/bin/air' "$$($(GO) env GOPATH)")
AIR_VERSION ?= v1.67.4
COMPOSE := docker compose --env-file deploy/local/.env -f deploy/local/compose.yaml
NATIVE_COMPOSE := $(COMPOSE) -f deploy/dev/compose.native.yaml
INFRA := postgres rauthy rustfs
LITE_HOST ?= 127.0.0.1
GOPROXY ?= https://goproxy.cn,direct
STEP := bash scripts/make-step.sh
TIMED := node "$(CURDIR)/scripts/timing.mjs" run
PACKAGE_INPUTS := node "$(CURDIR)/scripts/package-fixtures.mjs" --
PACKAGE_INPUTS_LAZY := node "$(CURDIR)/scripts/package-fixtures.mjs" --lazy --
PACKAGE_INPUTS_FOR_RUN = $(if $(strip $(RUN)),$(PACKAGE_INPUTS_LAZY),$(PACKAGE_INPUTS))
export GOPROXY
export GOTOOLCHAIN ?= auto

# Daily development needs crash recovery, not unbounded PITR archives.
PLATFORM_WAL_ARCHIVE_MODE ?= off
infra local docker local-update: export PLATFORM_WAL_ARCHIVE_MODE := $(PLATFORM_WAL_ARCHIVE_MODE)

.PHONY: _check _check-contract _check-frontend _test-pg _verify help hooks bootstrap setup local docker infra infra-down build-compute dev dev-light host lite build bundle contract local-update packages fast check check-frontend audit-capabilities verify verify-sql load-sql frontend-host frontend-dev trunk trunk-special trunk-changed test test-fast test-runner test-pg test-security-pg test-voice test-field field-gate field-pressure

help:
	@bash -c '\
	if [ -t 1 ] && [ -z "$${NO_COLOR:-}" ]; then \
	  B=$$'\''\033[1m'\''; C=$$'\''\033[36m'\''; D=$$'\''\033[2m'\''; Y=$$'\''\033[33m'\''; R=$$'\''\033[0m'\''; \
	else B=""; C=""; D=""; Y=""; R=""; fi; \
	printf "\n%s息壤 · Xirang 常用命令面板%s  %s(输入 make <命令> 执行)%s\n\n" "$$B" "$$R" "$$D" "$$R"; \
	printf "%s日常启动%s\n" "$$B" "$$R"; \
	printf "  %s%-18s%s %s\n" "$$C" "local" "$$R" "启动完整热更新环境（新前端 :8495 + 宿主 :18495）"; \
	printf "  %s%-18s%s %s\n" "$$C" "frontend-host" "$$R" "启动 PostgreSQL 夹具宿主（:18511，自带示例 CRM 数据）"; \
	printf "  %s%-18s%s %s\n" "$$C" "frontend-dev" "$$R" "单独启动新前端热更新（:8496，配合 frontend-host）"; \
	printf "  %s%-18s%s %s\n" "$$C" "lite" "$$R" "无 Docker 单机持久化运行"; \
	printf "  %s%-18s%s %s\n" "$$C" "infra-down" "$$R" "停止本地 Docker 容器并保留数据"; \
	printf "\n%s检查与验收%s\n" "$$B" "$$R"; \
	printf "  %s%-18s%s %s\n" "$$C" "fast" "$$R" "只核对暂存变更的空白与 Go 格式"; \
	printf "  %s%-18s%s %s\n" "$$C" "check" "$$R" "后端与仓库全检（本机编译/边界/契约；CHECK_CROSS=1 加 Windows）"; \
	printf "  %s%-18s%s %s\n" "$$C" "check-frontend" "$$R" "新前端静态门禁、类型检查与生产构建"; \
	printf "  %s%-18s%s %s\n" "$$C" "audit-capabilities" "$$R" "常态化体检：零耦合、minPlatformVersion、协议闭环、原语覆盖率与孤儿代码"; \
	printf "  %s%-18s%s %s  %s%s%s\n" "$$C" "test-fast" "$$R" "秒级核心不变量验收（Small <=1s + 内核子包）" "$$D" "RUN=K13 可缩窄" "$$R"; \
	printf "  %s%-18s%s %s\n" "$$C" "test-field" "$$R" "经纬现场采样与证据演练（离线）"; \
	printf "  %s%-18s%s %s\n" "$$C" "field-pressure" "$$R" "经纬三档采样压测与隔离盘写满恢复"; \
	printf "  %s%-18s%s %s\n" "$$C" "field-gate" "$$R" "经纬 + 独立仓储包真实月台流程（PG、浏览器、模拟秤）"; \
	printf "  %s%-18s%s %s  %s%s%s\n" "$$C" "test" "$$R" "服务端测试（6 分片并行，含非宿主包）" "$$D" "RUN=K13 只跑指定编号" "$$R"; \
	printf "  %s%-18s%s %s  %s%s%s\n" "$$C" "trunk" "$$R" "PostgreSQL 浏览器主干验收（常驻池、隔离数据库）" "$$D" "SPEC=crm 或 LAYER=runtime，HEADED=1 可看过程" "$$R"; \
	printf "  %s%-18s%s %s  %s%s%s\n" "$$C" "trunk-changed" "$$R" "只跑已明确映射的主干用例文件" "$$D" "BASE=origin/main 连同已提交的改动" "$$R"; \
	printf "  %s%-18s%s %s\n" "$$C" "test-security-pg" "$$R" "真实 PG 的纯 HTTP 租户隔离验收"; \
	printf "  %s%-18s%s %s\n" "$$C" "trunk-special" "$$R" "浏览器大列表窗口化专项"; \
	printf "  %s%-18s%s %s\n" "$$C" "verify" "$$R" "发版前：一次 PostgreSQL 服务端全量 + 一次 PostgreSQL 浏览器全量"; \
	printf "  %s%-18s%s %s\n" "$$C" "verify-sql" "$$R" "临时 PostgreSQL 写入与重启恢复验收"; \
	printf "\n%s构建与发行%s\n" "$$B" "$$R"; \
	printf "  %s%-18s%s %s\n" "$$C" "build" "$$R" "编译新前端与宿主二进制"; \
	printf "  %s%-18s%s %s\n" "$$C" "bundle" "$$R" "打包单文件独立发行版（前端内嵌，.build/bundle/）"; \
	printf "  %s%-18s%s %s\n" "$$C" "packages" "$$R" "验证外部验收夹具（不改包库）"; \
	printf "  %s%-18s%s %s\n" "$$C" "contract" "$$R" "重新生成宿主 API 类型与页面安全契约"; \
	printf "\n%s环境与维护%s\n" "$$B" "$$R"; \
	printf "  %s%-18s%s %s\n" "$$C" "setup" "$$R" "首次安装依赖与 Air 热重载工具"; \
	printf "  %s%-18s%s %s\n" "$$C" "hooks" "$$R" "启用 .githooks/（提交前自动检查）"; \
	printf "  %s%-18s%s %s\n" "$$C" "docker" "$$R" "切到全容器模式运行"; \
	printf "  %s%-18s%s %s\n" "$$C" "local-update" "$$R" "更新已提交版本并核对运行状态"; \
	printf "  %s%-18s%s %s  %s%s%s\n" "$$C" "load-sql" "$$R" "PostgreSQL 容量压测" "$$D" "USERS/ROWS/DURATION 可调" "$$R"; \
	printf "  %s%-18s%s %s  %s%s%s\n\n" "$$C" "host" "$$R" "编译并运行宿主" "$$D" "ARGS=... 传入参数" "$$R"; \
	'

hooks:
	git config core.hooksPath .githooks
	chmod +x .githooks/pre-commit .githooks/commit-msg

bootstrap:
	python3 deploy/local/bootstrap.py

setup:
	cd frontend && $(PNPM) install --frozen-lockfile
	$(GO) install github.com/air-verse/air@$(AIR_VERSION)

local:
	@AIR="$(AIR)" $(TIMED) local python3 deploy/dev/environment.py local

docker:
	@$(TIMED) docker python3 deploy/dev/environment.py docker

infra: bootstrap
	$(NATIVE_COMPOSE) up -d --wait $(INFRA)

infra-down:
	$(COMPOSE) stop

build-compute:
	mkdir -p .build/dev/compute
	cd capabilities/server && $(GO) build -o ../../.build/dev/compute ./cmd/wasm-worker ./cmd/code-builder

dev: bootstrap
	@test -x "$(AIR)" || { echo 'run make setup to install air'; exit 1; }
	mkdir -p .build/dev
	"$(AIR)" -c deploy/dev/air.toml

dev-light: bootstrap
	@test -x "$(AIR)" || { echo 'run make setup to install air'; exit 1; }
	mkdir -p .build/dev
	PLATFORM_DEV_LIGHT=1 "$(AIR)" -c deploy/dev/air.toml

host:
	mkdir -p .build/host
	cd capabilities/server && $(GO) build -o ../../.build/host/platform-server ./cmd/platform-server
	.build/host/platform-server $(ARGS)

frontend-host:
	@GO="$(GO)" $(TIMED) frontend-host $(PACKAGE_INPUTS_LAZY) node scripts/trunk-postgres.mjs --host

frontend-dev:
	PLATFORM_HOST="${PLATFORM_HOST:-http://127.0.0.1:18511}" $(PNPM) --dir frontend dev

lite:
	@GO="$(GO)" PNPM="$(PNPM)" LITE_HOST="$(LITE_HOST)" $(TIMED) lite deploy/local/lite.sh

build:
	cd frontend && $(PNPM) build
	mkdir -p .build/host
	cd capabilities/server && $(GO) build -o ../../.build/host/platform-server ./cmd/platform-server

bundle:
	cd frontend && $(PNPM) build
	@set -e; \
	target_os=$${GOOS:-$$($(GO) env GOOS)}; \
	target_arch=$${GOARCH:-$$($(GO) env GOARCH)}; \
	ext=""; [ "$$target_os" = "windows" ] && ext=".exe"; \
	out=".build/bundle/platform-$$target_os-$$target_arch$$ext"; \
	mkdir -p .build/bundle capabilities/server/cmd/platform-server/webdist; \
	trap 'rm -rf capabilities/server/cmd/platform-server/webdist' EXIT; \
	cp -R frontend/dist/. capabilities/server/cmd/platform-server/webdist/; \
	(cd capabilities/server && CGO_ENABLED=0 GOOS="$$target_os" GOARCH="$$target_arch" $(GO) build -trimpath -tags embedweb -ldflags="-s -w" -o "../../$$out" ./cmd/platform-server); \
	ls -lh "$$out"

contract:
	cd capabilities/server && $(TIMED) "生成页面安全契约" $(GO) run ./cmd/page-contract $(if $(CONTRACT_OUTPUT_DIR),-compat "$(CONTRACT_OUTPUT_DIR)/page_compat.json")
	cd capabilities/server && $(TIMED) "生成宿主 API 类型" $(GO) run ./cmd/api-types $(if $(CONTRACT_OUTPUT_DIR),-out "$(CONTRACT_OUTPUT_DIR)/gen/host.ts" -sdk "$(CONTRACT_OUTPUT_DIR)/gen/enterprise-sdk.ts")

packages:
	@$(TIMED) packages node scripts/package-fixtures.mjs --check --install

audit-capabilities:
	@node scripts/audit-capabilities.mjs $(ARGS)

fast:
	@bash .githooks/pre-commit

check:
	@$(TIMED) check $(MAKE) --no-print-directory _check

_check:
	@printf '\n\033[1m息壤 · 后端与仓库全检\033[0m\n'
	@$(STEP) "[1/8]" "Go 编译、vet 与代码格式" 'cd capabilities/server && $(TIMED) "Server Go 编译" $(GO) build ./... && $(if $(filter 1,$(CHECK_CROSS)),$(TIMED) "Windows 交叉编译" env CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build ./cmd/platform-server ./cmd/pkg && ,)$(TIMED) "Server go vet" $(GO) vet ./... && test -z "$$(gofmt -l .)" && cd ../voice && $(TIMED) "Voice Go 编译" $(GO) build ./... && $(TIMED) "Voice go vet" $(GO) vet ./... && test -z "$$(gofmt -l .)"'
	@cd capabilities/field && $(GO) vet ./... && test -z "$$(gofmt -l .)"
	@$(MAKE) --no-print-directory test-field
	@$(STEP) "[2/8]" "模块边界与代码形状棘轮" 'node scripts/check-boundaries.mjs'
	@$(STEP) "[3/8]" "远程包输入及验收包校验" 'node scripts/package-fixtures.mjs --check'
	@$(STEP) "[4/8]" "宿主契约零漂移校验" '$(MAKE) -s _check-contract'
	@$(STEP) "[5/8]" "文档预算与引用检查" 'node scripts/check-docs.mjs'
	@$(STEP) "[6/8]" "格式纪元：冻结之后只经迁移" 'node scripts/check-epoch.mjs'
	@$(STEP) "[7/8]" "Git 空白字符检查" 'git diff HEAD --check'
	@$(STEP) "[8/8]" "过程产物残留：文件名带 scratch" '! git ls-files --cached --others --exclude-standard | grep -i "scratch[^/]*$$"'
	@printf '\033[32m✓ 全部 8 项检查通过\033[0m\n\n'

_check-contract:
	@set -e; \
	  out=$$(mktemp -d); \
	  trap 'rm -rf -- "$$out"' EXIT; \
	  cp -R frontend/src/host/gen "$$out/gen"; \
	  $(MAKE) -s contract CONTRACT_OUTPUT_DIR="$$out"; \
	  cmp frontend/src/host/gen/host.ts "$$out/gen/host.ts"; \
	  cmp frontend/src/host/gen/enterprise-sdk.ts "$$out/gen/enterprise-sdk.ts"; \
	  cmp capabilities/server/services/apps/pages/page_compat.json "$$out/page_compat.json"

check-frontend:
	@$(TIMED) check-frontend $(MAKE) --no-print-directory _check-frontend

_check-frontend:
	@printf '\n\033[1m息壤 · 前端检查与构建\033[0m\n'
	@$(STEP) "[1/2]" "前端规范、翻译与行数门禁" 'node scripts/check-frontend.mjs'
	@$(STEP) "[2/2]" "TypeScript 类型检查与 Vite 构建" 'cd frontend && $(PNPM) build'
	@printf '\033[32m✓ 新前端检查全部通过\033[0m\n\n'

trunk:
	@TRUNK_SPECIAL= GO="$(GO)" $(TIMED) trunk $(if $(filter --list,$(TRUNK_ARGS)),,$(PACKAGE_INPUTS_LAZY)) node scripts/trunk-postgres.mjs --browser $(if $(LAYER),--layer "$(LAYER)") $(PNPM) exec playwright test -c e2e $(foreach spec,$(SPEC),$(spec).spec.ts) $(if $(HEADED),--headed) $(TRUNK_ARGS)

trunk-special:
	@TRUNK_SPECIAL=performance GO="$(GO)" $(TIMED) trunk-special $(if $(filter --list,$(TRUNK_ARGS)),,$(PACKAGE_INPUTS_LAZY)) node scripts/trunk-postgres.mjs --browser $(PNPM) exec playwright test -c e2e records.spec.ts $(if $(HEADED),--headed) $(TRUNK_ARGS)

test-pg:
	@$(TIMED) test-pg $(MAKE) --no-print-directory _test-pg

_test-pg:
	@GO="$(GO)" $(TIMED) "PG 后端验收" $(PACKAGE_INPUTS_FOR_RUN) node scripts/trunk-postgres.mjs --backend '$(RUN)'
	$(if $(RUN),:,$(MAKE) test-security-pg)

test-security-pg:
	@GO="$(GO)" $(TIMED) test-security-pg node scripts/trunk-postgres.mjs --security

trunk-changed:
	@set -e; specs="$$(node scripts/trunk-affected.mjs $(BASE))"; \
	if [ -z "$$specs" ]; then echo "没有影响主干用例的改动"; \
	elif [ "$$specs" = all ]; then echo "影响范围过广：请明确 SPEC 定点验收，或发版前运行 make verify；不自动启动全量。"; exit 2; \
	else echo "只跑：$$specs"; $(MAKE) trunk SPEC="$$(printf '%s' "$$specs" | sed 's/\.spec\.ts//g')"; fi

test-runner:
	@$(TIMED) test-runner node --test scripts/test-results.test.mjs scripts/trunk-seeds.test.mjs

test-fast:
	@GO="$(GO)" $(TIMED) test-fast $(PACKAGE_INPUTS_FOR_RUN) node scripts/check-invariants.mjs '$(RUN)' --tier=small

test:
	@GO="$(GO)" $(TIMED) test $(PACKAGE_INPUTS_FOR_RUN) node scripts/check-invariants.mjs '$(RUN)'

FIELD_SOURCE ?= $(CURDIR)/../platform-packages/packages
field-pressure:
	@set -eu; out=$$(mktemp -d); trap 'rm -rf -- "$$out"' EXIT; \
	  cd capabilities/field; \
	  CGO_ENABLED=0 $(GO) test -run '^$$' -bench '^BenchmarkFieldRates$$' -benchmem -benchtime=500ms -timeout=60s .; \
	  CGO_ENABLED=0 GOOS=linux GOARCH=$$(docker version --format '{{.Server.Arch}}') $(GO) test -c -o "$$out/spool.test" ./cmd/meridian; \
	  docker run --rm --network none --tmpfs /spool:size=1m -e TMPDIR=/spool -e MERIDIAN_TMPFS=1 -v "$$out:/tests:ro" --entrypoint /tests/spool.test platform-postgres:18-vector -test.run '^TestFullSpool$$' -test.v -test.timeout 15s

field-gate:
	@set -eu; \
	  out=$$(mktemp -d); \
	  trap 'rm -rf -- "$$out"' EXIT; \
	  (cd capabilities/server && $(GO) build -o "$$out/pkg" ./cmd/pkg); \
	  for name in uom item-master gl-contract stock-contract field-contract field inventory discrete-manufacturing; do \
	    "$$out/pkg" build -o "$$out/$$name.json" "$(FIELD_SOURCE)/$$name"; \
	  done; \
	  FIELD_PACKAGES="$$out" $(MAKE) --no-print-directory trunk SPEC=stage15-field-gate

test-field:
	@$(TIMED) test-field bash -c 'cd capabilities/field && CGO_ENABLED=0 $(GO) test -timeout=30s -count=1 ./...'

test-voice:
	@$(TIMED) test-voice bash -c 'cd capabilities/voice && $(GO) test -race -count=1 ./...'

verify:
	@GO="$(GO)" $(TIMED) verify $(PACKAGE_INPUTS) $(MAKE) --no-print-directory _verify

_verify:
	mkdir -p .build/trunk
	rm -f .build/trunk/playwright-results.json
	$(MAKE) test-pg RUN=
	PLAYWRIGHT_JSON_OUTPUT_FILE="$(CURDIR)/.build/trunk/playwright-results.json" $(MAKE) trunk SPEC= LAYER= HEADED= TRUNK_ARGS='--workers=1 --reporter=list,json --forbid-only --fail-on-flaky-tests'
	node -e 'const {stats} = require("./.build/trunk/playwright-results.json"); if (!stats.expected || stats.skipped !== 0 || stats.unexpected !== 0 || stats.flaky !== 0) process.exit(1)'

verify-sql:
	mkdir -p .build/host
	cd capabilities/server && $(GO) build -o ../../.build/host/platform-server ./cmd/platform-server
	deploy/dev/sql-smoke.sh

load-sql:
	mkdir -p .build/host
	cd capabilities/server && $(GO) build -o ../../.build/host/platform-server ./cmd/platform-server
	deploy/dev/sql-load.sh

local-update: bootstrap
	deploy/local/update.sh

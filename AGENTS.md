# 项目协作约定

- 请使用中文回答。
- 开始任务时先检查现有 worktree，优先复用适合当前任务的 worktree。
- 不要为每个新任务自动创建 worktree，仅在确有隔离需要时新建。

## 构建与测试

- **Windows 原生 `go test` 不适合本仓库**（SQLite/gcc、文件锁、路径等问题）。使用 WSL 发行版 `Ubuntu-24.04`，先同步到 Linux 原生文件系统再运行：
  ```bash
  wsl -d Ubuntu-24.04 -- bash -lc "rsync -a --no-perms --chmod=D755,F644 --delete \
    --exclude='data/' --exclude='config/' --exclude='.playwright-mcp/' \
    /mnt/e/LHA/supashare/ ~/supashare-test/ && cd ~/supashare-test && go test -tags test ./internal/..."
  ```
- **Go 测试必须带构建标签**，否则报 `build constraints exclude all Go files in internal/test`：
  - 单包/快速验证：`-tags test`
  - 完整矩阵：`-tags=test,noaws`（主组）与 `-tags=test,awsmock`（AWS mock 组），参考 `build/test-ui-local.sh`
- **race 与构建验证**：`go test -race -tags test` 跑关键包（webserver、api、notification 等）；构建需覆盖普通与 `noaws` 两种标签
- **node 测试**：`node --test build/tests/*.test.cjs`（WSL 中运行）
- **已知 flaky 测试**：`cmd/cli-uploader/cliapi` 的 `TestN11CLIAcquisitionRetryAndCancel/delay-cancel` 偶发失败，与功能改动无关，重跑即可

## 静态资源与 generate

- 修改 `internal/webserver/web/static/` 下的 JS/CSS 后必须重新生成：在 `cmd/supashare` 目录依次运行 `go run '../../build/go-generate/updateVersionNumbers.go'` 和 `minifyStaticContent.go`；内容哈希变化会产生新 `*.min.<hash>.*` 文件并删除旧的，`string_constants.tmpl` 同步更新
- WSL 中跑 generate 会造成 LF/CRLF 行尾污染（`VersionNumbers.go`、`all_public.min.js` 等），提交前用 `git diff --quiet` 检查并还原无实质变化的文件
- 提交前确认无测试垃圾文件：`internal/configuration/database/provider/sqlite/test/`、`internal/helper/testfile`

## PR 流程

- 每个阶段一个 PR：开 PR → 等待 Codex 自动审查 → 修复意见并 `@codex review` 复审 → 无未解决意见后合并（merge commit 风格）
- 回复 review comment 用中文说明修复方式和验证证据

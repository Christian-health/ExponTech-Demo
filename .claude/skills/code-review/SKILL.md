---
name: code-review
description: 对当前变更做正确性评审：先跑构建与单测拿到客观事实，再按本平台的错误映射、并发、契约清单逐项过，产出 file:line 级别的发现。当用户要求"评审 / code review"时使用。
---

# 代码评审（code-review）

先客观事实，后主观评审：评审开始前必须先跑 `./scripts/build.sh` 与 `./scripts/test.sh`，
让构建与单测结果成为评审输入，而不是评审替代品。

## 步骤

1. **客观层**：
   - `./scripts/build.sh`（vet + build）
   - `./scripts/test.sh`（go test -count=1）
   - 任一失败 → 转入 failure-triage skill，评审中止并记录。
2. **清单评审**（逐文件读 diff，按优先级）：
   - 正确性：错误映射（502/504/400 的边界）、边界输入（空 body / 超限 body / 非法参数）；
   - 并发：webhook Store 的锁覆盖、Upstream 客户端复用、handler 内的共享状态；
   - 契约：路由注册（ServeMux 模式冲突是本仓库真实发生过的事故——`GET /` 与 `/api/`
     重叠注册会在启动时 panic，见 backend/cmd/bff/main.go 的 mountStatic 注释）、
     静态资源引用完整性（index.html 引用的文件必须存在）；
   - 可排障性：错误是否 %w 包装、日志是否带 method/path/remote 上下文；
   - 文档：docs/ 声称的行为是否仍与实现一致。
3. **输出发现**：每条 = 描述 + file:line + 建议修复 + 严重度（must-fix / nice-to-have）。
   无发现时明确说"评审通过，无发现"，不编造发现凑数。
   发现追加到 `runs/<id>.json` 的 code-review 段。

## 边界

- 评审产出的是发现与建议；除非用户要求 --fix，不直接改业务代码。
- 评审范围是本仓库变更，不做全仓库扫描。

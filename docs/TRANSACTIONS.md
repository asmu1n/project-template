# 本地事务与提交后动作

模板默认使用同一个 Postgres 与根 `ent.Client`。module 是代码分层，不代表分库；跨 module 写入通过共享的本地事务保证一致性。

## 组成

| 组件 | 位置 | 职责 |
|------|------|------|
| `app.Runtime` | `internal/app/runtime.go` | 保存进程级共享能力，启动时初始化一次 |
| `port.TxManager` | `internal/port/tx.go` | 声明 `WithinTx` 与 `AfterCommit` 能力 |
| `database.db` | `internal/infra/database` | 基于 ent 实现事务、Client 选择和提交后回调 |
| app 用例 | `internal/app/*` | 决定事务边界并编排跨 module 写入 |
| module repo | `internal/module/*/repo` | 通过 `Cli(ctx)` 自动使用根 Client 或事务 Client |

`Runtime` 是全局单例，但只保存线程安全的根 `TxManager`。当前事务、事务 Client 和提交后回调都保存在请求 `context` 中，不是全局状态，因此不同请求不会共享事务。

启动时初始化：

```go
if err := app.InitRuntime(app.Runtime{TxManager: db}); err != nil {
    logger.Fatal("init app runtime failed", logger.FieldErr, err)
}
```

## 跨 module 事务

只有 app 用例决定何时开启事务。模板中的会员履约示例：

```go
err := app.CurrentRuntime().WithinTx(ctx, func(txCtx context.Context) error {
    paid, err := payments.MarkPaid(txCtx, paymentID)
    if err != nil {
        return err
    }
    _, err = users.SetVIP(txCtx, paid.UserID, true)
    return err
})
```

执行过程：

```text
CurrentRuntime().WithinTx(ctx)
  ├─ Begin ent.Tx
  ├─ txCtx 保存事务 Client 与 AfterCommit 队列
  ├─ paymentRepo.Write(txCtx) → Cli(txCtx) → 事务 Client
  ├─ userRepo.Write(txCtx)    → Cli(txCtx) → 同一事务 Client
  ├─ 失败或 panic → Rollback，丢弃 AfterCommit 队列
  └─ Commit 成功 → 使用原始非事务 ctx 执行 AfterCommit 队列
```

嵌套 `WithinTx` 不创建新事务，而是复用最外层事务。模板不提供 savepoint，因此内层成功不代表事务已经提交，任意外层错误仍会回滚全部写入。

## AfterCommit

数据写入成功后需要删除缓存、记录成功事件或触发轻量通知时，由拥有该业务规则的方法登记：

```go
out, err := repo.Update(ctx, params)
if err != nil {
    return nil, err
}

app.CurrentRuntime().AfterCommit(ctx, func(commitCtx context.Context) {
    invalidateCache(commitCtx)
})
return out, nil
```

| 调用场景 | 行为 |
|----------|------|
| 不在事务中 | 单条数据库语句已由 autocommit 提交，回调立即执行 |
| 位于事务中 | 回调加入当前事务队列，最外层 Commit 成功后执行 |
| 事务回滚 | 回调被丢弃 |
| 嵌套事务 | 回调归属最外层事务，只在最终 Commit 后执行 |

因此业务方法可以自行维护缓存规则，调用方不需要知道它是独立执行还是参与外层事务。

`AfterCommit` 是进程内最佳努力机制：数据库提交后若进程立即崩溃，尚未执行的回调会丢失。缓存可以依赖 TTL 兜底；必须可靠投递的业务事件应使用事务 Outbox。

## 如何接入新事务用例

1. 在 module 定义 Repository 接口，并在 repo 实现中统一通过 `Cli(ctx)` 访问 ent。
2. 在 app 用例中通过 `app.CurrentRuntime().WithinTx` 定义原子边界。
3. 将回调收到的 `txCtx` 传给所有参与事务的 Repository 或 tx-safe 方法。
4. 将缓存失效等副作用登记到 `AfterCommit`。
5. 在 `cmd/server` 只装配 repo 和 Service；不再给每个 Service 单独传入 `TxManager`。

## 约束

1. repo 不得自行 Begin、Commit 或 Rollback。
2. 事务回调中的所有调用必须继续传递收到的 `txCtx`。
3. 不要在事务中启动 goroutine，也不要把 `txCtx` 保存到事务之外。
4. LLM、外部 HTTP、长等待、缓存操作和异步任务应放在事务外或 `AfterCommit` 中。
5. 单次原子 SQL、只读操作不必额外套事务。
6. Runtime 必须由启动入口初始化；当前事务绝不能存入 Runtime 或其他全局变量。

## 测试建议

- Runtime：空 TxManager、正常初始化、重复初始化。
- database：根 Client、事务 Client、事务外立即回调、事务内延迟回调。
- 集成测试：第二步写入失败时，断言所有写入均被回滚且 AfterCommit 未执行。
- 嵌套事务：断言只开启一个事务，回调只在最外层 Commit 后执行。

## 常见错误

- 在事务回调中误用原始 `ctx`，导致某个 repo 使用根 Client。
- Commit 前删除缓存，其他请求可能把旧数据重新写回缓存。
- 在 `AfterCommit` 中继续使用 `txCtx`，访问已经结束的事务 Client。
- 把需要可靠投递的消息仅放在内存回调中。

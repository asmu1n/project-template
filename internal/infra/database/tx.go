package database

import (
	"context"
	"errors"
	"fmt"

	"projecttemp/ent"
	"projecttemp/internal/port"
)

type txCtxKey struct{}

type txState struct {
	client      *ent.Client
	afterCommit []port.AfterCommitFunc
}

func txStateFrom(ctx context.Context) *txState {
	state, _ := ctx.Value(txCtxKey{}).(*txState)
	return state
}

// Cli 返回事务上下文中的 Client；不在事务中时返回根 Client。
func (db *db) Cli(ctx context.Context) *ent.Client {
	if state := txStateFrom(ctx); state != nil {
		return state.client
	}
	return db.Client
}

// AfterCommit 在事务中登记提交后回调；没有事务时立即执行。
func (db *db) AfterCommit(ctx context.Context, fn port.AfterCommitFunc) {
	if fn == nil {
		return
	}
	if state := txStateFrom(ctx); state != nil {
		state.afterCommit = append(state.afterCommit, fn)
		return
	}
	fn(ctx)
}

// WithinTx 开启本地事务；嵌套调用复用最外层事务。
func (db *db) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if db == nil || db.Client == nil {
		return fmt.Errorf("database: nil transaction manager")
	}
	if txStateFrom(ctx) != nil {
		return fn(ctx)
	}

	tx, err := db.Client.Tx(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	// Commit 后再次 Rollback 只会返回事务已结束；忽略即可。该 defer 同时覆盖 panic。
	defer func() {
		_ = tx.Rollback()
	}()

	state := &txState{client: tx.Client()}
	txCtx := context.WithValue(ctx, txCtxKey{}, state)
	if err := fn(txCtx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return errors.Join(err, rbErr)
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	// 回调使用原始 ctx，避免继续取得已经提交的事务 Client。
	for _, callback := range state.afterCommit {
		callback(ctx)
	}
	return nil
}

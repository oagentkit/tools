package ptc

import "context"

// ctxOrBackground nil ctx 兜底（tools#380）：公开 API 遇 nil ctx 按
// context.Background() 处置——与同矩阵 queue/outbox（queue#216）、
// toolgate/toolsched（toolgate#216）、toolgate/toolprior、guardx/netguard 同口径。
//
// nil ctx 的语义就是「没有 ctx」（无值、无取消），不是宿主侧缺陷：此前
// Run/RunCompiled 把 context.WithCancelCause(nil) 的 panic 收编成 host_panic
// （误导成「宿主绑定 panic，宿主要修」），WithEnv 与子进程路径则直接崩溃。
// 统一在入口归一，保证下游（executeProgram / ctxscope.With / 绑定调用 /
// wire Server / startWithDeadline）拿到的 ctx 恒非 nil。
func ctxOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

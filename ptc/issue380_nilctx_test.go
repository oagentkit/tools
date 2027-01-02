package ptc

// 回归测试（tools#380）：ptc 公开 ctx 入口必须按同矩阵 nil-ctx 纪律兜底——
// nil ctx 的语义是「没有 ctx」⇒ 按 context.Background() 处置，不得崩溃，
// 也不得把调用方误用误报成宿主侧缺陷（host_panic）。同包 EnvOf 已做兜底，
// Run/RunCompiled/WithEnv/Provider.Exec/SubprocessProvider.Exec 此前漏了。

import (
	"context"
	"testing"
	"time"

	"github.com/oagentkit/guardx/sandbox"
	"github.com/oagentkit/guardx/wire"
)

// nilCtx 显式 nil ctx（绕开 staticcheck SA1012：本组用例测的就是调用方传 nil）。
var nilCtx context.Context

// TestRunNilCtxNormalized_Issue380 Run(nil ctx) 必须正常执行，不得落 host_panic。
func TestRunNilCtxNormalized_Issue380(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Run(nil ctx) 崩溃: %v", r)
		}
	}()
	res := Run(nilCtx, "return 1", nil, Options{})
	if !res.OK || res.Value != "1" {
		t.Fatalf("Run(nil ctx) 应按 Background 正常执行并返回 1，实得 ok=%v value=%q kind=%q err=%q",
			res.OK, res.Value, res.ErrorKind, res.Error)
	}
}

// TestRunNilCtxBindingGetsNonNilCtx_Issue380 传给绑定的 ctx 必须非 nil
// （工具侧常按 ctx 取 trace/超时，拿到 nil 会二次崩溃）。
func TestRunNilCtxBindingGetsNonNilCtx_Issue380(t *testing.T) {
	var gotCtx context.Context
	res := Run(nilCtx, "return await host.ping()", []Binding{{
		Name: "ping",
		Call: func(ctx context.Context, args string) (string, error) {
			gotCtx = ctx
			return "pong", nil
		},
	}}, Options{AllowUnmanaged: true})
	if !res.OK || res.Value != `"pong"` {
		t.Fatalf("Run(nil ctx) 绑定调用应成功，实得 ok=%v value=%q kind=%q err=%q",
			res.OK, res.Value, res.ErrorKind, res.Error)
	}
	if gotCtx == nil {
		t.Fatalf("绑定拿到的 ctx 不得为 nil（工具侧按 ctx 取值会二次崩溃）")
	}
}

// TestRunCompiledNilCtxNormalized_Issue380 RunCompiled(nil ctx) 同 Run 口径。
func TestRunCompiledNilCtxNormalized_Issue380(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("RunCompiled(nil ctx) 崩溃: %v", r)
		}
	}()
	p, err := Compile("return 2")
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	res := RunCompiled(nilCtx, p, nil, Options{})
	if !res.OK || res.Value != "2" {
		t.Fatalf("RunCompiled(nil ctx) 应按 Background 正常执行并返回 2，实得 ok=%v value=%q kind=%q err=%q",
			res.OK, res.Value, res.ErrorKind, res.Error)
	}
}

// TestWithEnvNilCtxNormalized_Issue380 WithEnv(nil ctx) 不得 panic，返回的 ctx 可被 EnvOf 取回。
func TestWithEnvNilCtxNormalized_Issue380(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("WithEnv(nil ctx) 崩溃: %v", r)
		}
	}()
	ctx := WithEnv(nilCtx, RunEnv{Table: []ToolTableEntry{{Name: "ping"}}})
	if ctx == nil {
		t.Fatalf("WithEnv(nil ctx) 返回值不得为 nil")
	}
	if got := EnvOf(ctx); len(got.Table) != 1 || got.Table[0].Name != "ping" {
		t.Fatalf("WithEnv(nil ctx) 注入的 RunEnv 应可被 EnvOf 取回，实得 %+v", got.Table)
	}
}

// TestProviderExecNilCtxNormalized_Issue380 Provider.Exec(nil ctx) 同 Run 口径。
func TestProviderExecNilCtxNormalized_Issue380(t *testing.T) {
	var p Provider
	out, err := p.Exec(nilCtx, sandbox.Request{Program: "return 3"})
	if err != nil {
		t.Fatalf("Provider.Exec(nil ctx) 不应返回 error: %v", err)
	}
	if !out.OK || out.Value != "3" {
		t.Fatalf("Provider.Exec(nil ctx) 应按 Background 正常执行并返回 3，实得 ok=%v value=%q err=%v",
			out.OK, out.Value, out.Err)
	}
}

// TestStartWithDeadlineNilCtxNormalized_Issue380 子进程等待路径（SubprocessProvider.Exec
// 经此）遇 nil ctx 不得 nil 解引用崩溃，且传给 call 的 ctx 非 nil。
func TestStartWithDeadlineNilCtxNormalized_Issue380(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("startWithDeadlineFn(nil ctx) 崩溃: %v", r)
		}
	}()
	var gotCtx context.Context
	res, err := startWithDeadlineFn(nilCtx, func(ctx context.Context) (wire.Result, error) {
		gotCtx = ctx
		return wire.Result{OK: true, Value: "ok"}, nil
	}, time.Second)
	if err != nil {
		t.Fatalf("startWithDeadlineFn(nil ctx) 不应报错: %v", err)
	}
	if !res.OK || res.Value != "ok" {
		t.Fatalf("startWithDeadlineFn(nil ctx) 应正常返回，实得 %+v", res)
	}
	if gotCtx == nil {
		t.Fatalf("call 拿到的 ctx 不得为 nil")
	}
}

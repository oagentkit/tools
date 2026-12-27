package sast

import (
	"context"
	"testing"
)

type typedNilSastLogger struct{ Logger }

// Scan 的 Logger 参数为 typed-nil（接口非 nil、持有 nil 指针）时与 nil 同口径
// 回落 logx.Nop，不得在 log.Warn / log.Info 上 nil 解引用 panic。
func TestScanTypedNilLoggerNoPanic(t *testing.T) {
	var log *typedNilSastLogger
	// semgrep bin 已配但 config 为空 → Scan 必定走 log.Warn 分支。
	res := Scan(context.Background(), Config{SemgrepBin: "/nonexistent-semgrep"}, t.TempDir(), "", nil, log)
	if len(res) != 0 {
		t.Fatalf("未实际运行任何工具应返回空结果，实得 %+v", res)
	}
}

package workcopy

// 回归（tools#322）：NewPool 只判 log == nil——typed-nil logger 绕过 logx.Nop
// 兜底，Sweep/Ensure 的日志调用在 nil 接收者上解引用 panic。

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oekit/logx"
)

// typedNilLogger 嵌入 logx.Logger 的 nil 指针壳：调用任何方法都会 panic。
type typedNilLogger struct{ logx.Logger }

// TestNewPoolTypedNilLogger_Issue322 typed-nil logger 与 nil 同口径回落 Nop：
// Sweep 回收路径（p.Log.Warn）不得 panic。
func TestNewPoolTypedNilLogger_Issue322(t *testing.T) {
	root := t.TempDir()
	orphan := filepath.Join(root, "wc-orphan")
	if err := os.Mkdir(orphan, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(orphan, old, old); err != nil {
		t.Fatal(err)
	}

	var nl *typedNilLogger
	p := NewPool(root, nl)
	if isNilLogger(p.Log) {
		t.Fatal("typed-nil logger 应被归一为 logx.Nop，不应保留 typed-nil")
	}
	// 触发 Sweep 的 orphan_swept 日志路径（workcopy.go:496 原 panic 点）。
	p.Sweep(time.Minute)
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("超 TTL 孤儿目录应被回收: err=%v", err)
	}
}

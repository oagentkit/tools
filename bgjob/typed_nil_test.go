package bgjob

import (
	"context"
	"errors"
	"testing"
)

// Start 的 Session 参数为 typed-nil（接口非 nil、持有 nil 指针）时与 nil
// 同口径返回 ErrNilSession，不得放行到 sess.Exec 上 nil 解引用 panic。
func TestStartRejectsTypedNilSession(t *testing.T) {
	var sess *recordingSession
	_, err := Start(context.Background(), sess, "echo hi", WithOutputPath("/tmp/bgjob-out"))
	if !errors.Is(err, ErrNilSession) {
		t.Fatalf("typed-nil Session 应返回 ErrNilSession，实得 %v", err)
	}
}

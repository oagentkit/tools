//go:build unix

package ptc_test

// 2026-12-26 审计回归（tools#282）：MaybeRunChild 吞掉 runChild 的启动故障并 os.Exit(0)
// ——子进程侧死因零通道（stderr 空、退出码 0），父侧只看到「退出 0 且未交回结果」。

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestMaybeRunChildFailureExitsNonZeroWithReason_Issue282 启动故障（fd 无效）
// 必须以非零退出码 + stderr 死因文案暴露，父侧 stderrTail 才有料。
func TestMaybeRunChildFailureExitsNonZeroWithReason_Issue282(t *testing.T) {
	bin := buildChildProgram(t)
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"AGENT_HARNESS_PTC_CHILD=1",
		"AGENT_HARNESS_PTC_CALL_REQ_FD=not-a-number",
		"AGENT_HARNESS_PTC_CALL_RESP_FD=4",
	)
	out, err := cmd.CombinedOutput()
	exitCode := 0
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		exitCode = ee.ExitCode()
	default:
		t.Fatalf("运行子进程失败: %v", err)
	}
	if exitCode == 0 {
		t.Fatalf("启动故障应以非零退出码暴露死因，实得 exit=0 out=%q（死因被吞）", out)
	}
	if exitCode != 1 {
		t.Fatalf("启动故障退出码应为 1，实得 %d out=%q", exitCode, out)
	}
	if !strings.Contains(string(out), "fd 无效") {
		t.Fatalf("stderr 应带死因文案（父侧 ExecutionAborted.Stderr 才有料），实得 %q", out)
	}
}

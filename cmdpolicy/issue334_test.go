package cmdpolicy_test

// 2026-12-29 深挖审计回归（tools#334）：SplitCommands 把 heredoc 正文当命令切段
// ——幻影段 "rm -rf /tmp/x" 命中 forbidden 规则，逐段取最严的宿主误拒真只读的
// cat <<'EOF' … EOF。heredoc 体是所在命令段的 stdin 数据，换行不是命令边界。

import (
	"testing"

	"github.com/oagentkit/tools/cmdpolicy"
)

// TestSplitCommandsHeredocBodyNotPhantomSegment_Issue334 heredoc 正文不产生幻影段：
// 整段 heredoc 留在所在命令段内；heredoc 结束后真接的 rm 仍照常独立成段（#310 行为）。
func TestSplitCommandsHeredocBodyNotPhantomSegment_Issue334(t *testing.T) {
	segs, err := cmdpolicy.SplitCommands("cat <<'EOF'\nrm -rf /tmp/x\nEOF")
	if err != nil {
		t.Fatalf("SplitCommands: %v", err)
	}
	assertSegTokens(t, "引号定界 heredoc 正文不切段", segs, [][]string{
		{"cat", "<<EOF", "rm", "-rf", "/tmp/x", "EOF"},
	})

	segs, err = cmdpolicy.SplitCommands("cat > run.sh <<'EOF'\nrm -rf /tmp/x\nEOF")
	if err != nil {
		t.Fatalf("SplitCommands(写脚本): %v", err)
	}
	assertSegTokens(t, "写脚本 heredoc 正文不切段", segs, [][]string{
		{"cat", ">", "run.sh", "<<EOF", "rm", "-rf", "/tmp/x", "EOF"},
	})

	// 未引号定界符 + 制表符缩进（<<-）
	segs, err = cmdpolicy.SplitCommands("cat <<-EOF\n\trm -rf /tmp/x\n\tEOF")
	if err != nil {
		t.Fatalf("SplitCommands(<<-): %v", err)
	}
	assertSegTokens(t, "<<- heredoc 正文不切段", segs, [][]string{
		{"cat", "<<-EOF", "rm", "-rf", "/tmp/x", "EOF"},
	})

	// heredoc 结束后真接 rm（tools#310 场景）照常被切成独立段
	segs, err = cmdpolicy.SplitCommands("cat <<'EOF'\nrm -rf /tmp/x\nEOF\nrm -rf /tmp/x")
	if err != nil {
		t.Fatalf("SplitCommands(后接 rm): %v", err)
	}
	assertSegTokens(t, "heredoc 后真接 rm 照常成段", segs, [][]string{
		{"cat", "<<EOF", "rm", "-rf", "/tmp/x", "EOF"},
		{"rm", "-rf", "/tmp/x"},
	})
}

// TestSplitCommandsHeredocConservative_Issue334 定界符行没出现（无法识别）维持
// 现状多切（过宽优于旁路）；here-string（<<<）不是跨行 heredoc，不受影响。
func TestSplitCommandsHeredocConservative_Issue334(t *testing.T) {
	segs, err := cmdpolicy.SplitCommands("cat <<'EOF'\nrm -rf /tmp/x")
	if err != nil {
		t.Fatalf("SplitCommands(未收口): %v", err)
	}
	assertSegTokens(t, "未收口 heredoc 维持现状多切", segs, [][]string{
		{"cat", "<<EOF"},
		{"rm", "-rf", "/tmp/x"},
	})

	segs, err = cmdpolicy.SplitCommands("cat <<< 'rm -rf /tmp/x'")
	if err != nil {
		t.Fatalf("SplitCommands(here-string): %v", err)
	}
	assertSegTokens(t, "here-string 单行不切", segs, [][]string{
		{"cat", "<<<", "rm -rf /tmp/x"},
	})
}

package cmdpolicy_test

// 2026-12-30 回归（tools#344）：heredoc 算子与相邻词粘连（cat file<<'EOF' /
// cat<<'EOF' / cat 2<<'EOF' / cat >out<<'EOF'）时切段漏识别，正文被切成幻影
// forbidden 段误拒真只读命令；粘连命令名还须拆开让 allow 前缀规则命中。

import (
	"testing"

	"github.com/oagentkit/tools/cmdpolicy"
	"github.com/oekit/pkg/shellx"
)

func TestSplitCommandsGluedHeredoc_Issue344(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want [][]string
	}{
		{"操作数粘连 <<'EOF'", "cat file<<'EOF'\nrm -rf /tmp/x\nEOF",
			[][]string{{"cat", "file", "<<EOF", "rm", "-rf", "/tmp/x", "EOF"}}},
		{"命令名粘连 <<'EOF'", "cat<<'EOF'\nrm -rf /tmp/x\nEOF",
			[][]string{{"cat", "<<EOF", "rm", "-rf", "/tmp/x", "EOF"}}},
		{"fd 前缀粘连 2<<'EOF'", "cat 2<<'EOF'\nrm -rf /tmp/x\nEOF",
			[][]string{{"cat", "2", "<<EOF", "rm", "-rf", "/tmp/x", "EOF"}}},
		{"无引号定界粘连 file<<EOF", "cat file<<EOF\nrm -rf /tmp/x\nEOF",
			[][]string{{"cat", "file", "<<EOF", "rm", "-rf", "/tmp/x", "EOF"}}},
		{"写重定向粘连 >out<<'EOF'", "cat >out<<'EOF'\nrm -rf /tmp/x\nEOF",
			[][]string{{"cat", ">out", "<<EOF", "rm", "-rf", "/tmp/x", "EOF"}}},
		{"粘连 <<- 缩进定界", "cat file<<-'EOF'\n\trm -rf /tmp/x\n\tEOF",
			[][]string{{"cat", "file", "<<-EOF", "rm", "-rf", "/tmp/x", "EOF"}}},
	}
	for _, c := range cases {
		segs, err := cmdpolicy.SplitCommands(c.cmd)
		if err != nil {
			t.Fatalf("%s: SplitCommands: %v", c.name, err)
		}
		assertSegTokens(t, c.name, segs, c.want)
	}
}

// TestSplitCommandsGluedHeredocAllowPrefix_Issue344 粘连命令名的段首 token
// 必须是命令名本身（cat<<'EOF' → cat），否则 allow 前缀规则失配。
func TestSplitCommandsGluedHeredocAllowPrefix_Issue344(t *testing.T) {
	segs, err := cmdpolicy.SplitCommands("cat<<'EOF'\nrm -rf /tmp/x\nEOF")
	if err != nil {
		t.Fatalf("SplitCommands: %v", err)
	}
	p, err := cmdpolicy.New([]cmdpolicy.Rule{
		{Name: "allow-cat", Prefix: cmdpolicy.Prefix{{"cat"}}, Decision: cmdpolicy.DecisionAllow},
		{Name: "deny-rm", Prefix: cmdpolicy.Prefix{{"rm"}}, Decision: cmdpolicy.DecisionForbidden},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if len(segs) != 1 {
		t.Fatalf("应 1 段，得 %d 段 %q", len(segs), segs)
	}
	argv, err := shellx.Split(segs[0])
	if err != nil {
		t.Fatalf("split segment: %v", err)
	}
	if v := p.Decide(argv); v.Rule != "allow-cat" {
		t.Fatalf("allow 前缀 cat 应命中，实得 %+v（argv=%v）", v, argv)
	}
}

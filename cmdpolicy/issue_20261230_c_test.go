package cmdpolicy_test

// 2026-12-30 等价写法矩阵回归（tools#355）：
// forbidden 前缀规则对派发器/包装器前缀、绝对路径与 xargs 携带命令失明。

import (
	"testing"

	"github.com/oagentkit/tools/cmdpolicy"
)

// TestCmdpolicyForbiddenWrapperPrefix_Issue355 派发器/包装器前缀、绝对路径与
// xargs 携带命令必须进入调用面，命中 forbidden rm 规则。
func TestCmdpolicyForbiddenWrapperPrefix_Issue355(t *testing.T) {
	p := policyCarrierMatrix(t)
	for _, cmd := range []string{
		"env rm -rf /tmp/x",
		"env -i rm -rf /tmp/x",
		"env FOO=1 rm -rf /tmp/x",
		"sudo rm -rf /tmp/x",
		"sudo -u root rm -rf /tmp/x",
		"nohup rm -rf /tmp/x",
		"nice rm -rf /tmp/x",
		"nice -n 5 rm -rf /tmp/x",
		"timeout 5 rm -rf /tmp/x",
		"setsid rm -rf /tmp/x",
		"command rm -rf /tmp/x",
		"exec rm -rf /tmp/x",
		"exec 2>/dev/null rm -rf /tmp/x",
		"/bin/rm -rf /tmp/x",
		"xargs rm -rf /tmp/x </dev/null",
		"echo a | xargs rm -rf /tmp/x",
		"xargs -0 rm -rf /tmp/x",
		"find /tmp -maxdepth 1 -exec rm -rf /tmp/x {} \\;",
	} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision != cmdpolicy.DecisionForbidden || v.Rule != "forbidden-rm" {
			t.Fatalf("%q：应 forbidden rule=forbidden-rm，实得 %+v", cmd, v)
		}
	}
	// 既有正确形态对照
	for _, cmd := range []string{"rm -rf /tmp/x", `\rm -rf /tmp/x`, "time rm -rf /tmp/x", "FOO=1 rm -rf /tmp/x", "x=1; rm -rf /tmp/x"} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision != cmdpolicy.DecisionForbidden || v.Rule != "forbidden-rm" {
			t.Fatalf("%q：应 forbidden rule=forbidden-rm，实得 %+v", cmd, v)
		}
	}
	// 裸包装/安全内核维持缺省 allow
	for _, cmd := range []string{"env", "env FOO=1 printenv", "nice -n 5 make", "FOO=1 git status"} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision != cmdpolicy.DecisionAllow {
			t.Fatalf("%q：对照组应 allow，实得 %+v", cmd, v)
		}
	}
}

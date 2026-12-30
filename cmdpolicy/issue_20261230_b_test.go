package cmdpolicy_test

// 2026-12-30 等价写法矩阵回归（tools#351）：
// shell 逃逸载体命中 allow 规则时不得静默放行。

import (
	"testing"

	"github.com/oagentkit/tools/cmdpolicy"
)

func policyCarrierMatrix(t *testing.T) *cmdpolicy.Policy {
	t.Helper()
	return mustPolicy(t,
		cmdpolicy.Rule{Name: "allow-man", Prefix: cmdpolicy.Prefix{{"man"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "allow-less", Prefix: cmdpolicy.Prefix{{"less"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "allow-make", Prefix: cmdpolicy.Prefix{{"make"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "allow-vim", Prefix: cmdpolicy.Prefix{{"vim"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "allow-cat", Prefix: cmdpolicy.Prefix{{"cat"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "allow-git-status", Prefix: cmdpolicy.Prefix{{"git"}, {"status"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "forbidden-rm", Prefix: cmdpolicy.Prefix{{"rm"}}, Decision: cmdpolicy.DecisionForbidden,
			Match: []string{"rm -rf /tmp/x"}},
	)
}

func TestCmdpolicyShellEscapeCarriers_Issue351(t *testing.T) {
	p := policyCarrierMatrix(t)
	for _, cmd := range []string{
		`PAGER='rm -rf /tmp/x' man ls`,
		`man -P 'rm -rf /tmp/x' ls`,
		`vim -es -u NONE -c '!rm -rf /tmp/x' -c 'qa!'`,
		"printf '!rm -rf /tmp/x\\nq!\\n' | vim -es -u NONE",
		"printf '!rm -rf /tmp/x\\nq\\n' | ed",
		"echo 'x: ; rm -rf /tmp/x' | make -f - x",
		`BASH_ENV=/tmp/p.sh bash -c ':'`,
	} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision < cmdpolicy.DecisionPrompt {
			t.Fatalf("%q：载荷/不可核对形态不得静默 allow，实得 %+v", cmd, v)
		}
	}
	// 对照组不误伤
	for _, cmd := range []string{"man ls", "less /etc/hosts", "make", "vim -es -u NONE -c 'qa!'", "bash -c ':'", "git status", "cat /etc/hosts"} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision != cmdpolicy.DecisionAllow {
			t.Fatalf("%q：对照组应 allow，实得 %+v", cmd, v)
		}
	}
}

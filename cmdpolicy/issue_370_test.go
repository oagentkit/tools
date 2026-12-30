package cmdpolicy_test

// tools#370：export 赋值载体与 git -c 新增执行键族不得被 cmdpolicy 静默 allow。

import (
	"testing"

	"github.com/oagentkit/tools/cmdpolicy"
)

func TestCmdpolicyIssue370(t *testing.T) {
	p := mustPolicy(t,
		cmdpolicy.Rule{Name: "allow-man", Prefix: cmdpolicy.Prefix{{"man"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "allow-git-log", Prefix: cmdpolicy.Prefix{{"git"}, {"log"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "deny-rm", Prefix: cmdpolicy.Prefix{{"rm"}}, Decision: cmdpolicy.DecisionForbidden},
	)
	for _, cmd := range []string{
		`export PAGER='rm -rf /tmp/x'; man ls`,
		`export PAGER; PAGER='rm -rf /tmp/x'; man ls`,
		`git -c pager.log='rm -rf /tmp/x' log -p`,
		`git -c merge.x.driver='rm -rf /tmp/x' merge other`,
		`git -c web.browser=custom -c browser.custom.cmd='rm -rf /tmp/x' web--browse http://example.invalid/x`,
		`git -c man.viewer=custom -c man.custom.cmd='rm -rf /tmp/x' help config`,
	} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision < cmdpolicy.DecisionPrompt {
			t.Fatalf("%q: 载荷不得静默 allow，实得 %+v", cmd, v)
		}
	}
	// 对照组不误伤
	for _, cmd := range []string{`export PAGER=less; man ls`, `git -c user.name=x log`} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision != cmdpolicy.DecisionAllow {
			t.Fatalf("%q: 对照组应 allow，实得 %+v", cmd, v)
		}
	}
}

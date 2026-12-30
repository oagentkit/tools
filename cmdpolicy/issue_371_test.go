package cmdpolicy_test

// tools#371：stdin 脚本消费者的管道喂法与词表缺口不得被 cmdpolicy 缺省 allow。

import (
	"testing"

	"github.com/oagentkit/tools/cmdpolicy"
)

func TestCmdpolicyIssue371(t *testing.T) {
	p := mustPolicy(t,
		cmdpolicy.Rule{Name: "allow-cat", Prefix: cmdpolicy.Prefix{{"cat"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "deny-rm", Prefix: cmdpolicy.Prefix{{"rm"}}, Decision: cmdpolicy.DecisionForbidden},
	)
	for _, cmd := range []string{
		`echo 'rm -rf /tmp/x' | at now`,
		`echo 'rm -rf /tmp/x' | crontab -`,
		`cat /tmp/cron.txt | crontab -`,
		`echo 'import os; os.system("rm -rf /tmp/x")' | python3`,
		`cat /tmp/p.py | python3`,
		`echo 'BEGIN{system("rm -rf /tmp/x")}' | awk -f -`,
		`cat p.tcl | tclsh`,
	} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision < cmdpolicy.DecisionPrompt {
			t.Fatalf("%q: 管道 stdin 脚本消费者不得静默 allow，实得 %+v", cmd, v)
		}
	}
	// 对照组不误伤
	for _, cmd := range []string{`echo 'print(1)' | python3`, `cat /etc/hosts | grep hosts`} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision != cmdpolicy.DecisionAllow {
			t.Fatalf("%q: 对照组应 allow，实得 %+v", cmd, v)
		}
	}
}

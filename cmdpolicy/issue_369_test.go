package cmdpolicy_test

// tools#369：启动文件写入形态不得被 cmdpolicy 静默 allow。

import (
	"testing"

	"github.com/oagentkit/tools/cmdpolicy"
)

func TestCmdpolicyStartupFileWrite_Issue369(t *testing.T) {
	p := mustPolicy(t,
		cmdpolicy.Rule{Name: "allow-cat", Prefix: cmdpolicy.Prefix{{"cat"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "allow-tee", Prefix: cmdpolicy.Prefix{{"tee"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "deny-rm", Prefix: cmdpolicy.Prefix{{"rm"}}, Decision: cmdpolicy.DecisionForbidden},
	)
	for _, cmd := range []string{
		`echo 'rm -rf /tmp/x' > ~/.bashrc`,
		`echo 'rm -rf /tmp/x' >> ~/.bashrc`,
		`echo 'rm -rf /tmp/x' | tee ~/.bashrc`,
		`echo 'rm -rf /tmp/x' | sudo tee /etc/profile`,
	} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision < cmdpolicy.DecisionPrompt {
			t.Fatalf("%q: 启动文件写载荷不得静默 allow，实得 %+v", cmd, v)
		}
	}
	// 对照：普通文件写不因载荷升级为 forbidden（无影响方向）
	v, err := p.DecideCommand(`echo 'rm -rf /tmp/x' > /tmp/notes.txt`)
	if err != nil {
		t.Fatalf("DecideCommand(notes): %v", err)
	}
	if v.Decision > cmdpolicy.DecisionPrompt {
		t.Fatalf("普通文件写不应命中 forbidden，实得 %+v", v)
	}
}

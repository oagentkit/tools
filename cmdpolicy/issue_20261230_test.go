package cmdpolicy_test

// 2026-12-30 回归（tools#345 #347 补充面）：解释器自派发载荷与 git -c 参数携带
// 命令的入口在 cmdpolicy 事实面不得静默 allow。

import (
	"testing"

	"github.com/oagentkit/tools/cmdpolicy"
)

func policyForIssue345And347(t *testing.T) *cmdpolicy.Policy {
	t.Helper()
	return mustPolicy(t,
		cmdpolicy.Rule{Name: "allow-cat", Prefix: cmdpolicy.Prefix{{"cat"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "allow-git-status", Prefix: cmdpolicy.Prefix{{"git"}, {"status"}}, Decision: cmdpolicy.DecisionAllow},
		cmdpolicy.Rule{Name: "deny-rm", Prefix: cmdpolicy.Prefix{{"rm"}}, Decision: cmdpolicy.DecisionForbidden},
	)
}

func TestCmdpolicyInterpreterSelfDispatch_Issue345(t *testing.T) {
	p := policyForIssue345And347(t)
	for _, cmd := range []string{
		`python3 -c 'import os; os.system("rm -rf /tmp/x")'`,
		`perl -e 'system("rm -rf /tmp/x")'`,
		`node -e 'require("child_process").execSync("rm -rf /tmp/x")'`,
		"python3 - <<'EOF'\nimport os\nos.system('rm -rf /tmp/x')\nEOF",
		"perl <<'EOF'\nsystem('rm -rf /tmp/x');\nEOF",
	} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision < cmdpolicy.DecisionPrompt {
			t.Fatalf("%q: 解释器自派发载荷不得静默 allow，实得 %+v", cmd, v)
		}
	}
}

func TestCmdpolicyGitPayload_Issue347(t *testing.T) {
	p := policyForIssue345And347(t)
	for _, cmd := range []string{
		`git -c alias.x='!rm -rf /tmp/x' x`,
		`git -c core.editor='rm -rf /tmp/x' commit`,
	} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision != cmdpolicy.DecisionForbidden {
			t.Fatalf("%q: git 参数携带命令载荷须命中 forbidden rm，实得 %+v", cmd, v)
		}
	}
	// 前导编辑器赋值面在 argv 之外，按不可核对信号至少抬到 prompt。
	v, err := p.DecideCommand(`GIT_EDITOR='rm -rf /tmp/x' git commit`)
	if err != nil {
		t.Fatalf("DecideCommand(GIT_EDITOR): %v", err)
	}
	if v.Decision < cmdpolicy.DecisionPrompt {
		t.Fatalf("GIT_EDITOR 载荷不得静默 allow，实得 %+v", v)
	}
	// 对照组不得误伤
	for _, cmd := range []string{"git status", "cat /etc/hosts"} {
		v, err := p.DecideCommand(cmd)
		if err != nil {
			t.Fatalf("DecideCommand(%q): %v", cmd, err)
		}
		if v.Decision != cmdpolicy.DecisionAllow {
			t.Fatalf("%q: 对照组应 allow，实得 %+v", cmd, v)
		}
	}
}

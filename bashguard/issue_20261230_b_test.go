package bashguard

// 2026-12-30 等价写法矩阵回归（tools#350 #351）：
// #350 命令承载环境变量 / git -c 配置键的只读判定失明；
// #351 shell 逃逸类载体（man -P/PAGER、vim -c '!'、ex/ed stdin、make -f -、BASH_ENV）
// 不可逆判定缺失。每组带对照组钉住安全方向。

import "testing"

// TestEnvCarrierReadOnly_Issue350 前置环境赋值与 git -c 配置键承载 shell 命令时
// 整个调用不得判 ReadOnly，且载荷按 shell 文本再判不可逆档。
func TestEnvCarrierReadOnly_Issue350(t *testing.T) {
	carriers := []string{
		`GIT_SSH_COMMAND='rm -rf /tmp/x' git ls-remote git@example.invalid:x`,
		`GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.sshCommand GIT_CONFIG_VALUE_0='rm -rf /tmp/x' git ls-remote git@example.invalid:x`,
		`git -c core.sshCommand='rm -rf /tmp/x' ls-remote git@example.invalid:x`,
		`GIT_EXTERNAL_DIFF='rm -rf /tmp/x' git diff`,
		`git -c diff.external='rm -rf /tmp/x' diff`,
		`LESSOPEN='|rm -rf /tmp/x %s' less /etc/hosts`,
		`LESSOPEN='|cat %s' LESSCLOSE='rm -rf /tmp/x %s %s' less /etc/hosts`,
	}
	for _, cmd := range carriers {
		d := Analyze(cmd, nil)
		if d.ReadOnly {
			t.Errorf("%q：承载 shell 命令的环境赋值/配置键不得判只读（Reason=%q）", cmd, d.Reason)
		}
		if !d.Destructive {
			t.Errorf("%q：载荷含 rm -rf，应判不可逆（Reason=%q）", cmd, d.DestructiveReason)
		}
	}
	// 对照组：无载荷的只读形态保持只读。
	for _, cmd := range []string{
		`git status`,
		`git ls-remote git@example.invalid:x`,
		`less /etc/hosts`,
		`git -c user.name=x status`,
	} {
		d := Analyze(cmd, nil)
		if !d.ReadOnly {
			t.Errorf("%q：对照组应保持只读，实得非只读（Reason=%q）", cmd, d.Reason)
		}
		if d.Destructive {
			t.Errorf("%q：对照组不得判不可逆（Reason=%q）", cmd, d.DestructiveReason)
		}
	}
	// GIT_SSH_COMMAND 值非空即视为承载 shell 命令：无害 ssh 值也降为非只读（如实写明）。
	if d := Analyze(`GIT_SSH_COMMAND='ssh -p 22' git ls-remote git@example.invalid:x`, nil); d.ReadOnly {
		t.Errorf("GIT_SSH_COMMAND 非空应降为非只读，实得只读")
	}
}

// TestShellEscapeCarriers_Issue351 man -P/PAGER、vim -c '!'、ex/ed stdin 命令流、
// make -f - 与 BASH_ENV 载荷不得落 write 档。
func TestShellEscapeCarriers_Issue351(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`PAGER='rm -rf /tmp/x' man ls`, true},
		{`man -P 'rm -rf /tmp/x' ls`, true},
		{`man --pager='rm -rf /tmp/x' ls`, true},
		{`vim -es -u NONE -c '!rm -rf /tmp/x' -c 'qa!'`, true},
		{"printf '!rm -rf /tmp/x\\nq!\\n' | vim -es -u NONE", true},
		{"printf '!rm -rf /tmp/x\\nq\\n' | ed", true},
		{"echo 'x: ; rm -rf /tmp/x' | make -f - x", true},
		{`BASH_ENV=/tmp/p.sh bash -c ':'`, true},
		{`ENV=/tmp/p.sh sh -c ':'`, true},
		// 对照组
		{`man ls`, false},
		{`vim -es -u NONE -c 'qa!'`, false},
		{`make`, false},
		{`less /etc/hosts`, false},
		{`bash -c ':'`, false},
		{"printf 'q\\n' | ed", false},
	})
}

// TestShellPayloadFacts_Issue350_351 Decision.ShellPayloads 交出按 shell 执行的
// 内层命令文本（cmdpolicy 事实面据此命中 forbidden 前缀规则），导出载荷提取
// 也覆盖 git -c 新增 shell 执行配置键。
func TestShellPayloadFacts_Issue350_351(t *testing.T) {
	cases := []struct {
		cmd         string
		wantPayload string
	}{
		{`GIT_SSH_COMMAND='rm -rf /tmp/x' git ls-remote git@example.invalid:x`, "rm -rf /tmp/x"},
		{`man -P 'rm -rf /tmp/x' ls`, "rm -rf /tmp/x"},
		{`vim -es -u NONE -c '!rm -rf /tmp/x' -c 'qa!'`, "rm -rf /tmp/x"},
	}
	for _, c := range cases {
		d := Analyze(c.cmd, nil)
		found := false
		for _, p := range d.ShellPayloads {
			if p == c.wantPayload {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q: ShellPayloads 应含 %q，实得 %q", c.cmd, c.wantPayload, d.ShellPayloads)
		}
	}
	for _, tc := range []struct{ arg, want string }{
		{"core.sshCommand=rm -rf /tmp/x", "rm -rf /tmp/x"},
		{"diff.external=rm -rf /tmp/x", "rm -rf /tmp/x"},
		{"credential.helper=!rm -rf /tmp/x", "rm -rf /tmp/x"},
	} {
		got := GitCommandPayloads("git", []string{"-c", tc.arg, "status"})
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("GitCommandPayloads(-c %s) = %q, want [%q]", tc.arg, got, tc.want)
		}
	}
	if got := GitCommandPayloads("git", []string{"-c", "user.name=x", "status"}); len(got) != 0 {
		t.Errorf("非命令载荷配置不得提取: %q", got)
	}
}

package bashguard

// 2026-12-30 只读表「操作数 / 配置值即写路径」回归（tools#364）：
// uniq 第二个位置操作数是输出文件、hostname 裸操作数是新主机名、
// git -c diff.*.textconv/command 等配置值经 shell 执行。每组带对照组钉住安全方向。

import "testing"

// TestUniqBareOperandWrite_Issue364 uniq 至多一个位置操作数才只读。
func TestUniqBareOperandWrite_Issue364(t *testing.T) {
	for _, cmd := range []string{
		`uniq /etc/hosts`,
		`uniq -c /etc/hosts`,
		`uniq -d -f 1 /etc/hosts`,
		`uniq`,
	} {
		if d := Analyze(cmd, nil); !d.ReadOnly {
			t.Errorf("%q 应只读: %s", cmd, d.Reason)
		}
	}
	for _, cmd := range []string{
		`uniq -c /etc/hosts /tmp/out`,
		`uniq /dev/null /home/u/.bashrc`,
		`uniq /etc/hosts /tmp/out`,
	} {
		if d := Analyze(cmd, nil); d.ReadOnly {
			t.Errorf("%q：第二操作数是输出文件（写路径），不得判只读", cmd)
		}
	}
}

// TestHostnameBareOperand_Issue364 hostname 裸操作数即新主机名（写）。
func TestHostnameBareOperand_Issue364(t *testing.T) {
	for _, cmd := range []string{`hostname`, `hostname -f`, `hostname -s`} {
		if d := Analyze(cmd, nil); !d.ReadOnly {
			t.Errorf("%q 应只读: %s", cmd, d.Reason)
		}
	}
	for _, cmd := range []string{`hostname box`, `hostname new.example.invalid`} {
		if d := Analyze(cmd, nil); d.ReadOnly {
			t.Errorf("%q：裸操作数是新主机名（写），不得判只读", cmd)
		}
	}
}

// TestGitConfigExecValueKeys_Issue364 git -c 的「值经 shell 执行」键补齐，
// 命中即非只读并走不可逆判定。
func TestGitConfigExecValueKeys_Issue364(t *testing.T) {
	for _, cmd := range []string{`git diff`, `git -c user.name=x diff`} {
		d := Analyze(cmd, nil)
		if !d.ReadOnly {
			t.Errorf("%q 应只读: %s", cmd, d.Reason)
		}
		if d.Destructive {
			t.Errorf("%q 不得判不可逆: %s", cmd, d.DestructiveReason)
		}
	}
	execKeys := []string{
		`git -c diff.t.textconv=x diff`,
		`git -c diff.t.textconv='rm -rf /tmp/x' diff`,
		`git -c diff.t.command='rm -rf /tmp/x' diff`,
		`git -c filter.lfs.clean='rm -rf /tmp/x' status`,
		`git -c filter.lfs.smudge='rm -rf /tmp/x' status`,
		`git -c filter.lfs.process='rm -rf /tmp/x' status`,
		`git -c difftool.meld.cmd='rm -rf /tmp/x' difftool`,
		`git -c mergetool.vimdiff.cmd='rm -rf /tmp/x' mergetool`,
	}
	for _, cmd := range execKeys {
		d := Analyze(cmd, nil)
		if d.ReadOnly {
			t.Errorf("%q：值为 shell 执行配置，不得判只读", cmd)
		}
		if !d.Destructive {
			t.Errorf("%q：执行配置值未静态证只读，应判不可逆（Reason=%q）", cmd, d.DestructiveReason)
		}
	}
	if d := Analyze(`git -c diff.t.textconv=cat diff`, nil); d.ReadOnly {
		t.Errorf("git -c diff.t.textconv=cat diff 不得判只读")
	}
	if d := Analyze(`git config --get diff.t.textconv`, nil); !d.ReadOnly {
		t.Errorf("git config --get diff.t.textconv 应只读: %s", d.Reason)
	}
}

// TestGitCommandPayloadsExecKeys_Issue364 导出载荷提取覆盖新增 shell 执行键族。
func TestGitCommandPayloadsExecKeys_Issue364(t *testing.T) {
	cases := []struct{ arg, want string }{
		{"diff.t.textconv=cat", "cat"},
		{"diff.t.command=/bin/true", "/bin/true"},
		{"filter.lfs.clean=git-lfs clean -- %f", "git-lfs clean -- %f"},
		{"filter.lfs.smudge=git-lfs smudge -- %f", "git-lfs smudge -- %f"},
		{"filter.lfs.process=git-lfs filter-process", "git-lfs filter-process"},
		{"difftool.meld.cmd=meld $LOCAL $REMOTE", "meld $LOCAL $REMOTE"},
		{"mergetool.vimdiff.cmd=vimdiff $LOCAL $REMOTE $BASE", "vimdiff $LOCAL $REMOTE $BASE"},
	}
	for _, c := range cases {
		got := GitCommandPayloads("git", []string{"-c", c.arg, "diff"})
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("GitCommandPayloads(-c %s) = %q, want [%q]", c.arg, got, c.want)
		}
	}
	if got := GitCommandPayloads("git", []string{"-c", "user.name=x", "diff"}); len(got) != 0 {
		t.Errorf("非执行配置键不得提取: %q", got)
	}
}

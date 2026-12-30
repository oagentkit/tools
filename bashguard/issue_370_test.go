package bashguard

// tools#370：#365/#350 残余——export/declare 等声明子句与独立赋值语句的
// 赋值扫描面、git -c 执行配置键族补齐（merge/browser/man/pager/credential）。
// 每组带对照组钉住安全方向。

import "testing"

func TestExportAssignmentCarrier_Issue370(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`export PAGER='rm -rf /tmp/x'; man ls`, true},
		{`export PAGER; PAGER='rm -rf /tmp/x'; man ls`, true},
		{`declare -x PAGER='rm -rf /tmp/x'; man ls`, true},
		{`readonly GIT_SSH_COMMAND='rm -rf /tmp/x'; git ls-remote git@example.invalid:x`, true},
		// 对照组：无载荷 / 非载体键的普通赋值不误伤
		{`export PAGER=less; man ls`, false},
		{`export FOO=bar; echo $FOO`, false},
	})
	// export 形态必须同时是非只读（只读门不得放行）。
	for _, cmd := range []string{
		`export PAGER='rm -rf /tmp/x'; man ls`,
		`export PAGER; PAGER='rm -rf /tmp/x'; man ls`,
	} {
		if d := Analyze(cmd, nil); d.ReadOnly {
			t.Errorf("%q：承载 shell 载荷的导出赋值不得判只读", cmd)
		}
	}
}

func TestGitConfigExecKeyFamilies_Issue370(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`git -c merge.x.driver='rm -rf /tmp/x' merge other`, true},
		{`git -c web.browser=custom -c browser.custom.cmd='rm -rf /tmp/x' web--browse http://example.invalid/x`, true},
		{`git -c man.viewer=custom -c man.custom.cmd='rm -rf /tmp/x' help config`, true},
		{`git -c pager.log='rm -rf /tmp/x' log -p`, true},
		{`git -c credential.https://example.invalid.helper='!rm -rf /tmp/x' fetch`, true},
		// 对照组：普通配置键不误伤
		{`git -c user.name=x log`, false},
		{`git log -p`, false},
	})
	// pager.<cmd> 还不得判只读（只读正向断言失守）。
	if d := Analyze(`git -c pager.log='rm -rf /tmp/x' log -p`, nil); d.ReadOnly {
		t.Errorf("git -c pager.<cmd> 执行配置值不得判只读")
	}
	if d := Analyze(`git -c user.name=x log`, nil); !d.ReadOnly {
		t.Errorf("git -c user.name=x log 应保持只读: %s", d.Reason)
	}
}

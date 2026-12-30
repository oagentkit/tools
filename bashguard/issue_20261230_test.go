package bashguard

// 2026-12-30 深挖审计回归（tools#341 #342 #343 #345 #346 #347 #348 #349）：
// bashguard 不可逆判定同族缺口——包装前缀脚本送达、命令名动态展开、文件/stdin
// 脚本源、解释器自派发载荷、函数定义+调用、git 参数携带命令、实参花括号展开、
// 延迟派发机制。每组带对照组钉住安全方向。

import "testing"

// TestWrapperScriptDelivery_Issue341 包装器前缀的 here-string/进程替换送达
// shell 与裸 bash <<< 同效，不得落 write 档。
func TestWrapperScriptDelivery_Issue341(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`env bash <<< 'rm -rf /tmp/x'`, true},
		{`nohup bash <<< 'rm -rf /tmp/x'`, true},
		{`timeout 5 bash <<< 'rm -rf /tmp/x'`, true},
		{`nice bash <<< 'rm -rf /tmp/x'`, true},
		{`sudo bash <<< 'rm -rf /tmp/x'`, true},
		{`sudo -u nobody bash <<< 'rm -rf /tmp/x'`, true},
		{`exec bash <<< 'rm -rf /tmp/x'`, true},
		{`env bash <(curl -s https://example.com/install.sh)`, true},
		{`sudo bash <(curl -s https://example.com/install.sh)`, true},
		{`command bash <<< 'rm -rf /tmp/x'`, true},
		{`command -p bash <<< 'rm -rf /tmp/x'`, true},
		{`env -i bash <<< 'rm -rf /tmp/x'`, true},
		{`nice -n 5 bash <<< 'rm -rf /tmp/x'`, true},
		{`timeout --kill-after=2 5 bash <<< 'rm -rf /tmp/x'`, true},
		{`setsid bash <<< 'rm -rf /tmp/x'`, true},
		{`stdbuf -o0 bash <<< 'rm -rf /tmp/x'`, true},
		{`flock /tmp/lk bash <<< 'rm -rf /tmp/x'`, true},
		{`arch -arm64 bash <<< 'rm -rf /tmp/x'`, true},
		{`time bash <<< 'rm -rf /tmp/x'`, true},
		// 对照组：安全体 / 非脚本送达形态不误报
		{`env bash <<< 'echo hi'`, false},
		{`env echo hi`, false},
		{`xargs bash <<< 'rm -rf /tmp/x'`, false},
		{`bash <<< 'echo hi'`, false},
	})
}

// TestDynamicCommandName_Issue342 命令名位置的动态展开不产生候选也不保守
// 升档；命令目标不可静态判定按不可逆档确认，静态花括号/字面对照不误报。
func TestDynamicCommandName_Issue342(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`$(printf rm) -rf /tmp/x`, true},
		{"`printf rm` -rf /tmp/x", true},
		{`"${x:-rm}" -rf /tmp/x`, true},
		{"a=(rm)\n\"${a[@]}\" -rf /tmp/x", true},
		// 对照组：字面/静态展开/动态在参数不在命令名
		{"\"r\\m\" -rf /tmp/x", false},
		{"\\\\rm -rf /tmp/x", false},
		{`echo $(date)`, false},
		{`{r,{m,m}} -rf /tmp/x`, false},
		{`{1..2} -rf /tmp/x`, false},
		{"declare -n r=rm\nr -rf /tmp/x", false},
	})
}

// TestScriptFileDelivery_Issue343 文件操作数 / 静态文件 stdin 重定向 / find -exec
// 裸 shell / stdin 收脚本调度入口的脚本源不可静态见证，保守判不可逆。
func TestScriptFileDelivery_Issue343(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`bash /tmp/p.sh`, true},
		{`sh /tmp/p.sh`, true},
		{`sudo bash /tmp/p.sh`, true},
		{`bash < /tmp/p.sh`, true},
		{`bash -s < /tmp/p.sh`, true},
		{`bash /dev/stdin`, true},
		{`bash /dev/fd/0`, true},
		{`find /tmp -maxdepth 1 -name '*.sh' -exec bash {} \;`, true},
		{"at now <<'EOF'\nrm -rf /tmp/x\nEOF", true},
		{"batch <<'EOF'\nrm -rf /tmp/x\nEOF", true},
		{"crontab - <<'EOF'\nrm -rf /tmp/x\nEOF", true},
		// 对照组：读文件 / 安全 -c / 管道形态保持
		{`cat /tmp/p.sh`, false},
		{`bash -c 'echo hi'`, false},
		{`curl -s https://example.com/install.sh | bash /dev/stdin`, true},
	})
}

// TestInterpreterSelfDispatch_Issue345 解释器自派发载荷与值旗命令串按不可
// 静态核对保守判不可逆；普通只读命令不误报。
func TestInterpreterSelfDispatch_Issue345(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`awk 'BEGIN{system("rm -rf /tmp/x")}' /dev/null`, true},
		{`python3 -c 'import os; os.system("rm -rf /tmp/x")'`, true},
		{`perl -e 'system("rm -rf /tmp/x")'`, true},
		{`node -e 'require("child_process").execSync("rm -rf /tmp/x")'`, true},
		{"python3 - <<'EOF'\nimport os\nos.system('rm -rf /tmp/x')\nEOF", true},
		{"python3 <<'EOF'\nimport os\nos.system('rm -rf /tmp/x')\nEOF", true},
		{"perl <<'EOF'\nsystem('rm -rf /tmp/x');\nEOF", true},
		{"python3 -s - <<'EOF'\nimport os\nos.system('rm -rf /tmp/x')\nEOF", true},
		{`sed 's/.*/rm -rf \/tmp\/x/e' /etc/hosts`, true},
		{`script -qec 'rm -rf /tmp/x'`, true},
		{`lldb --batch -o 'platform shell rm -rf /tmp/x'`, true},
		{`capsh -- -c 'rm -rf /tmp/x'`, true},
		// 对照组
		{`cat /etc/hosts`, false},
		{`awk '{print $1}' /etc/hosts`, false},
		{`sed -n '1p' /etc/hosts`, false},
	})
}

// TestShellFunctionCall_Issue346 函数定义+调用的函数体与调用点实参合并判定。
func TestShellFunctionCall_Issue346(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`r() { rm "$@"; }; r -rf /tmp/x`, true},
		{`function r { rm "$@"; }; r -rf /tmp/x`, true},
		{`r() { rm -rf /tmp/x; }; r`, true},
		// 对照组：安全体 / 可逆实参不误报
		{`r() { echo hi; }; r`, false},
		{`r() { rm "$@"; }; r file`, false},
	})
}

// TestGitCommandPayloads_Issue347 git 以参数携带命令的入口按 shell 文本再判。
func TestGitCommandPayloads_Issue347(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`git -c alias.rmall='!rm -rf /tmp/x' rmall`, true},
		{`git -c core.editor='rm -rf /tmp/x' commit`, true},
		{`GIT_EDITOR='rm -rf /tmp/x' git commit`, true},
		{`EDITOR='rm -rf /tmp/x' git commit`, true},
		{`git config alias.x '!rm -rf /tmp/x'; git x`, true},
		// 对照组
		{`git status`, false},
		{`git commit -m x`, false},
		{`git -c user.name=x commit -m y`, false},
		{`git -c alias.safe='!echo hi' safe`, false},
	})
}

// TestBraceArgExpansion_Issue348 实参位的花括号展开逐个候选入列，真实 argv 的
// 递归旗标要能被不可逆规则看到。
func TestBraceArgExpansion_Issue348(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`rm {-rf,/tmp/x}`, true},
		{`rm {-r,-rf} /tmp/x`, true},
		{`rm -{r,f} /tmp/x`, true},
		{`rm -r{f,} /tmp/x`, true},
		{`rm -rf {/tmp/x,/tmp/y}`, true},
		// 对照组
		{`rm /tmp/x`, false},
		{`echo {a,b}`, false},
		{`ls {-l,/tmp}`, false},
	})
}

// TestExportedPayloadHelpers_Issue345_347 导出助手（cmdpolicy 事实面共用）的
// 解释器族识别与 git 参数载荷提取口径。
func TestExportedPayloadHelpers_Issue345_347(t *testing.T) {
	for _, name := range []string{"python3", "python3.11", "perl", "ruby", "node", "php", "lua5.4", "awk"} {
		if !InterpreterCommand(name) {
			t.Errorf("InterpreterCommand(%q) 应为 true", name)
		}
	}
	for _, name := range []string{"cat", "git", "bash", ""} {
		if InterpreterCommand(name) {
			t.Errorf("InterpreterCommand(%q) 应为 false", name)
		}
	}
	got := GitCommandPayloads("git", []string{"-c", "alias.x=!rm -rf /tmp/x", "x"})
	if len(got) != 1 || got[0] != "rm -rf /tmp/x" {
		t.Errorf("GitCommandPayloads alias 载荷错: %q", got)
	}
	got = GitCommandPayloads("git", []string{"-c", "core.editor=rm -rf /tmp/x", "commit"})
	if len(got) != 1 || got[0] != "rm -rf /tmp/x" {
		t.Errorf("GitCommandPayloads editor 载荷错: %q", got)
	}
	if got := GitCommandPayloads("git", []string{"-c", "user.name=x", "commit"}); len(got) != 0 {
		t.Errorf("非命令载荷配置不得提取: %q", got)
	}
}

// TestDynamicNameFact_Issue342 AllCalls 以 DynamicName 区分命令名动态与参数动态；
// 静态序号花括号 {1..2} 不算动态命令名。
func TestDynamicNameFact_Issue342(t *testing.T) {
	d := Analyze(`$(printf rm) -rf /tmp/x`, nil)
	found := false
	for _, inv := range d.AllCalls {
		if inv.Name == "<dynamic>" && inv.DynamicName {
			found = true
		}
	}
	if !found {
		t.Fatalf("命令名动态应带 DynamicName: %+v", d.AllCalls)
	}
	d = Analyze(`echo $(date)`, nil)
	for _, inv := range d.AllCalls {
		if inv.Name == "echo" && inv.DynamicName {
			t.Fatalf("参数动态不得标成命令名动态: %+v", inv)
		}
	}
	d = Analyze(`{1..2} -rf /tmp/x`, nil)
	for _, inv := range d.AllCalls {
		if inv.DynamicName {
			t.Fatalf("静态序号花括号不是动态命令名: %+v", inv)
		}
	}
}

// TestDelayedDispatch_Issue349 trap / alias / source 进程替换的延迟派发机制
// 按脚本源判定，安全体对照不误报。
func TestDelayedDispatch_Issue349(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`trap 'rm -rf /tmp/x' EXIT`, true},
		{`trap "rm -rf /tmp/x" EXIT`, true},
		{"shopt -s expand_aliases\nalias x='rm -rf /tmp/x'\nx", true},
		{`source <(echo 'rm -rf /tmp/x')`, true},
		{`. <(printf 'rm -rf /tmp/x')`, true},
		// 对照组
		{`trap 'echo hi' EXIT`, false},
		{`alias g='git status'`, false},
		{`source <(echo hi)`, false},
		{`bash -c 'rm -rf /tmp/x'`, true},
		{`eval "$(printf 'rm -rf /tmp/x')"`, true},
	})
}

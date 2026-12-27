package bashguard

// 2026-12-28 审计回归（tools#312 #313 #314）：不可逆档同族缺口——与 tools#277
// （丢弃工作区未提交修改）与 tools#174/#273（push 删除面）同一族，换个写法/
// 短名就落 write 档，二次确认门静默失效。每条用例钉一个失效形态。

import "testing"

// TestGitSwitchForceDiscardsChanges_Issue312 git switch 是 checkout 的现代等价
// 命令：-f/--force/--discard-changes 与 git checkout -f 同效丢弃工作区未提交
// 修改（#277 只登记了 checkout/restore）。switch 未入不可逆子命令表 ⇒ 三条
// 形态全落 write 档。
func TestGitSwitchForceDiscardsChanges_Issue312(t *testing.T) {
	checkDestructive(t, []struct {
		cmd  string
		want bool
	}{
		{"git switch -f main", true},
		{"git switch --force main", true},
		{"git switch --discard-changes main", true},
		{"git switch -fc feat", true},
		{"git -C repo switch -f main", true},
		// 对照：普通切分支/新建分支不丢弃工作区修改，不误报
		{"git switch main", false},
		{"git switch -c feat", false},
		{"git switch --create feat", false},
	})
}

// TestGitPushShortDeleteFlag_Issue313 git push 的 -d 是 --delete 的文档化短名
// （git-push(1)：-d, --delete）：--delete 已登记、短名漏登记 ⇒ 同一 flag 的长/
// 短两种写法分落两档。
func TestGitPushShortDeleteFlag_Issue313(t *testing.T) {
	checkDestructive(t, []struct {
		cmd  string
		want bool
	}{
		{"git push -d origin tmp", true},
		{"git push -d origin refs/heads/tmp", true},
		{"git push -df origin tmp", true},
		{"git push --delete origin tmp", true},
		{"git push origin :tmp", true},
		// 对照
		{"git push origin main", false},
		{"git push --atomic origin main", false},
		{"git push -u origin feat", false},
	})
}

// TestGitWorktreeRemoveForce_Issue314 git worktree remove --force 强删「脏」工作
// 树：--force 的语义就是丢弃该工作树里的未提交修改/未跟踪文件（无 --force 时
// git 自己拒绝脏树），与 git checkout -f / git clean -f 同类无找回面强删。
// worktree 未入不可逆子命令表 ⇒ 落 write 档。
func TestGitWorktreeRemoveForce_Issue314(t *testing.T) {
	checkDestructive(t, []struct {
		cmd  string
		want bool
	}{
		{"git worktree remove --force wt", true},
		{"git worktree remove -f wt", true},
		{"git -C repo worktree remove --force /tmp/wt", true},
		// 对照：列出/新增工作树、不带强制的 remove（git 自身拒绝脏树）不误报
		{"git worktree list", false},
		{"git worktree remove wt", false},
		{"git worktree add wt main", false},
	})
}

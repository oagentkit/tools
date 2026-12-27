package bashguard

// 2026-12-28 审计回归第二批（tools#316 #317 #318 #319 #320）：不可逆档同族
// 缺口——写设备族（tee / cp 目标操作数）、删 stash 引用、强制重置分支引用、
// git push --prune。每条用例钉一个失效形态并带对照组。

import "testing"

// TestTeeWritesDevice_Issue316 tee 是把 stdin 写到**操作数**指向的文件——
// echo x | tee /dev/sda 与 echo x > /dev/sda 逐字同效（#175 写设备族的第三种
// 写法，tee 此前未入不可逆表）。操作数静态落 /dev/ 且非无害汇点即判设备写。
func TestTeeWritesDevice_Issue316(t *testing.T) {
	checkDestructive(t, []struct {
		cmd  string
		want bool
	}{
		{"tee /dev/sda", true},
		{"tee -a /dev/sdb", true},
		{"echo x | tee /dev/sda", true},
		{"tee /dev/./sda", true},
		// 对照：无害汇点与普通文件不误报
		{"tee /dev/null", false},
		{"tee /dev/fd/3", false},
		{"tee /tmp/x", false},
	})
}

// TestGitStashDropClear_Issue317 git stash drop/clear 删 stash 引用（reflog 条目
// 随删），stash 里的未提交修改没有别的找回入口——与 #174 删分支、#277 丢工作区
// 同族；此前 git 不可逆子命令表没有 stash 项。
func TestGitStashDropClear_Issue317(t *testing.T) {
	checkDestructive(t, []struct {
		cmd  string
		want bool
	}{
		{"git stash clear", true},
		{"git stash drop", true},
		{"git stash drop stash@{0}", true},
		// 对照：列出/弹出/裸 stash 不误报
		{"git stash list", false},
		{"git stash pop", false},
		{"git stash", false},
	})
}

// TestGitBranchForceReset_Issue318 强制重置/覆盖已有分支引用（branch -f/--force/
// -M、checkout -B、switch -C/--force-create）：旧 tip 失去引用、只剩 reflog——
// 与 #174 删分支引用同族（#277 只覆盖了工作区丢弃面）。
func TestGitBranchForceReset_Issue318(t *testing.T) {
	checkDestructive(t, []struct {
		cmd  string
		want bool
	}{
		{"git branch -f feat HEAD~1", true},
		{"git branch --force feat HEAD~1", true},
		{"git branch -M old new", true},
		{"git checkout -B main HEAD~1", true},
		{"git switch -C feat HEAD~1", true},
		{"git switch --force-create feat", true},
		// 对照：非强制迁移/新建分支不覆盖已有引用，不误报
		{"git branch -m a b", false},
		{"git branch feat", false},
		{"git checkout -b new", false},
		{"git switch -c feat", false},
	})
}

// TestGitPushPrune_Issue319 git push --prune 删除本地没有对应引用的全部远端
// 分支（git-push(1)），与 --delete/--mirror（#273）同效远端删除；push 不可逆
// 旗表登记了它们、漏了 --prune。
func TestGitPushPrune_Issue319(t *testing.T) {
	checkDestructive(t, []struct {
		cmd  string
		want bool
	}{
		{"git push --prune origin", true},
		{"git push --prune origin main", true},
		// 对照：--no-prune 与普通推送不误报
		{"git push --no-prune origin main", false},
		{"git push origin main", false},
	})
}

// TestCpWritesDevice_Issue320 cp 的**最后一个操作数**是写入目标（-t/
// --target-directory 指定时取其值）——cp img /dev/sda 与 tee /dev/sda、
// echo x > /dev/sda 同效覆写设备；源侧操作数落 /dev/ 是读（cp /dev/sda img，
// 与 dd if= 同法），不得误报。
func TestCpWritesDevice_Issue320(t *testing.T) {
	checkDestructive(t, []struct {
		cmd  string
		want bool
	}{
		{"cp img /dev/sda", true},
		{"cp -a src /dev/sdb", true},
		{"cp -t /dev/sda img", true},
		{"cp --target-directory=/dev/sda img", true},
		{"cp -- img /dev/sda", true},
		// 对照：设备当读源/普通目标/无害汇点不误报
		{"cp /dev/sda /tmp/backup.img", false},
		{"cp a b", false},
		{"cp img /dev/null", false},
	})
}

package bashguard

// tools#371：stdin 脚本消费者的管道喂法 / 词表缺口——同一消费者同一载荷，
// 管道与 heredoc / 重定向同档；awk -f - 与 tclsh / lldb / gdb / dc 补入词表。
// 每组带对照组钉住无载荷不误伤。

import "testing"

func TestStdinConsumerPipe_Issue371(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`echo 'rm -rf /tmp/x' | at now`, true},
		{`echo 'rm -rf /tmp/x' | batch`, true},
		{`echo 'rm -rf /tmp/x' | crontab -`, true},
		{`cat /tmp/cron.txt | crontab -`, true},
		{`echo 'import os; os.system("rm -rf /tmp/x")' | python3`, true},
		{`cat /tmp/p.py | python3`, true},
		// 对照组：静态无害 / 非消费者管道不误伤
		{`echo 'print(1)' | python3`, false},
		{`cat /etc/hosts | grep hosts`, false},
	})
}

func TestStdinScriptVocabulary_Issue371(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`cat p.awk | awk -f -`, true},
		{`awk -f- /etc/hosts`, true},
		{`awk -f /dev/stdin < p.awk`, true},
		{`echo 'BEGIN{system("rm -rf /tmp/x")}' | awk -f -`, true},
		{`cat p.tcl | tclsh`, true},
		{`echo 'exec rm -rf /tmp/x' | tclsh`, true},
		{`tclsh < p.tcl`, true},
		{`cat p.lldb | lldb`, true},
		{`cat p.sed | sed -f -`, true},
		{`sed -sf /dev/stdin`, true},
		{`sed --file=/dev/stdin`, true},
		{`cat p.gdb | gdb -q`, true},
		{`echo '!rm -rf /tmp/x' | dc`, true},
		{`dc < p.dc`, true},
		// 对照组：常规 awk 程序 / 过滤管道不误伤
		{`awk '{print}' f | sort`, false},
		{`cat f | grep x`, false},
	})
}

package bashguard

// tools#369：启动文件写入的判定面——写入目标为登录脚本（重定向 / tee 操作数）
// 时被写入文本按 shell 文本再判不可逆；对照组钉住无载荷与普通文件不误伤。

import "testing"

func TestStartupFileWrite_Issue369(t *testing.T) {
	checkDestructiveIssue(t, []struct {
		cmd  string
		want bool
	}{
		{`echo 'rm -rf /tmp/x' > ~/.bashrc`, true},
		{`echo 'rm -rf /tmp/x' >> ~/.bashrc`, true},
		{`echo 'rm -rf /tmp/x' | tee ~/.bashrc`, true},
		{`echo 'rm -rf /tmp/x' | sudo tee /etc/profile`, true},
		{`printf 'rm -rf /tmp/x\n' >> ~/.zshrc`, true},
		{`echo 'rm -rf /tmp/x' | tee -a /etc/profile.d/x.sh`, true},
		// 对照组：无载荷 / 非启动文件不误伤
		{`echo hello >> ~/.bashrc`, false},
		{`echo hello | tee ~/.bashrc`, false},
		{`echo 'rm -rf /tmp/x' > /tmp/notes.txt`, false},
	})
}

package cmdpolicy_test

import (
	"strings"
	"testing"

	"github.com/oagentkit/tools/cmdpolicy"
	"github.com/oekit/pkg/errors"
	"github.com/oekit/pkg/shellx"
)

// v0.35.0：导出的 Split 转发已删（裸分词直连 oekit/pkg/shellx.Split）。
// 本文件只钉**本包还拥有的那一层**：SplitCommands 的切段与错误语义。
// 上游分词口径（POSIX 反斜杠 / 分隔符相邻合并 / CR / 空参数）由上游仓
// 自己的用例钉住——本仓不再为转发壳维持第二份口径用例。

// 分词失败时判不了就不放行：SplitCommands 的错误必须能判出本包哨兵，
// 也必须能判出上游哨兵（两层判法都成立）。
func TestSplitCommandsErrorsAreIdentifiable(t *testing.T) {
	_, err := cmdpolicy.SplitCommands("echo \"abc; still open")
	if err == nil {
		t.Fatal("未闭合的引号必须报错")
	}
	if !errors.Is(err, cmdpolicy.ErrUnclosedQuote) {
		t.Fatalf("应能判为本包哨兵：%v", err)
	}
	if !errors.Is(err, shellx.ErrUnclosedQuote) {
		t.Fatalf("应能判为上游哨兵：%v", err)
	}
	_, err = cmdpolicy.SplitCommands("echo x\\")
	if err == nil {
		t.Fatal("以转义符结尾必须报错")
	}
	if !errors.Is(err, cmdpolicy.ErrTrailingEscape) {
		t.Fatalf("应能判为本包哨兵：%v", err)
	}
	if !errors.Is(err, shellx.ErrTrailingEscape) {
		t.Fatalf("应能判为上游哨兵：%v", err)
	}
}

// 段必须可往返：段再分词一次得到与原段逐项相同的 token。
// 否则含空格的备选前缀（如 git + a b）会永不命中——
// 段若被摊平成空格分隔，token 边界就变了。
func TestSplitCommandsSegmentsRoundTrip(t *testing.T) {
	segs, err := cmdpolicy.SplitCommands("git 'a b' status; rm -rf /tmp/x")
	if err != nil {
		t.Fatalf("SplitCommands: %v", err)
	}
	if len(segs) != 2 {
		t.Fatalf("want 2 segments, got %v", segs)
	}
	wantTokens := [][]string{
		{"git", "a b", "status"},
		{"rm", "-rf", "/tmp/x"},
	}
	for i, seg := range segs {
		argv, err := shellx.Split(seg)
		if err != nil {
			t.Fatalf("段 %d 再分词失败: %v", i, err)
		}
		if strings.Join(argv, "\x00") != strings.Join(wantTokens[i], "\x00") {
			t.Fatalf("段 %d 往返后 token 变了：段=%q 得=%v 期望=%v", i, seg, argv, wantTokens[i])
		}
	}
}

// 未加引号的**换行**也是命令分隔符（本包 godoc：; && || | & 与换行）。
//
// 上游 shellx.Split 把 \n 归入空白（它只拆词、不产出分隔 token），于是换行
// 必须由本包自己切——否则按文档「逐段 Decide 取最严」的宿主会把后半段吞进
// 前一条命令的参数里：allow 规则 {git} 命中整串，forbidden 规则 {rm} 永不命中
// （与 TestSplitCommandsBlocksPrefixBypass 同一类前缀绕过，只是分隔符换成换行）。
func TestSplitCommandsSplitsUnquotedNewline(t *testing.T) {
	segs, err := cmdpolicy.SplitCommands("git status\nrm -rf /tmp/x")
	if err != nil {
		t.Fatalf("SplitCommands: %v", err)
	}
	assertSegTokens(t, "换行切段", segs, [][]string{
		{"git", "status"},
		{"rm", "-rf", "/tmp/x"},
	})

	// CRLF：\r 归上游当空白，\n 仍是分隔符（从配置/工单粘贴的命令行）。
	segs, err = cmdpolicy.SplitCommands("git status\r\nrm -rf /tmp/x\r\n")
	if err != nil {
		t.Fatalf("SplitCommands(CRLF): %v", err)
	}
	assertSegTokens(t, "CRLF 切段", segs, [][]string{
		{"git", "status"},
		{"rm", "-rf", "/tmp/x"},
	})

	// 引号内的换行是词的一部分，不是分隔符。
	segs, err = cmdpolicy.SplitCommands("echo 'a\nb' \"c\nd\"")
	if err != nil {
		t.Fatalf("SplitCommands(引号内换行): %v", err)
	}
	assertSegTokens(t, "引号内换行不切", segs, [][]string{{"echo", "a\nb", "c\nd"}})

	// 反斜杠续行（\<newline>）是行拼接，不是分隔符。
	segs, err = cmdpolicy.SplitCommands("git status \\\n  --short")
	if err != nil {
		t.Fatalf("SplitCommands(续行): %v", err)
	}
	assertSegTokens(t, "续行不切", segs, [][]string{{"git", "status", "--short"}})
}

// assertSegTokens 断言段数，并逐段确认**可往返**：段再 Split 一次得到期望 token。
func assertSegTokens(t *testing.T, name string, segs []string, want [][]string) {
	t.Helper()
	if len(segs) != len(want) {
		t.Fatalf("%s：want %d 段 %v，得 %d 段 %q", name, len(want), want, len(segs), segs)
	}
	for i, seg := range segs {
		argv, err := shellx.Split(seg)
		if err != nil {
			t.Fatalf("%s：段 %d %q 再分词失败: %v", name, i, seg, err)
		}
		if len(argv) != len(want[i]) {
			t.Fatalf("%s：段 %d token 数变了：段=%q 得=%v 期望=%v", name, i, seg, argv, want[i])
		}
		for j := range argv {
			if argv[j] != want[i][j] {
				t.Fatalf("%s：段 %d 第 %d 个 token 变了：段=%q 得=%v 期望=%v", name, i, j, seg, argv, want[i])
			}
		}
	}
}

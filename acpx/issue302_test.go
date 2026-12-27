package acpx

// 回归测试：trimPartialEscape 的边界（oagentkit/tools#302）。
// 此前两点边界错误吞掉中断抢救的已产出正文：
//   1. 尾部奇数反斜杠 run 切 s[:i-1] 多吞 1 字节——\`saved to C:\\\` 丢 \`:\`、
//      \`a\\\\\\\`（完整 \\\\ + 悬空 \\）吞成空串；
//   2. \`\\u\` 位置启发式把 \`x\\\\u12\` 中完整 \`\\\\\` 转义后的字面 \`u\` 误判成半个
//      \`\\uXXXX\`，切完留尾随反斜杠 ⇒ 解码必败 ⇒ salvageTruncatedLine 返回 false
//      整条残行正文丢失。
// 修法：奇数 run 只削最后 1 字节；\`\\u\` 改为从左到右按完整转义边界扫描。

import (
	"context"
	"errors"
	"testing"

	pkgprocx "github.com/oekit/pkg/procx"
)

// TestTrimPartialEscape_Issue302 尾部截断转义剥离的表驱动边界。
func TestTrimPartialEscape_Issue302(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"路径尾部悬空反斜杠只削 1 字节", `saved to C:\`, `saved to C:`},
		{"三连反斜杠（完整 \\ + 悬空 \\）", `a\\\`, `a\\`},
		{"成对反斜杠不动（对照组）", `ok:\\`, `ok:\\`},
		{"四连反斜杠不动", `a\\\\`, `a\\\\`},
		{"成对 \\ 之后半个 \\u", `abc\\\u12`, `abc\\`},
		{"裸 \\u 不完整截断", `x\u12`, `x`},
		{"完整 \\ 后的字面 u12 原样保留", `x\\u12`, `x\\u12`},
		{"字面 \\u1234 形态（完整 \\ 后）保留", `\\u1234`, `\\u1234`},
		{"完整 \\uXXXX 保留", `a\u1234`, `a\u1234`},
		{"完整 \\uXXXX 后悬空反斜杠", `a\u1234\`, `a\u1234`},
		{"完整 \\uXXXX 后成对反斜杠", `a\u1234\\`, `a\u1234\\`},
		{"单个悬空反斜杠", `\`, ""},
		{"空串", ``, ``},
		{"纯文本不动", `正常正文`, `正常正文`},
		{"中文尾部悬空反斜杠", `正文结束\`, `正文结束`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := trimPartialEscape(c.in); got != c.want {
				t.Fatalf("trimPartialEscape(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// TestSalvageTruncatedLineBoundaries_Issue302 残行抢救（salvageTruncatedLine）
// 对上述边界的解码结果：trim 后必须是合法 JSON 串，正文按 JSON 语义还原。
func TestSalvageTruncatedLineBoundaries_Issue302(t *testing.T) {
	const prefix = `{"role":"assistant","content":"` // 无闭合引号（被截断的残行）
	cases := []struct {
		name     string
		body     string
		wantText string
	}{
		{"三连反斜杠", `a\\\`, `a\`},
		{"路径尾部悬空反斜杠", `saved to C:\`, `saved to C:`},
		{"成对反斜杠", `ok:\\`, `ok:\`},
		{"成对 \\ 后字面 u12 完整解码", `x\\u12`, `x\u12`},
		{"裸 \\u 不完整", `x\u12`, `x`},
		{"成对转义后半个 \\u", `abc\\\u12`, `abc\`},
		{"正常未截断正文（对照）", `正常正文`, `正常正文`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := salvageTruncatedLine(prefix+c.body, "content")
			if !ok {
				t.Fatalf("残行应可抢救（trim 后 JSON 解码成立）: %q", prefix+c.body)
			}
			if got != c.wantText {
				t.Fatalf("抢救正文 = %q, want %q", got, c.wantText)
			}
		})
	}
}

// TestKimiInterruptedSalvageKeepPartialText_Issue302 公开 API 端到端（issue
// 复现链：acpx.NewKimi().Run + fakeExec 注入超时错）：写到一半被杀的行里已产出
// 正文必须按「宁多不丢」保留，边界形态不得丢字节或丢整段。
func TestKimiInterruptedSalvageKeepPartialText_Issue302(t *testing.T) {
	cases := []struct {
		name   string
		stdout string // 无尾换行的残行
		want   string
	}{
		{"A 三连反斜杠", `{"role":"assistant","content":"a\\\`, `a\`},
		{"B 路径尾部悬空反斜杠", `{"role":"assistant","content":"saved to C:\`, `saved to C:`},
		{"C 对组成对反斜杠", `{"role":"assistant","content":"ok:\\`, `ok:\`},
		{"D 成对 \\ 后字面 u12", `{"role":"assistant","content":"x\\u12`, `x\u12`},
		{"E 裸 \\u 不完整", `{"role":"assistant","content":"x\u12`, `x`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := NewKimi().Run(context.Background(), RunRequest{
				Prompt:   "x",
				Executor: fakeExec{stdout: c.stdout, err: timeoutErr()},
			})
			if !errors.Is(err, pkgprocx.ErrTimeout) {
				t.Fatalf("超时须如实上抛（中断不吞）: %v", err)
			}
			if res == nil || !res.Interrupted {
				t.Fatalf("中断路径应带 RunResult{Interrupted:true}: %+v", res)
			}
			if res.Text != c.want {
				t.Fatalf("抢救正文 = %q, want %q", res.Text, c.want)
			}
			if string(res.Raw) != c.stdout {
				t.Fatalf("Raw 必须保留全部 stdout: %q", res.Raw)
			}
		})
	}
}

// TestEnvelopePartialTextBoundaries_Issue302 信封协议（gemini/opencode/mcode/
// generic 共用）的残行分支同样走修好的 trim：半截信封里已写出的正文可抢救。
func TestEnvelopePartialTextBoundaries_Issue302(t *testing.T) {
	cases := []struct {
		name   string
		stdout string
		want   string
	}{
		{"悬空反斜杠不吞前一字节", `{"text":"saved to C:\`, `saved to C:`},
		{"成对转义后字面 u12 不整段丢弃", `{"text":"x\\u12`, `x\u12`},
		{"三连反斜杠", `{"text":"a\\\`, `a\`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := envelopePartialText(c.stdout, "text"); got != c.want {
				t.Fatalf("envelopePartialText = %q, want %q", got, c.want)
			}
		})
	}
}

// TestTrimPartialEscapeNeverLeavesDanglingBackslash_Issue302 不变量：任何输入
// 经 trim 后，只要原文不是以完整转义收尾的合法 JSON 片段，结果都不得以悬空
// 反斜杠收尾（否则 salvage 的 json.Unmarshal 必败、整条残行被弃）。
func TestTrimPartialEscapeNeverLeavesDanglingBackslash_Issue302(t *testing.T) {
	inputs := []string{
		`a\\\`, `saved to C:\`, `x\\u12`, `x\u12`,
		`abc\\\u12`, `\`, `a\\`, `a\u1234\`,
	}
	for _, in := range inputs {
		got := trimPartialEscape(in)
		run := 0
		for i := len(got) - 1; i >= 0 && got[i] == '\\'; i-- {
			run++
		}
		if run%2 == 1 {
			t.Errorf("trimPartialEscape(%q) = %q 仍以奇数个反斜杠收尾——salvage 解码必败", in, got)
		}
	}
}

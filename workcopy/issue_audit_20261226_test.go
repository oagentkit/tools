package workcopy

// 2026-12-26 审计回归（tools#285）：deepen 的 tail() 按字节尾切 stderr——中文
// 错误消息被腰斬成非法 UTF-8（同仓 harness.Tail 已明令禁止并单源 stringx.TruncTailBytes）。

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestDeepenTailUTF8Aligned_Issue285 尾切必须码点对齐：不得腰斬中文，限长仍生效。
func TestDeepenTailUTF8Aligned_Issue285(t *testing.T) {
	// 长中文段：按字节尾切（旧实现）切点落在 3 字节汉字的中间。
	s := "fatal: 远端" + strings.Repeat("汉", 700) + "：不存在"
	got := tail(s, 400)
	if !utf8.ValidString(got) {
		t.Fatalf("tail 产物非法 UTF-8（腰斬中文）: %q", got)
	}
	if !strings.HasPrefix(got, "…") {
		t.Fatalf("限长截断应带省略号前缀: %q", got[:3])
	}
	if len(got) > len("…")+400 {
		t.Fatalf("tail 产物超长: %d 字节", len(got))
	}
	if !strings.HasSuffix(got, "：不存在") {
		t.Fatalf("tail 应保留原文尾部: %q", got[len(got)-12:])
	}
	// 短串原样返回。
	if short := "短 stderr"; tail(short, 400) != short {
		t.Fatalf("未超限应原样返回: %q", tail(short, 400))
	}
	// 任意切点都不产生非法 UTF-8。
	mixed := "ab汉cd字é"
	for n := 1; n <= len(mixed); n++ {
		if out := tail(mixed, n); !utf8.ValidString(out) {
			t.Fatalf("n=%d: tail 产物非法 UTF-8: %q", n, out)
		}
	}
}

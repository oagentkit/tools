package codexparse

// 2026-12-26 审计回归（tools#284）：ScanLine 把「合法 JSON 但非对象」的行
// （数组/字符串/数字）判成 BadLine，与包文档「合法但非事件的行返回零值 Fact」
// 相悖，且 null 恰好走零值 Fact 造成同类输入两种判法。

import "testing"

// TestScanLineLegalNonObjectJSONIsZeroFact_Issue284 合法非对象 JSON 一律零值
// Fact（BadLine 空），不得进 BadLines；真非法行仍留坏行样本。
func TestScanLineLegalNonObjectJSONIsZeroFact_Issue284(t *testing.T) {
	legal := []string{`[1,2,3]`, `"just a string"`, `42`, `true`, `null`, `{"type":"turn.completed"}`}
	for _, line := range legal {
		f := ScanLine(line)
		if f.BadLine != "" {
			t.Errorf("合法 JSON 行 %s 被判 BadLine=%q（应为合法但非事件 → 零值 Fact）", line, f.BadLine)
		}
	}
	for _, line := range []string{`[1,2`, `"unterminated`, `不是 JSON{{{`, `{"a":}`} {
		f := ScanLine(line)
		if f.BadLine == "" {
			t.Errorf("非法行 %q 应留 BadLine 样本", line)
		}
	}
}

// TestScanLegalNonObjectNotInBadLines_Issue284 Scan 侧 BadLines 只收真非法行。
func TestScanLegalNonObjectNotInBadLines_Issue284(t *testing.T) {
	s := Scan("[1,2,3]\n42\nnot-json-here\n{\"type\":\"agent_message\",\"text\":\"hi\"}\nnull\n")
	if len(s.BadLines) != 1 || s.BadLines[0] != "not-json-here" {
		t.Fatalf("BadLines 应只含真非法行，实得 %q", s.BadLines)
	}
	if s.Message != "hi" {
		t.Fatalf("对象事件仍应正常解析消息，实得 Message=%q", s.Message)
	}
}

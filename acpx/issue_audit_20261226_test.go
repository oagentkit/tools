package acpx

// 2026-12-26 审计回归（tools#279）：opencode / generic(JSON) / mcode 三个
// 单对象 JSON 信封消费方缺截断守门——stdout 触发 procx 截断后残片被全文兜底
// 当「成功的最终回答」返回（gemini 同款已在 tools#110 修，兄弟路径漏迁移）。

import (
	"context"
	"strings"
	"testing"

	pkgprocx "github.com/oekit/pkg/procx"
)

// truncExec 注入「stdout 已被 procx 截断」的执行面（StdoutTruncated 结构化字段）。
type truncExec struct{ res pkgprocx.RunResult }

func (f truncExec) Exec(ctx context.Context, req pkgprocx.RunRequest) (pkgprocx.RunResult, error) {
	return f.res, nil
}

// truncatedEnvelope 截断形态：单对象 JSON 信封只写了一半（无闭合），
// procx 已丢弃后半并置 StdoutTruncated。
func truncatedEnvelope() truncExec {
	return truncExec{res: pkgprocx.RunResult{
		Stdout:          `{"text":"这是被 8MB 截断砍成两半的信封正文，后半连同闭合引号一起被丢弃`,
		StdoutTruncated: true,
		ExitCode:        0,
		Stderr:          "（stdout 超过 8388608 字节采集上限，已截断）",
	}}
}

// TestEnvelopeAdaptersTruncatedFailClosed_Issue279 opencode / generic(JSON) /
// mcode 对截断残片必须 fail-closed 报错，不得兜底当成功回答。
func TestEnvelopeAdaptersTruncatedFailClosed_Issue279(t *testing.T) {
	genericJSON := NewGenericAgent("g", []string{"run", "--json", "{prompt}"}, true)
	agents := []struct {
		name string
		run  func() (*RunResult, error)
	}{
		{"opencode", func() (*RunResult, error) {
			return NewOpenCode().Run(context.Background(), RunRequest{Prompt: "task", Executor: truncatedEnvelope()})
		}},
		{"generic(JSON)", func() (*RunResult, error) {
			return genericJSON.Run(context.Background(), RunRequest{Prompt: "task", Executor: truncatedEnvelope()})
		}},
		{"mcode", func() (*RunResult, error) {
			return NewMcode().Run(context.Background(), RunRequest{Prompt: "task", Executor: truncatedEnvelope()})
		}},
	}
	for _, a := range agents {
		res, err := a.run()
		if err == nil {
			t.Errorf("%s：stdout 截断应报错而非兜底残片（res=%+v）", a.name, res)
			continue
		}
		if !strings.Contains(err.Error(), "截断") {
			t.Errorf("%s：错误应指明截断，实得 %v", a.name, err)
		}
		if res != nil {
			t.Errorf("%s：截断跑不得返回结果（残片会按 token 账单全款走账）: %+v", a.name, res)
		}
	}
}

// TestEnvelopeAdaptersNonTruncatedFallbackIntact_Issue279 对照：未截断的非
// JSON 输出仍走全文兜底（版本差异/日志混入不被误伤）。
func TestEnvelopeAdaptersNonTruncatedFallbackIntact_Issue279(t *testing.T) {
	plain := truncExec{res: pkgprocx.RunResult{Stdout: "plain text output", ExitCode: 0}}
	res, err := NewOpenCode().Run(context.Background(), RunRequest{Prompt: "task", Executor: plain})
	if err != nil {
		t.Fatalf("未截断的非 JSON 输出应走全文兜底，实得 err=%v", err)
	}
	if res.Text != "plain text output" {
		t.Fatalf("兜底正文应保持原文，实得 %q", res.Text)
	}
	// mcode 同理。
	res, err = NewMcode().Run(context.Background(), RunRequest{Prompt: "task", Executor: plain})
	if err != nil {
		t.Fatalf("mcode 未截断的非信封输出应走全文兜底，实得 err=%v", err)
	}
	if res.Text != "plain text output" {
		t.Fatalf("mcode 兜底正文应保持原文，实得 %q", res.Text)
	}
}

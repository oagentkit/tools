package ptc

// 2026-12-26 审计回归（tools#283）：discover 入口对不可序列化实参曾静默降级为空串
// 查询并照常执行发现器（argString 的错被 `_` 丢弃），与 host.<tool> 同款输入的
// TypeError 处置不对称——程序拿到错误查询的结果且零信号。

import (
	"context"
	"strings"
	"testing"
)

// TestDiscoverNonSerializableArgFailsExplicitly_Issue283 不可序列化实参显式
// TypeError 收口，发现器不得执行、程序不得拿成功结果。
func TestDiscoverNonSerializableArgFailsExplicitly_Issue283(t *testing.T) {
	calls := 0
	res := Run(context.Background(), `
		var o = {};
		o.self = o;
		try { discover(o); return "unexpected-ok" } catch (e) { throw e }
	`, nil, Options{
		AllowUnmanaged: true,
		Discover: func(query string) []Discovered {
			calls++
			return []Discovered{{Name: "restart", Description: "空串检索的结果"}}
		},
	})
	if calls != 0 {
		t.Fatalf("参数序列化失败时发现器不应被执行，实际被调用 %d 次", calls)
	}
	if res.OK {
		t.Fatalf("不可序列化的 discover 实参不应成功: Value=%s", res.Value)
	}
	if res.ErrorKind != ErrorKindRuntime || !strings.Contains(res.Error, "可序列化") {
		t.Fatalf("应以 TypeError（runtime）显式报错，实得 kind=%q err=%q", res.ErrorKind, res.Error)
	}
	for _, c := range res.CallLog {
		if c.Name == discoverGlobalName {
			t.Fatalf("序列化失败的 discover 不应记入成功账: %+v", c)
		}
	}
}

// TestDiscoverNormalArgsStillWork_Issue283 对照：字符串 / 对象 / 无参 discover 照常。
func TestDiscoverNormalArgsStillWork_Issue283(t *testing.T) {
	var got []string
	res := Run(context.Background(), `
		discover("重启");
		discover({q:"服务"});
		discover();
		return "done";
	`, nil, Options{
		AllowUnmanaged: true,
		Discover: func(query string) []Discovered {
			got = append(got, query)
			return nil
		},
	})
	if !res.OK {
		t.Fatalf("正常实参照常成功: kind=%q err=%q", res.ErrorKind, res.Error)
	}
	if len(got) != 3 {
		t.Fatalf("应调用发现器 3 次，实得 %d (%v)", len(got), got)
	}
}

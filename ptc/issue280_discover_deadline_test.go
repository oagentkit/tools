package ptc

// 2026-12-26 审计回归（tools#280）：墙钟闸打不断阻塞中的 Discoverer——发现器
// 签名无 ctx，同步直调把 Run 拖过 deadline 任意久，「deadline 到点=中断」在这条
// 路径结构性不可兑现。

import (
	"context"
	"testing"
	"time"
)

// TestDeadlineInterruptsBlockedDiscoverer_Issue280 墙钟到点即收口返回，不等
// 阻塞中的发现器；收口归 deadline 档。
func TestDeadlineInterruptsBlockedDiscoverer_Issue280(t *testing.T) {
	const deadline = 200 * time.Millisecond
	const blocks = 3 * time.Second

	started := time.Now()
	res := Run(context.Background(), `
		const r = discover("重启");
		return r;
	`, nil, Options{
		Timeout: deadline,
		Discover: func(query string) []Discovered {
			time.Sleep(blocks)
			return []Discovered{{Name: "restart"}}
		},
	})
	elapsed := time.Since(started)
	if elapsed >= blocks {
		t.Fatalf("墙钟闸打不断阻塞中的 Discoverer：deadline=%v 实际阻塞 %v", deadline, elapsed.Round(time.Millisecond))
	}
	if res.ErrorKind != ErrorKindDeadline {
		t.Fatalf("应在 deadline 到点收口（kind=deadline），实得 kind=%q err=%q elapsed=%v", res.ErrorKind, res.Error, elapsed.Round(time.Millisecond))
	}
}

// TestCtxCancelInterruptsBlockedDiscoverer_Issue280 调用方 ctx 取消同样打断
// 阻塞中的发现器。
func TestCtxCancelInterruptsBlockedDiscoverer_Issue280(t *testing.T) {
	const blocks = 3 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	started := time.Now()
	res := Run(ctx, `return discover("x");`, nil, Options{
		Timeout: 10 * time.Second,
		Discover: func(query string) []Discovered {
			time.Sleep(blocks)
			return nil
		},
	})
	elapsed := time.Since(started)
	if elapsed >= blocks {
		t.Fatalf("ctx 取消应打断阻塞中的 Discoverer：实际阻塞 %v", elapsed.Round(time.Millisecond))
	}
	if res.OK {
		t.Fatalf("ctx 取消后不应报成功: value=%q kind=%q", res.Value, res.ErrorKind)
	}
}

// TestDiscoverPanicStillHostPanic_Issue280 发现器 panic 的归因不变（host_panic）。
func TestDiscoverPanicStillHostPanic_Issue280(t *testing.T) {
	res := Run(context.Background(), `return discover("x");`, nil, Options{
		Timeout: 5 * time.Second,
		Discover: func(string) []Discovered {
			panic("发现器崩了")
		},
	})
	if res.OK {
		t.Fatalf("发现器 panic 不应成功: value=%q", res.Value)
	}
	if res.ErrorKind != ErrorKindHostPanic {
		t.Fatalf("发现器 panic 应归 host_panic，实得 kind=%q err=%q", res.ErrorKind, res.Error)
	}
}

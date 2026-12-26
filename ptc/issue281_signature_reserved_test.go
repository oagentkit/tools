package ptc

// 2026-12-26 审计回归（tools#281）：parseSignature 放行包装器保留标识符作形参名/函数名，
// 装配期不拒 ⇒ Run 期该绑定每次调用必炸（__ptcRaw 遮蔽原始函数；__ptcO 造自引用对象）。

import (
	"context"
	"errors"
	"testing"
)

// TestSignatureRejectsReservedWrapperIdents_Issue281 包装器保留标识符在装配期
// 以 binding_signature 拒绝，宿主 Call 根本不被触达。
func TestSignatureRejectsReservedWrapperIdents_Issue281(t *testing.T) {
	reserved := []string{
		"__ptcRaw", "__ptcO", "__ptcName", "__ptcLo", "__ptcHi", "__ptcAnything",
		"arguments", "undefined", "TypeError",
	}
	for _, name := range reserved {
		called := false
		res := Run(context.Background(), `return await host.t("hello");`,
			[]Binding{{Name: "t", Signature: "t(" + name + ")", Call: func(context.Context, string) (string, error) {
				called = true
				return "ok", nil
			}}},
			Options{AllowUnmanaged: true})
		if res.ErrorKind != ErrorKindBindingSignature {
			t.Errorf("形参 %q：应装配期拒为 binding_signature，实得 kind=%q err=%q", name, res.ErrorKind, res.Error)
		}
		if called {
			t.Errorf("形参 %q：装配期已拒，宿主 Call 不应被触达", name)
		}
		if _, err := parseSignature("t(" + name + ")"); !errors.Is(err, ErrInvalidSignature) {
			t.Errorf("parseSignature(t(%s)) 应返回 ErrInvalidSignature，实得 %v", name, err)
		}
	}
	// 函数名同样受保留字约束。
	if _, err := parseSignature("__ptcRaw(x)"); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("函数名 __ptcRaw 应被拒，实得 %v", err)
	}
}

// TestSignatureReservedControlNormalParamStillWorks_Issue281 对照：普通形参名
// 与可选形参照常挂载、调用成功。
func TestSignatureReservedControlNormalParamStillWorks_Issue281(t *testing.T) {
	called := false
	res := Run(context.Background(), `return await host.t("hello", 2);`,
		[]Binding{{
			Name: "t", Signature: "t(msg, count?)",
			Call: func(_ context.Context, args string) (string, error) {
				called = true
				return "got:" + args, nil
			},
		}},
		Options{AllowUnmanaged: true})
	if !res.OK || !called {
		t.Fatalf("普通形参名应正常：ok=%v called=%v kind=%q err=%q", res.OK, called, res.ErrorKind, res.Error)
	}
}

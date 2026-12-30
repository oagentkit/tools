package bashguard

// 启动文件写入判定面（tools#369）：写入目标为登录脚本（重定向 / tee 操作数）
// 时，被写入文本按 shell 文本再判一次——与 trap/alias 延迟派发同机制；
// 内容不可静态见证的写入按不可逆档确认。

import (
	"fmt"
	"path"
	"strings"

	mvdan "mvdan.cc/sh/v3/syntax"
)

// isStartupScriptPath 写入目标是否登录/启动脚本：用户启动文件（任意目录下
// 同名文件，覆盖 ~/.bashrc 与 /home/u/.bashrc 形态）与系统 profile。
func isStartupScriptPath(target string) bool {
	if target == "" {
		return false
	}
	clean := path.Clean(target)
	switch path.Base(clean) {
	case ".bashrc", ".bash_profile", ".bash_login", ".profile",
		".zshrc", ".zshenv", ".zprofile", ".zlogin":
		return true
	}
	switch clean {
	case "/etc/profile", "/etc/bash.bashrc", "/etc/bashrc",
		"/etc/zshrc", "/etc/zshenv", "/etc/zprofile":
		return true
	}
	return strings.HasPrefix(clean, "/etc/profile.d/")
}

// startupFileWriteScan 全 AST 的启动文件写入扫描：写重定向目标、非管道 tee
// 操作数与管道右段 tee 操作数指向启动文件时，对被写入文本按 shell 文本再判。
func (t *Table) startupFileWriteScan(f *mvdan.File, addRaw func(string), setReason func(string)) {
	if f == nil {
		return
	}
	pipeRHS := map[*mvdan.Stmt]bool{}
	mvdan.Walk(f, func(n mvdan.Node) bool {
		if bc, ok := n.(*mvdan.BinaryCmd); ok && (bc.Op == mvdan.Pipe || bc.Op == mvdan.PipeAll) && bc.Y != nil {
			pipeRHS[bc.Y] = true
		}
		return true
	})
	mvdan.Walk(f, func(n mvdan.Node) bool {
		stmt, ok := n.(*mvdan.Stmt)
		if !ok {
			return true
		}
		// 1) 写重定向到启动文件
		for _, r := range stmt.Redirs {
			if readRedirOps[r.Op] || r.Word == nil {
				continue
			}
			target, dyn := literalWord(r.Word)
			if dyn || !isStartupScriptPath(target) {
				continue
			}
			text, ok := staticStmtWriteOutput(stmt)
			if !ok {
				setReason(fmt.Sprintf("写入启动文件 %s 的内容不可静态见证（不可逆）", target))
				continue
			}
			if why := startupTextVerdict(target, text); why != "" {
				addRaw(text)
				setReason(why)
			}
		}
		// 2) tee 写启动文件（非管道右段；管道右段在下面的 BinaryCmd 扫描）
		if pipeRHS[stmt] {
			return true
		}
		call, ok := stmt.Cmd.(*mvdan.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		name, dyn := literalWord(call.Args[0])
		if dyn {
			return true
		}
		effBase, effArgs := t.effectiveInvocation(path.Base(name), literalArgs(call.Args[1:]))
		if effBase != "tee" {
			return true
		}
		target := startupTeeTarget(effArgs)
		if target == "" {
			return true
		}
		text, static, why := startupTeeStmtInput(stmt)
		if !static {
			if why == "" {
				why = fmt.Sprintf("tee 写入启动文件 %s 的内容不可静态见证（不可逆）", target)
			}
			setReason(why)
			return true
		}
		if w := startupTextVerdict(target, text); w != "" {
			addRaw(text)
			setReason(w)
		}
		return true
	})
	// 3) 管道右段 tee 写启动文件：左段字面 echo/printf 求静态输出再判
	mvdan.Walk(f, func(n mvdan.Node) bool {
		bc, ok := n.(*mvdan.BinaryCmd)
		if !ok || (bc.Op != mvdan.Pipe && bc.Op != mvdan.PipeAll) {
			return true
		}
		call, ok := bc.Y.Cmd.(*mvdan.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		name, dyn := literalWord(call.Args[0])
		if dyn {
			return true
		}
		effBase, effArgs := t.effectiveInvocation(path.Base(name), literalArgs(call.Args[1:]))
		if effBase != "tee" {
			return true
		}
		target := startupTeeTarget(effArgs)
		if target == "" {
			return true
		}
		text, ok := staticPipelineOutput(bc.X)
		if !ok {
			setReason(fmt.Sprintf("tee 写入启动文件 %s 的内容不可静态见证（不可逆）", target))
			return true
		}
		if why := startupTextVerdict(target, text); why != "" {
			addRaw(text)
			setReason(why)
		}
		return true
	})
}

// staticStmtWriteOutput 语句命令的静态输出文本（忽略写重定向本身）。
func staticStmtWriteOutput(stmt *mvdan.Stmt) (string, bool) {
	if stmt == nil {
		return "", false
	}
	call, ok := stmt.Cmd.(*mvdan.CallExpr)
	if !ok {
		return "", false
	}
	return staticCallOutput(call)
}

// startupTeeTarget tee 参数里是否有启动文件目标（任一操作数）。
func startupTeeTarget(args []string) string {
	for _, a := range args {
		if strings.HasPrefix(a, "-") && a != "-" {
			continue
		}
		if isStartupScriptPath(a) {
			return a
		}
	}
	return ""
}

// startupTeeStmtInput 非管道 tee 的输入来源：heredoc/here-string 体静态取文本；
// < 文件或无输入不可静态见证。
func startupTeeStmtInput(stmt *mvdan.Stmt) (text string, static bool, why string) {
	for _, r := range stmt.Redirs {
		switch r.Op {
		case mvdan.WordHdoc, mvdan.Hdoc, mvdan.DashHdoc:
			body := r.Hdoc
			if r.Op == mvdan.WordHdoc {
				body = r.Word
			}
			if body == nil {
				return "", false, ""
			}
			s, dyn := literalWord(body)
			if dyn {
				return "", false, ""
			}
			return s, true, ""
		case mvdan.RdrIn:
			return "", false, ""
		}
	}
	return "", false, ""
}

// startupTextVerdict 被写入启动文件的文本按 shell 文本再判（只看 Destructive，
// 与 trap/alias 延迟派发同口径：普通配置行不误伤）。
func startupTextVerdict(target, text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	if d := analyzePayload(text, nil); d.Destructive {
		return fmt.Sprintf("写入启动文件 %s 的文本按 shell 文本判出不可逆动作：%s", target, d.DestructiveReason)
	}
	return ""
}

// effectiveInvocation 剥掉已登记包装器与常见调度器（sudo/doas/command/exec/
// setsid）定位实际执行的内核命令与参数（tools#369 管道右段 sudo tee 等）。
func (t *Table) effectiveInvocation(base string, args []string) (string, []string) {
	for depth := 0; depth <= MaxDispatchDepth+2; depth++ {
		if pol, ok := t.Commands[base]; ok && pol.Wrapper {
			if base == "env" {
				args = expandEnvSplitString(args)
			}
			rest := stripWrapper(args, pol)
			if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
				return base, args
			}
			base = path.Base(rest[0])
			args = rest[1:]
			continue
		}
		switch base {
		case "sudo", "doas", "command", "exec", "setsid":
			i := 0
			for i < len(args) {
				a := args[i]
				if a == "--" {
					i++
					break
				}
				if !strings.HasPrefix(a, "-") || a == "-" {
					break
				}
				if dispatchOptionTakesValue(a) && i+1 < len(args) {
					i++
				}
				i++
			}
			if i >= len(args) {
				return base, nil
			}
			base = path.Base(args[i])
			args = args[i+1:]
			continue
		}
		return base, args
	}
	return base, args
}

// dispatchOptionTakesValue 调度器带值选项（保守枚举，值归属明确时跳过）。
func dispatchOptionTakesValue(opt string) bool {
	switch opt {
	case "-u", "-g", "-C", "-p", "-r", "-t", "-U", "-h", "-D", "-R", "-T", "-a",
		"--user", "--group", "--close-from", "--prompt", "--role", "--type",
		"--other-user", "--host", "--chdir", "--chroot", "--command-timeout",
		"--auth-type":
		return true
	}
	return false
}

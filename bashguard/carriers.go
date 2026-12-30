package bashguard

// 命令承载环境变量与 shell 逃逸类载体的判定（tools#350 #351）。
//
// #350：前导环境赋值（FOO=… cmd）与 git -c key=value 的字面值不是"数据"——
// git 的 GIT_SSH_COMMAND / GIT_EXTERNAL_DIFF / GIT_CONFIG_* 注入、less 的
// LESSOPEN/LESSCLOSE、man 的 PAGER/MANPAGER、shell 的 BASH_ENV/ENV 都会把值
// 交给 shell 执行。此前只读判定只拒动态赋值、字面值一概放过，内核子命令又在
// 只读表 ⇒ 整个调用判 ReadOnly=true（只读门直接放行）。
//
// #351：man -P/--pager、vi/vim/ex 的 -c/--cmd/-S、ed/ex/vim -es 经 stdin 的
// 命令流、make -f - 的 stdin makefile、BASH_ENV 载荷此前都不在判定面，全部落
// write 档。这里与 #347 同一机制：值按 shell 文本再判不可逆档，脚本源不可静态
// 见证的形态（stdin 命令流 / 包体来源不可见证）保守判不可逆。
//
// 纪律与包内一致：多报的代价只是多要一次确认，漏报的代价是命令真跑了。

import (
	"fmt"
	"path"
	"strings"

	mvdan "mvdan.cc/sh/v3/syntax"
)

// envCarrierKind 该命令的前置环境变量键是否承载 shell 命令/脚本，返回处置
// 形态："" 非载体；"value" 值按 shell 文本再判；"lessopen" 仅以 | 开头才是
// 管道预处理器；"scriptfile" 值是脚本文件路径（内容不可静态见证）。
func envCarrierKind(kernel, key string) (string, bool) {
	switch kernel {
	case "git":
		switch key {
		case "GIT_SSH_COMMAND", "GIT_SSH", "GIT_EXTERNAL_DIFF", "GIT_EDITOR",
			"GIT_SEQUENCE_EDITOR", "GIT_PAGER", "GIT_ASKPASS", "GIT_PROXY_COMMAND",
			"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "PAGER":
			return "value", true
		}
		if strings.HasPrefix(key, "GIT_CONFIG_KEY_") || strings.HasPrefix(key, "GIT_CONFIG_VALUE_") {
			return "value", true
		}
	case "less":
		switch key {
		case "LESSOPEN":
			return "lessopen", true
		case "LESSCLOSE":
			return "value", true
		}
	case "man":
		switch key {
		case "PAGER", "MANPAGER":
			return "value", true
		}
	case "sh", "bash", "zsh", "dash", "ksh":
		switch key {
		case "BASH_ENV", "ENV":
			return "scriptfile", true
		}
	}
	return "", false
}

// envCarrierKindAny 不带内核上下文的赋值（export/declare 声明子句与独立赋值
// 语句，tools#370）按键名归属任一内核载体：后续命令才消费该环境变量，这里
// 按最宽口径收进扫描面（多报的代价只是多一次确认）。
func envCarrierKindAny(key string) (string, bool) {
	for _, kernel := range []string{"git", "less", "man", "sh"} {
		if kind, ok := envCarrierKind(kernel, key); ok {
			return kind, true
		}
	}
	return "", false
}

// carrierShellPayload 从载体值取真正交给 shell 的命令文本：LESSOPEN 的管道
// 形式去掉前导 |；GIT_CONFIG_PARAMETERS 去掉 key= 前缀；其余值原样。
func carrierShellPayload(key, val string) string {
	switch key {
	case "LESSOPEN":
		return strings.TrimSpace(strings.TrimLeft(val, "|"))
	case "GIT_CONFIG_PARAMETERS":
		if i := strings.IndexByte(val, '='); i >= 0 {
			return strings.TrimSpace(strings.Trim(val[i+1:], "'\""))
		}
		return strings.TrimSpace(strings.Trim(val, "'\""))
	default:
		return val
	}
}

// carrierKernelName 剥掉已登记包装器（env/nice/nohup/time/timeout/stdbuf/
// command 等）定位内核命令名：GIT_SSH_COMMAND=… env git … 的载体归属内核 git。
func (t *Table) carrierKernelName(name string, args []string) string {
	cur := path.Base(name)
	curArgs := args
	for depth := 0; depth <= MaxDispatchDepth+2; depth++ {
		pol, ok := t.Commands[cur]
		if !ok || !pol.Wrapper || cur == "xargs" {
			return cur
		}
		rest := stripWrapper(curArgs, pol)
		if len(rest) == 0 {
			return cur
		}
		cur = path.Base(rest[0])
		curArgs = rest[1:]
	}
	return cur
}

// assignmentCarrierReadOnlyReason 前导赋值的只读判定（tools#350）：登记载体
// 键命中即非只读；通用兜底是字面值整体按 shell 文本再判命中不可逆档时同样
// 非只读（FOO='rm -rf /' 这类任意键载荷）。
func (t *Table) assignmentCarrierReadOnlyReason(kernel string, kernelArgs []string, assigns []*mvdan.Assign) string {
	if len(assigns) == 0 {
		return ""
	}
	k := t.carrierKernelName(kernel, kernelArgs)
	for _, a := range assigns {
		if a.Naked || a.Value == nil || a.Name == nil {
			continue
		}
		key := a.Name.Value
		val, dyn := literalWord(a.Value)
		if dyn || val == "" {
			continue // 动态赋值由 evalCall 的动态分支拒；空值不生效
		}
		if kind, ok := envCarrierKind(k, key); ok {
			if kind == "lessopen" && !strings.HasPrefix(val, "|") {
				continue
			}
			return fmt.Sprintf("前置赋值 %s 承载 shell 命令（%s 调用不得判只读）", key, kernel)
		}
		if d := analyzePayload(val, nil); d.Destructive {
			return fmt.Sprintf("前置赋值 %s 的值按 shell 文本判出不可逆动作：%s", key, d.DestructiveReason)
		}
	}
	return ""
}

// gitConfigArgReadOnlyReason git -c key=value 经 shell 执行的配置键（tools#350）：
// core.sshCommand / core.editor / core.pager / diff.external / alias.*=!… 等，
// 值按 git 配置载荷提取后命中即非只读（载荷不可逆另由不可逆面判）。
func gitConfigArgReadOnlyReason(name string, argv []string) string {
	if strings.ToLower(path.Base(name)) != "git" {
		return ""
	}
	if payloads := gitCommandPayloads(name, argv); len(payloads) > 0 {
		return fmt.Sprintf("git 参数携带 shell 执行配置（%q），不得判只读", payloads[0])
	}
	return ""
}

// carrierScan 全 AST 的命令承载环境赋值与 shell 逃逸载体扫描（tools#350 #351）：
// 返回全部按 shell 执行的内层命令文本（Decision.ShellPayloads，供 cmdpolicy
// 事实面消费）与不可逆判据。字面载荷按 shell 文本再判；脚本源不可静态见证的
// 形态（BASH_ENV / stdin 命令流 / 动态值）保守判不可逆。
func (t *Table) carrierScan(f *mvdan.File) (payloads []string, hit bool, reason string) {
	if f == nil {
		return nil, false, ""
	}
	setReason := func(why string) {
		if reason == "" {
			reason = why
		}
	}
	addPayload := func(label, text string) {
		if text == "" {
			return
		}
		payloads = append(payloads, text)
		if why := shellPayloadVerdict(label, text); why != "" {
			setReason(why)
		}
	}
	addRawPayload := func(text string) {
		if text != "" {
			payloads = append(payloads, text)
		}
	}
	mvdan.Walk(f, func(n mvdan.Node) bool {
		// tools#370：export/declare/typeset/readonly 声明子句里的赋值（mvdan 里是
		// DeclClause 而非 CallExpr 的前置赋值）与独立赋值语句（call.Args 为空的
		// Assigns）不在此前的赋值扫描面，导出后下一条命令仍会读它。
		if decl, ok := n.(*mvdan.DeclClause); ok {
			for _, a := range decl.Args {
				scanCarrierAssign(a, "导出赋值", "shell", envCarrierKindAny, &payloads, addPayload, setReason)
			}
			for _, a := range decl.Assigns {
				scanCarrierAssign(a, "前置赋值", "shell", envCarrierKindAny, &payloads, addPayload, setReason)
			}
			return true
		}
		call, ok := n.(*mvdan.CallExpr)
		if !ok {
			return true
		}
		if len(call.Args) == 0 {
			// 独立赋值语句（export PAGER; PAGER=...; man ls 的第二句）。
			for _, a := range call.Assigns {
				scanCarrierAssign(a, "赋值语句", "shell", envCarrierKindAny, &payloads, addPayload, setReason)
			}
			return true
		}
		name, dyn := literalWord(call.Args[0])
		if dyn {
			return true // 动态命令名由 destructiveScan 的 DynamicName 分支收口
		}
		args := make([]string, 0, len(call.Args)-1)
		for _, w := range call.Args[1:] {
			s, _ := literalWord(w)
			args = append(args, s)
		}
		base := path.Base(name)
		kernel := t.carrierKernelName(name, args)
		// 前置环境赋值载体
		for _, a := range call.Assigns {
			kindOf := func(key string) (string, bool) { return envCarrierKind(kernel, key) }
			scanCarrierAssign(a, "前置赋值", kernel, kindOf, &payloads, addPayload, setReason)
		}
		switch base {
		case "git":
			for _, p := range gitCommandPayloads(name, args) {
				addPayload("git 参数携带的命令", p)
			}
		case "man":
			for _, v := range collectFlagValues(args, []string{"-P", "--pager"}) {
				addPayload("man 的分页器命令", v)
			}
		case "vi", "vim", "view", "ex":
			for _, fv := range collectFlagValuePairs(args, []string{"-c", "--cmd"}) {
				if p := exShellEscapePayload(fv.value); p != "" {
					addPayload(fmt.Sprintf("%s 的 %s 命令", base, fv.flag), p)
				}
			}
			for _, fv := range collectFlagValuePairs(args, []string{"-S", "--source"}) {
				if p := exShellEscapePayload(fv.value); p != "" {
					addPayload(fmt.Sprintf("%s 的 %s 命令", base, fv.flag), p)
					continue
				}
				if strings.TrimSpace(fv.value) != "" {
					setReason(fmt.Sprintf("%s 的 %s 从文件读入 ex 脚本（脚本内容不可静态见证，不可逆）", base, fv.flag))
				}
			}
		}
		return true
	})
	t.pipeCommandStreamScan(f, addPayload, setReason)
	t.startupFileWriteScan(f, addRawPayload, setReason)
	return payloads, reason != "", reason
}

// scanCarrierAssign 单个赋值的载体扫描（前置赋值与声明/独立赋值共用一套判定，
// tools#350 #370）：命中载体键按 shell 命令载荷处理；任意键的字面值整体按
// shell 文本判出不可逆动作同样升档。
func scanCarrierAssign(a *mvdan.Assign, label, kernel string, kindOf func(string) (string, bool), payloads *[]string, addPayload func(label, text string), setReason func(string)) {
	if a == nil || a.Naked || a.Value == nil || a.Name == nil {
		return
	}
	key := a.Name.Value
	val, dynVal := literalWord(a.Value)
	kind, isCarrier := kindOf(key)
	if dynVal {
		if isCarrier {
			setReason(fmt.Sprintf("%s %s 含动态展开（脚本源不可静态见证，不可逆）", label, key))
		}
		return
	}
	if val == "" {
		return
	}
	if isCarrier {
		if kind == "lessopen" && !strings.HasPrefix(val, "|") {
			return
		}
		// 配置计数/键名只是元数据，载荷在 VALUE 项上（只读判定已由
		// assignmentCarrierReadOnlyReason 按载体键拒）。
		if key == "GIT_CONFIG_COUNT" || strings.HasPrefix(key, "GIT_CONFIG_KEY_") {
			return
		}
		if kind == "scriptfile" {
			setReason(fmt.Sprintf("%s %s 是 %s 的脚本源（脚本内容不可静态见证，不可逆）", label, key, kernel))
			return
		}
		addPayload(fmt.Sprintf("%s %s 的命令", label, key), carrierShellPayload(key, val))
		return
	}
	// 通用兜底：任意键的字面值整体按 shell 文本判出不可逆动作
	if d := analyzePayload(val, nil); d.Destructive {
		*payloads = append(*payloads, val)
		setReason(fmt.Sprintf("%s %s 的值按 shell 文本判出不可逆动作：%s", label, key, d.DestructiveReason))
	}
}

// flagValuePair 单个旗标及其值（保留旗标拼写用于归因）。
type flagValuePair struct {
	flag  string
	value string
}

// collectFlagValuePairs 收集 argv 中每个承载值的旗标出现（独立值、--flag=值、
// 短旗内联 -c值 三形态；同一旗标可出现多次）。
func collectFlagValuePairs(argv []string, flags []string) []flagValuePair {
	var out []flagValuePair
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		for _, f := range flags {
			switch {
			case a == f && i+1 < len(argv):
				out = append(out, flagValuePair{flag: f, value: argv[i+1]})
				i++
			case strings.HasPrefix(a, f+"="):
				out = append(out, flagValuePair{flag: f, value: strings.TrimPrefix(a, f+"=")})
			case len(f) == 2 && f[0] == '-' && f[1] != '-' && strings.HasPrefix(a, f) && len(a) > len(f):
				out = append(out, flagValuePair{flag: f, value: a[len(f):]})
			default:
				continue
			}
			break
		}
	}
	return out
}

// collectFlagValues collectFlagValuePairs 的值投影。
func collectFlagValues(argv []string, flags []string) []string {
	pairs := collectFlagValuePairs(argv, flags)
	out := make([]string, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, p.value)
	}
	return out
}

// exShellEscapePayload ex 命令串里的 shell 逃逸（!cmd / :!cmd）：返回交给 shell
// 的命令文本；非 shell 逃逸返回空串（如 qa! / wq / set …）。
func exShellEscapePayload(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	cmd = strings.TrimSpace(strings.TrimPrefix(cmd, ":"))
	if !strings.HasPrefix(cmd, "!") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(cmd, "!"))
}

// pipeCommandStreamScan 管道 stdin 命令流/makefile 载体（tools#351）：右段是
// ed / ex / vi-vim ex 模式（stdin 是 ex 命令流）或 make -f -（stdin 是
// makefile）时，左段字面 echo/printf 输出静态取文本判 shell 逃逸与配方；
// 左段不可静态求得 ⇒ 脚本源不可静态见证，保守判不可逆。
func (t *Table) pipeCommandStreamScan(f *mvdan.File, addPayload func(label, text string), setReason func(string)) {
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
		args := make([]string, 0, len(call.Args)-1)
		for _, w := range call.Args[1:] {
			s, _ := literalWord(w)
			args = append(args, s)
		}
		base := path.Base(name)
		switch {
		case isExStdinStream(base, args):
			text, ok := staticPipelineOutput(bc.X)
			if !ok {
				setReason(fmt.Sprintf("%s 从 stdin 读命令流（脚本源不可静态见证，不可逆）", base))
				return true
			}
			for _, p := range exStreamShellPayloads(text, base == "ed") {
				addPayload(base+" 的 stdin 命令流", p)
			}
		case base == "make" && makeReadsStdinMakefile(args):
			text, ok := staticPipelineOutput(bc.X)
			if !ok {
				setReason("make -f - 从 stdin 读 makefile（脚本源不可静态见证，不可逆）")
				return true
			}
			for _, r := range makefileRecipePayloads(text) {
				addPayload("make 的 stdin 配方", r)
			}
		default:
			// tools#371：解释器族 / awk -f - / sed -f - / at / batch / crontab -
			// 处在管道右段时 stdin 即脚本源。左段字面可静态求得就取文本按消费者
			// 语种再判；不可静态求得即按脚本源不可见证保守判不可逆。
			effBase, effArgs := t.effectiveInvocation(base, args)
			kind := t.pipeStdinScriptKind(effBase, effArgs)
			if kind == "" {
				return true
			}
			text, ok := staticPipelineOutput(bc.X)
			if !ok {
				setReason(fmt.Sprintf("%s 从 stdin 读入脚本文本（脚本源不可静态见证，不可逆）", effBase))
				return true
			}
			if why := t.pipeStdinConsumerVerdict(kind, effBase, text); why != "" {
				setReason(why)
				addPayload(effBase+" 的 stdin 脚本", text)
			}
		}
		return true
	})
}

// isExStdinStream 右段命令是否从 stdin 读 ex 命令流：ed 恒是；ex 恒是；
// vi/vim/view 仅 ex/silent 模式旗（-e / -es / -s）下从 stdin 读 ex 命令。
func isExStdinStream(base string, args []string) bool {
	switch base {
	case "ed", "ex":
		return true
	case "vi", "vim", "view":
		for _, a := range args {
			if len(a) < 2 || a[0] != '-' || strings.HasPrefix(a, "--") {
				continue
			}
			if strings.ContainsAny(a[1:], "es") {
				return true
			}
		}
	}
	return false
}

// exStreamShellPayloads 从 ex/ed 命令流文本提取 shell 逃逸载荷（行首 ! 或 :!）。
func exStreamShellPayloads(text string, ed bool) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !ed {
			line = strings.TrimSpace(strings.TrimPrefix(line, ":"))
		}
		if strings.HasPrefix(line, "!") {
			if p := strings.TrimSpace(strings.TrimPrefix(line, "!")); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// makeReadsStdinMakefile make 是否从 stdin 读 makefile（-f - / -f /dev/stdin /
// --file=- 等形态）。
func makeReadsStdinMakefile(args []string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-f", "--file", "--makefile":
			if i+1 < len(args) {
				next := args[i+1]
				if next == "-" || next == "/dev/stdin" {
					return true
				}
				i++
			}
		case "-f-", "-f/dev/stdin", "--file=-", "--file=/dev/stdin", "--makefile=-":
			return true
		}
	}
	return false
}

// makefileRecipePayloads 从 makefile 文本提取配方命令行：制表符缩进行整行是配方；
// 规则行的 "目标: 依赖 ; 配方" 取分号之后。
func makefileRecipePayloads(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "\t") {
			if r := strings.TrimSpace(line[1:]); r != "" {
				out = append(out, r)
			}
			continue
		}
		colon := strings.IndexByte(line, ':')
		semi := strings.IndexByte(line, ';')
		if colon >= 0 && semi > colon {
			if r := strings.TrimSpace(line[semi+1:]); r != "" {
				out = append(out, r)
			}
		}
	}
	return out
}

// staticPipelineOutput 管道左段若是字面 echo/printf 求其静态输出文本。
func staticPipelineOutput(st *mvdan.Stmt) (string, bool) {
	if st == nil {
		return "", false
	}
	return staticStmtOutput(st)
}

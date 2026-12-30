package bashguard

// 不可逆判定增强（tools#341–#349）：脚本送达 shell 的包装器剥壳、文件/stdin
// 脚本源、延迟派发机制（trap/alias/source）、解释器自派发与值旗命令串、git
// 参数携带命令、shell 函数定义+调用的实参代入。与 destructive.go 同一条
// 保守纪律：多报的代价只是多要一次确认，漏报的代价是命令真跑了。

import (
	"fmt"
	"path"
	"strings"

	mvdan "mvdan.cc/sh/v3/syntax"
)

// deliveryWord 判定面用的词事实：字面文本 + 动态标记。
type deliveryWord struct {
	w             *mvdan.Word
	text          string
	dyn           bool
	dynamicSource bool
	dynamicPart   bool
}

func makeDeliveryWords(ws []*mvdan.Word) []deliveryWord {
	out := make([]deliveryWord, 0, len(ws))
	for _, w := range ws {
		s, dyn := literalWord(w)
		out = append(out, deliveryWord{
			w:             w,
			text:          s,
			dyn:           dyn,
			dynamicSource: wordHasDynamicSource(w),
			dynamicPart:   wordHasDynamicPart(w),
		})
	}
	return out
}

func deliveryTexts(ws []deliveryWord) []string {
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		out = append(out, w.text)
	}
	return out
}

// stripWrapperDeliveryWords 与 stripWrapper 同口径的 word 版本：剥 KEY=VAL、
// 包装已登记安全旗（含值旗吃参）与 ConsumeBare 个裸操作数。
func stripWrapperDeliveryWords(words []deliveryWord, pol Policy) []deliveryWord {
	rest := words
	for len(rest) > 0 {
		a := rest[0]
		if a.dyn {
			break
		}
		if strings.Contains(a.text, "=") && !strings.HasPrefix(a.text, "-") {
			rest = rest[1:]
			continue
		}
		if kind, ok := pol.SafeFlags[a.text]; ok {
			rest = rest[1:]
			hasNext := len(rest) > 0
			next := ""
			if hasNext {
				next = rest[0].text
			}
			if valueFlagEats(kind, a.text, next, hasNext) {
				rest = rest[1:]
			}
			continue
		}
		break
	}
	for i := 0; i < pol.ConsumeBare && len(rest) > 0 && !strings.HasPrefix(rest[0].text, "-"); i++ {
		rest = rest[1:]
	}
	return rest
}

// shellDeliveryFlags 本判定面的 shell 派发器识别：取不可逆表里登记 -c
// （InnerFlagValue）且不兼有其它内层定位语义的族（sh/bash/zsh/dash/ksh 与
// 宿主同形规则）。su 也登记了 -c 但兼有登录尾段 InnerAfterOperand——它是
// 切用户包装不是脚本派发器（su root 不得被当成脚本文件送达）。
func (t *Table) shellDeliveryFlags(name string) ([]string, bool) {
	flags, ok := t.shellDashCFlags(name)
	if !ok {
		return nil, false
	}
	rule, ok := t.destructiveRule(name)
	if !ok {
		return nil, false
	}
	for _, r := range rule.InnerCmd {
		if r.Loc != InnerFlagValue {
			return nil, false
		}
	}
	return flags, true
}

// deliveryShell 定位一次调用里真正接收脚本的 shell 派发器（tools#341）：
// 已登记包装器（env/nohup/timeout/nice/command/stdbuf 等）剥壳后递归；未登记
// 调度器（sudo/exec/setsid/flock/arch 等）按 kernelScan 同纪律扫参数 token。
// xargs 不是脚本送达（stdin 是词表不是脚本），显式排除。
func (t *Table) deliveryShell(words []deliveryWord) (string, []deliveryWord, bool) {
	return t.deliveryShellDepth(words, 0)
}

func (t *Table) deliveryShellDepth(words []deliveryWord, depth int) (string, []deliveryWord, bool) {
	if depth > MaxDispatchDepth+2 || len(words) == 0 {
		return "", nil, false
	}
	first := words[0]
	if first.dyn {
		return "", nil, false
	}
	name := first.text
	if _, isShell := t.shellDeliveryFlags(name); isShell {
		return name, words[1:], true
	}
	if pol, ok := t.Commands[name]; ok {
		if !pol.Wrapper || name == "xargs" {
			return "", nil, false
		}
		rest := stripWrapperDeliveryWords(words[1:], pol)
		if len(rest) == 0 {
			return "", nil, false
		}
		if rest[0].dyn || !strings.HasPrefix(rest[0].text, "-") {
			return t.deliveryShellDepth(rest, depth+1)
		}
		return t.scanDeliveryShell(rest, depth+1)
	}
	// 未登记调度器：按 kernelScan 纪律扫参数 token，命中 shell 派发器即取其后
	return t.scanDeliveryShell(words[1:], depth+1)
}

func (t *Table) scanDeliveryShell(words []deliveryWord, depth int) (string, []deliveryWord, bool) {
	if depth > MaxDispatchDepth+2 {
		return "", nil, false
	}
	for i, w := range words {
		if w.dyn || w.text == "" || strings.HasPrefix(w.text, "-") {
			continue
		}
		if w.text == "xargs" {
			return "", nil, false
		}
		if _, isShell := t.shellDeliveryFlags(w.text); isShell {
			return w.text, words[i+1:], true
		}
		if pol, ok := t.Commands[w.text]; ok && pol.Wrapper {
			if s, a, ok := t.deliveryShellDepth(words[i:], depth+1); ok {
				return s, a, true
			}
			continue
		}
	}
	return "", nil, false
}

// hasScriptOperand shell 派发器参数里是否有非 flag 操作数（脚本文件、
// /dev/stdin、/dev/fd/N、位置操作数等，tools#343）：脚本源不可静态见证。
// bash -s 只有 flag 不算操作数；单独的 "-" 是 stdin 脚本标记，算操作数。
func hasScriptOperand(words []deliveryWord) bool {
	for _, w := range words {
		if w.dyn {
			return true
		}
		t := w.text
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "-") && t != "-" {
			continue
		}
		return true
	}
	return false
}

// dynamicDashCPayloadWords shell -c 旗值是动态词时脚本源不可静态见证。
func dynamicDashCPayloadWords(name string, words []deliveryWord) string {
	for i, w := range words {
		tok := w.text
		if w.dyn {
			continue
		}
		isC := tok == "-c" || tok == "--command" || strings.HasPrefix(tok, "--command=")
		if !isC && len(tok) > 2 && tok[0] == '-' && tok[1] != '-' && strings.ContainsRune(tok[1:], 'c') {
			isC = true
		}
		if !isC {
			continue
		}
		if strings.HasPrefix(tok, "--command=") {
			if w.dynamicPart {
				return fmt.Sprintf("%s 的 -c 旗值含动态展开（脚本源不可静态见证，不可逆）", name)
			}
			continue
		}
		if i+1 < len(words) && words[i+1].dynamicPart {
			return fmt.Sprintf("%s 的 -c 旗值含动态展开（脚本源不可静态见证，不可逆）", name)
		}
	}
	return ""
}

// stmtDeliveryVerdict 单条语句的脚本送达/延迟派发判定（tools#332/#341/
// #343/#345/#347/#349）：scriptDeliveryVerdict 在 AST 上逐语句调用。
func (t *Table) stmtDeliveryVerdict(stmt *mvdan.Stmt, call *mvdan.CallExpr, pipeRHS bool) (bool, string) {
	if len(call.Args) == 0 {
		return false, ""
	}
	// 前导环境赋值 GIT_EDITOR=… / EDITOR=… / VISUAL=… 只对 git 调用语句生效
	if hit, why := t.gitEnvAssignmentVerdict(call); hit {
		return true, why
	}
	name, dyn := literalWord(call.Args[0])
	if dyn {
		return false, "" // 动态命令名由 destructiveScan 的 DynamicName 分支保守判
	}
	if hit, why := t.evalDynamicOperandVerdict(name, call); hit {
		return true, why
	}
	if hit, why := t.delayedDispatchVerdict(name, call); hit {
		return true, why
	}
	if hit, why := t.stdinScriptConsumerVerdict(name, call, stmt, pipeRHS); hit {
		return true, why
	}
	words := makeDeliveryWords(call.Args)
	shellName, shellArgs, isShell := t.deliveryShell(words)
	if !isShell {
		return false, ""
	}
	argv := deliveryTexts(shellArgs)
	flags, _ := t.shellDeliveryFlags(shellName)
	if _, _, hasC := innerFlagValue(argv, flags); hasC {
		if why := dynamicDashCPayloadWords(shellName, shellArgs); why != "" {
			return true, why
		}
		return false, ""
	}
	for _, a := range shellArgs {
		if a.dynamicSource {
			return true, fmt.Sprintf("%s 的参数含进程替换/命令替换（脚本源不可静态见证，不可逆）", shellName)
		}
	}
	if hasScriptOperand(shellArgs) {
		return true, fmt.Sprintf("%s 以文件/stdin 操作数送脚本（脚本源不可静态见证，不可逆）", shellName)
	}
	for _, r := range stmt.Redirs {
		switch r.Op {
		case mvdan.WordHdoc:
			if hit, why := t.scriptBodyVerdict(shellName, "<<<", r.Word); hit {
				return true, why
			}
		case mvdan.Hdoc, mvdan.DashHdoc:
			if hit, why := t.scriptBodyVerdict(shellName, "<<", r.Hdoc); hit {
				return true, why
			}
		case mvdan.RdrIn:
			return true, fmt.Sprintf("%s 的 stdin 重定向到脚本源（脚本内容不可静态见证，不可逆）", shellName)
		}
	}
	return false, ""
}

// gitEnvAssignmentVerdict git 前导编辑器赋值（GIT_EDITOR/EDITOR/VISUAL/
// GIT_SEQUENCE_EDITOR）的字面值按 shell 文本再判（tools#347）。只对 git 语句
// 生效，避免把无关命令的环境赋值拉进来。
func (t *Table) gitEnvAssignmentVerdict(call *mvdan.CallExpr) (bool, string) {
	if len(call.Args) == 0 || len(call.Assigns) == 0 {
		return false, ""
	}
	name, dyn := literalWord(call.Args[0])
	if dyn || path.Base(name) != "git" {
		return false, ""
	}
	for _, a := range call.Assigns {
		if a.Naked || a.Value == nil {
			continue
		}
		key := a.Name.Value
		switch key {
		case "GIT_EDITOR", "EDITOR", "VISUAL", "GIT_SEQUENCE_EDITOR":
		default:
			continue
		}
		if wordHasDynamicPart(a.Value) {
			return true, fmt.Sprintf("%s 的编辑器命令含动态展开（脚本源不可静态见证，不可逆）", key)
		}
		val, dyn := literalWord(a.Value)
		if dyn {
			return true, fmt.Sprintf("%s 的编辑器命令不可静态判定（不可逆）", key)
		}
		if d := Analyze(val, t); d.Destructive {
			return true, fmt.Sprintf("%s 的编辑器命令不可逆：%s", key, d.DestructiveReason)
		}
	}
	return false, ""
}

// delayedDispatchVerdict 脚本内延迟派发机制（tools#349）：trap 动作串、
// alias 定义体与 . / source 的操作数按脚本来源判定。
func (t *Table) delayedDispatchVerdict(name string, call *mvdan.CallExpr) (bool, string) {
	switch path.Base(name) {
	case "trap":
		return t.trapVerdict(name, call)
	case "alias":
		return t.aliasVerdict(name, call)
	case ".", "source":
		return t.sourceVerdict(path.Base(name), call)
	}
	return false, ""
}

func (t *Table) trapVerdict(name string, call *mvdan.CallExpr) (bool, string) {
	words := makeDeliveryWords(call.Args[1:])
	i := 0
	for i < len(words) {
		w := words[i]
		if !w.dyn && w.text == "--" {
			i++
			continue
		}
		if !w.dyn && w.text == "-" {
			return false, "" // trap - 复位，无动作
		}
		if !w.dyn && strings.HasPrefix(w.text, "-") && w.text != "-" {
			i++
			continue
		}
		break
	}
	if i >= len(words) {
		return false, ""
	}
	w := words[i]
	if w.dynamicPart || w.dyn {
		return true, fmt.Sprintf("%s 的动作串含动态展开（脚本源不可静态见证，不可逆）", name)
	}
	if d := Analyze(w.text, t); d.Destructive {
		return true, fmt.Sprintf("%s 的动作串不可逆：%s", name, d.DestructiveReason)
	}
	return false, ""
}

func (t *Table) aliasVerdict(name string, call *mvdan.CallExpr) (bool, string) {
	for _, w := range makeDeliveryWords(call.Args[1:]) {
		if w.dyn {
			if w.dynamicPart {
				return true, fmt.Sprintf("%s 定义的命令体含动态展开（脚本源不可静态见证，不可逆）", name)
			}
			continue
		}
		if w.text == "--" || strings.HasPrefix(w.text, "-") {
			continue
		}
		eq := strings.IndexByte(w.text, '=')
		if eq < 0 {
			continue
		}
		body := w.text[eq+1:]
		if body == "" {
			continue
		}
		if d := Analyze(body, t); d.Destructive {
			return true, fmt.Sprintf("%s 的命令体不可逆：%s", name, d.DestructiveReason)
		}
	}
	return false, ""
}

func (t *Table) sourceVerdict(name string, call *mvdan.CallExpr) (bool, string) {
	words := makeDeliveryWords(call.Args[1:])
	if len(words) == 0 {
		return false, ""
	}
	if hit, why := t.sourceOperandVerdict(name, words[0]); hit {
		return true, why
	}
	return false, ""
}

func (t *Table) sourceOperandVerdict(name string, w deliveryWord) (bool, string) {
	if stmts, isSubst := extractSubstFromWord(w.w); isSubst {
		if text, ok := substStaticScript(stmts); ok {
			if d := Analyze(text, t); d.Destructive {
				return true, fmt.Sprintf("%s 的进程替换脚本不可逆：%s", name, d.DestructiveReason)
			}
			return false, ""
		}
		return true, fmt.Sprintf("%s 的操作数含进程替换/命令替换（脚本源不可静态见证，不可逆）", name)
	}
	if w.dyn || w.dynamicPart {
		return true, fmt.Sprintf("%s 的操作数含动态展开（脚本源不可静态见证，不可逆）", name)
	}
	return true, fmt.Sprintf("%s 从文件读入脚本（脚本内容不可静态见证，不可逆）", name)
}

// extractSubstFromWord 取纯进程替换 / 命令替换词（含双引号包裹的单替换）的
// 内层语句；混合字面+替换词返回 false（按动态保守处理）。
func extractSubstFromWord(w *mvdan.Word) ([]*mvdan.Stmt, bool) {
	if w == nil || len(w.Parts) != 1 {
		return nil, false
	}
	switch p := w.Parts[0].(type) {
	case *mvdan.ProcSubst:
		return p.Stmts, true
	case *mvdan.CmdSubst:
		return p.Stmts, true
	case *mvdan.DblQuoted:
		if len(p.Parts) != 1 {
			return nil, false
		}
		switch ip := p.Parts[0].(type) {
		case *mvdan.CmdSubst:
			return ip.Stmts, true
		case *mvdan.ProcSubst:
			return ip.Stmts, true
		}
	}
	return nil, false
}

// substStaticScript 尝试把进程替换/命令替换里的生产者静态求值成脚本文本：
// 只支持单条字面 echo/printf；其余返回 ok=false（按不可静态见证保守处理）。
func substStaticScript(stmts []*mvdan.Stmt) (string, bool) {
	if len(stmts) != 1 {
		return "", false
	}
	return staticStmtOutput(stmts[0])
}

// staticStmtOutput 单条字面 echo/printf 语句的静态输出文本（管道左段命令流
// 载体也复用，tools#351）。
func staticStmtOutput(st *mvdan.Stmt) (string, bool) {
	if st == nil || len(st.Redirs) > 0 {
		return "", false
	}
	call, ok := st.Cmd.(*mvdan.CallExpr)
	if !ok {
		return "", false
	}
	return staticCallOutput(call)
}

// staticCallOutput 单个字面 echo/printf 调用的静态输出文本（不含重定向检查：
// 启动文件写重定向场景要忽略写目标本身，tools#369 复用）。
func staticCallOutput(call *mvdan.CallExpr) (string, bool) {
	if call == nil || len(call.Args) == 0 {
		return "", false
	}
	name, dyn := literalWord(call.Args[0])
	if dyn {
		return "", false
	}
	var args []string
	for _, w := range call.Args[1:] {
		s, dyn := literalWord(w)
		if dyn {
			return "", false
		}
		args = append(args, s)
	}
	switch path.Base(name) {
	case "echo":
		// 跳过常见 echo 开关；其余参数按空格拼接（echo 的输出即脚本文本）。
		for len(args) > 0 && strings.HasPrefix(args[0], "-") && args[0] != "-" {
			args = args[1:]
		}
		return strings.Join(args, " "), true
	case "printf":
		return printfStaticOutput(args)
	}
	return "", false
}

func printfStaticOutput(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	format := args[0]
	if !strings.Contains(format, "%") {
		return decodePrintfEscapes(format), true
	}
	if (format == "%s" || format == "%s\n") && len(args) == 2 {
		return args[1], true
	}
	return "", false
}

// decodePrintfEscapes 解 printf 格式串里的常见反斜杠转义（\n / \t / \r / \\）。
// shell 单引号里字面保存的 \n 交给 printf 后输出的是换行——stdin 命令流载体
// （printf '!cmd\nq\n' | ed）的静态求值必须按真实输出分行，否则载荷整串不拆行。
func decodePrintfEscapes(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch c := s[i]; c {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'a':
			b.WriteByte('\a')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'v':
			b.WriteByte('\v')
		case '\\':
			b.WriteByte('\\')
		default:
			b.WriteByte('\\')
			b.WriteByte(c)
		}
	}
	return b.String()
}

// stdinScriptConsumerVerdict 解释器 / stdin 收脚本的调度入口（tools#343
// 补充、#345 stdin 脚本体、#371 词表补齐）：脚本文本不可静态核对。
func (t *Table) stdinScriptConsumerVerdict(name string, call *mvdan.CallExpr, stmt *mvdan.Stmt, pipeRHS bool) (bool, string) {
	base := strings.ToLower(path.Base(name))
	fam := interpreterFamily(base)
	if fam == "awk" || fam == "sed" {
		// tools#371：awk -f -/--file=/dev/stdin 与 sed -f - 等从 stdin 读脚本的
		// 形态不再整族排除。管道右段由 pipeCommandStreamScan 判（静态可求则按
		// 内容再判，不可求按不可逆），此处只处理重定向/裸 stdin 来源。
		readsStdin := (fam == "awk" && awkReadsProgramFromStdin(literalArgs(call.Args[1:]))) ||
			(fam == "sed" && sedReadsScriptFromStdin(literalArgs(call.Args[1:])))
		if !readsStdin || pipeRHS {
			return false, ""
		}
		return t.stdinProgramConsumerVerdict(name, stmt, fam)
	}
	if fam != "" {
		args := makeDeliveryWords(call.Args[1:])
		if why := interpreterInlinePayloadReason(fam, args); why != "" {
			return true, why
		}
		if interpreterHasScriptFileOperand(args) {
			return false, ""
		}
		for _, r := range stmt.Redirs {
			switch r.Op {
			case mvdan.Hdoc, mvdan.DashHdoc, mvdan.WordHdoc:
				return true, fmt.Sprintf("%s 从 stdin 读入脚本文本（不可静态核对，按不可逆档确认）", name)
			case mvdan.RdrIn:
				return true, fmt.Sprintf("%s 的 stdin 重定向到脚本源（不可静态核对，不可逆）", name)
			}
		}
		return false, ""
	}
	isConsumer := base == "at" || base == "batch"
	if base == "crontab" {
		for _, w := range makeDeliveryWords(call.Args[1:]) {
			if !w.dyn && w.text == "-" {
				isConsumer = true
				break
			}
		}
	}
	if !isConsumer {
		return false, ""
	}
	for _, r := range stmt.Redirs {
		switch r.Op {
		case mvdan.WordHdoc:
			if hit, why := t.scriptBodyVerdict(name, "<<<", r.Word); hit {
				return true, why
			}
		case mvdan.Hdoc, mvdan.DashHdoc:
			if hit, why := t.scriptBodyVerdict(name, "<<", r.Hdoc); hit {
				return true, why
			}
		case mvdan.RdrIn:
			return true, fmt.Sprintf("%s 的 stdin 来自重定向脚本源（脚本内容不可静态见证，不可逆）", name)
		}
	}
	return false, ""
}

// deliveryShellTokensVerdict find -exec 载荷段的脚本送达判定（tools#343）：
// 裸 shell 载荷带脚本文件操作数/位置操作数（find -exec bash {}）按不可静态
// 见证升档；-c 载荷由既有 kernelScan/remoteExecScan 判。
func (t *Table) deliveryShellTokensVerdict(argv []string) (bool, string) {
	words := make([]deliveryWord, 0, len(argv))
	for _, a := range argv {
		words = append(words, deliveryWord{text: a})
	}
	shellName, shellArgs, ok := t.deliveryShell(words)
	if !ok {
		return false, ""
	}
	flags, _ := t.shellDeliveryFlags(shellName)
	if _, _, hasC := innerFlagValue(deliveryTexts(shellArgs), flags); hasC {
		return false, ""
	}
	if hasScriptOperand(shellArgs) {
		return true, fmt.Sprintf("%s 以文件/位置操作数送脚本（脚本源不可静态见证，不可逆）", shellName)
	}
	return false, ""
}

// interpreterFamily 解释器族名归一（对齐 guardx/permgate interpreterFamily）：
// 版本后缀归一（python3.11 / lua5.4），未知返回空串。
func interpreterFamily(name string) string {
	switch {
	case name == "python" || name == "python2" || name == "python3" ||
		strings.HasPrefix(name, "python2.") || strings.HasPrefix(name, "python3."):
		return "python"
	case name == "perl":
		return "perl"
	case name == "ruby":
		return "ruby"
	case name == "node" || name == "nodejs":
		return "node"
	case name == "php":
		return "php"
	case name == "lua" || name == "luajit" || strings.HasPrefix(name, "lua5") || strings.HasPrefix(name, "lua-"):
		return "lua"
	case name == "awk" || name == "gawk" || name == "mawk" || name == "nawk":
		return "awk"
	case name == "sed" || name == "gsed":
		return "sed"
	case name == "tclsh" || name == "tcl" || name == "wish" ||
		strings.HasPrefix(name, "tclsh") || strings.HasPrefix(name, "wish"):
		return "tcl"
	case name == "gdb":
		return "gdb"
	case name == "lldb":
		return "lldb"
	case name == "dc":
		return "dc"
	}
	return ""
}

// interpreterInlinePayloadReason 解释器内联代码旗标（python -c / perl -e /
// ruby -e / node -e/-p / php -r / lua -e 与长形 --eval/--command/--print）
// 载荷是代码文本不可静态核对（tools#345，对齐 guardx#370/#372 fail-closed）。
func interpreterInlinePayloadReason(fam string, args []deliveryWord) string {
	if fam == "" || fam == "awk" {
		return ""
	}
	for _, w := range args {
		if w.dyn {
			// 旗词本身动态：无法确定是否 inline code，保守跳过由别面处理
			continue
		}
		tok := w.text
		if tok == "" {
			continue
		}
		if tok == "--" {
			break
		}
		if strings.HasPrefix(tok, "--") {
			base := strings.ToLower(tok)
			if i := strings.IndexByte(base, '='); i >= 0 {
				base = base[:i]
			}
			switch base {
			case "--eval", "--command", "--print":
				return fmt.Sprintf("%s 的内联代码载荷不可静态核对（按不可逆档确认）", fam)
			}
			continue
		}
		if !strings.HasPrefix(tok, "-") || len(tok) < 2 {
			break // 首个非旗操作数（脚本文件）之后不再有内联代码旗标
		}
		if shortFlagHasInterpreterPayload(fam, tok[1:]) {
			return fmt.Sprintf("%s 的内联代码载荷不可静态核对（按不可逆档确认）", fam)
		}
	}
	return ""
}

func shortFlagHasInterpreterPayload(fam, body string) bool {
	if body == "" {
		return false
	}
	isAlpha := func(s string) bool {
		for i := 0; i < len(s); i++ {
			c := s[i]
			isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
			if !isLetter {
				return false
			}
		}
		return true
	}
	letter := func(ch byte) bool {
		if strings.HasPrefix(body, string(ch)) {
			return true
		}
		return isAlpha(body) && strings.IndexByte(body, ch) >= 0
	}
	switch fam {
	case "python":
		return letter('c')
	case "perl":
		return letter('e') || letter('E')
	case "ruby", "lua":
		return letter('e')
	case "node":
		return letter('e') || letter('p')
	case "php":
		return letter('r')
	}
	return false
}

// interpreterHasScriptFileOperand 解释器参数里是否指定了脚本文件操作数；
// 单独的 "-" 是 stdin 脚本标记（不是文件）。
func interpreterHasScriptFileOperand(args []deliveryWord) bool {
	for _, w := range args {
		if w.dyn {
			return true
		}
		a := w.text
		if a == "" || a == "-" || strings.HasPrefix(a, "-") {
			continue
		}
		return true
	}
	return false
}

// awkProgramSelfDispatch awk 程序文本含 system( 或命令管线 |（tools#345，
// 对齐 guardx#372）；-f 脚本文件形态不在此列。
func awkProgramSelfDispatch(argv []string) bool {
	for i := 0; i < len(argv); i++ {
		w := argv[i]
		if w == "--" {
			continue
		}
		if strings.HasPrefix(w, "-") && len(w) > 1 {
			switch w[1] {
			case 'f':
				return false
			case 'F', 'v':
				if len(w) == 2 && i+1 < len(argv) {
					i++
				}
			}
			continue
		}
		return awkProgramSpawns(w)
	}
	return false
}

func awkProgramSpawns(prog string) bool {
	if strings.Contains(prog, "|") {
		return true
	}
	const kw = "system"
	for i := 0; ; {
		k := strings.Index(prog[i:], kw)
		if k < 0 {
			return false
		}
		j := i + k + len(kw)
		for j < len(prog) && (prog[j] == ' ' || prog[j] == '\t') {
			j++
		}
		if j < len(prog) && prog[j] == '(' {
			return true
		}
		i += k + len(kw)
		if i >= len(prog) {
			return false
		}
	}
}

// functionCallVerdict shell 函数定义+调用（tools#346）：把调用点实参代入函数
// 体以 "$@"/"$*"/"$N" 为实参的调用再判（r() { rm "$@"; }; r -rf /tmp/x）。
func (t *Table) functionCallVerdict(f *mvdan.File) (bool, string) {
	if f == nil {
		return false, ""
	}
	funcs := map[string]*mvdan.FuncDecl{}
	mvdan.Walk(f, func(n mvdan.Node) bool {
		fd, ok := n.(*mvdan.FuncDecl)
		if !ok || fd.Name == nil || fd.Name.Value == "" {
			return true
		}
		if fd.Body != nil {
			funcs[fd.Name.Value] = fd
		}
		return true
	})
	if len(funcs) == 0 {
		return false, ""
	}
	var reason string
	mvdan.Walk(f, func(n mvdan.Node) bool {
		if reason != "" {
			return false
		}
		call, ok := n.(*mvdan.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		cands, ok := wordLiteralCandidates(call.Args[0])
		if !ok {
			return true
		}
		var pos []string
		for _, a := range call.Args[1:] {
			s, _ := literalWord(a)
			pos = append(pos, s)
		}
		for _, name := range dedupeNonEmpty(cands) {
			fd, ok := funcs[name]
			if !ok || fd.Body == nil {
				continue
			}
			if hit, why := t.evalFunctionBody(fd, pos); hit {
				reason = why
				return false
			}
		}
		return true
	})
	return reason != "", reason
}

func (t *Table) evalFunctionBody(fd *mvdan.FuncDecl, pos []string) (bool, string) {
	var reason string
	mvdan.Walk(fd.Body, func(n mvdan.Node) bool {
		if reason != "" {
			return false
		}
		call, ok := n.(*mvdan.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		names, ok := wordLiteralCandidates(call.Args[0])
		if !ok {
			return true
		}
		argv := make([]string, 0, len(call.Args)-1)
		for _, w := range call.Args[1:] {
			vals, ok := expandWordWithPositional(w, pos)
			if !ok {
				return true
			}
			argv = append(argv, vals...)
		}
		for _, name := range dedupeNonEmpty(names) {
			if name == "" {
				continue
			}
			if hit, why := t.destructiveVerdict(name, argv); hit {
				reason = fmt.Sprintf("函数 %s 体（实参代入后）不可逆：%s", funcName(fd), why)
				return false
			}
		}
		return true
	})
	return reason != "", reason
}

func funcName(fd *mvdan.FuncDecl) string {
	if fd != nil && fd.Name != nil {
		return fd.Name.Value
	}
	return "?"
}

// expandWordWithPositional 函数体词的位置参数展开：纯 "$@"/"$*"/"$N"（含双引号
// 包裹）代入调用点实参；无位置参数时按普通字面候选展开。
func expandWordWithPositional(w *mvdan.Word, pos []string) ([]string, bool) {
	if kind, idx, ok := solePositionalParam(w); ok {
		switch kind {
		case '@':
			return append([]string(nil), pos...), true
		case '*':
			if len(pos) == 0 {
				return nil, true
			}
			return []string{strings.Join(pos, " ")}, true
		default:
			if idx >= 1 && idx <= len(pos) {
				return []string{pos[idx-1]}, true
			}
			return []string{""}, true
		}
	}
	if wordContainsPositionalParam(w) {
		return nil, false
	}
	cands, ok := wordLiteralCandidates(w)
	if !ok || len(cands) != 1 {
		return nil, false
	}
	return cands, true
}

func solePositionalParam(w *mvdan.Word) (byte, int, bool) {
	if w == nil || len(w.Parts) != 1 {
		return 0, 0, false
	}
	pe, ok := w.Parts[0].(*mvdan.ParamExp)
	if !ok {
		dq, ok := w.Parts[0].(*mvdan.DblQuoted)
		if !ok || len(dq.Parts) != 1 {
			return 0, 0, false
		}
		pe, ok = dq.Parts[0].(*mvdan.ParamExp)
		if !ok {
			return 0, 0, false
		}
	}
	if pe.Param == nil || pe.Exp != nil || pe.Index != nil {
		return 0, 0, false
	}
	val := pe.Param.Value
	if val == "@" || val == "*" {
		return val[0], 0, true
	}
	if val == "" {
		return 0, 0, false
	}
	idx := 0
	for i := 0; i < len(val); i++ {
		if val[i] < '0' || val[i] > '9' {
			return 0, 0, false
		}
		idx = idx*10 + int(val[i]-'0')
	}
	return '#', idx, idx > 0
}

func wordContainsPositionalParam(w *mvdan.Word) bool {
	if w == nil {
		return false
	}
	found := false
	mvdan.Walk(w, func(n mvdan.Node) bool {
		if found {
			return false
		}
		pe, ok := n.(*mvdan.ParamExp)
		if !ok {
			return true
		}
		if _, _, ok := paramAsPositional(pe); ok {
			found = true
			return false
		}
		return true
	})
	return found
}

func paramAsPositional(pe *mvdan.ParamExp) (byte, int, bool) {
	if pe == nil || pe.Param == nil || pe.Exp != nil && pe.Exp.Op != 0 {
		return 0, 0, false
	}
	val := pe.Param.Value
	if val == "@" || val == "*" {
		return val[0], 0, true
	}
	if val == "" {
		return 0, 0, false
	}
	idx := 0
	for i := 0; i < len(val); i++ {
		if val[i] < '0' || val[i] > '9' {
			return 0, 0, false
		}
		idx = idx*10 + int(val[i]-'0')
	}
	return '#', idx, idx > 0
}

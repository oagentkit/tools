// 命令事实面：把「这条命令里出现了什么」交给上游 AST（收编 oagentkit/tools/bashguard）。
//
// # 为什么事实面必须走 AST 而不能走词法
//
// 词法层（shellx.Split）看不见重定向运算符粘词（echo a>b 里的 > 是运算符不是参数）、
// 命令替换（$(…) / 反引号里的调用）、管道后半——而这些恰恰是前缀判据最典型的
// 绕过面：git status > /etc/passwd 的前两个 token 仍是 git status，一条只读规则
// 就放行了任意文件写。手写解析器补这一层必然漏（引号/转义/替换的组合形态太多），
// 而漏的形态是「判据比声明宽」——本包最贵的那种失效。
//
// 故事实面收编上游 bashguard（mvdan.cc/sh 真 AST）：全调用集（含嵌套 $(…)、
// 管道后半、子 shell、多段）与全重定向集都是它的结构化输出（tools#35/#79），
// 本仓不维护第二份 shell 解析——事实面与判据面同仓，依赖天然成立。
// 判据装配（前缀规则 / 三态裁决 / 下限）仍归本包。
package cmdpolicy

import (
	"path"
	"strings"

	"github.com/oagentkit/tools/bashguard"
	"github.com/oekit/pkg/errors"
)

// ErrUnjudgeable 命令未进 AST 判定（超长 / 解析失败）。
//
// 判不了就不放行：与 Split 的 ErrUnclosedQuote 同一处置口径——
// 报错让调用方按自己的 fail-closed 口径处置，而不是当成「没有命中规则」。
var ErrUnjudgeable = errors.New("cmdpolicy: 命令未进判定（超长/解析失败），判不了就不放行")

// commandFacts 一条命令行的结构化事实（AST 面）。
type commandFacts struct {
	// calls 全调用面 argv（每项含命令名）：管道后半、$(…) 嵌套、子 shell、
	// 多段里的调用全部在此——判定要对**每一次调用**取最严。
	calls [][]string
	// wrote 含写重定向（任一非读侧重定向）。写重定向是语句级事实，
	// 不在 argv 里——前缀规则结构上看不见它。
	wrote bool
	// dynamic 含动态展开（$() / 反引号 / $VAR，含赋值含展开）。
	// 判据只看字面，展开内容在判定时不可知。
	dynamic bool
}

// commandFactsOf 提取命令事实。未进判定（超长 / 解析失败）⇒ ErrUnjudgeable。
//
// 事实面 = bashguard 全调用/全重定向 + 规则看不见的载荷面（tools#345
// #347）：解释器自派发载荷置动态/不可核对下限；git -c / config alias 等
// 参数携带的 shell 命令文本按内层调用入列（forbidden 前缀规则据此命中）。
func commandFactsOf(cmdline string) (commandFacts, error) {
	d := bashguard.Analyze(cmdline, nil)
	if d.Unevaluated {
		switch {
		case d.OverLength:
			return commandFacts{}, errors.Wrap(ErrUnjudgeable, "命令超长未进判定")
		case d.Unparsed:
			return commandFacts{}, errors.Wrap(ErrUnjudgeable, "命令解析失败")
		default:
			return commandFacts{}, ErrUnjudgeable
		}
	}
	f := commandFacts{}
	seen := map[string]bool{}
	appendCall := func(name string, args []string) {
		if name == "" {
			return
		}
		argv := make([]string, 0, len(args)+1)
		argv = append(argv, name)
		argv = append(argv, args...)
		key := strings.Join(argv, "\x00")
		if seen[key] {
			return
		}
		seen[key] = true
		f.calls = append(f.calls, argv)
	}
	for _, inv := range d.AllCalls {
		if inv.Dynamic {
			f.dynamic = true
		}
		if inv.Name == "" {
			// 只有赋值没有命令（FOO=bar）：不构成调用，不进判定面。
			continue
		}
		appendKernelCandidates(inv.Name, inv.Args, appendCall)
		// 解释器自派发（tools#345）：-c/-e 内联代码或 stdin 脚本文本不可
		// 静态核对，按事实面下限抬到 prompt（不得静默 allow）。
		if bashguard.InterpreterCommand(inv.Name) && d.Destructive {
			f.dynamic = true
		}
		// git 参数携带 shell 命令（tools#347）：-c alias.*=!… / core.editor
		// 与 config alias.* 定义体解析成内层调用入列（forbidden 前缀规则
		// 可见）；前导 GIT_EDITOR/EDITOR 等赋值面不可从 argv 定位，按
		// 不可核对信号置动态。
		if isGitCall(inv.Name) {
			payloads := bashguard.GitCommandPayloads(inv.Name, inv.Args)
			for _, payload := range payloads {
				inner := bashguard.Analyze(payload, nil)
				for _, iinv := range inner.AllCalls {
					if iinv.Dynamic {
						f.dynamic = true
					}
					appendCall(iinv.Name, iinv.Args)
				}
				if inner.Unevaluated {
					f.dynamic = true
				}
			}
			if len(payloads) == 0 && d.Destructive && hasGitEditorEnv(cmdline) {
				f.dynamic = true
			}
		}
	}
	// 派发器/包装器前缀与绝对路径形态（tools#355）：复用同仓 bashguard.
	// UnwrapDispatch（单源在 guardx/permgate）把 env/sudo/nohup/nice/timeout/
	// setsid/command/exec 等前缀剥开后的内层命令一并入列；原段恒保留，判定
	// 取最严，解包只可能多并调用、不会放松。
	for _, seg := range bashguard.UnwrapDispatch(cmdline) {
		argv, serr := split(seg)
		if serr != nil || len(argv) == 0 {
			continue
		}
		appendKernelCandidates(argv[0], argv[1:], appendCall)
	}
	// 命令承载环境赋值与 shell 逃逸载体（tools#350 #351）：按 shell 执行的内层
	// 命令文本解析成调用事实入列（forbidden 前缀规则可见）；解析不了的按不可
	// 核对信号置动态。
	for _, payload := range d.ShellPayloads {
		inner := bashguard.Analyze(payload, nil)
		for _, iinv := range inner.AllCalls {
			if iinv.Dynamic {
				f.dynamic = true
			}
			appendCall(iinv.Name, iinv.Args)
		}
		if inner.Unevaluated {
			f.dynamic = true
		}
	}
	// 不可逆事实本身就是不可静态核对信号（如 BASH_ENV 脚本文件载体 / 无法定位
	// 内层调用的不可逆动作）：即使没有规则命中也不得静默 allow（事实面下限）。
	if d.Destructive {
		f.dynamic = true
	}
	for _, r := range d.Redirs {
		if !r.Read {
			f.wrote = true
		}
		if r.Dynamic {
			f.dynamic = true
		}
	}
	return f, nil
}

func isGitCall(name string) bool {
	for len(name) > 0 && name[len(name)-1] == '/' {
		name = name[:len(name)-1]
	}
	i := 0
	for j := len(name) - 1; j >= 0; j-- {
		if name[j] == '/' {
			i = j + 1
			break
		}
	}
	base := name[i:]
	return base == "git" || base == "GIT"
}

func hasGitEditorEnv(cmdline string) bool {
	for _, key := range []string{"GIT_EDITOR=", "EDITOR=", "VISUAL=", "GIT_SEQUENCE_EDITOR="} {
		if strings.Contains(cmdline, key) {
			return true
		}
	}
	return false
}

// appendKernelCandidates 把一次调用及其内核候选补进调用面（tools#355）：
// 外层调用原样保留；绝对路径命令名按 basename 另出一条（/bin/rm → rm）；
// xargs / find -exec 携带的命令名与 exec 内建后缀作为内核候选补进。
func appendKernelCandidates(name string, args []string, appendCall func(string, []string)) {
	if name == "" {
		return
	}
	appendCall(name, args)
	base := path.Base(name)
	if base != name {
		appendCall(base, args)
	}
	switch base {
	case "xargs":
		if k, kargs, ok := xargsInnerCommand(args); ok {
			appendCall(k, kargs)
			if kb := path.Base(k); kb != k {
				appendCall(kb, kargs)
			}
		}
	case "exec":
		if k, kargs, ok := execInnerCommand(args); ok {
			appendCall(k, kargs)
		}
	case "find":
		for _, seg := range findExecSegments(args) {
			if len(seg) > 0 {
				appendCall(seg[0], seg[1:])
			}
		}
	}
}

// xargsInnerCommand 取 xargs 携带的命令（首个非 flag token）及其后参数；
// flag 值归属按 xargs 已知带值旗跳过（未知 flag 保守只跳自身）。
func xargsInnerCommand(args []string) (string, []string, bool) {
	boolFlags := map[string]bool{
		"-r": true, "-0": true, "-t": true, "-p": true, "-x": true, "-l": true,
		"--no-run-if-empty": true, "--null": true, "--verbose": true,
		"--interactive": true, "--exit": true,
	}
	valueFlags := map[string]bool{
		"-d": true, "-E": true, "-n": true, "-P": true, "-L": true, "-I": true,
		"-J": true, "-S": true, "-s": true, "-a": true,
		"--delimiter": true, "--eof": true, "--max-args": true, "--max-procs": true,
		"--max-lines": true, "--replace": true, "--max-chars": true,
		"--arg-file": true, "--process-slot-var": true,
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			if i+1 < len(args) && args[i+1] != "" {
				return args[i+1], args[i+2:], true
			}
			return "", nil, false
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			if !boolFlags[a] && valueFlags[a] {
				i++ // 跳带值旗的独立值
			}
			continue
		}
		if a == "" {
			continue
		}
		return a, args[i+1:], true
	}
	return "", nil, false
}

// execInnerCommand 取 shell 内建 exec 的内核命令（跳过前置 flag 与 -a 名）。
func execInnerCommand(args []string) (string, []string, bool) {
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "--" {
			i++
			break
		}
		if a == "-a" && i+1 < len(args) {
			i += 2
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			i++
			continue
		}
		break
	}
	if i < len(args) && args[i] != "" {
		return args[i], args[i+1:], true
	}
	return "", nil, false
}

// findExecSegments 取 find -exec/-execdir/-ok/-okdir 的载荷命令段（以 ; 或 + 收界）。
func findExecSegments(args []string) [][]string {
	var out [][]string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-exec", "-execdir", "-ok", "-okdir":
			j := i + 1
			var seg []string
			for ; j < len(args); j++ {
				if args[j] == ";" || args[j] == "+" {
					break
				}
				seg = append(seg, args[j])
			}
			if len(seg) > 0 {
				out = append(out, seg)
			}
			i = j
		}
	}
	return out
}

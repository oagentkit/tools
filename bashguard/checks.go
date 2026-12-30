package bashguard

// 不可逆规则表新增登记面的判定钩子（tools#345 #347 及 #382 同族）：
// 解释器自派发、awk 程序自派发、值旗整体即命令串（script/lldb/capsh）、
// sed 的 s///e 执行面与 git 参数携带命令入口。全部按包内保守纪律：
// 载荷不可静态核对即按不可逆档确认。

import (
	"fmt"
	"path"
	"strings"
)

// interpreterDestructiveCheck 解释器族内联代码自派发（tools#345）：python -c /
// perl -e / ruby -e / node -e/-p / php -r / lua -e 及长形 --eval/--command/
// --print 的载荷是代码文本不可静态核对；awk 程序文本含 system()/管线 | 同族。
func interpreterDestructiveCheck(name string, argv []string) string {
	fam := interpreterFamily(strings.ToLower(path.Base(name)))
	if fam == "" {
		return ""
	}
	if fam == "awk" {
		if awkProgramSelfDispatch(argv) {
			return fmt.Sprintf("%s 程序含 system()/命令管线（可执行 shell 命令，不可静态核对，不可逆）", name)
		}
		return ""
	}
	words := make([]deliveryWord, 0, len(argv))
	for _, a := range argv {
		words = append(words, deliveryWord{text: a})
	}
	if why := interpreterInlinePayloadReason(fam, words); why != "" {
		return fmt.Sprintf("%s: %s", name, why)
	}
	return ""
}

// analyzePayload 间接指向 Analyze，避免 defaultTable 初始化环（defaultTable
// → defaultDestructive → 本文件的检查钩子 → Analyze → defaultTable）。
// 由 init 赋值，包初始化完成后始终非 nil。
var analyzePayload func(string, *Table) Decision

func init() {
	analyzePayload = Analyze
}

// shellPayloadVerdict 一段以参数/赋值携带的 shell 命令文本按不可逆再判：
// 字面文本走 Analyze；动态占位或不可静态解析按不可静态见证保守处理。
// 载荷未命中只读表（既非只读也非已知可逆）时同样按不可逆档确认（tools#364）：
// 配置值/载体值经 shell 执行，静态不可证其只读就不直通（多报只多一次确认）。
func shellPayloadVerdict(label, val string) string {
	if val == "" {
		return ""
	}
	if strings.Contains(val, "<dynamic>") {
		return fmt.Sprintf("%s 含动态展开（脚本源不可静态见证，不可逆）", label)
	}
	d := analyzePayload(val, nil)
	if d.Destructive {
		return fmt.Sprintf("%s 内层不可逆：%s", label, d.DestructiveReason)
	}
	if d.Unevaluated {
		return fmt.Sprintf("%s 不可静态评估（按不可逆档确认）", label)
	}
	if !d.ReadOnly {
		return fmt.Sprintf("%s 未命中只读表（shell 执行载荷不可静态证只读，按不可逆档确认）", label)
	}
	return ""
}

// scriptDestructiveCheck script 的 -c/--command 值即待执行 shell 命令串
// （BSD 与 util-linux 同语法；支持 -qec 选项簇内联，tools#345 补充）。
func scriptDestructiveCheck(name string, argv []string) string {
	val, flag, ok := innerFlagValue(argv, []string{"-c", "--command"})
	if !ok {
		return ""
	}
	return shellPayloadVerdict(fmt.Sprintf("%s 的 %s 值", name, flag), val)
}

// lldbDestructiveCheck lldb --batch -o 'platform shell CMD'（macOS 出厂即可）：
// platform shell 命令经 shell 执行（tools#345 补充）。
func lldbDestructiveCheck(name string, argv []string) string {
	for _, a := range argv {
		if strings.Contains(a, "platform shell") {
			return shellPayloadVerdict(fmt.Sprintf("%s 的 platform shell 命令", name), strings.TrimSpace(a[strings.Index(a, "platform shell")+len("platform shell"):]))
		}
	}
	return ""
}

// capshDestructiveCheck capsh -- -c 'CMD'：-- 之后的 -c 值经 shell 执行
// （文档语义，tools#345 补充）。
func capshDestructiveCheck(name string, argv []string) string {
	for i, a := range argv {
		if a != "--" {
			continue
		}
		val, flag, ok := innerFlagValue(argv[i+1:], []string{"-c", "--command"})
		if !ok {
			return ""
		}
		return shellPayloadVerdict(fmt.Sprintf("%s 的 %s 值", name, flag), val)
	}
	return ""
}

// sedDestructiveCheck sed 的 GNU s///e / e 命令把文本交给 shell 执行
// （tools#345 补充）：统一复用只读面 sed 脚本解析的拒因，仅当拒因指向
// 「执行 shell 命令」时判不可逆（w/W/r/R 等写文件面不在此档）。
func sedDestructiveCheck(name string, argv []string) string {
	for _, script := range sedScripts(argv) {
		if strings.Contains(sedScriptReadOnly(script), "执行 shell 命令") {
			return fmt.Sprintf("%s 脚本执行 shell 命令（不可逆）", name)
		}
	}
	return ""
}

// sedScripts 按 sed 语义定位脚本段（-e/--expression 值与首个裸操作数）；
// -f/--file 脚本来自文件不在本扫描面（遇之停止）。
func sedScripts(argv []string) []string {
	var out []string
	seen := false
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "--":
			for _, op := range argv[i+1:] {
				if !seen {
					out = append(out, op)
					seen = true
				}
			}
			return out
		case a == "-e" || a == "--expression":
			if i+1 < len(argv) {
				out = append(out, argv[i+1])
				seen = true
				i++
			}
		case strings.HasPrefix(a, "--expression="):
			out = append(out, strings.TrimPrefix(a, "--expression="))
			seen = true
		case a == "-f" || a == "--file" || strings.HasPrefix(a, "--file="):
			return out
		default:
			if !strings.HasPrefix(a, "-") || a == "-" {
				if !seen {
					out = append(out, a)
					seen = true
				}
			}
		}
	}
	return out
}

// gitPayloadDestructiveCheck git 以参数携带 shell 命令的入口（tools#347 #350
// #364）：-c alias.*=!CMD / core.editor=CMD / core.sshCommand / diff.external /
// core.pager / diff.*.textconv|command / filter.*.clean|smudge|process /
// difftool.*.cmd / mergetool.*.cmd 等值、以及 git config 定义。
func gitPayloadDestructiveCheck(name string, argv []string) string {
	for _, payload := range gitCommandPayloads(name, argv) {
		if why := shellPayloadVerdict("git 参数携带的命令", payload); why != "" {
			return why
		}
	}
	return ""
}

// GitCommandPayloads 返回 git 调用 argv 中经 shell 执行的内层命令文本
// （tools#347）：-c alias.*=!… / core.editor 的值与 config alias.* '!…' 的
// 定义体。cmdpolicy 事实面据此把内层命令再送 Analyze 生成调用事实。
func GitCommandPayloads(name string, argv []string) []string {
	return gitCommandPayloads(name, argv)
}

// InterpreterCommand 报告 name 是否为自派发解释器族（tools#345，对齐
// guardx/permgate interpreterFamily）：python/perl/ruby/php/node/lua/awk 系。
func InterpreterCommand(name string) bool {
	return interpreterFamily(strings.ToLower(path.Base(name))) != ""
}

// gitCommandPayloads 从 git 调用 argv 提取经 shell 执行的内层命令文本：
// 全局 -c key=value（alias.*=!… 余部 / core.editor / sequence.editor 的值）
// 与 config 子命令定义（git config alias.x '!…' / core.editor …）。
// 前导 GIT_EDITOR/EDITOR/VISUAL 赋值不在 argv 面（由 AST 赋值扫描处理）。
func gitCommandPayloads(name string, argv []string) []string {
	if strings.ToLower(path.Base(name)) != "git" {
		return nil
	}
	var out []string
	sub := ""
	var subArgs []string
	for i := 0; i < len(argv); {
		a := argv[i]
		switch {
		case a == "-c" && i+1 < len(argv):
			if p := gitConfigPayload(argv[i+1]); p != "" {
				out = append(out, p)
			}
			i += 2
		case strings.HasPrefix(a, "-c") && len(a) > 2 && !strings.HasPrefix(a, "--"):
			if p := gitConfigPayload(a[2:]); p != "" {
				out = append(out, p)
			}
			i++
		case a == "-C" || a == "--git-dir" || a == "--work-tree":
			i += 2
		case strings.HasPrefix(a, "-"):
			i++
		default:
			sub = a
			subArgs = argv[i+1:]
			i = len(argv)
		}
	}
	if strings.ToLower(sub) != "config" {
		return out
	}
	var ops []string
	for j := 0; j < len(subArgs); j++ {
		a := subArgs[j]
		if a == "-f" || a == "--file" || a == "--type" || a == "--default" || a == "--blob" {
			j++
			continue
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			continue
		}
		ops = append(ops, a)
	}
	if len(ops) >= 2 {
		key := strings.ToLower(ops[0])
		val := ops[1]
		if p := gitConfigKeyPayload(key, val); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// gitConfigKeyPayload 配置键 → 经 shell 执行的命令载荷（非命令键返回空串）。
func gitConfigKeyPayload(key, val string) string {
	switch {
	case strings.HasPrefix(key, "alias."):
		if strings.HasPrefix(val, "!") {
			return strings.TrimSpace(strings.TrimPrefix(val, "!"))
		}
	case key == "core.sshcommand", key == "core.editor", key == "sequence.editor",
		key == "core.pager", key == "core.askpass", key == "diff.external",
		key == "core.fsmonitor":
		return val
	case key == "credential.helper":
		if strings.HasPrefix(val, "!") {
			return strings.TrimSpace(strings.TrimPrefix(val, "!"))
		}
	// tools#370：guardx 侧已登记的 credential.<url>.helper 通配同步收编（值以 !
	// 前缀才是 shell 命令）。
	case configKeyFamily(key, "credential.", ".helper"):
		if strings.HasPrefix(val, "!") {
			return strings.TrimSpace(strings.TrimPrefix(val, "!"))
		}
	// tools#364：值经 shell 执行的驱动/过滤键族。diff.<driver>.textconv 由 git
	// 经 shell 执行（textconv 过滤器），diff.<driver>.command 是外部 diff 驱动；
	// filter.<driver>.clean/smudge/process 在 checkout/add 时执行；difftool /
	// mergetool 的 <tool>.cmd 是自定义工具命令。键/段名大小写已由调用方归一。
	// tools#370 补齐残余：merge.<driver>.driver（合并驱动）、browser.<tool>.cmd
	// 与 man.<tool>.cmd（git web--browse / help 的浏览器与手册命令）、
	// pager.<cmd>（按子命令指定分页器，经 shell 执行）。
	case configKeyFamily(key, "diff.", ".textconv"),
		configKeyFamily(key, "diff.", ".command"),
		configKeyFamily(key, "filter.", ".clean"),
		configKeyFamily(key, "filter.", ".smudge"),
		configKeyFamily(key, "filter.", ".process"),
		configKeyFamily(key, "difftool.", ".cmd"),
		configKeyFamily(key, "mergetool.", ".cmd"),
		configKeyFamily(key, "merge.", ".driver"),
		configKeyFamily(key, "browser.", ".cmd"),
		configKeyFamily(key, "man.", ".cmd"),
		configKeyFamily(key, "pager.", ""):
		return val
	}
	return ""
}

// configKeyFamily 配置键是否属「前缀 + 非空段名 + 后缀」族（tools#364）：
// 段名不允许为空（diff..textconv 不是合法驱动键）。
func configKeyFamily(key, prefix, suffix string) bool {
	return len(key) > len(prefix)+len(suffix) && strings.HasPrefix(key, prefix) && strings.HasSuffix(key, suffix)
}

// gitConfigPayload 单条 git 配置赋值 key=value 的命令载荷提取。
func gitConfigPayload(assign string) string {
	eq := strings.IndexByte(assign, '=')
	if eq <= 0 {
		return ""
	}
	key := strings.ToLower(assign[:eq])
	val := assign[eq+1:]
	return gitConfigKeyPayload(key, val)
}

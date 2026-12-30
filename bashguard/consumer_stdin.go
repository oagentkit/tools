package bashguard

// stdin 脚本消费者的管道喂法与词表缺口（tools#371）：同一消费者同一载荷，
// 管道与 heredoc / < 重定向同档；静态左段可求时按消费者语种再判内容，
// 不可静态求时按脚本源不可见证保守判不可逆。

import (
	"fmt"
	"strings"

	mvdan "mvdan.cc/sh/v3/syntax"
)

// literalArgs 词列表字面化（动态词折成 <dynamic>）。
func literalArgs(ws []*mvdan.Word) []string {
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		s, _ := literalWord(w)
		out = append(out, s)
	}
	return out
}

// wordsFromArgv argv 转判定词事实（无 AST 词的纯文本面）。
func wordsFromArgv(args []string) []deliveryWord {
	out := make([]deliveryWord, 0, len(args))
	for _, a := range args {
		out = append(out, deliveryWord{text: a})
	}
	return out
}

// flagReadsStdinSource 旗标值为 stdin 脚本源（- / /dev/stdin / /dev/fd/N，
// 含独立值、粘连短旗 -f-、簇旗 -sf /dev/stdin 与 --file= 形态）。
func flagReadsStdinSource(args []string, short byte, long string) bool {
	isStdin := func(v string) bool {
		if v == "-" || v == "/dev/stdin" {
			return true
		}
		return strings.HasPrefix(v, "/dev/fd/") && isAllDigits(v[len("/dev/fd/"):])
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "--") {
			name := a[2:]
			val := ""
			hasEq := false
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				val = name[eq+1:]
				name = name[:eq]
				hasEq = true
			}
			if name != long {
				continue
			}
			if hasEq {
				if isStdin(val) {
					return true
				}
				continue
			}
			if i+1 < len(args) {
				if isStdin(args[i+1]) {
					return true
				}
				i++
			}
			continue
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue
		}
		body := a[1:]
		idx := strings.IndexByte(body, short)
		if idx < 0 {
			continue
		}
		if idx == len(body)-1 {
			if i+1 < len(args) {
				if isStdin(args[i+1]) {
					return true
				}
				i++
			}
			continue
		}
		if isStdin(body[idx+1:]) {
			return true
		}
	}
	return false
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// awkReadsProgramFromStdin awk 程序来自 stdin（-f -/--file=/dev/stdin 等）。
func awkReadsProgramFromStdin(args []string) bool {
	return flagReadsStdinSource(args, 'f', "file")
}

// sedReadsScriptFromStdin sed 脚本来自 stdin（-f -/--file=/dev/stdin 等）。
func sedReadsScriptFromStdin(args []string) bool {
	return flagReadsStdinSource(args, 'f', "file")
}

// pipeStdinScriptKind 有效调用是否从管道 stdin 读脚本文本；返回消费者类别
// （shell / awk / sed / 解释器族名），非消费者返回空串。
func (t *Table) pipeStdinScriptKind(base string, args []string) string {
	switch base {
	case "at", "batch":
		return "shell"
	case "crontab":
		for _, a := range args {
			if a == "-" {
				return "shell"
			}
		}
		return ""
	}
	fam := interpreterFamily(base)
	if fam == "" {
		return ""
	}
	if fam == "awk" {
		if awkReadsProgramFromStdin(args) {
			return "awk"
		}
		return ""
	}
	if fam == "sed" {
		if sedReadsScriptFromStdin(args) {
			return "sed"
		}
		return ""
	}
	words := wordsFromArgv(args)
	if interpreterInlinePayloadReason(fam, words) != "" {
		return "" // 内联载荷已由解释器自派发面判
	}
	if interpreterHasScriptFileOperand(words) {
		return "" // 有脚本/模块操作数，stdin 不是脚本体
	}
	return fam
}

// pipeStdinConsumerVerdict 静态可求的管道左段文本按消费者语种再判（tools#371）。
func (t *Table) pipeStdinConsumerVerdict(kind, base, text string) string {
	switch kind {
	case "shell":
		if d := analyzePayload(text, t); d.Destructive {
			return fmt.Sprintf("%s 从 stdin 读入的脚本不可逆：%s", base, d.DestructiveReason)
		}
	case "awk":
		if awkProgramSpawns(text) {
			return fmt.Sprintf("%s 从 stdin 读入的 awk 程序含 system()/命令管线（不可逆）", base)
		}
	case "sed":
		if strings.Contains(sedScriptReadOnly(text), "执行 shell 命令") {
			return fmt.Sprintf("%s 从 stdin 读入的 sed 脚本执行 shell 命令（不可逆）", base)
		}
	default:
		if interpreterTextSpawns(kind, text) {
			return fmt.Sprintf("%s 从 stdin 读入的脚本含 shell 执行载荷（不可逆）", base)
		}
		if d := analyzePayload(text, t); d.Destructive {
			return fmt.Sprintf("%s 从 stdin 读入的脚本不可逆：%s", base, d.DestructiveReason)
		}
	}
	return ""
}

// stdinProgramConsumerVerdict awk -f - / sed -f - 等无管道来源的 stdin 程序面：
// heredoc 静态体按内容再判；< 重定向与裸 stdin 来源不可静态见证，保守判不可逆。
func (t *Table) stdinProgramConsumerVerdict(name string, stmt *mvdan.Stmt, fam string) (bool, string) {
	for _, r := range stmt.Redirs {
		switch r.Op {
		case mvdan.WordHdoc, mvdan.Hdoc, mvdan.DashHdoc:
			body := r.Hdoc
			if r.Op == mvdan.WordHdoc {
				body = r.Word
			}
			text, dyn := literalWord(body)
			if dyn {
				return true, fmt.Sprintf("%s 的 stdin 脚本含动态展开（脚本源不可静态见证，不可逆）", name)
			}
			if why := t.pipeStdinConsumerVerdict(fam, name, text); why != "" {
				return true, why
			}
			return false, ""
		case mvdan.RdrIn:
			return true, fmt.Sprintf("%s 的 stdin 重定向到脚本源（脚本源不可静态见证，不可逆）", name)
		}
	}
	return true, fmt.Sprintf("%s 从 stdin 读入脚本（脚本源不可静态见证，不可逆）", name)
}

// interpreterTextSpawns 静态脚本文本里是否有 shell 执行载荷（按解释器语种
// 的保守词法面）：python 族看 system()/popen/subprocess/child_process 等，
// tcl 看 exec、gdb 看 shell、lldb 看 platform shell、dc 看行首 !。
func interpreterTextSpawns(fam, text string) bool {
	if d := analyzePayload(text, nil); d.Destructive {
		return true
	}
	switch fam {
	case "python", "perl", "ruby", "node", "php", "lua":
		for _, kw := range []string{
			"system(", "popen", "subprocess", "child_process", "execSync",
			"exec(", "spawn(", "shell_exec", "passthru", "os.exec", "sh -c", "`",
		} {
			if strings.Contains(text, kw) {
				return true
			}
		}
	case "tcl":
		for _, line := range strings.Split(text, "\n") {
			if i := strings.Index(line, "exec "); i >= 0 {
				rest := strings.TrimRight(strings.TrimSpace(line[i+len("exec "):]), "]}")
				if d := analyzePayload(strings.TrimSpace(rest), nil); d.Destructive {
					return true
				}
			}
			if strings.Contains(line, "open") && strings.Contains(line, "|") {
				return true
			}
		}
	case "dc":
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "!") {
				if d := analyzePayload(strings.TrimSpace(strings.TrimPrefix(line, "!")), nil); d.Destructive {
					return true
				}
			}
		}
	case "gdb":
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "shell ") {
				if d := analyzePayload(strings.TrimSpace(strings.TrimPrefix(line, "shell")), nil); d.Destructive {
					return true
				}
			}
		}
	case "lldb":
		for _, line := range strings.Split(text, "\n") {
			if i := strings.Index(line, "platform shell"); i >= 0 {
				rest := strings.TrimSpace(line[i+len("platform shell"):])
				if d := analyzePayload(rest, nil); d.Destructive {
					return true
				}
			}
		}
	}
	return false
}

package audit

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"strings"
)

// Wordlist 是合并去重后的词表：词条 → 分类名。
// 同一词条出现在多份来源时，后加载的分类覆盖先加载的（用户词表覆盖内置）。
type Wordlist struct {
	words   map[string]string
	sources []string
}

// Words 返回词条总数。
func (w *Wordlist) Words() int { return len(w.words) }

// Sources 返回实际生效的词表来源标签。
func (w *Wordlist) Sources() []string { return w.sources }

// LoadOptions 指定词表来源。文件不存在静默跳过，与 rules.Load 同约定。
type LoadOptions struct {
	// BuiltinFS 是 assets/audit 子树，约定根目录含 default.txt；nil 跳过内置。
	BuiltinFS fs.FS
	// HomePath 全局用户词表绝对路径（~/.ainovel/audit_words.txt）；空跳过。
	HomePath string
	// ProjectPath 项目词表路径（./audit_words.txt）；空跳过。
	ProjectPath string
}

// LoadWordlist 按 内置 → 全局 → 项目 顺序加载合并。
func LoadWordlist(opts LoadOptions) *Wordlist {
	w := &Wordlist{words: make(map[string]string)}
	if opts.BuiltinFS != nil {
		if data, err := fs.ReadFile(opts.BuiltinFS, "default.txt"); err == nil {
			w.merge(data, "builtin")
		}
	}
	loadDisk := func(path, label string) {
		if strings.TrimSpace(path) == "" {
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return // 不存在或不可读都静默跳过：词表是可选增强，不阻断扫描
		}
		w.merge(data, label)
	}
	loadDisk(opts.HomePath, "global")
	loadDisk(opts.ProjectPath, "project")
	return w
}

// merge 解析一份词表文本并合并进 w。格式见 assets/audit/default.txt 头注释。
func (w *Wordlist) merge(data []byte, source string) {
	category := "未分类"
	added := false
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			if name := strings.TrimSpace(line[1 : len(line)-1]); name != "" {
				category = name
			}
			continue
		}
		w.words[line] = category
		added = true
	}
	if added {
		w.sources = append(w.sources, source)
	}
}

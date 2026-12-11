package main

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

type Entry struct {
	Name       string
	IsDir      bool
	Size       int64
	Virtual    bool
	Symlink    bool // Символическая ссылка (не разыменовывается при отображении)
	Broken     bool // Ссылка указывает на несуществующий объект
	Binary     bool // Классификация содержимого (лениво, при отрисовке)
	Script     bool // .sh или файл с shebang (лениво, при отрисовке)
	Exec       bool // Есть хотя бы один бит исполнения
	Classified bool // Binary/Script уже определены (или не требуются)
}

// afmCacheRoot возвращает каталог кэша AFM с учётом XDG_CACHE_HOME.
func afmCacheRoot() string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "afm")
}

// sbMountRoot is shared with the msb method. A virtual entry links to it.
func sbMountRoot() string {
	root := afmCacheRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(root, "tmp_mnt")
}

func sbEntryPath(dir string, e Entry) string {
	if e.Virtual {
		return sbMountRoot()
	}
	return filepath.Join(dir, e.Name)
}

// isBinaryBuffer классифицирует файл по первым байтам.
// Сигнатуры ELF, PDF, gzip, ZIP, PNG и др. определяются по
// управляющим байтам или невалидному UTF-8; UTF-16 — по NUL.
// Исполняемые текстовые скрипты остаются текстовыми независимо от chmod +x.
func isBinaryBuffer(buf []byte) bool {
	if len(buf) == 0 {
		return false
	}
	if !utf8.Valid(buf) {
		// Срез мог оборваться посередине UTF-8 символа: допускаем
		// неполную последовательность в конце буфера.
		for cut := 1; cut <= 3 && cut < len(buf); cut++ {
			if utf8.Valid(buf[:len(buf)-cut]) {
				return false
			}
		}
		return true
	}
	for _, b := range buf {
		if b == 0 || (b < 0x20 && b != '\n' && b != '\r' && b != '\t' && b != '\f' && b != '\b' && b != 0x1b) {
			return true
		}
	}
	return false
}

// classifyFile читает файл один раз и определяет бинарность и скриптовость.
// Раньше на каждый файл приходилось два открытия (isBinaryFile + isScriptFile).
func classifyFile(path, name string) (binary, script bool) {
	f, err := os.Open(path)
	if err != nil {
		return false, false
	}
	defer f.Close()
	buf := make([]byte, 4096)
	n, err := f.Read(buf)
	if err != nil && err != io.EOF {
		return false, false
	}
	buf = buf[:n]
	if isBinaryBuffer(buf) {
		return true, false
	}
	if strings.EqualFold(filepath.Ext(name), ".sh") {
		return false, true
	}
	if len(buf) >= 2 && buf[0] == '#' && buf[1] == '!' {
		return false, true
	}
	return false, false
}

// isArchiveName распознаёт архивы по имени без чтения содержимого.
// Составные расширения проверяются целиком, регистр не учитывается.
func isArchiveName(name string) bool {
	name = strings.ToLower(name)
	for _, suffix := range []string{
		".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst", ".tar.lz", ".tar.lzma", ".tar.lzo", ".tar.br",
		".tgz", ".tbz", ".tbz2", ".txz", ".tzst", ".taz",
		".zip", ".zipx", ".7z", ".rar", ".tar", ".gz", ".bz2", ".xz", ".zst", ".lz", ".lzma", ".lzo", ".br", ".cab", ".arj", ".ace", ".cpio", ".z", ".sb", ".squashfs",
	} {
		if strings.HasSuffix(name, suffix) && len(name) > len(suffix) {
			return true
		}
	}
	return false
}

func readDir(path string) ([]Entry, error) {
	des, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		fullPath := filepath.Join(path, de.Name())
		isDir := de.IsDir()
		isLink := de.Type()&os.ModeSymlink != 0
		broken := false
		var size int64
		var executable bool
		classified := true // каталоги/ссылки/спецфайлы содержимое не классифицируют
		if info, err := os.Stat(fullPath); err == nil {
			isDir = info.IsDir()
			size = info.Size()
			// Содержимое обычных файлов классифицируем лениво (при отрисовке),
			// чтобы не открывать весь каталог. Ссылки не разыменовываем.
			if info.Mode().IsRegular() && !isLink {
				executable = info.Mode().Perm()&0111 != 0
				classified = false
			}
		} else if isLink {
			broken = true
		}
		out = append(out, Entry{Name: de.Name(), IsDir: isDir, Size: size, Symlink: isLink, Broken: broken, Exec: executable, Classified: classified})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	// The mount collection is a virtual first row, not a real child of path.
	root := sbMountRoot()
	if root != "" && filepath.Clean(path) != filepath.Clean(root) && !strings.HasPrefix(filepath.Clean(path), filepath.Clean(root)+string(os.PathSeparator)) {
		if st, err := os.Stat(root); err == nil && st.IsDir() {
			out = append([]Entry{{Name: "tmp_mnt [SB]", IsDir: true, Virtual: true}}, out...)
		}
	}
	return out, nil
}

// classifyEntry лениво определяет тип содержимого и кэширует результат в Entry.
// Вызывается только для видимых строк, поэтому большие каталоги не открывают
// все файлы сразу.
func (a *AFM) classifyEntry(e *Entry, dir string) {
	if e.Classified || e.IsDir {
		e.Classified = true
		return
	}
	e.Binary, e.Script = classifyFile(filepath.Join(dir, e.Name), e.Name)
	e.Classified = true
}

// enterPaneDir запоминает исходный каталог только при виртуальном переходе.
func (a *AFM) enterPaneDir(p int, e Entry) {
	if e.Virtual {
		a.sbReturnPath[p] = a.paths[p]
	}
	a.paths[p] = sbEntryPath(a.paths[p], e)
	a.cursors[p] = 0
	a.queries[p] = ""
	a.reloadPane(p)
}

// leavePaneDir возвращает из корня tmp_mnt в исходный каталог,
// не раскрывая пользователю внутренний путь ~/.cache/afm.
func (a *AFM) leavePaneDir(p int) {
	current := filepath.Clean(a.paths[p])
	root := filepath.Clean(sbMountRoot())
	if a.sbReturnPath[p] != "" && current == root {
		a.paths[p] = a.sbReturnPath[p]
		a.sbReturnPath[p] = ""
		cleanMavCaches()
		unmountMsbCaches()
	} else {
		parent := filepath.Dir(current)
		if parent == current {
			return
		}
		a.paths[p] = parent
	}
	a.cursors[p] = 0
	a.queries[p] = ""
	a.reloadPane(p)
}

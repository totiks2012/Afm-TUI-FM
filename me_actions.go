package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func getMeMethods() []string {
	configDir, err := os.UserConfigDir()
	if err != nil || configDir == "" {
		return nil
	}
	listPath := filepath.Join(configDir, "me", "me_list")
	f, err := os.Open(listPath)
	if err != nil {
		return nil
	}
	defer f.Close()

	var methods []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			fields := strings.Fields(line)
			if len(fields) > 0 {
				methods = append(methods, fields[0])
			}
		}
	}
	return methods
}

// methodContextCommand adds AFM state to a single me invocation without
// changing the method's positional arguments. Existing me methods may ignore it.
// AFM_MARKED_JSON is a JSON array, so filenames containing newlines remain safe.
func (a *AFM) methodContextCommand(command string) string {
	current, _ := filepath.Abs(a.GetCurrentDir())
	other, _ := filepath.Abs(a.GetOtherDir())
	selected := ""
	if e := a.GetSelectedEntry(); e != nil && !e.Virtual {
		selected, _ = filepath.Abs(filepath.Join(a.GetCurrentDir(), e.Name))
	}
	marked := make([]string, 0)
	dir := filepath.Clean(a.GetCurrentDir())
	for path := range a.marked {
		if filepath.Dir(filepath.Clean(path)) == dir {
			abs, err := filepath.Abs(path)
			if err == nil {
				marked = append(marked, abs)
			}
		}
	}
	sort.Strings(marked)
	data, _ := json.Marshal(marked)
	env := []string{
		"AFM_SELECTED=" + shellQuote(selected),
		"AFM_CURRENT_DIR=" + shellQuote(current),
		"AFM_OTHER_DIR=" + shellQuote(other),
		"AFM_MARKED_JSON=" + shellQuote(string(data)),
	}
	return strings.Join(env, " ") + " " + command
}

func (a *AFM) injectMethodToTerminal(methodName string) {
	command := a.methodContextCommand("me " + methodName)
	sh := a.OpenTerminal("")
	if sh != nil {
		go func() {
			time.Sleep(100 * time.Millisecond)
			sh.InjectInput(command)
		}()
	}
}

// shellQuote безопасно заключает аргумент в одинарные кавычки для Bash.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

// runUnpackMethod запускает метод распаковки с архивом из активной панели
// и каталогом назначения из второй панели.
func (a *AFM) runUnpackMethod() {
	selected := a.GetSelectedEntry()
	if selected == nil {
		a.statusMessage = "unpack: не выбран архив"
		return
	}
	if selected.IsDir {
		a.statusMessage = "unpack: выбран каталог, а не архив"
		return
	}

	archive, err := filepath.Abs(filepath.Join(a.GetCurrentDir(), selected.Name))
	if err != nil {
		a.statusMessage = "unpack: ошибка пути архива: " + err.Error()
		return
	}
	destination, err := filepath.Abs(a.GetOtherDir())
	if err != nil {
		a.statusMessage = "unpack: ошибка пути назначения: " + err.Error()
		return
	}
	if info, statErr := os.Stat(archive); statErr != nil || !info.Mode().IsRegular() {
		if statErr != nil {
			a.statusMessage = "unpack: архив недоступен: " + statErr.Error()
		} else {
			a.statusMessage = "unpack: выбранный объект не является обычным файлом"
		}
		return
	}

	command := a.methodContextCommand("me unpack " + shellQuote(archive) + " " + shellQuote(destination))
	if a.OpenTerminal(command) == nil {
		a.statusMessage = "unpack: не удалось открыть терминал"
	}
}

// startPackMethod собирает источники из отметок активной панели
// и запускает метод pack. Формат, каталог и имя архива выбираются в fzf.
func (a *AFM) startPackMethod() {
	sources := a.currentMarkedPaths()
	if len(sources) == 0 {
		a.statusMessage = "pack: нечего упаковывать"
		return
	}

	for _, source := range sources {
		if _, err := os.Lstat(source); err != nil {
			a.statusMessage = "pack: источник недоступен: " + filepath.Base(source)
			return
		}
	}

	args := make([]string, 0, len(sources)+2)
	args = append(args, "me", "pack")
	for _, source := range sources {
		absolute, err := filepath.Abs(source)
		if err != nil {
			a.statusMessage = "pack: ошибка пути источника: " + err.Error()
			return
		}
		args = append(args, shellQuote(filepath.Clean(absolute)))
	}
	command := a.methodContextCommand(strings.Join(args, " "))

	if a.OpenTerminal(command) == nil {
		a.statusMessage = "pack: не удалось открыть терминал"
		return
	}
	a.statusMessage = fmt.Sprintf("Упаковка %d объектов", len(sources))
}

// runSqp2Method упаковывает отмеченные объекты (или текущий объект)
// в .sb. Каталог и имя образа выбираются в fzf.
func (a *AFM) runSqp2Method() {
	sources := a.currentMarkedPaths()
	if len(sources) == 0 {
		a.statusMessage = "sqp2: нечего упаковывать"
		return
	}
	for _, src := range sources {
		if _, err := os.Lstat(src); err != nil {
			a.statusMessage = "sqp2: источник недоступен: " + err.Error()
			return
		}
	}

	args := make([]string, 0, len(sources)+2)
	args = append(args, "me", "sqp2")
	for _, src := range sources {
		absolute, err := filepath.Abs(src)
		if err != nil {
			a.statusMessage = "sqp2: ошибка пути источника: " + err.Error()
			return
		}
		args = append(args, shellQuote(filepath.Clean(absolute)))
	}
	if a.OpenTerminal(a.methodContextCommand(strings.Join(args, " "))) == nil {
		a.statusMessage = "sqp2: VT недоступен"
	}
}

// runMsbMethod открывает меню монтирования для текущего .sb.
func (a *AFM) runMsbMethod() {
	selected := a.GetSelectedEntry()
	if selected == nil || selected.IsDir || !strings.EqualFold(filepath.Ext(selected.Name), ".sb") {
		a.statusMessage = "msb: выбери файл .sb"
		return
	}
	path, err := filepath.Abs(filepath.Join(a.GetCurrentDir(), selected.Name))
	if err != nil {
		a.statusMessage = "msb: ошибка пути"
		return
	}
	if a.OpenTerminal(a.methodContextCommand("me msb "+shellQuote(path))) == nil {
		a.statusMessage = "msb: VT недоступен"
	}
}

// runCpMethod передаёт выделенные файлы и каталог второй панели методу me cp.
func (a *AFM) runCpMethod() {
	sources := a.currentMarkedPaths()
	if len(sources) == 0 {
		a.statusMessage = "cp: нет выбранных файлов"
		return
	}
	for _, src := range sources {
		if _, err := os.Lstat(src); err != nil {
			a.statusMessage = "cp: источник недоступен: " + err.Error()
			return
		}
	}
	destination, err := filepath.Abs(a.GetOtherDir())
	if err != nil {
		a.statusMessage = "cp: ошибка каталога назначения"
		return
	}
	if info, err := os.Stat(destination); err != nil || !info.IsDir() {
		a.statusMessage = "cp: каталог второй панели недоступен"
		return
	}
	cmd := "me cp"
	for _, src := range sources {
		cmd += " " + shellQuote(src)
	}
	cmd += " " + shellQuote(destination)
	if a.OpenTerminal(a.methodContextCommand(cmd)) == nil {
		a.statusMessage = "cp: VT недоступен"
	}
}

// startSymlinkMethod создаёт симлинк на объект под курсором во второй панели.
// Имя ссылки редактируется в модальном окне и по умолчанию совпадает с именем
// источника.
func (a *AFM) startSymlinkMethod() {
	entry := a.GetSelectedEntry()
	if entry == nil || entry.Virtual || entry.Name == ".." {
		a.statusMessage = "lns: выбери файл или каталог"
		return
	}
	dir := a.GetCurrentDir()
	source, err := filepath.Abs(filepath.Join(dir, entry.Name))
	if err != nil {
		a.statusMessage = "lns: ошибка пути источника: " + err.Error()
		return
	}
	source = filepath.Clean(source)
	if _, err := os.Lstat(source); err != nil {
		a.statusMessage = "lns: источник недоступен: " + err.Error()
		return
	}
	destDir, err := filepath.Abs(a.GetOtherDir())
	if err != nil {
		a.statusMessage = "lns: ошибка пути второй панели: " + err.Error()
		return
	}
	if info, err := os.Stat(destDir); err != nil || !info.IsDir() {
		a.statusMessage = "lns: каталог второй панели недоступен"
		return
	}

	a.inputTitle = "Создать симлинк: имя"
	a.inputValue = entry.Name
	a.inputAction = func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || name == "." || name == ".." || strings.ContainsRune(name, '/') || strings.ContainsRune(name, 0) {
			a.statusMessage = "lns: недопустимое имя ссылки"
			return
		}
		dest := filepath.Join(destDir, name)
		if err := createSymlink(source, dest); err != nil {
			a.statusMessage = "lns: " + err.Error()
			return
		}
		a.statusMessage = "Симлинк создан: " + name
		destPane := 1 - a.activePane
		a.refreshPanes()
		for i, e := range a.getFilteredEntries(destPane) {
			if e.Name == name {
				a.cursors[destPane] = i
				break
			}
		}
	}
	a.showInputModal = true
}

// runEapMethod открывает контекстный выбор действий me eap для объекта
// под курсором. EAP сам решает, какие методы применимы к этому объекту.
func (a *AFM) runEapMethod() {
	entry := a.GetSelectedEntry()
	if entry == nil || entry.Virtual || entry.Name == ".." {
		a.statusMessage = "eap: выбери файл или каталог"
		return
	}
	object, err := filepath.Abs(filepath.Join(a.GetCurrentDir(), entry.Name))
	if err != nil {
		a.statusMessage = "eap: ошибка пути: " + err.Error()
		return
	}
	command := a.methodContextCommand("me eap -- " + shellQuote(filepath.Clean(object)))
	if a.OpenTerminal(command) == nil {
		a.statusMessage = "eap: VT недоступен"
	}
}

// launchSelectedMethod сохраняет обычный режим вставки метода в VT,
// unpack и pack запускаются со специальными аргументами из двух панелей.
func (a *AFM) launchSelectedMethod(methodName string) {
	if strings.EqualFold(methodName, "eap") {
		a.runEapMethod()
		return
	}
	if strings.EqualFold(methodName, "cp") {
		a.runCpMethod()
		return
	}
	if strings.EqualFold(methodName, "lns") {
		a.startSymlinkMethod()
		return
	}
	if strings.EqualFold(methodName, "sqp2") {
		a.runSqp2Method()
		return
	}
	if strings.EqualFold(methodName, "msb") {
		a.runMsbMethod()
		return
	}
	if strings.EqualFold(methodName, "unpack") {
		a.runUnpackMethod()
		return
	}
	if strings.EqualFold(methodName, "pack") {
		a.startPackMethod()
		return
	}
	a.injectMethodToTerminal(methodName)
}

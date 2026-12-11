package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func TestShellQuote(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "''"},
		{"plain", "'plain'"},
		{"a b c", "'a b c'"},
		{"it's", `'it'"'"'s'`},
		{"a'b'c", `'a'"'"'b'"'"'c'`},
		{"$HOME `id` ; rm -rf /", "'$HOME `id` ; rm -rf /'"},
	}
	for _, c := range cases {
		if got := shellQuote(c.in); got != c.want {
			t.Errorf("shellQuote(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// Round-trip: значение, обёрнутое shellQuote, должно дойти до процесса байт-в-байт.
func TestShellQuoteRoundTrip(t *testing.T) {
	inputs := []string{
		"", "plain", "with space", "it's", `a"b'c`,
		"$USER; rm -rf / #", "tab\tand\nnewline", "юникод — тест", "$(echo pwn)",
	}
	for _, in := range inputs {
		cmd := exec.Command("bash", "-c", "printf %s "+shellQuote(in))
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("bash round-trip failed for %q: %v", in, err)
		}
		if string(out) != in {
			t.Errorf("round-trip mismatch: in=%q out=%q", in, string(out))
		}
	}
}

func TestIsBinaryBuffer(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want bool
	}{
		{"empty", []byte{}, false},
		{"text", []byte("hello\nworld\n"), false},
		{"tab and cr", []byte("a\tb\r\n"), false},
		{"nul", []byte{'a', 0x00, 'b'}, true},
		{"control", []byte{0x01, 'a'}, true},
		{"invalid utf8", []byte{0xff, 0xfe, 0xfd}, true},
		// Обрыв UTF-8 в конце буфера не должен считаться бинаром.
		{"truncated utf8", []byte("привет"[0 : len("привет")-1]), false},
	}
	for _, c := range cases {
		if got := isBinaryBuffer(c.in); got != c.want {
			t.Errorf("%s: isBinaryBuffer(%v) = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}

func TestIsArchiveName(t *testing.T) {
	yes := []string{"a.zip", "x.tar.gz", "f.SB", "d.squashfs", "a.tar.zst", "b.tgz", "c.7z", "e.rar"}
	no := []string{"a.txt", ".zip", "zip", "archive", "photo.png", "a.gzx"}
	for _, n := range yes {
		if !isArchiveName(n) {
			t.Errorf("isArchiveName(%q) = false, want true", n)
		}
	}
	for _, n := range no {
		if isArchiveName(n) {
			t.Errorf("isArchiveName(%q) = true, want false", n)
		}
	}
}

func TestClassifyFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	shebang := write("script", []byte("#!/bin/sh\necho hi\n"))
	shExt := write("plain.sh", []byte("echo hi\n"))
	bin := write("blob.bin", []byte{'M', 'Z', 0x00, 0x01, 0x02})
	txt := write("note.txt", []byte("just text\n"))

	cases := []struct {
		name        string
		path        string
		file        string
		bin, script bool
	}{
		{"shebang", shebang, "script", false, true},
		{"sh extension", shExt, "plain.sh", false, true},
		{"binary", bin, "blob.bin", true, false},
		{"plain text", txt, "note.txt", false, false},
		{"missing file", filepath.Join(dir, "nope"), "nope", false, false},
	}
	for _, c := range cases {
		b, s := classifyFile(c.path, c.file)
		if b != c.bin || s != c.script {
			t.Errorf("%s: classifyFile = (%v,%v), want (%v,%v)", c.name, b, s, c.bin, c.script)
		}
	}
}

func TestMethodContextCommand(t *testing.T) {
	cur := t.TempDir()
	other := t.TempDir()

	mk := func(active int, entries []Entry, cursor int, marked map[string]bool) *AFM {
		a := &AFM{}
		a.paths[0] = cur
		a.paths[1] = other
		a.activePane = active
		a.entries[active] = entries
		a.cursors[active] = cursor
		a.marked = marked
		return a
	}

	t.Run("selected and marked", func(t *testing.T) {
		name := "file with 'quote'.txt"
		a := mk(0, []Entry{{Name: name}}, 0, map[string]bool{
			filepath.Join(cur, "b.txt"): true,
			filepath.Join(cur, "a.txt"): true,
			filepath.Join(other, "x"):   true,
		})
		got := a.methodContextCommand("me prop")

		wantSel := "AFM_SELECTED=" + shellQuote(filepath.Join(cur, name))
		if !strings.Contains(got, wantSel) {
			t.Errorf("missing %q in %q", wantSel, got)
		}
		wantCur := "AFM_CURRENT_DIR=" + shellQuote(cur)
		if !strings.Contains(got, wantCur) {
			t.Errorf("missing %q in %q", wantCur, got)
		}
		wantOther := "AFM_OTHER_DIR=" + shellQuote(other)
		if !strings.Contains(got, wantOther) {
			t.Errorf("missing %q in %q", wantOther, got)
		}

		// Отмеченные: только из текущего каталога, отсортированы.
		wantMarked := []string{filepath.Join(cur, "a.txt"), filepath.Join(cur, "b.txt")}
		sort.Strings(wantMarked)
		data, _ := json.Marshal(wantMarked)
		wantJSON := "AFM_MARKED_JSON=" + shellQuote(string(data))
		if !strings.Contains(got, wantJSON) {
			t.Errorf("missing %q in %q", wantJSON, got)
		}
		if !strings.HasSuffix(got, " me prop") {
			t.Errorf("command must be appended at the end: %q", got)
		}
	})

	t.Run("no selection", func(t *testing.T) {
		a := mk(0, nil, 0, nil)
		got := a.methodContextCommand("me prop")
		if !strings.Contains(got, "AFM_SELECTED=''") {
			t.Errorf("expected empty selected in %q", got)
		}
	})

	t.Run("virtual entry is not selected", func(t *testing.T) {
		a := mk(0, []Entry{{Name: "tmp_mnt [SB]", Virtual: true}}, 0, nil)
		got := a.methodContextCommand("me prop")
		if !strings.Contains(got, "AFM_SELECTED=''") {
			t.Errorf("virtual entry must not be selected: %q", got)
		}
	})
}

type recordingObserver struct {
	bytes int64
	files []string
}

func (o *recordingObserver) addBytes(n int64) { o.bytes += n }
func (o *recordingObserver) setFile(name string) {
	o.files = append(o.files, name)
}

func TestCopyPathObsReportsNestedBytes(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "b"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	obs := &recordingObserver{}
	dst := filepath.Join(dir, "dst")
	if err := copyPathObs(src, dst, obs); err != nil {
		t.Fatal(err)
	}
	if obs.bytes != 8 {
		t.Errorf("reported bytes = %d, want 8", obs.bytes)
	}
	if len(obs.files) < 2 {
		t.Errorf("observer saw files %v, want nested files too", obs.files)
	}
}

func TestTotalSizeOf(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	total, files := totalSizeOf([]string{dir})
	if total != 8 || files != 2 {
		t.Fatalf("totalSizeOf = (%d,%d), want (8,2)", total, files)
	}
}

func TestFormatSize(t *testing.T) {
	cases := map[int64]string{
		0:           "0B",
		1023:        "1023B",
		1024:        "1.0KiB",
		1536:        "1.5KiB",
		1024 * 1024: "1.0MiB",
	}
	for in, want := range cases {
		if got := formatSize(in); got != want {
			t.Errorf("formatSize(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestCacheAndBookmarkPathsUseXDG(t *testing.T) {
	cache := t.TempDir()
	config := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("XDG_CONFIG_HOME", config)
	if got, want := sbMountRoot(), filepath.Join(cache, "afm", "tmp_mnt"); got != want {
		t.Errorf("sbMountRoot = %q, want %q", got, want)
	}
	if got, want := bookmarkFile(), filepath.Join(config, "afm", "bookmarks"); got != want {
		t.Errorf("bookmarkFile = %q, want %q", got, want)
	}
}

func TestGetMeMethodsUsesUserConfigDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	meDir := filepath.Join(dir, "me")
	if err := os.MkdirAll(meDir, 0o755); err != nil {
		t.Fatal(err)
	}
	list := "# comment\nfoo\neap\nlns\n"
	if err := os.WriteFile(filepath.Join(meDir, "me_list"), []byte(list), 0o644); err != nil {
		t.Fatal(err)
	}
	got := getMeMethods()
	want := []string{"foo", "eap", "lns"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("getMeMethods = %v, want %v", got, want)
	}
}

func TestOperationProgressCancel(t *testing.T) {
	canceled := make(chan struct{})
	p := &operationProgress{cancel: func() { close(canceled) }}
	p.requestCancel()
	select {
	case <-canceled:
	default:
		t.Fatal("requestCancel did not call cancel")
	}
	_, _, _, _, _, _, canceling := p.snapshot()
	if !canceling {
		t.Fatal("canceling state not set")
	}
}

func TestOperationProgressConcurrent(t *testing.T) {
	p := &operationProgress{cancel: func() {}}
	var wg sync.WaitGroup
	wg.Add(4)
	go func() { defer wg.Done(); p.addBytes(10) }()
	go func() { defer wg.Done(); p.setFile("f") }()
	go func() { defer wg.Done(); p.setTotals(100, 2) }()
	go func() { defer wg.Done(); p.requestCancel() }()
	wg.Wait()
	if p.bytesDone() != 10 {
		t.Fatalf("bytesDone = %d, want 10", p.bytesDone())
	}
}

func TestCopyDirContextCanceled(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dst := filepath.Join(dir, "dst")
	err := copyDirContext(ctx, src, dst, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("copyDirContext = %v, want context.Canceled", err)
	}
	if _, statErr := os.Lstat(dst); !os.IsNotExist(statErr) {
		t.Errorf("canceled copy must not leave destination, Lstat=%v", statErr)
	}
}

func TestCreateSymlink(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.txt")
	if err := os.WriteFile(src, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "link.txt")
	if err := createSymlink(src, dst); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("created object is not a symlink: mode=%v", fi.Mode())
	}
	target, err := os.Readlink(dst)
	if err != nil {
		t.Fatal(err)
	}
	if target != src {
		t.Errorf("link target = %q, want %q", target, src)
	}
	if err := createSymlink(src, dst); err == nil {
		t.Fatal("expected error when destination already exists")
	}
	if err := createSymlink("relative", filepath.Join(dir, "other")); err == nil {
		t.Fatal("expected error for relative source")
	}
}

func TestCopyPathSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink("target.txt", link); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "link-copy")
	if err := copyPath(link, dst); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("copy of symlink is not a symlink: mode=%v", fi.Mode())
	}
	got, err := os.Readlink(dst)
	if err != nil {
		t.Fatal(err)
	}
	if got != "target.txt" {
		t.Errorf("link target = %q, want %q", got, "target.txt")
	}
}

// Каталог с циклической ссылкой должен копироваться без зацикливания,
// а сама ссылка — сохраняться как ссылка.
func TestCopyDirCyclicSymlink(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("..", filepath.Join(src, "sub", "up")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "dst")

	done := make(chan error, 1)
	go func() { done <- copyDir(src, dst) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("copyDir hung on cyclic symlink")
	}

	fi, err := os.Lstat(filepath.Join(dst, "sub", "up"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Error("cyclic symlink was not preserved as a symlink")
	}
}

// Специальные файлы (FIFO) не поддерживаются: копирование обязано вернуть
// ошибку, а частично созданный каталог — откатиться.
func TestCopyDirSpecialFileRollback(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("mkfifo is linux-only here")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(src, "pipe"), 0o644); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	dst := filepath.Join(dir, "dst")
	if err := copyDir(src, dst); err == nil {
		t.Fatal("expected error when copying a FIFO")
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Errorf("dst should be rolled back, Lstat err=%v", err)
	}
}

func TestCopyFilePreservesModeAndMtime(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a")
	if err := os.WriteFile(src, []byte("data"), 0o640); err != nil {
		t.Fatal(err)
	}
	mt := time.Unix(1000000000, 0)
	if err := os.Chtimes(src, mt, mt); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "b")
	if err := copyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	si, _ := os.Stat(src)
	di, _ := os.Stat(dst)
	if di.Mode().Perm() != si.Mode().Perm() {
		t.Errorf("mode = %v, want %v", di.Mode().Perm(), si.Mode().Perm())
	}
	if !di.ModTime().Equal(si.ModTime()) {
		t.Errorf("mtime = %v, want %v", di.ModTime(), si.ModTime())
	}
}

func TestDocWrappedLines(t *testing.T) {
	a := &AFM{}
	a.docText = "aaaa\n\n你好世界\nx\ry"
	got := a.docWrappedLines(2)
	want := []string{"aa", "aa", "", "你", "好", "世", "界", "xy"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("docWrappedLines(2) = %q, want %q", got, want)
	}
}

func TestReadDirSymlinkFlag(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "real.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.txt", filepath.Join(dir, "good_link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nowhere", filepath.Join(dir, "bad_link")); err != nil {
		t.Fatal(err)
	}

	entries, err := readDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Entry{}
	for _, e := range entries {
		got[e.Name] = e
	}
	if e, ok := got["real.txt"]; !ok || e.Symlink || e.Broken {
		t.Errorf("real.txt must be a regular file, got %+v", e)
	}
	if e, ok := got["good_link"]; !ok || !e.Symlink || e.Broken {
		t.Errorf("good_link must be a non-broken symlink, got %+v", e)
	}
	if e, ok := got["bad_link"]; !ok || !e.Symlink || !e.Broken {
		t.Errorf("bad_link must be a broken symlink, got %+v", e)
	}
}

// На русской раскладке клавиша "/" даёт "." или "," — поиск по закладкам
// должен запускаться и с этих символов, а не только с "/".
func TestBookmarkSearchStartsFromLayoutVariant(t *testing.T) {
	cases := []struct {
		r   rune
		mod tcell.ModMask
	}{
		{'/', tcell.ModNone},
		{'.', tcell.ModNone},
		{',', tcell.ModShift},
		{'?', tcell.ModShift},
	}
	root := t.TempDir()
	dev := filepath.Join(root, "DEV")
	other := filepath.Join(root, "mnt")
	for _, c := range cases {
		a := &AFM{bookmarks: []string{dev, other}}
		a.handleBookmarksInput(tcell.NewEventKey(tcell.KeyRune, c.r, c.mod))
		if !a.bookmarkSearching {
			t.Fatalf("%q: поиск не запустился", c.r)
		}
		if a.bookmarkQuery != "" {
			t.Fatalf("%q: триггер поиска не должен попадать в запрос: %q", c.r, a.bookmarkQuery)
		}
		for _, r := range "DEV" {
			a.handleBookmarksInput(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
		}
		if got := a.filteredBookmarks(); len(got) != 1 || got[0] != dev {
			t.Fatalf("%q: неверная фильтрация: %v", c.r, got)
		}
	}
}

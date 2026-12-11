package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// copyToClipboard копирует текст в системный буфер обмена.
// Поддерживаются Wayland (wl-copy) и X11 (xclip/xsel).
func copyToClipboard(value string) error {
	commands := []struct {
		name string
		args []string
	}{
		{name: "xclip", args: []string{"-selection", "clipboard"}},
		{name: "xsel", args: []string{"--clipboard", "--input"}},
		{name: "wl-copy"},
	}

	var failures []string
	for _, item := range commands {
		path, err := exec.LookPath(item.name)
		if err != nil {
			continue
		}

		cmd := exec.Command(path, item.args...)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: stdin: %v", item.name, err))
			continue
		}
		if err := cmd.Start(); err != nil {
			_ = stdin.Close()
			failures = append(failures, fmt.Sprintf("%s: запуск: %v", item.name, err))
			continue
		}

		// Не вызываем Run/CombinedOutput: xclip и xsel могут оставаться
		// активными, пока владеют выделением. Ожидание здесь блокировало UI.
		_, writeErr := io.WriteString(stdin, value)
		closeErr := stdin.Close()
		if writeErr != nil || closeErr != nil {
			_ = cmd.Process.Kill()
			go func() { _ = cmd.Wait() }()
			if writeErr != nil {
				failures = append(failures, fmt.Sprintf("%s: запись: %v", item.name, writeErr))
			} else {
				failures = append(failures, fmt.Sprintf("%s: закрытие stdin: %v", item.name, closeErr))
			}
			continue
		}

		// Сбор процесса выполняется в фоне, чтобы интерфейс не зависал.
		go func() { _ = cmd.Wait() }()
		return nil
	}

	if len(failures) > 0 {
		return fmt.Errorf("не удалось записать в буфер обмена (%s)", strings.Join(failures, "; "))
	}
	return fmt.Errorf("не найдена утилита буфера обмена (установи xclip, xsel или wl-clipboard)")
}

// copyToPrimary копирует текст в PRIMARY (вставка средней кнопкой мыши).
// Использует ту же неблокирующую схему, что и copyToClipboard.
func copyToPrimary(value string) error {
	commands := []struct {
		name string
		args []string
	}{
		{"xclip", []string{"-selection", "primary"}},
		{"xsel", []string{"--primary", "--input"}},
		{"wl-copy", []string{"--primary"}},
	}
	var failures []string
	for _, item := range commands {
		path, err := exec.LookPath(item.name)
		if err != nil {
			continue
		}
		cmd := exec.Command(path, item.args...)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: stdin: %v", item.name, err))
			continue
		}
		if err := cmd.Start(); err != nil {
			_ = stdin.Close()
			failures = append(failures, fmt.Sprintf("%s: запуск: %v", item.name, err))
			continue
		}
		_, writeErr := io.WriteString(stdin, value)
		closeErr := stdin.Close()
		if writeErr != nil || closeErr != nil {
			_ = cmd.Process.Kill()
			go func() { _ = cmd.Wait() }()
			if writeErr != nil {
				failures = append(failures, fmt.Sprintf("%s: запись: %v", item.name, writeErr))
			} else {
				failures = append(failures, fmt.Sprintf("%s: закрытие stdin: %v", item.name, closeErr))
			}
			continue
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
	if len(failures) > 0 {
		return fmt.Errorf("PRIMARY: %s", strings.Join(failures, "; "))
	}
	return fmt.Errorf("нет xclip, xsel или wl-copy для PRIMARY")
}

// copyFileObjectToClipboard помещает файл в буфер как URI, а не как текст пути.
// Поддержка вставки файла зависит от принимающего приложения (включая браузер).
func copyFileObjectsToClipboard(paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("нет файлов для копирования")
	}
	var uris []string
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return fmt.Errorf("не файл и не каталог: %s", path)
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		uris = append(uris, (&url.URL{Scheme: "file", Path: abs}).String())
	}
	payload := strings.Join(uris, "\r\n") + "\r\n"
	var cmd *exec.Cmd
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if bin, e := exec.LookPath("wl-copy"); e == nil {
			cmd = exec.Command(bin, "--type", "text/uri-list")
		}
	}
	if cmd == nil {
		if bin, e := exec.LookPath("xclip"); e == nil {
			cmd = exec.Command(bin, "-selection", "clipboard", "-t", "text/uri-list", "-i")
		}
	}
	if cmd == nil {
		return fmt.Errorf("требуется xclip (X11) или wl-copy (Wayland)")
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}
	_, writeErr := io.WriteString(stdin, payload)
	closeErr := stdin.Close()
	if writeErr != nil || closeErr != nil {
		_ = cmd.Process.Kill()
		go func() { _ = cmd.Wait() }()
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// clipboardFilePaths reads file objects, not the textual path copied by Alt+4.
func clipboardFilePaths() ([]string, error) {
	var cmd *exec.Cmd
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if bin, err := exec.LookPath("wl-paste"); err == nil {
			cmd = exec.CommandContext(ctx, bin, "--no-newline", "--type", "text/uri-list")
		}
	}
	if cmd == nil {
		if bin, err := exec.LookPath("xclip"); err == nil {
			cmd = exec.CommandContext(ctx, bin, "-selection", "clipboard", "-t", "text/uri-list", "-o")
		}
	}
	if cmd == nil {
		return nil, fmt.Errorf("для вставки нужен xclip (X11) или wl-paste (Wayland)")
	}
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("буфер не содержит файлов в формате text/uri-list")
	}
	seen := make(map[string]bool)
	var paths []string
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") {
			return nil, fmt.Errorf("неподдерживаемый URI: %s", line)
		}
		path, err := url.PathUnescape(u.EscapedPath())
		if err != nil || !filepath.IsAbs(path) {
			return nil, fmt.Errorf("некорректный путь в буфере: %s", line)
		}
		path = filepath.Clean(path)
		if !seen[path] {
			paths = append(paths, path)
			seen[path] = true
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("в буфере нет файлов")
	}
	return paths, nil
}

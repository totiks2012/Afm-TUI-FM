package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// copyObserver получает ход копирования: уже перенесённые байты и текущий объект.
type copyObserver interface {
	addBytes(int64)
	setFile(string)
}

type copyProgressWriter struct {
	w   io.Writer
	obs copyObserver
}

func (p copyProgressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	if n > 0 {
		p.obs.addBytes(int64(n))
	}
	return n, err
}

func copyPath(src, dst string) error {
	return copyPathContext(context.Background(), src, dst, nil)
}

func copyPathObs(src, dst string, obs copyObserver) error {
	return copyPathContext(context.Background(), src, dst, obs)
}

func copyPathContext(ctx context.Context, src, dst string, obs copyObserver) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if filepath.Clean(src) == filepath.Clean(dst) {
		return fmt.Errorf("источник и назначение совпадают: %s", src)
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		return copySymlink(src, dst)
	case info.IsDir():
		if rel, err := filepath.Rel(src, dst); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("нельзя копировать каталог внутрь самого себя")
		}
		return copyDirContext(ctx, src, dst, obs)
	case info.Mode().IsRegular():
		if existing, err := os.Lstat(dst); err == nil && existing.IsDir() {
			return fmt.Errorf("назначение является каталогом: %s", dst)
		} else if err != nil && !os.IsNotExist(err) {
			return err
		}
		return copyFileContext(ctx, src, dst, obs)
	default:
		return fmt.Errorf("неподдерживаемый тип файла: %s", src)
	}
}

// copySymlink воссоздаёт символическую ссылку как ссылку, не разыменовывая её.
// Это исключает бесконечную рекурсию на циклических ссылках и сохраняет ссылки.
func copySymlink(src, dst string) error {
	target, err := os.Readlink(src)
	if err != nil {
		return err
	}
	if existing, err := os.Lstat(dst); err == nil {
		if existing.IsDir() {
			return fmt.Errorf("назначение является каталогом: %s", dst)
		}
		if err := os.Remove(dst); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Symlink(target, dst)
}

// createSymlink создаёт символическую ссылку dst на абсолютный путь src.
func createSymlink(src, dst string) error {
	if filepath.Clean(src) == filepath.Clean(dst) {
		return fmt.Errorf("источник и ссылка совпадают: %s", src)
	}
	if !filepath.IsAbs(src) {
		return fmt.Errorf("источник должен быть абсолютным: %s", src)
	}
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("назначение уже существует: %s", dst)
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Symlink(src, dst)
}

// permBits — права доступа с сохранением setuid/setgid/sticky.
func permBits(m os.FileMode) os.FileMode {
	return m.Perm() | (m & (os.ModeSetuid | os.ModeSetgid | os.ModeSticky))
}

// syncDir best-effort фиксирует каталог на диске после переименования.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// movePath перемещает файл/каталог. Если Rename невозможен из-за разных
// файловых систем, выполняет копирование и только затем удаляет источник.
func movePath(src, dst string) error {
	return movePathContext(context.Background(), src, dst, nil)
}

func movePathObs(src, dst string, obs copyObserver) error {
	return movePathContext(context.Background(), src, dst, obs)
}

func movePathContext(ctx context.Context, src, dst string, obs copyObserver) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if filepath.Clean(src) == filepath.Clean(dst) {
		return nil
	}
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("назначение уже существует: %s", dst)
	} else if !os.IsNotExist(err) {
		return err
	}

	if err := os.Rename(src, dst); err == nil {
		return nil
	} else if !errors.Is(err, syscall.EXDEV) {
		return err
	}

	if err := copyPathContext(ctx, src, dst, obs); err != nil {
		return fmt.Errorf("копирование не удалось: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("перемещение прервано после копирования: %w", err)
	}
	if err := os.RemoveAll(src); err != nil {
		return fmt.Errorf("скопировано, но исходник удалить не удалось: %w", err)
	}
	return nil
}

func copyFile(src, dst string) error {
	return copyFileContext(context.Background(), src, dst, nil)
}

func copyFileObs(src, dst string, obs copyObserver) error {
	return copyFileContext(context.Background(), src, dst, obs)
}

func copyFileContext(ctx context.Context, src, dst string, obs copyObserver) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if obs != nil {
		obs.setFile(filepath.Base(src))
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	// Пишем во временный файл: ошибка чтения не уничтожит старую копию.
	out, err := os.CreateTemp(filepath.Dir(dst), ".afm-copy-*")
	if err != nil {
		return err
	}
	tmp := out.Name()
	defer os.Remove(tmp)
	if err = out.Chmod(permBits(info.Mode())); err != nil {
		// setuid/setgid/sticky могут быть запрещены — деградируем до обычных прав.
		if err = out.Chmod(info.Mode().Perm()); err != nil {
			out.Close()
			return err
		}
	}
	var w io.Writer = out
	if obs != nil {
		w = copyProgressWriter{w: out, obs: obs}
	}
	if _, err = io.Copy(w, contextReader{ctx: ctx, r: in}); err != nil {
		out.Close()
		return err
	}
	if err = out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp, dst); err != nil {
		return err
	}
	// Best-effort: сохранить mtime и зафиксировать каталог назначения.
	_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
	syncDir(filepath.Dir(dst))
	return nil
}

// copyDir копирует каталог рекурсивно. При ошибке, если целевой каталог был
// создан этой операцией, он удаляется (частичный результат не остаётся).
func copyDir(src, dst string) error {
	return copyDirContext(context.Background(), src, dst, nil)
}

func copyDirObs(src, dst string, obs copyObserver) error {
	return copyDirContext(context.Background(), src, dst, obs)
}

func copyDirContext(ctx context.Context, src, dst string, obs copyObserver) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	_, statErr := os.Lstat(dst)
	if statErr != nil && !os.IsNotExist(statErr) {
		return statErr
	}
	created := os.IsNotExist(statErr)

	if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		if created {
			_ = os.RemoveAll(dst)
		}
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			if created {
				_ = os.RemoveAll(dst)
			}
			return err
		}
		s := filepath.Join(src, entry.Name())
		d := filepath.Join(dst, entry.Name())
		if err := copyPathContext(ctx, s, d, obs); err != nil {
			if created {
				_ = os.RemoveAll(dst)
			}
			return err
		}
	}
	syncDir(filepath.Dir(dst))
	return nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// totalSizeOf считает суммарный размер обычных файлов и их количество.
func totalSizeOf(paths []string) (int64, int) {
	return totalSizeOfContext(context.Background(), paths)
}

func totalSizeOfContext(ctx context.Context, paths []string) (int64, int) {
	var total int64
	files := 0
	for _, root := range paths {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if ctx.Err() != nil {
				return filepath.SkipAll
			}
			if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			info, err := d.Info()
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
			total += info.Size()
			files++
			return nil
		})
	}
	return total, files
}

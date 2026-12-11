package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// cleanMavCaches удаляет распаковки mav при выходе из tmp_mnt.
// Точки монтирования msb не затрагиваются: удаляются только каталоги,
// для которых есть маркер в кэше mav.
func cleanMavCaches() {
	root := afmCacheRoot()
	if root == "" {
		return
	}
	stateRoot := filepath.Join(root, "mav")
	mountRoot := filepath.Clean(filepath.Join(root, "tmp_mnt"))
	entries, err := os.ReadDir(stateRoot)
	if err != nil {
		return
	}
	for _, de := range entries {
		name := de.Name()
		if de.IsDir() || !strings.HasSuffix(name, ".archive.ready") {
			continue
		}
		cacheName := strings.TrimSuffix(name, ".ready")
		if cacheName == "" || strings.ContainsRune(cacheName, os.PathSeparator) {
			continue
		}
		cache := filepath.Join(mountRoot, cacheName)
		if info, statErr := os.Lstat(cache); statErr == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			_ = os.RemoveAll(cache)
		}
		_ = os.Remove(filepath.Join(stateRoot, name))
	}
}

// isMountPoint сообщает, является ли path точкой монтирования.
// Пути с пробелами в /proc/self/mounts закодированы как \040.
func isMountPoint(path string) bool {
	data, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return false
	}
	want := filepath.Clean(path)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		mp := strings.ReplaceAll(fields[1], `\040`, " ")
		if filepath.Clean(mp) == want {
			return true
		}
	}
	return false
}

// unmountMsbCaches размонтирует образы msb при выходе из tmp_mnt.
// Занятые точки (вторая панель внутри) остаются: umount не форсируется.
func unmountMsbCaches() {
	root := filepath.Clean(sbMountRoot())
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, de := range entries {
		if !de.IsDir() {
			continue
		}
		mp := filepath.Join(root, de.Name())
		if !isMountPoint(mp) {
			continue
		}
		var cmd *exec.Cmd
		if os.Geteuid() == 0 {
			cmd = exec.Command("umount", "--", mp)
		} else {
			cmd = exec.Command("sudo", "-n", "umount", "--", mp)
		}
		if err := cmd.Run(); err != nil {
			continue
		}
		_ = os.Remove(mp)
	}
}

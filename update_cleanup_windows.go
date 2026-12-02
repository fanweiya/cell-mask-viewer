package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func startUpdateCleanup() {
	executable, err := os.Executable()
	if err != nil {
		panic(fmt.Errorf("获取程序路径失败：%w", err))
	}
	go func() {
		if err := cleanUpdateBackups(filepath.Dir(executable), filepath.Base(executable)); err != nil {
			panic(err)
		}
	}()
}

func cleanUpdateBackups(directory, executableName string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("读取更新目录失败：%w", err)
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !isUpdateBackup(entry.Name(), executableName) {
			continue
		}
		if err := removeUpdateBackup(filepath.Join(directory, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func isUpdateBackup(name, executableName string) bool {
	name = strings.ToLower(name)
	for _, original := range []string{executableName, "CellMaskViewer.exe", ".mygo-files", "icon.ico", "icon.png"} {
		prefix := "." + strings.ToLower(original) + ".old-"
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		text := strings.TrimPrefix(name, prefix)
		pid, err := strconv.ParseUint(text, 10, 32)
		return err == nil && pid > 0 && strconv.FormatUint(pid, 10) == text
	}
	return false
}

func removeUpdateBackup(path string) error {
	deadline := time.Now().Add(30 * time.Second)
	for {
		err := os.Remove(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if !errors.Is(err, syscall.Errno(5)) && !errors.Is(err, syscall.Errno(32)) && !errors.Is(err, syscall.Errno(33)) {
			return fmt.Errorf("删除更新备份失败 %s：%w", path, err)
		}
		if time.Now().Add(200 * time.Millisecond).After(deadline) {
			return fmt.Errorf("等待更新备份释放超过30秒 %s：%w", path, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

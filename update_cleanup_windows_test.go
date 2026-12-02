package main

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func cleanupTestDirectory(t *testing.T) string {
	t.Helper()
	base, err := filepath.Abs(".verification")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	directory, err := os.MkdirTemp(base, "update-cleanup-")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(directory, base+string(os.PathSeparator)) {
		t.Fatalf("测试目录超出工作目录：%s", directory)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(directory); err != nil {
			t.Error(err)
		}
	})
	return directory
}

func copyCleanupTestFile(t *testing.T, source, target string) {
	t.Helper()
	input, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	output, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(output, input)
	closeOutputErr := output.Close()
	closeInputErr := input.Close()
	if copyErr != nil {
		t.Fatal(copyErr)
	}
	if closeOutputErr != nil {
		t.Fatal(closeOutputErr)
	}
	if closeInputErr != nil {
		t.Fatal(closeInputErr)
	}
}

func TestUpdateCleanupWaitsForWindowsFileRelease(t *testing.T) {
	directory := cleanupTestDirectory(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(directory, ".CellMaskViewer.exe.old-"+strconv.Itoa(os.Getpid()))
	copyCleanupTestFile(t, executable, backup)
	path, err := syscall.UTF16PtrFromString(backup)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(path, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	t.Cleanup(func() {
		if !released {
			if err := syscall.CloseHandle(handle); err != nil {
				t.Error(err)
			}
		}
	})
	completed := make(chan error, 1)
	go func() { completed <- cleanUpdateBackups(directory, "CellMaskViewer.exe") }()
	select {
	case err := <-completed:
		t.Fatalf("文件仍被 Windows 占用时清理提前结束：%v", err)
	case <-time.After(450 * time.Millisecond):
	}
	if err := syscall.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	released = true
	select {
	case err := <-completed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Windows 释放文件后清理未完成")
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatalf("更新备份仍然存在：%v", err)
	}
}

func TestUpdateCleanupPreservesApplicationFiles(t *testing.T) {
	directory := cleanupTestDirectory(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pid := strconv.Itoa(os.Getpid())
	backups := []struct{ original, source string }{
		{"renamed.exe", executable},
		{"CellMaskViewer.exe", executable},
		{".mygo-files", executable},
		{"icon.ico", "resources/icon.ico"},
		{"icon.png", "resources/icon.png"},
	}
	for _, backup := range backups {
		copyCleanupTestFile(t, backup.source, filepath.Join(directory, "."+backup.original+".old-"+pid))
	}
	preserved := []string{"CellMaskViewer.exe", ".notes.old-" + pid, ".CellMaskViewer.exe.old-0", ".CellMaskViewer.exe.old-not-a-pid"}
	for _, name := range preserved {
		copyCleanupTestFile(t, executable, filepath.Join(directory, name))
	}
	for _, name := range []string{".mygo-files", "icon.ico", "icon.png"} {
		source := executable
		if name != ".mygo-files" {
			source = filepath.Join("resources", name)
		}
		copyCleanupTestFile(t, source, filepath.Join(directory, name))
		preserved = append(preserved, name)
	}
	backupDirectory := filepath.Join(directory, ".CellMaskViewer.exe.old-12345")
	if err := os.Mkdir(backupDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	copyCleanupTestFile(t, "resources/icon.png", filepath.Join(backupDirectory, "icon.png"))
	if err := cleanUpdateBackups(directory, "renamed.exe"); err != nil {
		t.Fatal(err)
	}
	for _, backup := range backups {
		path := filepath.Join(directory, "."+backup.original+".old-"+pid)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("更新备份未删除 %s：%v", path, err)
		}
	}
	for _, name := range preserved {
		if _, err := os.Stat(filepath.Join(directory, name)); err != nil {
			t.Fatalf("需要保留的文件无法读取 %s：%v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(backupDirectory, "icon.png")); err != nil {
		t.Fatalf("更新目录中的文件无法读取：%v", err)
	}
}

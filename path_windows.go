package main

import "syscall"

const maxLongPath = 240

func longPath(path string) string {
	if len(path) < maxLongPath {
		return path
	}
	if len(path) >= 4 && path[0] == '\\' && path[1] == '\\' && (path[2] == '?' || path[2] == '.') {
		return path
	}
	abs, err := syscall.FullPath(path)
	if err != nil {
		return path
	}
	if len(abs) >= 2 && abs[1] == ':' {
		return `\\?\` + abs
	}
	return `\\?\UNC\` + abs[2:]
}

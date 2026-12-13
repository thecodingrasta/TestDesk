package toolchain

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// virtualEnvNames are the folder names projects conventionally give a Python
// virtual environment, in the order they are preferred.
var virtualEnvNames = []string{".venv", "venv", "env", ".env"}

// ResolveProjectTool finds a Python-ecosystem executable such as pytest inside
// the project's own virtual environment. A project that keeps its tools in a
// virtualenv has nothing on PATH, and running the bare name would fail even
// though the project is healthy.
//
// It returns the absolute path and true only when the project has a virtualenv
// that contains the tool. Otherwise the caller keeps using the bare name, and
// PATH resolution behaves exactly as before.
func ResolveProjectTool(workingDir string, name string) (string, bool) {
	return resolveProjectTool(workingDir, name, runtime.GOOS, fileExists)
}

func resolveProjectTool(workingDir string, name string, goos string, exists func(string) bool) (string, bool) {
	if workingDir == "" || name == "" || strings.ContainsAny(name, `/\`) {
		return "", false
	}
	binDir, suffixes := "bin", []string{""}
	if goos == "windows" {
		binDir, suffixes = "Scripts", []string{".exe", ".cmd", ".bat"}
	}
	for _, env := range virtualEnvNames {
		// A real virtualenv has pyvenv.cfg; this stops an unrelated "env" folder
		// from being treated as one.
		if !exists(filepath.Join(workingDir, env, "pyvenv.cfg")) {
			continue
		}
		for _, suffix := range suffixes {
			candidate := filepath.Join(workingDir, env, binDir, name+suffix)
			if exists(candidate) {
				return candidate, true
			}
		}
	}
	return "", false
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// IsProjectPythonTool reports whether exe is a bare Python tool name that a
// project virtualenv may provide.
func IsProjectPythonTool(exe string) bool {
	switch strings.ToLower(exe) {
	case "pytest", "py.test":
		return true
	}
	return false
}

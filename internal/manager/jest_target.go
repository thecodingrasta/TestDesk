package manager

import (
	"path/filepath"
	"reflect"
	"runtime"
	"strings"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
)

func isBuiltInJestTarget(provider domain.Provider) bool {
	generated := config.JestProvider()
	return provider.Kind == domain.ProviderJest && provider.Results == generated.Results && reflect.DeepEqual(provider.Run.Test, generated.Run.Test)
}

func jestResultStatus(test domain.TestCase, results []domain.TestResult, workingDir string) (bool, domain.Status) {
	if test.Selector == "" || len(results) == 0 {
		return false, domain.StatusUnknown
	}
	resolve := func(path string) string {
		path = filepath.FromSlash(path)
		if !filepath.IsAbs(path) {
			path = filepath.Join(workingDir, path)
		}
		path = filepath.Clean(path)
		if runtime.GOOS == "windows" {
			path = strings.ToLower(path)
		}
		return path
	}
	expected := resolve(test.Selector)
	status := domain.StatusSkipped
	for _, result := range results {
		if result.File == "" || resolve(result.File) != expected {
			return false, domain.StatusUnknown
		}
		switch result.Status {
		case domain.StatusFailed:
			status = domain.StatusFailed
		case domain.StatusPassed:
			if status != domain.StatusFailed {
				status = domain.StatusPassed
			}
		case domain.StatusSkipped:
		default:
			return false, domain.StatusUnknown
		}
	}
	return true, status
}

// jestFileOutcome settles one file-level Jest entry from a provider-wide run.
// Jest is listed per file, so the entry stands for every test in that file: it
// failed if any of them failed, passed if any passed and none failed, and was
// skipped only if every one was. Results without a file, or for other files,
// say nothing about this entry.
func jestFileOutcome(test domain.TestCase, results []domain.TestResult, workingDir string) (domain.Status, string, int64, bool) {
	if test.Selector == "" {
		return domain.StatusUnknown, "", 0, false
	}
	resolve := func(path string) string {
		path = filepath.FromSlash(strings.ReplaceAll(path, `\`, "/"))
		if !filepath.IsAbs(path) {
			path = filepath.Join(workingDir, path)
		}
		path = filepath.Clean(path)
		if runtime.GOOS == "windows" {
			path = strings.ToLower(path)
		}
		return path
	}
	want := resolve(test.Selector)
	status := domain.StatusUnknown
	var message string
	var duration int64
	seen := false
	for _, result := range results {
		if result.File == "" || resolve(result.File) != want {
			continue
		}
		seen = true
		duration += result.DurationMillis
		switch result.Status {
		case domain.StatusFailed:
			status = domain.StatusFailed
			if message == "" {
				message = result.Message
				if message == "" {
					message = result.Name
				}
			}
		case domain.StatusPassed:
			if status != domain.StatusFailed {
				status = domain.StatusPassed
			}
		case domain.StatusSkipped:
			if status == domain.StatusUnknown {
				status = domain.StatusSkipped
			}
		default:
			// An inconclusive result in the file makes the whole file inconclusive.
			return domain.StatusUnknown, "", 0, false
		}
	}
	return status, message, duration, seen && status != domain.StatusUnknown
}

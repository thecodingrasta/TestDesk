package results

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

// reportScanSkips are directories that never hold a build's test reports, and
// that can be enormous. Build output directories are deliberately absent: the
// reports live inside them.
var reportScanSkips = map[string]bool{".git": true, "node_modules": true, ".gradle": true, "src": true, ".idea": true, ".testdesk": true}

// ParseJUnitModules reads the JUnit reports of every build module below root.
// A module's reports sit in a fixed place (target/surefire-reports for Maven,
// build/test-results/test for Gradle), given as suffix. Reports that were last
// written before since are ignored: a build tool leaves the reports of earlier
// runs in place, and a report from before this run says nothing about it.
func ParseJUnitModules(root, suffix string, since time.Time) ([]domain.TestResult, error) {
	suffix = "/" + strings.Trim(filepath.ToSlash(suffix), "/")
	var dirs []string
	err := filepath.WalkDir(root, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrPermission) {
				return fs.SkipDir
			}
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		if current != root && reportScanSkips[entry.Name()] {
			return fs.SkipDir
		}
		if strings.HasSuffix(filepath.ToSlash(current), suffix) {
			dirs = append(dirs, current)
			return fs.SkipDir
		}
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return []domain.TestResult{}, nil
	}
	if err != nil {
		return nil, err
	}
	sort.Strings(dirs)
	parsed := []domain.TestResult{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, item := range entries {
			name := item.Name()
			if item.IsDir() || !strings.HasPrefix(name, "TEST-") || !strings.HasSuffix(strings.ToLower(name), ".xml") {
				continue
			}
			info, err := item.Info()
			if err != nil || info.ModTime().Before(since) {
				continue
			}
			results, err := ParseJUnitFile(filepath.Join(dir, name))
			if err != nil {
				return nil, err
			}
			parsed = append(parsed, results...)
		}
	}
	return parsed, nil
}

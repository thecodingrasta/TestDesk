package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

// ConfigState identifies whether a registered project's configuration can be
// loaded without changing it.
type ConfigState string

const (
	ConfigValid        ConfigState = "valid"
	ConfigMissing      ConfigState = "missing"
	ConfigCorrupt      ConfigState = "corrupt"
	ConfigInaccessible ConfigState = "inaccessible"
)

// ErrCorruptConfig is returned when regeneration would replace a corrupt file
// without the caller's explicit permission.
var ErrCorruptConfig = errors.New("project configuration is corrupt")

// Inspection describes the on-disk configuration state of a project.
type Inspection struct {
	State  ConfigState
	Config domain.ProjectConfig
	Err    error
}

// Inspect distinguishes missing, corrupt and inaccessible configuration. A
// missing project directory or an unreadable file is reported as inaccessible,
// not as a missing configuration that can be regenerated.
func Inspect(projectRoot string) Inspection {
	root := strings.TrimSpace(projectRoot)
	if root == "" {
		return Inspection{State: ConfigInaccessible, Err: errors.New("project root is required")}
	}
	info, err := os.Stat(root)
	if err != nil {
		return Inspection{State: ConfigInaccessible, Err: err}
	}
	if !info.IsDir() {
		return Inspection{State: ConfigInaccessible, Err: fmt.Errorf("%s is not a directory", root)}
	}
	path := filepath.Join(root, FileName)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return Inspection{State: ConfigMissing}
	} else if err != nil {
		return Inspection{State: ConfigInaccessible, Err: err}
	}
	cfg, err := Load(root)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return Inspection{State: ConfigInaccessible, Err: err}
		}
		return Inspection{State: ConfigCorrupt, Err: err}
	}
	return Inspection{State: ConfigValid, Config: cfg}
}

// RecoveryOutcome describes what Regenerate changed.
type RecoveryOutcome string

const (
	RecoveryRegenerated RecoveryOutcome = "regenerated"
	RecoveryUnchanged   RecoveryOutcome = "unchanged"
	RecoveryReplaced    RecoveryOutcome = "replaced"
)

// RecoveryResult is the explicit result of a configuration recovery attempt.
type RecoveryResult struct {
	Config     domain.ProjectConfig `json:"config"`
	Outcome    RecoveryOutcome      `json:"outcome"`
	State      ConfigState          `json:"state"`
	BackupPath string               `json:"backupPath,omitempty"`
	Warnings   []string             `json:"warnings,omitempty"`
}

// Regenerate restores a usable configuration without overwriting a valid one.
// Missing configuration is regenerated from detection. Corrupt configuration
// requires replaceCorrupt and is first preserved under a timestamped backup
// name. The existing workspace directory and its history are never removed.
func Regenerate(projectRoot string, displayName string, replaceCorrupt bool) (RecoveryResult, error) {
	return RegenerateWithPrevious(projectRoot, displayName, replaceCorrupt, nil)
}

// RegenerateWithPrevious also preserves preferences from the last valid
// in-memory configuration when a file disappears or is replaced. Missing
// configuration retains custom providers; corrupt configuration is never
// silently reconstructed from a potentially stale custom provider list.
func RegenerateWithPrevious(projectRoot string, displayName string, replaceCorrupt bool, previous *domain.ProjectConfig) (RecoveryResult, error) {
	inspection := Inspect(projectRoot)
	switch inspection.State {
	case ConfigInaccessible:
		return RecoveryResult{State: inspection.State}, inspection.Err
	case ConfigValid:
		return RecoveryResult{Config: inspection.Config, Outcome: RecoveryUnchanged, State: ConfigValid}, nil
	case ConfigCorrupt:
		if !replaceCorrupt {
			return RecoveryResult{State: ConfigCorrupt}, fmt.Errorf("%w: %v", ErrCorruptConfig, inspection.Err)
		}
	case ConfigMissing:
	default:
		return RecoveryResult{State: inspection.State}, fmt.Errorf("unexpected configuration state %q", inspection.State)
	}

	result := RecoveryResult{State: inspection.State}
	if inspection.State == ConfigCorrupt {
		backupPath, err := preserveCorruptConfig(projectRoot)
		if err != nil {
			return RecoveryResult{State: ConfigCorrupt}, err
		}
		result.BackupPath = backupPath
		result.Outcome = RecoveryReplaced
		result.Warnings = append(result.Warnings, "The corrupt configuration was preserved at "+backupPath)
	} else {
		result.Outcome = RecoveryRegenerated
	}

	cfg := Detect(projectRoot)
	if previous != nil {
		if strings.TrimSpace(displayName) == "" && strings.TrimSpace(previous.Name) != "" {
			cfg.Name = previous.Name
		}
		if previous.Workspace != "" {
			cfg.Workspace = previous.Workspace
		}
		cfg.UI = previous.UI
		if inspection.State == ConfigMissing {
			cfg.Providers = MergeDetectedProviders(previous.Providers, cfg.Providers)
		}
	}
	if name := strings.TrimSpace(displayName); name != "" {
		cfg.Name = name
	}
	if len(cfg.Providers) == 0 {
		result.Warnings = append(result.Warnings, "No built-in test providers were detected; add a provider manually if this project uses a custom runner.")
	}
	if err := Save(projectRoot, cfg); err != nil {
		return RecoveryResult{State: inspection.State}, err
	}
	result.Config = cfg
	return result, nil
}

func preserveCorruptConfig(projectRoot string) (string, error) {
	source := filepath.Join(projectRoot, FileName)
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	target := filepath.Join(projectRoot, FileName+".corrupt-"+stamp+".bak")
	if err := os.Rename(source, target); err == nil {
		return target, nil
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(target, data, 0o600); err != nil {
		return "", err
	}
	return target, nil
}

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	DefaultConfigFileName = "ws.yaml"
	AppConfigDirName      = "withsecrets"
)

// ConfigFileNames lists project config filenames in search priority order.
var ConfigFileNames = []string{"ws.yaml", "withsecrets.yaml"}

// FindConfigFile searches for a project config file in the current directory and parents.
func FindConfigFile() (string, error) {
	currentDir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		for _, name := range ConfigFileNames {
			configPath := filepath.Join(currentDir, name)
			if _, err := os.Stat(configPath); err == nil {
				return configPath, nil
			}
		}

		parent := filepath.Dir(currentDir)
		if parent == currentDir {
			break
		}
		currentDir = parent
	}

	return "", fmt.Errorf("no config file found (%s); searched current directory and parents", stringsJoinConfigNames())
}

// MergeUpwards is how many parent directories to include when merging configs.
// Unlimited walks until the filesystem root. Levels 0 is only the start directory.
type MergeUpwards struct {
	Unlimited bool
	Levels    int
}

// ParseMergeUpwards accepts "infinity" or a non-negative integer.
// An empty string means infinity.
func ParseMergeUpwards(raw string) (MergeUpwards, error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "infinity") {
		return MergeUpwards{Unlimited: true}, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return MergeUpwards{}, fmt.Errorf("invalid --config-merge-upwards %q: want a non-negative integer or infinity", raw)
	}
	return MergeUpwards{Levels: n}, nil
}

// FindConfigFiles returns project config files from farthest to closest.
// start is a directory, a config file, or empty for the working directory.
// An explicit file is the closest file even when another config name sits beside it.
// levels counts parent directories above the start. Directories without a config still count.
// One file is chosen per directory, using ConfigFileNames priority.
func FindConfigFiles(start string, limit MergeUpwards) ([]string, error) {
	dir, explicit, err := resolveConfigStart(start)
	if err != nil {
		return nil, err
	}
	startDir := dir

	nearestFirst := make([]string, 0, limit.Levels+1)
	level := 0
	for {
		if level == 0 && explicit != "" {
			nearestFirst = append(nearestFirst, explicit)
		} else if p, ok := configFileInDir(dir); ok {
			nearestFirst = append(nearestFirst, p)
		}
		if !limit.Unlimited && level >= limit.Levels {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
		level++
	}

	if len(nearestFirst) == 0 {
		return nil, fmt.Errorf("no config file found (%s); searched %s and parents", stringsJoinConfigNames(), startDir)
	}

	for i, j := 0, len(nearestFirst)-1; i < j; i, j = i+1, j-1 {
		nearestFirst[i], nearestFirst[j] = nearestFirst[j], nearestFirst[i]
	}
	return nearestFirst, nil
}

// ExpandInheritedConfigs inserts each file's top-level inherits before that file.
// files are farthest-first absolute or relative config paths. The result is
// farthest-first, and a repeated path keeps its closest occurrence.
// Inherited files are not walked upward. Relative paths are resolved from the
// file that lists them. A cycle or a missing file names that file.
func ExpandInheritedConfigs(files []string) ([]string, error) {
	out := make([]string, 0, len(files))
	for _, file := range files {
		abs, err := filepath.Abs(file)
		if err != nil {
			return nil, err
		}
		expanded, err := expandInheritedConfig(filepath.Clean(abs), nil)
		if err != nil {
			return nil, err
		}
		out = append(out, expanded...)
	}
	return dedupeInheritPaths(out), nil
}

func expandInheritedConfig(path string, stack []string) ([]string, error) {
	for _, seen := range stack {
		if seen == path {
			return nil, fmt.Errorf("%s: inherits cycle through %s", stack[len(stack)-1], path)
		}
	}
	listed, err := readFileInherits(path)
	if err != nil {
		return nil, err
	}
	next := make([]string, len(stack)+1)
	copy(next, stack)
	next[len(stack)] = path
	out := make([]string, 0, len(listed)+1)
	for _, raw := range listed {
		abs, err := resolveInheritPath(path, raw)
		if err != nil {
			return nil, err
		}
		expanded, err := expandInheritedConfig(abs, next)
		if err != nil {
			return nil, err
		}
		out = append(out, expanded...)
	}
	out = append(out, path)
	return out, nil
}

func resolveInheritPath(fromFile, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%s: inherits an empty path", fromFile)
	}
	target := raw
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(fromFile), target)
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("%s: inherits %q: %w", fromFile, raw, err)
	}
	abs = filepath.Clean(abs)
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("%s: inherits %q: %w", fromFile, raw, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s: inherits %q: is a directory", fromFile, raw)
	}
	return abs, nil
}

func dedupeInheritPaths(paths []string) []string {
	last := make(map[string]int, len(paths))
	for i, path := range paths {
		last[path] = i
	}
	out := make([]string, 0, len(last))
	for i, path := range paths {
		if last[path] == i {
			out = append(out, path)
		}
	}
	return out
}

func resolveConfigStart(start string) (dir string, explicit string, err error) {
	if strings.TrimSpace(start) == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", "", err
		}
		abs, err := filepath.Abs(cwd)
		if err != nil {
			return "", "", err
		}
		return abs, "", nil
	}

	abs, err := filepath.Abs(start)
	if err != nil {
		return "", "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", "", fmt.Errorf("config path %s: %w", start, err)
	}
	if info.IsDir() {
		return abs, "", nil
	}
	return filepath.Dir(abs), abs, nil
}

func configFileInDir(dir string) (string, bool) {
	for _, name := range ConfigFileNames {
		candidate := filepath.Join(dir, name)
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	return "", false
}

func stringsJoinConfigNames() string {
	switch len(ConfigFileNames) {
	case 0:
		return DefaultConfigFileName
	case 1:
		return ConfigFileNames[0]
	default:
		result := ConfigFileNames[0]
		for _, name := range ConfigFileNames[1 : len(ConfigFileNames)-1] {
			result += ", " + name
		}
		return result + ", or " + ConfigFileNames[len(ConfigFileNames)-1]
	}
}

// GlobalConfigDir returns the directory for global withsecrets config (~/.config/withsecrets).
func GlobalConfigDir(homeDir string) string {
	return filepath.Join(homeDir, ".config", AppConfigDirName)
}

// CacheDir returns the withsecrets cache directory (~/.cache/withsecrets).
func CacheDir(homeDir string) string {
	return filepath.Join(homeDir, ".cache", AppConfigDirName)
}

// GUIDir returns the GUI cache directory (~/.cache/withsecrets/gui).
func GUIDir(homeDir string) string {
	return filepath.Join(CacheDir(homeDir), "gui")
}

// GUIWebDir returns the extracted GUI static assets directory.
func GUIWebDir(homeDir string) string {
	return filepath.Join(GUIDir(homeDir), "web")
}

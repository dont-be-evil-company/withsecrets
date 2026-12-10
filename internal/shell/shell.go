package shell

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Kind is a shell dialect for export and unset scripts.
type Kind string

const (
	Bash       Kind = "bash"
	Zsh        Kind = "zsh"
	Fish       Kind = "fish"
	Sh         Kind = "sh"
	PowerShell Kind = "powershell"
	Cmd        Kind = "cmd"

	// SourcedKeysVar records the names exported by the last ws source.
	// The value is "1:" plus the raw base64 of newline-joined names.
	SourcedKeysVar = "__WS_SOURCED_KEYS"
)

const keyListPrefix = "1:"

// Parse converts a --shell value into a dialect.
func Parse(name string) (Kind, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "bash":
		return Bash, nil
	case "zsh":
		return Zsh, nil
	case "fish":
		return Fish, nil
	case "sh":
		return Sh, nil
	case "powershell", "pwsh":
		return PowerShell, nil
	case "cmd":
		return Cmd, nil
	default:
		return "", fmt.Errorf("invalid --shell %q: want auto, bash, zsh, fish, sh, powershell, or cmd", name)
	}
}

// Resolve returns an explicit dialect, or detects one when name is empty or auto.
func Resolve(name string) (Kind, error) {
	if strings.TrimSpace(name) == "" || strings.EqualFold(strings.TrimSpace(name), "auto") {
		return Detect(), nil
	}
	return Parse(name)
}

// Detect chooses a dialect from the parent process, then $SHELL.
func Detect() Kind {
	if kind, ok := kindFromProcess(parentComm()); ok {
		return kind
	}
	if kind, ok := kindFromProcess(os.Getenv("SHELL")); ok {
		return kind
	}
	if runtime.GOOS == "windows" {
		return Cmd
	}
	return Sh
}

// ExportScript prints assignments for vars and unsets names that a previous
// source recorded but this one no longer exports. It also records the new names
// in SourcedKeysVar.
func ExportScript(kind Kind, vars map[string]string, previous []string) string {
	current := make([]string, 0, len(vars))
	for key := range vars {
		if key == SourcedKeysVar || key == "" {
			continue
		}
		current = append(current, key)
	}
	sort.Strings(current)

	dropped := make([]string, 0)
	for _, key := range previous {
		if key == "" || key == SourcedKeysVar {
			continue
		}
		if _, ok := vars[key]; !ok {
			dropped = append(dropped, key)
		}
	}
	sort.Strings(dropped)

	var b strings.Builder
	for _, key := range dropped {
		b.WriteString(unsetLine(kind, key))
		b.WriteByte('\n')
	}
	for _, key := range current {
		b.WriteString(exportLine(kind, key, vars[key]))
		b.WriteByte('\n')
	}
	b.WriteString(exportLine(kind, SourcedKeysVar, EncodeKeys(current)))
	b.WriteByte('\n')
	return b.String()
}

// UnsetScript prints commands that remove keys and the sourced-name marker.
func UnsetScript(kind Kind, keys []string) string {
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	var b strings.Builder
	seen := map[string]bool{}
	for _, key := range sorted {
		if key == "" || key == SourcedKeysVar || seen[key] {
			continue
		}
		seen[key] = true
		b.WriteString(unsetLine(kind, key))
		b.WriteByte('\n')
	}
	b.WriteString(unsetLine(kind, SourcedKeysVar))
	b.WriteByte('\n')
	return b.String()
}

// EncodeKeys serializes names for SourcedKeysVar.
func EncodeKeys(keys []string) string {
	cleaned := make([]string, 0, len(keys))
	for _, key := range keys {
		if key != "" && key != SourcedKeysVar {
			cleaned = append(cleaned, key)
		}
	}
	sort.Strings(cleaned)
	return keyListPrefix + base64.RawStdEncoding.EncodeToString([]byte(strings.Join(cleaned, "\n")))
}

// DecodeKeys reads a SourcedKeysVar value.
// ok is false when raw is empty or not a list this package wrote.
func DecodeKeys(raw string) (keys []string, ok bool) {
	if raw == "" || !strings.HasPrefix(raw, keyListPrefix) {
		return nil, false
	}
	payload, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(raw, keyListPrefix))
	if err != nil {
		return nil, false
	}
	if len(payload) == 0 {
		return nil, true
	}
	parts := strings.Split(string(payload), "\n")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out, true
}

func exportLine(kind Kind, key, value string) string {
	switch kind {
	case Fish:
		return "set -gx " + key + " " + quoteFish(value)
	case PowerShell:
		return "$env:" + key + " = " + quotePowerShell(value)
	case Cmd:
		return "set \"" + key + "=" + escapeCmd(value) + "\""
	default:
		return "export " + key + "=" + quotePOSIX(value)
	}
}

func unsetLine(kind Kind, key string) string {
	switch kind {
	case Fish:
		return "set -e " + key
	case PowerShell:
		return "Remove-Item -ErrorAction SilentlyContinue -Path Env:" + key
	case Cmd:
		return "set \"" + key + "=\""
	default:
		return "unset " + key
	}
}

func quotePOSIX(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func quoteFish(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `\'`) + "'"
}

func quotePowerShell(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// escapeCmd prepares a value for set "KEY=value".
// Percent signs and quotes are escaped. Newlines use cmd line continuation.
func escapeCmd(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch r {
		case '%':
			b.WriteString("%%")
		case '"':
			b.WriteString(`""`)
		case '\r':
			continue
		case '\n':
			b.WriteString("^\r\n")
		case '&', '|', '<', '>', '^', '!':
			b.WriteByte('^')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func kindFromProcess(name string) (Kind, bool) {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(name)))
	base = strings.TrimPrefix(base, "-")
	base = strings.TrimSuffix(base, ".exe")
	switch base {
	case "bash":
		return Bash, true
	case "zsh":
		return Zsh, true
	case "fish":
		return Fish, true
	case "sh", "dash", "ash":
		return Sh, true
	case "pwsh", "powershell":
		return PowerShell, true
	case "cmd":
		return Cmd, true
	default:
		return "", false
	}
}

func parentComm() string {
	if runtime.GOOS == "windows" {
		return parentCommWindows()
	}
	if runtime.GOOS == "linux" {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", os.Getppid()))
		if err == nil {
			return strings.TrimSpace(string(data))
		}
	}
	out, err := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(os.Getppid())).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

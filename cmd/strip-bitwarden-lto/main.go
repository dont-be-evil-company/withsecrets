// Command strip-bitwarden-lto rewrites the cached Bitwarden static library so
// Go can link it. The upstream archive embeds LLVM bitcode (.llvmbc), which
// current Go toolchains reject as a linker input.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func main() {
	cache := strings.TrimSpace(os.Getenv("GOMODCACHE"))
	if cache == "" {
		out, err := exec.Command("go", "env", "GOMODCACHE").Output()
		if err != nil {
			fatal(err)
		}
		cache = strings.TrimSpace(string(out))
	}
	matches, err := filepath.Glob(filepath.Join(cache, "github.com", "bitwarden", "sdk-go", "v2@*", "internal", "cinterface", "lib", hostLibDir(), "libbitwarden_c.a"))
	if err != nil {
		fatal(err)
	}
	if len(matches) == 0 {
		fmt.Fprintf(os.Stderr, "no bitwarden static libraries under %s\n", cache)
		return
	}
	objcopy, err := exec.LookPath("objcopy")
	if err != nil {
		fatal(fmt.Errorf("objcopy is required to strip Bitwarden LTO sections: %w", err))
	}
	for _, lib := range matches {
		if err := stripArchive(objcopy, lib); err != nil {
			fatal(fmt.Errorf("%s: %w", lib, err))
		}
		fmt.Println(lib)
	}
}

func stripArchive(objcopy, lib string) error {
	if !needsStrip(lib) {
		return nil
	}
	dir, err := os.MkdirTemp("", "bitwarden-lto-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	cmd := exec.Command("ar", "x", lib)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ar x: %w: %s", err, out)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var members []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".o") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		members = append(members, path)
		if err := removeLTOSections(objcopy, path); err != nil {
			if !hasLTOSection(path) {
				continue
			}
			return fmt.Errorf("objcopy %s: %w", entry.Name(), err)
		}
	}
	outLib := filepath.Join(dir, "libbitwarden_c.a")
	args := append([]string{"rcs", outLib}, members...)
	if out, err := exec.Command("ar", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("ar rcs: %w: %s", err, out)
	}
	if err := os.Chmod(lib, 0o644); err != nil && !os.IsNotExist(err) {
		return err
	}
	data, err := os.ReadFile(outLib)
	if err != nil {
		return err
	}
	return os.WriteFile(lib, data, 0o644)
}

func hostLibDir() string {
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x64"
	case "386":
		arch = "x86"
	}
	return runtime.GOOS + "-" + arch
}

func removeLTOSections(objcopy, path string) error {
	args := []string{"--remove-section=.llvmbc", "--remove-section=.llvmcmd", path}
	if out, err := exec.Command(objcopy, args...).CombinedOutput(); err != nil {
		if llvm, lookErr := exec.LookPath("llvm-objcopy"); lookErr == nil && llvm != objcopy {
			if out, err := exec.Command(llvm, args...).CombinedOutput(); err != nil {
				return fmt.Errorf("%w: %s", err, out)
			}
			return nil
		}
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

func hasLTOSection(path string) bool {
	out, err := exec.Command("readelf", "-S", path).CombinedOutput()
	if err != nil {
		return true
	}
	text := string(out)
	return strings.Contains(text, ".llvmbc") || strings.Contains(text, ".llvmcmd")
}

func needsStrip(lib string) bool {
	objdump, err := exec.LookPath("llvm-objdump")
	if err != nil {
		return true
	}
	out, err := exec.Command(objdump, "-h", lib).CombinedOutput()
	if err != nil {
		return true
	}
	text := string(out)
	return strings.Contains(text, ".llvmbc") || strings.Contains(text, ".llvmcmd")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

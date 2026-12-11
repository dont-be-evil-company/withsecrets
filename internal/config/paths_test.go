package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindConfigFilePriority(t *testing.T) {
	root := t.TempDir()
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	write := func(name string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte("default:\n  provider: local\n  env:\n    X:\n      value: y\n"), 0644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	if _, err := FindConfigFile(); err == nil {
		t.Fatalf("expected error when no config exists")
	}

	write("withsecrets.yaml")
	got, err := FindConfigFile()
	if err != nil || filepath.Base(got) != "withsecrets.yaml" {
		t.Fatalf("expected withsecrets.yaml, got %q err=%v", got, err)
	}

	write("ws.yaml")
	got, err = FindConfigFile()
	if err != nil || filepath.Base(got) != "ws.yaml" {
		t.Fatalf("expected ws.yaml, got %q err=%v", got, err)
	}
}

func TestParseMergeUpwards(t *testing.T) {
	unlimited, err := ParseMergeUpwards("infinity")
	if err != nil || !unlimited.Unlimited {
		t.Fatalf("infinity: %+v err=%v", unlimited, err)
	}
	unlimited, err = ParseMergeUpwards("  Infinity ")
	if err != nil || !unlimited.Unlimited {
		t.Fatalf("Infinity: %+v err=%v", unlimited, err)
	}
	unlimited, err = ParseMergeUpwards("")
	if err != nil || !unlimited.Unlimited {
		t.Fatalf("empty: %+v err=%v", unlimited, err)
	}
	zero, err := ParseMergeUpwards("0")
	if err != nil || zero.Unlimited || zero.Levels != 0 {
		t.Fatalf("0: %+v err=%v", zero, err)
	}
	two, err := ParseMergeUpwards("2")
	if err != nil || two.Unlimited || two.Levels != 2 {
		t.Fatalf("2: %+v err=%v", two, err)
	}
	if _, err := ParseMergeUpwards("-1"); err == nil {
		t.Fatal("expected error for -1")
	}
	if _, err := ParseMergeUpwards("nope"); err == nil {
		t.Fatal("expected error for nope")
	}
}

func TestFindConfigFilesMergeLimits(t *testing.T) {
	root := t.TempDir()
	mid := filepath.Join(root, "a")
	leaf := filepath.Join(mid, "b")
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		t.Fatal(err)
	}
	rootFile := filepath.Join(root, "ws.yaml")
	leafWS := filepath.Join(leaf, "ws.yaml")
	leafAlt := filepath.Join(leaf, "withsecrets.yaml")
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(rootFile, "default:\n  provider: local\n  env:\n    X:\n      value: root\n")
	write(leafAlt, "default:\n  provider: local\n  env:\n    X:\n      value: alt\n")

	zero, err := ParseMergeUpwards("0")
	if err != nil {
		t.Fatal(err)
	}
	// No ws.yaml yet, so the only file in the leaf is withsecrets.yaml.
	got, err := FindConfigFiles(leaf, zero)
	if err != nil || len(got) != 1 || got[0] != leafAlt {
		t.Fatalf("level 0: got %v err=%v", got, err)
	}

	write(leafWS, "default:\n  provider: local\n  env:\n    X:\n      value: leaf\n")
	got, err = FindConfigFiles(leaf, zero)
	if err != nil || len(got) != 1 || got[0] != leafWS {
		t.Fatalf("level 0 prefers ws.yaml: got %v err=%v", got, err)
	}

	one, err := ParseMergeUpwards("1")
	if err != nil {
		t.Fatal(err)
	}
	got, err = FindConfigFiles(leaf, one)
	if err != nil || len(got) != 1 || got[0] != leafWS {
		t.Fatalf("level 1 skips empty parent: got %v err=%v", got, err)
	}

	two, err := ParseMergeUpwards("2")
	if err != nil {
		t.Fatal(err)
	}
	got, err = FindConfigFiles(leaf, two)
	if err != nil || len(got) != 2 || got[0] != rootFile || got[1] != leafWS {
		t.Fatalf("level 2: got %v err=%v", got, err)
	}

	all, err := FindConfigFiles(leaf, MergeUpwards{Unlimited: true})
	if err != nil {
		t.Fatal(err)
	}
	if all[len(all)-1] != leafWS {
		t.Fatalf("closest file = %s", all[len(all)-1])
	}
	foundRoot := false
	for i, path := range all {
		if path == rootFile {
			foundRoot = true
			if i > len(all)-2 {
				t.Fatalf("root file should be farther than the leaf: %v", all)
			}
		}
	}
	if !foundRoot {
		t.Fatalf("infinity walk missing root file: %v", all)
	}

	// An explicit file stays closest even when ws.yaml is beside it.
	got, err = FindConfigFiles(leafAlt, two)
	if err != nil || len(got) != 2 || got[0] != rootFile || got[1] != leafAlt {
		t.Fatalf("explicit file: got %v err=%v", got, err)
	}

	if _, err := FindConfigFiles(mid, zero); err == nil {
		t.Fatal("expected error when the start directory has no config and the limit is 0")
	}
}

func TestExpandInheritedConfigs(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	services := filepath.Join(root, "services", "api")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(services, 0o755); err != nil {
		t.Fatal(err)
	}
	down := filepath.Join(services, "ws.yaml")
	parent := filepath.Join(root, "ws.yaml")
	child := filepath.Join(app, "ws.yaml")
	extra := filepath.Join(root, "extra.yaml")
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(down, "default:\n  provider: local\n  env:\n    FROM_DOWN:\n      value: down\n")
	write(extra, "default:\n  provider: local\n  env:\n    FROM_EXTRA:\n      value: extra\n")
	write(outside, "default:\n  provider: local\n  env:\n    FROM_OUTSIDE:\n      value: outside\n")
	write(parent, "inherits:\n  - ./services/api/ws.yaml\ndefault:\n  provider: local\n  env:\n    FROM_PARENT:\n      value: parent\n")
	write(child, "inherits:\n  - "+outside+"\n  - ../extra.yaml\ndefault:\n  provider: local\n  env:\n    FROM_CHILD:\n      value: child\n")

	got, err := ExpandInheritedConfigs([]string{parent, child})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{down, parent, outside, extra, child}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}

	// The same inherited file keeps the closest occurrence.
	write(parent, "inherits:\n  - ./extra.yaml\ndefault:\n  provider: local\n  env:\n    FROM_PARENT:\n      value: parent\n")
	write(child, "inherits: ../extra.yaml\ndefault:\n  provider: local\n  env:\n    FROM_CHILD:\n      value: child\n")
	got, err = ExpandInheritedConfigs([]string{parent, child})
	if err != nil {
		t.Fatal(err)
	}
	want = []string{parent, extra, child}
	if len(got) != len(want) || got[0] != parent || got[1] != extra || got[2] != child {
		t.Fatalf("dedupe got %v", got)
	}

	// Limit 0 is only the closest file, plus that file's own inherits.
	closest, err := FindConfigFiles(app, MergeUpwards{})
	if err != nil {
		t.Fatal(err)
	}
	got, err = ExpandInheritedConfigs(closest)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != extra || got[1] != child {
		t.Fatalf("closest inherits got %v", got)
	}

	write(child, "default:\n  provider: local\n  env:\n    FROM_CHILD:\n      value: child\n")
	got, err = ExpandInheritedConfigs([]string{child})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != child {
		t.Fatalf("closest without inherits got %v", got)
	}

	write(parent, "inherits:\n  - ./missing.yaml\ndefault:\n  provider: local\n  env:\n    FROM_PARENT:\n      value: parent\n")
	if _, err := ExpandInheritedConfigs([]string{parent}); err == nil || !strings.Contains(err.Error(), parent) {
		t.Fatalf("missing file: %v", err)
	}

	left := filepath.Join(root, "left.yaml")
	right := filepath.Join(root, "right.yaml")
	write(left, "inherits:\n  - ./right.yaml\ndefault:\n  provider: local\n  env:\n    A:\n      value: a\n")
	write(right, "inherits:\n  - ./left.yaml\ndefault:\n  provider: local\n  env:\n    B:\n      value: b\n")
	if _, err := ExpandInheritedConfigs([]string{left}); err == nil || !strings.Contains(err.Error(), right) {
		t.Fatalf("cycle: %v", err)
	}
}

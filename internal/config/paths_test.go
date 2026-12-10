package config

import (
	"os"
	"path/filepath"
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

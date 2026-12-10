package shell

import (
	"strings"
	"testing"
)

func TestExportAndUnsetDialects(t *testing.T) {
	vars := map[string]string{
		"NAME":  "it's\n$fine",
		"EMPTY": "",
	}
	previous := []string{"NAME", "GONE"}

	posix := ExportScript(Bash, vars, previous)
	if !strings.Contains(posix, "unset GONE\n") {
		t.Fatalf("missing unset:\n%s", posix)
	}
	if !strings.Contains(posix, "export EMPTY=''\n") {
		t.Fatalf("missing empty export:\n%s", posix)
	}
	if !strings.Contains(posix, "export NAME='it'\\''s\n$fine'") {
		t.Fatalf("posix quoting:\n%s", posix)
	}
	if ExportScript(Zsh, vars, nil) != ExportScript(Sh, vars, nil) {
		t.Fatal("zsh and sh should share POSIX syntax")
	}

	fish := ExportScript(Fish, vars, previous)
	if !strings.Contains(fish, "set -e GONE\n") {
		t.Fatalf("fish unset:\n%s", fish)
	}
	if !strings.Contains(fish, `set -gx NAME 'it\'s`+"\n"+`$fine'`) {
		t.Fatalf("fish quoting:\n%s", fish)
	}

	ps := ExportScript(PowerShell, vars, previous)
	if !strings.Contains(ps, "Remove-Item -ErrorAction SilentlyContinue -Path Env:GONE\n") {
		t.Fatalf("powershell unset:\n%s", ps)
	}
	if !strings.Contains(ps, "$env:NAME = 'it''s\n$fine'") {
		t.Fatalf("powershell quoting:\n%s", ps)
	}

	cmd := ExportScript(Cmd, map[string]string{"Q": "a\"b&c%d\nnext"}, nil)
	if !strings.Contains(cmd, `set "Q=a""b^&c%%d^`) {
		t.Fatalf("cmd quoting:\n%s", cmd)
	}
	if !strings.Contains(cmd, "next\"") {
		t.Fatalf("cmd newline continuation:\n%s", cmd)
	}

	keys, ok := DecodeKeys(EncodeKeys([]string{"B", "A"}))
	if !ok || len(keys) != 2 || keys[0] != "A" || keys[1] != "B" {
		t.Fatalf("round trip: %v ok=%v", keys, ok)
	}
	if _, ok := DecodeKeys(""); ok {
		t.Fatal("empty marker should not decode")
	}
	empty, ok := DecodeKeys(EncodeKeys(nil))
	if !ok || len(empty) != 0 {
		t.Fatalf("empty list: %v ok=%v", empty, ok)
	}

	unset := UnsetScript(Bash, []string{"B", "A"})
	if unset != "unset A\nunset B\nunset __WS_SOURCED_KEYS\n" {
		t.Fatalf("unset script:\n%s", unset)
	}
}

func TestParseShell(t *testing.T) {
	kind, err := Parse("pwsh")
	if err != nil || kind != PowerShell {
		t.Fatalf("pwsh: %s err=%v", kind, err)
	}
	if _, err := Parse("tcsh"); err == nil {
		t.Fatal("expected error")
	}
	kind, err = Resolve("fish")
	if err != nil || kind != Fish {
		t.Fatalf("resolve fish: %s err=%v", kind, err)
	}
}

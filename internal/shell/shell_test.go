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

	posix := mustExportScript(t, Bash, vars, previous)
	if !strings.Contains(posix, "unset GONE\n") {
		t.Fatalf("missing unset:\n%s", posix)
	}
	if !strings.Contains(posix, "export EMPTY=''\n") {
		t.Fatalf("missing empty export:\n%s", posix)
	}
	if !strings.Contains(posix, "export NAME='it'\\''s\n$fine'") {
		t.Fatalf("posix quoting:\n%s", posix)
	}
	if mustExportScript(t, Zsh, vars, nil) != mustExportScript(t, Sh, vars, nil) {
		t.Fatal("zsh and sh should share POSIX syntax")
	}

	fish := mustExportScript(t, Fish, vars, previous)
	if !strings.Contains(fish, "set -e GONE\n") {
		t.Fatalf("fish unset:\n%s", fish)
	}
	if !strings.Contains(fish, `set -gx NAME 'it\'s`+"\n"+`$fine'`) {
		t.Fatalf("fish quoting:\n%s", fish)
	}

	ps := mustExportScript(t, PowerShell, vars, previous)
	if !strings.Contains(ps, "Remove-Item -ErrorAction SilentlyContinue -Path Env:GONE\n") {
		t.Fatalf("powershell unset:\n%s", ps)
	}
	if !strings.Contains(ps, "$env:NAME = 'it''s\n$fine'") {
		t.Fatalf("powershell quoting:\n%s", ps)
	}

	cmd := mustExportScript(t, Cmd, map[string]string{"Q": "a\"b&c%d\nnext"}, nil)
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

	unset := mustUnsetScript(t, Bash, []string{"B", "A"})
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

// Helpers keep the existing successful-output assertions concise.
func mustExportScript(t *testing.T, kind Kind, vars map[string]string, previous []string) string {
	t.Helper()
	script, err := ExportScript(kind, vars, previous)
	if err != nil {
		t.Fatal(err)
	}
	return script
}

func mustUnsetScript(t *testing.T, kind Kind, keys []string) string {
	t.Helper()
	script, err := UnsetScript(kind, keys)
	if err != nil {
		t.Fatal(err)
	}
	return script
}

func TestShellScriptsRejectInvalidNames(t *testing.T) {
	names := []string{"", "1BAD", "-OPTION", "BAD-NAME", "X;Y", "X\nY", "X\rY", "X Y", "X=Y", "X$Y", "X%Y", "X&Y", "X[0]", "X'Y", "X\"Y", "X\\Y", "X\x00Y", "é", "*"}
	for _, kind := range []Kind{Bash, Zsh, Sh, Fish, PowerShell, Cmd} {
		t.Run(string(kind), func(t *testing.T) {
			for _, name := range names {
				vars := map[string]string{"A_VALID": "ok", name: "value"}
				check := func(script string, err error) {
					t.Helper()
					if err == nil || script != "" {
						t.Fatalf("name %q: expected error and empty script, got %q, %v", name, script, err)
					}
				}
				check(ExportAssignments(kind, vars))
				check(ExportScript(kind, vars, nil))
				check(ExportScript(kind, map[string]string{"A_VALID": "ok"}, []string{"A_VALID", name}))
				check(UnsetScript(kind, []string{"A_VALID", name}))
				check(exportLine(kind, name, "value"))
				check(unsetLine(kind, name))
			}
			valid := map[string]string{"_": "ok", "lowerCase_123": "ok", "UPPER": "ok"}
			if script, err := ExportAssignments(kind, valid); err != nil || script == "" || strings.Contains(script, SourcedKeysVar) {
				t.Fatalf("valid assignments: %q, %v", script, err)
			}
		})
	}
}

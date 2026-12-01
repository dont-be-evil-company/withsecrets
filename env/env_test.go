package env

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListAndShowLocalProvider(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "http")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	body := []byte(`default:
  provider: local
  env:
    API_BEARER_TOKEN:
      value: "local-token"
broken:
  provider: azure
  env:
    MISSING:
      secret-key: "nope"
`)
	if err := os.WriteFile(filepath.Join(root, "kuba.yaml"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AZURE_KEY_VAULT_URL", "")

	names, err := List(nested)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "broken" || names[1] != "default" {
		t.Fatalf("names %#v", names)
	}
	if _, err := List(t.TempDir()); err != nil {
		t.Fatal(err)
	}

	values, err := Show(nested, "default")
	if err != nil {
		t.Fatal(err)
	}
	if values["API_BEARER_TOKEN"] != "local-token" {
		t.Fatalf("token %#v", values)
	}
	broken, err := Show(nested, "broken")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := broken["MISSING"]; ok {
		t.Fatalf("failed provider returned a value: %#v", broken)
	}
	if _, err := Show(nested, "missing-env"); err == nil {
		t.Fatal("expected an unknown environment to fail")
	}
}

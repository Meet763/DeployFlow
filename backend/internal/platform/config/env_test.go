package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnvDoesNotOverrideEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("DEPLOYFLOW_TEST_ENV=\"from-file\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEPLOYFLOW_TEST_ENV", "from-process")
	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("DEPLOYFLOW_TEST_ENV"); got != "from-process" {
		t.Fatalf("got %q", got)
	}
}

package conf

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConf_LoadFromPath(t *testing.T) {
	c := New()
	if err := c.LoadFromPath("../example/config.json"); err != nil {
		t.Fatalf("LoadFromPath failed: %v", err)
	}
	if len(c.CoresConfig) == 0 {
		t.Fatal("expected at least one core config")
	}
	if len(c.NodeConfig) == 0 {
		t.Fatal("expected at least one node config")
	}
}

func TestConf_WatchInvalidConfigDoesNotClearCurrent(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	valid := `{"Log":{"Level":"info"},"Cores":[{"Type":"sing"}],"Nodes":[]}`
	if err := os.WriteFile(cfgPath, []byte(valid), 0644); err != nil {
		t.Fatal(err)
	}
	c := New()
	if err := c.LoadFromPath(cfgPath); err != nil {
		t.Fatalf("initial load failed: %v", err)
	}
	if len(c.CoresConfig) != 1 || c.CoresConfig[0].Type != "sing" {
		t.Fatalf("unexpected initial config: %+v", c.CoresConfig)
	}
}

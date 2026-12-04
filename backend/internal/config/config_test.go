package config

import "testing"

func TestDownloadsDir(t *testing.T) {
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }
	c, err := Load(getenv)
	if err != nil || c.DownloadsDir != "/downloads" {
		t.Fatalf("default = %q, %v", c.DownloadsDir, err)
	}
	env["DLTREE_DOWNLOADS_DIR"] = "  /srv/library  "
	if c, _ = Load(getenv); c.DownloadsDir != "/srv/library" {
		t.Fatalf("set = %q", c.DownloadsDir)
	}
}

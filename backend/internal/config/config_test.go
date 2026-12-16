package config

import "testing"

func TestDownloadsDir(t *testing.T) {
	env := map[string]string{}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	c, err := Load(lookup)
	if err != nil || c.DownloadsDir != "/downloads" || c.StaticDir != "/app/static" {
		t.Fatalf("default = %+v, %v", c, err)
	}
	env["DLTREE_DOWNLOADS_DIR"] = "  /srv/library  "
	env["DLTREE_STATIC_DIR"] = ""
	if c, err = Load(lookup); err != nil || c.DownloadsDir != "/srv/library" || c.StaticDir != "" {
		t.Fatalf("set = %+v, %v", c, err)
	}
	env["DLTREE_UPLOAD_MAX_MB"] = "9999999999999"
	if _, err = Load(lookup); err == nil {
		t.Fatal("expected overflow error for DLTREE_UPLOAD_MAX_MB")
	}
}

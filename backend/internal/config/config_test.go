package config

import (
	"slices"
	"testing"
)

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

func TestAllowedHosts(t *testing.T) {
	load := func(v string) ([]string, error) {
		env := map[string]string{"DLTREE_ALLOWED_HOSTS": v}
		c, err := Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
		return c.AllowedHosts, err
	}
	for v, want := range map[string][]string{
		"":                              nil,
		" , ":                           nil,
		"dltree.example":                {"dltree.example"},
		" DLTree.Example , nas,my_box,": {"dltree.example", "nas", "my_box"},
	} {
		if got, err := load(v); err != nil || !slices.Equal(got, want) {
			t.Errorf("%q = %q, %v; want %q", v, got, err, want)
		}
	}
	for _, v := range []string{"https://dltree.example", "nas:7648", "nas/dltree", "*", "*.example", "nas dltree"} {
		if got, err := load(v); err == nil {
			t.Errorf("%q = %q, want an error", v, got)
		}
	}
}

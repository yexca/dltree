package mega

import (
	"strings"
	"testing"
)

// The fixtures behind each GetProblem: observed/ from the image with made-up
// links, derived/ from MEGAcmd's source (testdata/README.md).
func TestClassifyGetFixtures(t *testing.T) {
	cases := []struct {
		file string
		exit int
		want GetProblem
	}{
		{"derived/get-success.stdout", 0, GetOK},
		{"observed/get-not-found.stderr", 9, GetLinkUnavailable},
		{"observed/get-folder-not-found.stderr", 9, GetLinkUnavailable},
		{"observed/get-bad-link.stderr", 2, GetLinkUnavailable},
		{"derived/get-missing-key.stderr", 13, GetLinkUnavailable},
		{"derived/get-wrong-key.stderr", 14, GetLinkUnavailable},
		{"derived/get-taken-down.stderr", 16, GetLinkUnavailable},
		{"derived/get-quota-start.stdout", 17, GetQuota},
		{"derived/get-quota-wait.stderr", -1, GetQuota},
		{"derived/server-down.stderr", 255, GetUnavailable},
		{"derived/get-canceled.stderr", 13, GetFailed},
		{"derived/get-temporary.stderr", 3, GetFailed},
		{"observed/get-missing-destination.stderr", 55, GetFailed},
		{"observed/get-dash-argument.stderr", 51, GetFailed},
		{"observed/get-not-a-link.stderr", 57, GetFailed},
	}
	for _, c := range cases {
		if got := classifyGet(c.exit, fixture(t, c.file)); got != c.want {
			t.Errorf("%s (exit %d) = %q, want %q", c.file, c.exit, got, c.want)
		}
	}
}

func TestIsPublicLink(t *testing.T) {
	for url, want := range map[string]bool{
		"https://mega.nz/file/AAAAAAAA#BBBBBBBB":        true,
		"https://mega.nz/folder/AAAAAAAA#BBBBBBBB":      true,
		"https://mega.nz/#!AAAAAAAA!BBBBBBBB":           true,
		"https://mega.example/file/size-50000000-slow":  true,
		"https://mega.example/abc":                      false, // MEGAcmd: a cloud path
		"/Documents/example.zip":                        false,
		"-q":                                            false,
		"https://mega.nz/file/A A#B":                    false,
		"https://mega.nz/file/AAAA#BB\"BB":              false,
		"https://mega.nz/file/AAAA#BB\nmega-logout":     false,
		"ftp://mega.example/file/AAAA#BBBB":             false,
		"https://mega.nz/file/AAAAAAAA#BBBBBBBB?x='1'":  false,
		"http://mega.example/file/AAAAAAAA#BBBBBBBBBBB": true,
	} {
		if got := isPublicLink(url); got != want {
			t.Errorf("isPublicLink(%q) = %v, want %v", url, got, want)
		}
	}
}

func TestRedactLink(t *testing.T) {
	cases := []struct {
		url, text string
		secrets   []string
	}{
		{
			url:     "https://mega.nz/file/HANDLE01#KEYKEYKEYKEY",
			text:    "a https://mega.nz/file/HANDLE01#KEYKEYKEYKEY b HANDLE01#KEYKEYKEYKEY c KEYKEYKEYKEY d",
			secrets: []string{"HANDLE01", "KEYKEYKEYKEY"},
		},
		{
			url:     "https://mega.nz/#!HANDLE01!KEYKEYKEYKEY",
			text:    "x #!HANDLE01!KEYKEYKEYKEY y !HANDLE01!KEYKEYKEYKEY z KEYKEYKEYKEY",
			secrets: []string{"HANDLE01", "KEYKEYKEYKEY"},
		},
		{
			// A file inside a folder link: MEGAcmd may print the file handle
			// alone ("Failed to get node corresponding to handle ...").
			url:     "https://mega.nz/folder/FOLDER01#FOLDERKEY123/file/FILE0001",
			text:    "handle within public link FILE0001; key FOLDERKEY123/file/FILE0001; FOLDERKEY123",
			secrets: []string{"FILE0001", "FOLDERKEY123"},
		},
		{
			// Old-style folder-file link: must redact folder handle, folder key, and file handle.
			url:     "https://mega.nz/#F!FOLDER01!FOLDERKEY123!FILE0001",
			text:    "failed https://mega.nz/#F!FOLDER01!FOLDERKEY123 key FOLDERKEY123 file FILE0001",
			secrets: []string{"FOLDER01", "FOLDERKEY123", "FILE0001"},
		},
	}
	for _, c := range cases {
		got := redactLink(c.text, c.url)
		for _, s := range append(c.secrets, c.url) {
			if strings.Contains(got, s) {
				t.Errorf("redactLink(%q) = %q, still has %q", c.text, got, s)
			}
		}
	}
	// A key shorter than minLinkPart is left alone in other words, but the
	// whole URL still goes.
	if got := redactLink("Download https://mega.example/file/x#k k", "https://mega.example/file/x#k"); got != "Download [link] k" {
		t.Fatalf("short key: %q", got)
	}
}

func TestGetMessage(t *testing.T) {
	// Progress bars, server notice, and .megaCmd paths go; a file in the
	// destination keeps only its name.
	out := "[Initiating MEGAcmd server in background. Log: /root/.megaCmd/megacmdserver.log]\n" +
		"[ERR] Cannot read /root/.megaCmd/session\n" +
		fixture(t, "derived/get-success.stderr") + fixture(t, "derived/get-success.stdout")
	if got := getMessage(out, "https://mega.nz/file/AAAAAAAA#BBBBBBBB", "/downloads/.dltree-partial/7"); got != "Download finished: Example.zip" {
		t.Fatalf("success message = %q", got)
	}

	// The quota box loses its borders.
	got := getMessage(fixture(t, "derived/get-quota-wait.stderr"), "https://mega.nz/file/AAAAAAAA#BBBBBBBB", "/d")
	if !strings.HasPrefix(got, "Transfer quota exceeded. You can't continue downloading as you've used all of\nthe transfer quota available to you.\n") ||
		strings.Contains(got, "|") || strings.Contains(got, "---") || strings.Contains(got, "TRANSFERRING") {
		t.Fatalf("quota message = %q", got)
	}

	// Log prefixes go, and so does the link.
	url := "https://mega.nz/file/AAAAAAAA#CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC"
	got = getMessage(fixture(t, "derived/get-wrong-key.stderr"), url, "/d")
	if got != "Key not valid [link]\nDownload failed. error code: Invalid key/Decryption error" {
		t.Fatalf("wrong key message = %q", got)
	}

	// Long output keeps its end, in whole lines, within the cap.
	var b strings.Builder
	for i := 0; b.Len() < 3*getMessageCap; i++ {
		b.WriteString("[2026-12-04_07-24-30.100000 cmd ERR  some line]\n")
	}
	b.WriteString("[2026-12-04_07-24-30.100000 cmd ERR  Download failed. error code: Write error]\n")
	got = getMessage(b.String(), url, "/d")
	if len(got) > getMessageCap || !strings.HasSuffix(got, "Download failed. error code: Write error") || !strings.HasPrefix(got, "some line") {
		t.Fatalf("long message: %d bytes, starts %q", len(got), got[:20])
	}
}

func TestParseTransfers(t *testing.T) {
	got := parseTransfers(fixture(t, "derived/transfers-list.stdout"))
	want := []transfer{
		{Tag: "7", Dest: "/downloads/.dltree-partial/7/Example.zip"},
		{Tag: "12", Dest: "/downloads/.dltree-partial/12/A|B (1).zip"},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("parseTransfers = %+v", got)
	}
	if got := parseTransfers(fixture(t, "observed/transfers-empty.stdout")); len(got) != 0 {
		t.Fatalf("empty listing = %+v", got)
	}
}

func TestWatchBufferFindsSplitMarker(t *testing.T) {
	w := &watchBuffer{marker: []byte(quotaMarker), found: make(chan struct{})}
	_, _ = w.Write([]byte("progress \r| Transfer quo"))
	select {
	case <-w.found:
		t.Fatal("found before the marker is complete")
	default:
	}
	_, _ = w.Write([]byte("ta exceeded. You can't"))
	select {
	case <-w.found:
	default:
		t.Fatal("marker split across writes not found")
	}
	_, _ = w.Write([]byte(" Transfer quota exceeded again")) // closes once only

	// It keeps the last getMessageCap bytes.
	w = &watchBuffer{marker: []byte(quotaMarker), found: make(chan struct{})}
	for i := 0; i < 100; i++ {
		_, _ = w.Write([]byte(strings.Repeat("x", 1000)))
	}
	_, _ = w.Write([]byte("end"))
	if s := w.String(); len(s) != getMessageCap || !strings.HasSuffix(s, "xend") {
		t.Fatalf("kept %d bytes", len(s))
	}
}

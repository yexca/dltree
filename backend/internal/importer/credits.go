package importer

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync/atomic"
)

// builtinSlashCredits hold a slash and never name two people.
var builtinSlashCredits = []string{"N/A"}

// slashCredits are the credits of one performer that hold a slash: the
// built-in ones and those the voice actor credits file lists.
var slashCredits atomic.Pointer[map[string]bool]

func init() { setSlashCredits(nil) }

// setSlashCredits makes the built-in credits and names the only credits kept
// whole.
func setSlashCredits(names []string) {
	credits := map[string]bool{}
	for _, name := range append(append([]string{}, builtinSlashCredits...), names...) {
		if key := slashCreditKey(name); key != "" {
			credits[key] = true
		}
	}
	slashCredits.Store(&credits)
}

// isSlashCredit reports whether the slash-separated parts are one credit.
func isSlashCredit(parts []string) bool {
	return (*slashCredits.Load())[strings.ToLower(strings.Join(parts, "/"))]
}

// slashCreditKey is the credit's parts, trimmed and joined with "/", in
// lower case; "" when it holds no slash between two parts.
func slashCreditKey(name string) string {
	var parts []string
	for _, p := range strings.FieldsFunc(name, isSlash) {
		if part := normalizeText(p); part.Valid {
			parts = append(parts, part.String)
		}
	}
	if len(parts) < 2 {
		return ""
	}
	return strings.ToLower(strings.Join(parts, "/"))
}

// LoadVoiceActorCredits reads the voice actor credits file at path: one credit
// per line that holds a slash but names a single performer, such as a name
// beside its reading. Blank lines and lines starting with "#" are skipped. A
// missing file lists nothing. It returns how many credits the file lists.
// serve and import call it before ResplitVoiceActors, which then brings the
// stored names in line with the list.
func LoadVoiceActorCredits(path string) (int, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		setSlashCredits(nil)
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("importer: read voice actor credits: %w", err)
	}
	defer f.Close()
	var names []string
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scan.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if slashCreditKey(line) != "" {
			names = append(names, line)
		}
	}
	if err := scan.Err(); err != nil {
		return 0, fmt.Errorf("importer: read voice actor credits: %w", err)
	}
	setSlashCredits(names)
	return len(names), nil
}

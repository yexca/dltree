package mega

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, h http.Handler, method, target, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var v map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%s %s: body %q is not JSON: %v", method, target, rec.Body.String(), err)
	}
	return rec, v
}

func errorCode(v map[string]any) string {
	e, _ := v["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func TestHandlerStatusShape(t *testing.T) {
	f := newFake(t)
	h := NewHandler(f.Client)
	rec, v := serve(t, h, http.MethodGet, "/api/mega/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %v", rec.Code, v)
	}
	// Absent values are null, never omitted.
	for _, k := range []string{"installed", "version", "commands", "loggedIn", "email", "storage", "checkedAt", "message"} {
		if _, ok := v[k]; !ok {
			t.Errorf("missing key %q in %v", k, v)
		}
	}
	cmds, _ := v["commands"].(map[string]any)
	for _, k := range []string{"whoami", "login", "logout", "df", "version", "get"} {
		if _, ok := cmds[k]; !ok {
			t.Errorf("missing commands.%s", k)
		}
	}
	if v["email"] != nil || v["storage"] != nil || v["loggedIn"] != false {
		t.Fatalf("signed-out status = %v", v)
	}

	f.signIn(t, "user@example.com")
	_, v = serve(t, h, http.MethodGet, "/api/mega/status", "")
	if v["loggedIn"] != false {
		t.Fatal("the cached status should still say signed out")
	}
	_, v = serve(t, h, http.MethodGet, "/api/mega/status?refresh=1", "")
	storage, _ := v["storage"].(map[string]any)
	if v["loggedIn"] != true || v["email"] != "user@example.com" || storage["usedBytes"] != float64(1074790400) || storage["totalBytes"] != float64(21474836480) {
		t.Fatalf("refreshed status = %v", v)
	}
}

func TestHandlerLoginAndLogout(t *testing.T) {
	f := newFake(t)
	h := NewHandler(f.Client)

	rec, v := serve(t, h, http.MethodPost, "/api/mega/login", `{"email":"user@example.com","password":"mfa-pw","authCode":null}`)
	if rec.Code != http.StatusBadRequest || errorCode(v) != "mega_2fa_required" {
		t.Fatalf("login without code: %d %v", rec.Code, v)
	}
	rec, v = serve(t, h, http.MethodPost, "/api/mega/login", `{"email":"user@example.com","password":"mfa-pw","authCode":"123456"}`)
	if rec.Code != http.StatusOK || v["loggedIn"] != true {
		t.Fatalf("login: %d %v", rec.Code, v)
	}
	rec, v = serve(t, h, http.MethodPost, "/api/mega/login", `{"email":"user@example.com","password":"pw"}`)
	if rec.Code != http.StatusConflict || errorCode(v) != "mega_already_logged_in" {
		t.Fatalf("second login: %d %v", rec.Code, v)
	}
	rec, v = serve(t, h, http.MethodPost, "/api/mega/logout", "")
	if rec.Code != http.StatusOK || v["loggedIn"] != false {
		t.Fatalf("logout: %d %v", rec.Code, v)
	}
}

func TestHandlerErrors(t *testing.T) {
	f := newFake(t)
	h := NewHandler(f.Client)
	tests := []struct {
		method, target, body string
		status               int
		code                 string
	}{
		{http.MethodPost, "/api/mega/login", `{"email":"user@example.com"}`, 400, "invalid_request"},
		{http.MethodPost, "/api/mega/login", `{"email":"user@example.com","password":"pw","extra":1}`, 400, "invalid_request"},
		{http.MethodPost, "/api/mega/login", `not json`, 400, "invalid_request"},
		{http.MethodPost, "/api/mega/login", `{"email":"nobody@example.com","password":"wrongpassword"}`, 400, "mega_login_failed"},
		{http.MethodGet, "/api/mega/login", "", 404, "not_found"},
		{http.MethodPost, "/api/mega/status", "", 404, "not_found"},
		{http.MethodGet, "/api/mega/unknown", "", 404, "not_found"},
	}
	for _, tt := range tests {
		rec, v := serve(t, h, tt.method, tt.target, tt.body)
		if rec.Code != tt.status || errorCode(v) != tt.code {
			t.Errorf("%s %s %s: %d %v, want %d %s", tt.method, tt.target, tt.body, rec.Code, v, tt.status, tt.code)
		}
	}
}

func TestHandlerMissingMEGAcmd(t *testing.T) {
	needCommands(t)
	h := NewHandler(NewClient(Config{CommandDir: t.TempDir()}))
	rec, v := serve(t, h, http.MethodGet, "/api/mega/status", "")
	if rec.Code != http.StatusOK || v["installed"] != false || v["message"] != "MEGAcmd is not installed." {
		t.Fatalf("status: %d %v", rec.Code, v)
	}
	rec, v = serve(t, h, http.MethodPost, "/api/mega/logout", "")
	if rec.Code != http.StatusServiceUnavailable || errorCode(v) != "mega_unavailable" {
		t.Fatalf("logout: %d %v", rec.Code, v)
	}
}

package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidSegment(t *testing.T) {
	valid := []string{"a", "a b.txt", "报告 2026.pdf", "emoji-🙂", strings.Repeat("a", 255)}
	for _, s := range valid {
		if !validSegment(s) {
			t.Errorf("validSegment(%q) = false, want true", s)
		}
	}
	invalid := []string{"", ".", "..", "a/b", "a\\b", "line\nbreak", "nul\x00byte", "del\x7f", strings.Repeat("a", 256)}
	for _, s := range invalid {
		if validSegment(s) {
			t.Errorf("validSegment(%q) = true, want false", s)
		}
	}
}

func TestCleanRel(t *testing.T) {
	if got, err := cleanRel(""); err != nil || got != "" {
		t.Fatalf("empty path: got %q, %v", got, err)
	}
	if got, err := cleanRel("照片/2026/a.jpg"); err != nil || got != "照片/2026/a.jpg" {
		t.Fatalf("normal path: got %q, %v", got, err)
	}
	for _, raw := range []string{"/a", "a/", "a//b", "../a", "a/../b", "a\\b", "."} {
		if _, err := cleanRel(raw); !errors.Is(err, errBadPath) {
			t.Errorf("cleanRel(%q) error = %v, want errBadPath", raw, err)
		}
	}
}

func TestRelativePaths(t *testing.T) {
	cases := []struct{ dir, name, joined, parent string }{
		{"", "a.txt", "a.txt", ""},
		{"docs", "a.txt", "docs/a.txt", "docs"},
		{"docs/2026", "a.txt", "docs/2026/a.txt", "docs/2026"},
	}
	for _, c := range cases {
		if got := joinRel(c.dir, c.name); got != c.joined {
			t.Errorf("joinRel(%q, %q) = %q, want %q", c.dir, c.name, got, c.joined)
		}
		if got := parentOf(c.joined); got != c.parent {
			t.Errorf("parentOf(%q) = %q, want %q", c.joined, got, c.parent)
		}
	}
}

func TestEmbeddedIndex(t *testing.T) {
	a := &app{}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	resp := httptest.NewRecorder()
	a.handleIndex(resp, req)
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), "<title>文件管理 · 机内存储</title>") {
		t.Fatalf("unexpected index response: %d", resp.Code)
	}
	if got := resp.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	bad := httptest.NewRecorder()
	a.handleIndex(bad, httptest.NewRequest(http.MethodPost, "/", nil))
	if bad.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST / = %d, want 405", bad.Code)
	}
}

func TestEmbeddedShortcuts(t *testing.T) {
	a := &app{}
	for _, tc := range []struct{ route, asset, marker string }{
		{"/shortcuts/windows", "web/desktop/windows-shortcut.cmd", "powershell.exe"},
		{"/shortcuts/macos", "web/desktop/macos-shortcut.zip", "PK"},
	} {
		var h http.HandlerFunc
		if tc.route == "/shortcuts/windows" {
			h = a.handleShortcut(tc.asset, "windows.cmd", "application/octet-stream")
		} else {
			h = a.handleShortcut(tc.asset, "macos.zip", "application/zip")
		}
		resp := httptest.NewRecorder()
		h(resp, httptest.NewRequest(http.MethodGet, tc.route, nil))
		if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), tc.marker) {
			t.Errorf("%s returned %d or unexpected content", tc.route, resp.Code)
		}
		if !strings.HasPrefix(resp.Header().Get("Content-Disposition"), "attachment;") {
			t.Errorf("%s is not an attachment", tc.route)
		}
	}
}

func TestWriteGuardAndPathsRejectBeforeSMB(t *testing.T) {
	a := &app{}
	for _, route := range []string{"/api/upload?path=a.txt", "/api/mkdir", "/api/rename", "/api/delete"} {
		resp := httptest.NewRecorder()
		a.handleUpload(resp, httptest.NewRequest(http.MethodPut, route, nil))
		if route != "/api/upload?path=a.txt" {
			continue
		}
		if resp.Code != http.StatusForbidden {
			t.Errorf("upload without write header = %d, want 403", resp.Code)
		}
		var payload struct {
			OK    bool
			Error string
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil || payload.OK {
			t.Errorf("invalid error payload: %s", resp.Body.String())
		}
	}
	resp := httptest.NewRecorder()
	a.handleList(resp, httptest.NewRequest(http.MethodGet, "/api/list?path=../escape", nil))
	if resp.Code != http.StatusBadRequest {
		t.Errorf("list with traversal = %d, want 400 before any SMB connection", resp.Code)
	}
	resp = httptest.NewRecorder()
	a.handleDownload(resp, httptest.NewRequest(http.MethodGet, "/api/download", nil))
	if resp.Code != http.StatusBadRequest {
		t.Errorf("download without path = %d, want 400", resp.Code)
	}
}

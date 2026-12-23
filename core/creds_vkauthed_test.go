package core

import (
	"context"
	"testing"
)

func TestNormalizeOKCDNBaseURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", vkAuthedDefaultOKURL},
		{"  ", vkAuthedDefaultOKURL},
		{"https://calls.okcdn.ru", "https://calls.okcdn.ru/fb.do"},
		{"https://calls.okcdn.ru/", "https://calls.okcdn.ru/fb.do"},
		{"https://calls.okcdn.ru/fb.do", "https://calls.okcdn.ru/fb.do"},
	}
	for _, tc := range cases {
		if got := normalizeOKCDNBaseURL(tc.in); got != tc.want {
			t.Errorf("normalizeOKCDNBaseURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestVKWebTokenCache(t *testing.T) {
	clearCachedWebToken()
	defer clearCachedWebToken()

	if _, ok := getCachedWebToken("remixsid=abc"); ok {
		t.Fatal("expected empty cache miss")
	}
	setCachedWebToken("remixsid=abc", "tok1")
	if got, ok := getCachedWebToken("remixsid=abc"); !ok || got != "tok1" {
		t.Fatalf("got (%q, %v), want (%q, true)", got, ok, "tok1")
	}
	if _, ok := getCachedWebToken("remixsid=other"); ok {
		t.Fatal("expected cache miss for different cookie")
	}
	clearCachedWebToken()
	if _, ok := getCachedWebToken("remixsid=abc"); ok {
		t.Fatal("expected cache miss after clear")
	}
}

func TestFatalCallError960(t *testing.T) {
	resp := map[string]interface{}{
		"error": map[string]interface{}{
			"error_code": float64(960),
			"error_msg":  "Call requires auth: anonymous calls are disabled",
		},
	}
	err := fatalCallError(resp)
	if err == nil {
		t.Fatal("expected CallUnavailableError for error_code 960, got nil")
	}
	if err.Code != 960 {
		t.Fatalf("expected Code=960, got %d", err.Code)
	}
}

func TestGetVKCredsAuthedRequiresCreds(t *testing.T) {
	_, _, _, err := getVKCredsAuthed(context.Background(), "abc123", 1, "", "")
	if err == nil {
		t.Fatal("expected error when both token and cookie are empty")
	}
}

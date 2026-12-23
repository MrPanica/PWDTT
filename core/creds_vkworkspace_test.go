package core

import (
	"testing"
)

func TestCheckVKTeamsStatus(t *testing.T) {
	if err := checkVKTeamsStatus(map[string]interface{}{
		"status": map[string]interface{}{"code": float64(20000)},
	}, "auth/guest"); err != nil {
		t.Fatalf("expected 20000 to succeed, got %v", err)
	}
	if err := checkVKTeamsStatus(map[string]interface{}{
		"status": map[string]interface{}{"code": float64(40300)},
		"message": "forbidden",
	}, "auth/guest"); err == nil {
		t.Fatal("expected non-20000 status to fail")
	}
}

func TestFindVKTeamsString(t *testing.T) {
	reply := map[string]interface{}{
		"results": map[string]interface{}{
			"token": "",
			"nested": map[string]interface{}{
				"token": "tok123",
			},
		},
		"response": map[string]interface{}{
			"data": map[string]interface{}{
				"aimsid": "aim999",
			},
		},
	}
	if got := findVKTeamsString(reply, "token"); got != "tok123" {
		t.Fatalf("expected nested non-empty token, got %q", got)
	}
	if got := findVKTeamsString(reply, "aimsid"); got != "aim999" {
		t.Fatalf("expected aimsid=aim999, got %q", got)
	}
	if got := findVKTeamsString(reply, "missing"); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
}

func TestNormalizeVKAuthMode(t *testing.T) {
	cases := map[string]string{
		"":             "vkcalls",
		"vkcalls":      "vkcalls",
		"vkworkspace":  "vkworkspace",
		"vk_workspace": "vkworkspace",
		"workspace":    "vkworkspace",
		"teams":        "vkworkspace",
		"legacy":       "legacy",
		"unknown":      "vkcalls",
	}
	for input, want := range cases {
		if got := normalizeVKAuthMode(input); got != want {
			t.Fatalf("normalizeVKAuthMode(%q) = %q, want %q", input, got, want)
		}
	}
}

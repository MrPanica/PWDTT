package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateSingleVKCallAutoAPI_Success(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.Form.Get("method") {
		case "auth.anonymLogin":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"session_key": "ok-sess-123",
			})
		case "vchat.startConversation":
			if r.Form.Get("session_key") != "ok-sess-123" {
				t.Fatalf("unexpected session_key: %q", r.Form.Get("session_key"))
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"join_link": "https://vk.com/call/join/TestAutoHash999",
			})
		default:
			t.Fatalf("unexpected OK method: %q", r.Form.Get("method"))
		}
	}))
	defer okSrv.Close()

	vkSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"response": map[string]interface{}{
				"token":        "call-tok-abc",
				"api_base_url": okSrv.URL,
			},
		})
	}))
	defer vkSrv.Close()

	hash, err := createSingleVKCallAutoAPIWithEndpoints(context.Background(), "vk1.a.testtoken", vkSrv.URL, okSrv.URL, okSrv.Client())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hash != "TestAutoHash999" {
		t.Fatalf("got hash %q, want TestAutoHash999", hash)
	}
}

func TestCreateSingleVKCallAutoAPI_ExpiredToken(t *testing.T) {
	vkSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"error": map[string]interface{}{
				"error_code": 5,
				"error_msg":  "User authorization failed",
			},
		})
	}))
	defer vkSrv.Close()

	_, err := createSingleVKCallAutoAPIWithEndpoints(context.Background(), "vk1.a.expired", vkSrv.URL, "http://127.0.0.1:1", vkSrv.Client())
	if err == nil || !strings.Contains(err.Error(), "error_code=5") {
		t.Fatalf("expected error_code=5, got %v", err)
	}
}

func TestSaveSettingsPreservesVKSession(t *testing.T) {
	store := NewTestStore(t)
	initial := store.LoadSettings()
	initial.VKToken = "vk1.a.secret"
	initial.VKCookie = "remixsid=123456"
	initial.VKUserID = 42
	initial.VKUserName = "Test User"
	if err := store.SaveSettings(initial); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	incoming := store.LoadSettings()
	incoming.VKToken = ""
	incoming.VKCookie = ""
	incoming.VKUserID = 0
	incoming.VKUserName = ""
	incoming.VKAutoAPI = true
	if err := app.SaveSettings(incoming); err != nil {
		t.Fatal(err)
	}

	saved := store.LoadSettings()
	if saved.VKCookie != "remixsid=123456" || saved.VKToken != "vk1.a.secret" || saved.VKUserID != 42 || !saved.VKAutoAPI {
		t.Fatalf("SaveSettings overwrote VK session: %+v", saved)
	}
}

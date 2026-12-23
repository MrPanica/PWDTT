package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	neturl "net/url"
	"sort"
	"strings"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	tlsclient "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
	"github.com/google/uuid"
)

const (
	vkTeamsBaseURL     = "https://u.myteam.vmailru.net"
	vkTeamsOkcdnURL    = "https://calls.okcdn.ru/fb.do"
	vkTeamsOkcdnAppKey = "CIAPPDKGDIHBABABA"
	vkTeamsSessionKey  = "ic1zmlWFTdkiTnkL"
	vkTeamsAssertCaps  = "094613584C7F11D18222444553540000,0946135C4C7F11D18222444553540000"
	vkTeamsUserAgent   = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// getVKCredsViaVKWorkspace получает гостевые TURN-креды через VK Workspace / MyTeam
// (guest -> wim/aim/startSession -> okcalls/getAuthToken -> auth.anonymLogin -> vchat.startConversation)
// без аккаунта VK и без VK-хешей.
func getVKCredsViaVKWorkspace(ctx context.Context, streamID int) (string, string, []string, error) {
	client, err := tlsclient.NewHttpClient(tlsclient.NewNoopLogger(),
		tlsclient.WithTimeoutSeconds(20),
		tlsclient.WithClientProfile(profiles.Chrome_146),
		tlsclient.WithCookieJar(tlsclient.NewCookieJar()),
	)
	if err != nil {
		return "", "", nil, fmt.Errorf("VK Teams: create tls client: %w", err)
	}

	deviceID := uuid.New().String()
	startedAt := time.Now().Unix()

	postTeams := func(step, targetURL, contentType string, body []byte, extraHeaders map[string]string) (map[string]interface{}, error) {
		req, err := fhttp.NewRequestWithContext(ctx, "POST", targetURL, bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("VK Teams (%s): create request: %w", step, err)
		}
		req.Header.Set("Origin", "https://myteam.mail.ru")
		req.Header.Set("Referer", "https://myteam.mail.ru/")
		req.Header.Set("User-Agent", vkTeamsUserAgent)
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Accept", "*/*")
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}

		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("VK Teams (%s): request failed: %w", step, err)
		}
		defer func() { _ = resp.Body.Close() }()

		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("VK Teams (%s): read response: %w", step, err)
		}

		var decoded map[string]interface{}
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, fmt.Errorf("VK Teams (%s): HTTP %d non-JSON: %s", step, resp.StatusCode, truncateVKCallsLog(string(raw), 300))
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("VK Teams (%s): HTTP %d: %s", step, resp.StatusCode, truncateVKCallsLog(string(raw), 300))
		}
		return decoded, nil
	}

	postJSON := func(step, targetURL string, payload interface{}, extra map[string]string) (map[string]interface{}, error) {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("VK Teams (%s): marshal JSON: %w", step, err)
		}
		return postTeams(step, targetURL, "application/json", b, extra)
	}

	postForm := func(step, targetURL string, fields neturl.Values) (map[string]interface{}, error) {
		return postTeams(step, targetURL, "application/x-www-form-urlencoded", []byte(fields.Encode()), nil)
	}

	guestResp, err := postJSON("auth/guest", vkTeamsBaseURL+"/api/v149/rapi/auth/guest", map[string]interface{}{
		"reqId": fmt.Sprintf("78200-%d", startedAt),
		"params": map[string]interface{}{
			"name":   "Test Guest",
			"scopes": []string{"calls/probe"},
		},
	}, nil)
	if err != nil {
		return "", "", nil, err
	}
	if err := checkVKTeamsStatus(guestResp, "auth/guest"); err != nil {
		return "", "", nil, err
	}
	guestToken, err := needVKTeamsString(guestResp, "token", "auth/guest")
	if err != nil {
		return "", "", nil, err
	}
	guestSn, err := needVKTeamsString(guestResp, "sn", "auth/guest")
	if err != nil {
		return "", "", nil, err
	}
	log.Printf("[STREAM %d] [VK Teams] guest OK: token %d chars, sn %d chars", streamID, len(guestToken), len(guestSn))

	sessionResp, err := postForm("wim/aim/startSession", vkTeamsBaseURL+"/api/v149/wim/aim/startSession", neturl.Values{
		"ts":             {fmt.Sprintf("%d", startedAt)},
		"a":              {guestToken},
		"userSn":         {guestSn},
		"k":              {vkTeamsSessionKey},
		"view":           {"online"},
		"clientName":     {"webVKTeams"},
		"language":       {"en-US"},
		"deviceId":       {deviceID},
		"sessionTimeout": {"2592000"},
		"assertCaps":     {vkTeamsAssertCaps},
		"events":         {"myInfo,presence,webrtcMsg"},
	})
	if err != nil {
		return "", "", nil, err
	}
	aimsid, err := needVKTeamsString(sessionResp, "aimsid", "wim/aim/startSession")
	if err != nil {
		return "", "", nil, err
	}
	log.Printf("[STREAM %d] [VK Teams] startSession OK: aimsid %d chars", streamID, len(aimsid))

	authResp, err := postJSON("okcalls/getAuthToken", vkTeamsBaseURL+"/api/v149/rapi/okcalls/getAuthToken", map[string]interface{}{
		"reqId":  fmt.Sprintf("10711-%d", startedAt),
		"aimsid": aimsid,
	}, map[string]string{
		"X-Teams-Aimsid": aimsid,
	})
	if err != nil {
		return "", "", nil, err
	}
	if err := checkVKTeamsStatus(authResp, "okcalls/getAuthToken"); err != nil {
		return "", "", nil, err
	}
	authToken, err := needVKTeamsString(authResp, "token", "okcalls/getAuthToken")
	if err != nil {
		return "", "", nil, err
	}
	log.Printf("[STREAM %d] [VK Teams] getAuthToken OK: token %d chars", streamID, len(authToken))

	sessionDataBytes, err := json.Marshal(map[string]interface{}{
		"version":        3,
		"device_id":      deviceID,
		"client_version": "1.1",
		"client_type":    "SDK_JS",
		"auth_token":     authToken,
	})
	if err != nil {
		return "", "", nil, fmt.Errorf("VK Teams: marshal session_data: %w", err)
	}
	loginResp, err := postForm("auth.anonymLogin", vkTeamsOkcdnURL, neturl.Values{
		"method":          {"auth.anonymLogin"},
		"application_key": {vkTeamsOkcdnAppKey},
		"format":          {"JSON"},
		"session_data":    {string(sessionDataBytes)},
	})
	if err != nil {
		return "", "", nil, err
	}
	if okErr := vkCallsOKError(loginResp); okErr != nil {
		return "", "", nil, fmt.Errorf("VK Teams (auth.anonymLogin): %w", okErr)
	}
	sessionKey, err := needVKTeamsString(loginResp, "session_key", "auth.anonymLogin")
	if err != nil {
		return "", "", nil, err
	}
	log.Printf("[STREAM %d] [VK Teams] anonymLogin OK: session_key %d chars", streamID, len(sessionKey))

	conversationResp, err := postForm("vchat.startConversation", vkTeamsOkcdnURL, neturl.Values{
		"method":          {"vchat.startConversation"},
		"application_key": {vkTeamsOkcdnAppKey},
		"format":          {"JSON"},
		"session_key":     {sessionKey},
		"anonymToken":     {authToken},
		"conversationId":  {uuid.New().String()},
		"isVideo":         {"false"},
		"protocolVersion": {"6"},
		"createJoinLink":  {"true"},
	})
	if err != nil {
		return "", "", nil, err
	}
	if okErr := vkCallsOKError(conversationResp); okErr != nil {
		return "", "", nil, fmt.Errorf("VK Teams (vchat.startConversation): %w", okErr)
	}

	user, err := extractVKCallsStr(conversationResp, "turn_server", "username")
	if err != nil {
		return "", "", nil, fmt.Errorf("VK Teams: parse turn_server.username: %w (resp: %s)", err, truncateVKCallsResp(conversationResp))
	}
	pass, err := extractVKCallsStr(conversationResp, "turn_server", "credential")
	if err != nil {
		return "", "", nil, fmt.Errorf("VK Teams: parse turn_server.credential: %w", err)
	}
	addrs := parseVKCallsTURNAddresses(conversationResp)
	if len(addrs) == 0 {
		return "", "", nil, fmt.Errorf("VK Teams: vchat.startConversation has no usable turn_server")
	}
	log.Printf("[STREAM %d] [VK Teams] SUCCESS: TURN urls=%d", streamID, len(addrs))
	return user, pass, addrs, nil
}

func checkVKTeamsStatus(resp map[string]interface{}, step string) error {
	status, ok := resp["status"].(map[string]interface{})
	if !ok {
		return nil
	}
	codeFloat, ok := status["code"].(float64)
	if !ok {
		return nil
	}
	code := int64(codeFloat)
	if code == 20000 {
		return nil
	}
	msg := findVKTeamsString(resp, "message")
	if msg == "" {
		msg = findVKTeamsString(resp, "error")
	}
	return fmt.Errorf("VK Teams: %s status=%d %s", step, code, msg)
}

func needVKTeamsString(resp map[string]interface{}, key, step string) (string, error) {
	if s := findVKTeamsString(resp, key); s != "" {
		return s, nil
	}
	return "", fmt.Errorf("VK Teams: %s returned no %q (resp: %s)", step, key, truncateVKCallsResp(resp))
}

func findVKTeamsString(v interface{}, key string) string {
	switch val := v.(type) {
	case map[string]interface{}:
		if direct, exists := val[key]; exists {
			if s, ok := direct.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
		for _, priority := range []string{"results", "response", "data"} {
			if child, exists := val[priority]; exists {
				if found := findVKTeamsString(child, key); found != "" {
					return found
				}
			}
		}
		keys := make([]string, 0, len(val))
		for k := range val {
			if k != "results" && k != "response" && k != "data" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			if found := findVKTeamsString(val[k], key); found != "" {
				return found
			}
		}
	case []interface{}:
		for _, item := range val {
			if found := findVKTeamsString(item, key); found != "" {
				return found
			}
		}
	}
	return ""
}

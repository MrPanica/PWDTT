package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	neturl "net/url"
	"strings"
	"sync"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	tlsclient "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
	"github.com/google/uuid"
)

const (
	vkAuthedWebAppID      = "6287487"
	vkAuthedAPIVersion    = "5.280"
	vkAuthedClientVersion = "1.1"
	vkAuthedHost          = "vk.ru"
	vkAuthedDefaultOKKey  = "CGMMEJLGDIHBABABA"
	vkAuthedDefaultOKURL  = "https://calls.okcdn.ru/fb.do"
	vkWebTokenCacheTTL    = 10 * time.Minute
)

// ErrVKAuthSessionInvalid сигнализирует о том, что сохранённая сессия VK (cookie или token)
// отклонена сервером VK и требуется повторный вход в аккаунт.
var ErrVKAuthSessionInvalid = errors.New("VK session invalid or expired")

type cachedWebTokenEntry struct {
	cookieHash string
	token      string
	expiresAt  time.Time
}

var (
	vkWebTokenMu    sync.Mutex
	vkWebTokenCache *cachedWebTokenEntry
)

func hashCookieKey(cookie string) string {
	sum := sha256.Sum256([]byte(cookie))
	return hex.EncodeToString(sum[:])
}

func getCachedWebToken(cookie string) (string, bool) {
	key := hashCookieKey(cookie)
	vkWebTokenMu.Lock()
	defer vkWebTokenMu.Unlock()
	if vkWebTokenCache == nil || vkWebTokenCache.cookieHash != key {
		return "", false
	}
	if time.Now().After(vkWebTokenCache.expiresAt) {
		return "", false
	}
	return vkWebTokenCache.token, true
}

func setCachedWebToken(cookie, token string) {
	key := hashCookieKey(cookie)
	vkWebTokenMu.Lock()
	defer vkWebTokenMu.Unlock()
	vkWebTokenCache = &cachedWebTokenEntry{
		cookieHash: key,
		token:      token,
		expiresAt:  time.Now().Add(vkWebTokenCacheTTL),
	}
}

func clearCachedWebToken() {
	vkWebTokenMu.Lock()
	defer vkWebTokenMu.Unlock()
	vkWebTokenCache = nil
}

// getVKCredsAuthed получает TURN-реквизиты для звонка VK от имени авторизованного пользователя.
// Поддерживает cookie-сессию (remixsid -> login.vk.ru/?act=web_token) и прямой OAuth access_token.
func getVKCredsAuthed(ctx context.Context, link string, streamID int, vkToken string, vkCookie string) (string, string, []string, error) {
	vkToken = strings.TrimSpace(vkToken)
	vkCookie = strings.TrimSpace(vkCookie)
	if vkCookie == "" && vkToken == "" {
		return "", "", nil, fmt.Errorf("no VK auth credentials provided")
	}

	joinLink := strings.TrimSpace(link)
	if idx := strings.LastIndex(joinLink, "join/"); idx >= 0 {
		joinLink = joinLink[idx+len("join/"):]
	}
	joinLink = strings.Trim(joinLink, "/")
	if joinLink == "" {
		return "", "", nil, fmt.Errorf("empty join link")
	}

	client, err := tlsclient.NewHttpClient(tlsclient.NewNoopLogger(),
		tlsclient.WithTimeoutSeconds(20),
		tlsclient.WithClientProfile(profiles.Chrome_146),
		tlsclient.WithCookieJar(tlsclient.NewCookieJar()),
	)
	if err != nil {
		return "", "", nil, fmt.Errorf("create tls client: %w", err)
	}

	ua := vkCallsProfile.UserAgent

	doForm := func(endpoint string, form neturl.Values, bearer string, cookie string) (map[string]interface{}, error) {
		req, err := fhttp.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return nil, fmt.Errorf("create request: %w", err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Origin", "https://"+vkAuthedHost)
		req.Header.Set("Referer", "https://"+vkAuthedHost+"/")
		req.Header.Set("Sec-Fetch-Site", "same-site")
		req.Header.Set("Sec-Fetch-Mode", "cors")
		req.Header.Set("Sec-Fetch-Dest", "empty")
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}

		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("request failed: %w", err)
		}
		defer func() { _ = resp.Body.Close() }()

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("read response: %w", err)
		}

		var out map[string]interface{}
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, fmt.Errorf("decode json: %w (body: %s)", err, truncateVKCallsLog(string(body), 200))
		}
		return out, nil
	}

	activeToken := ""
	usedCookie := false

	if vkCookie != "" {
		if cached, ok := getCachedWebToken(vkCookie); ok {
			activeToken = cached
			usedCookie = true
		} else {
			webResp, err := doForm(
				"https://login."+vkAuthedHost+"/?act=web_token",
				neturl.Values{"version": {"1"}, "app_id": {vkAuthedWebAppID}},
				"",
				vkCookie,
			)
			if err != nil {
				if vkToken == "" {
					return "", "", nil, fmt.Errorf("web_token: %w", err)
				}
				log.Printf("[STREAM %d] [VK Authed] web_token failed (%v), fallback to OAuth token", streamID, err)
			} else {
				wt, _ := extractVKCallsStr(webResp, "data", "access_token")
				if wt != "" {
					activeToken = wt
					usedCookie = true
					setCachedWebToken(vkCookie, wt)
					log.Printf("[STREAM %d] [VK Authed] web_token OK (%d chars)", streamID, len(wt))
				} else if vkToken == "" {
					return "", "", nil, fmt.Errorf("%w: web_token rejected cookie (resp: %s)", ErrVKAuthSessionInvalid, truncateVKCallsResp(webResp))
				} else {
					log.Printf("[STREAM %d] [VK Authed] web_token empty, fallback to OAuth token", streamID)
				}
			}
		}
	}

	if activeToken == "" {
		activeToken = vkToken
	}

	// Шаг 2: calls.getSettings -> public_key OK.ru (опционально, при ошибке используем дефолтный ключ)
	appKey := vkAuthedDefaultOKKey
	settingsResp, err := doForm(
		"https://api."+vkAuthedHost+"/method/calls.getSettings",
		neturl.Values{"v": {vkAuthedAPIVersion}},
		activeToken,
		vkCookie,
	)
	if err != nil {
		log.Printf("[STREAM %d] [VK Authed] calls.getSettings failed (%v), using default appKey", streamID, err)
	} else if apiErr := vkCallsAPIError(settingsResp); apiErr != nil {
		log.Printf("[STREAM %d] [VK Authed] calls.getSettings returned %v, using default appKey", streamID, apiErr)
	} else if k, err := extractVKCallsStr(settingsResp, "response", "settings", "public_key"); err == nil && k != "" {
		appKey = k
	} else if k, err := extractVKCallsStr(settingsResp, "response", "public_key"); err == nil && k != "" {
		appKey = k
	}

	// Шаг 3: messages.getCallToken -> авторизованный OK auth_token + api_base_url
	callTokResp, err := doForm(
		"https://api."+vkAuthedHost+"/method/messages.getCallToken",
		neturl.Values{"v": {vkAuthedAPIVersion}, "env": {"production"}, "access_token": {activeToken}},
		activeToken,
		vkCookie,
	)
	if err != nil {
		return "", "", nil, fmt.Errorf("messages.getCallToken: %w", err)
	}
	if apiErr := vkCallsAPIError(callTokResp); apiErr != nil {
		if usedCookie {
			clearCachedWebToken()
		}
		var vkErr *vkCallsVKAPIError
		if errors.As(apiErr, &vkErr) && (vkErr.Code == 3 || vkErr.Code == 5) {
			return "", "", nil, fmt.Errorf("%w: %v — перейдите в Настройки → ВКонтакте и войдите заново", ErrVKAuthSessionInvalid, apiErr)
		}
		return "", "", nil, fmt.Errorf("messages.getCallToken: %w", apiErr)
	}
	authToken, err := extractVKCallsStr(callTokResp, "response", "token")
	if err != nil || authToken == "" {
		return "", "", nil, fmt.Errorf("messages.getCallToken: missing token (resp: %s)", truncateVKCallsResp(callTokResp))
	}
	apiBaseURL, _ := extractVKCallsStr(callTokResp, "response", "api_base_url")
	apiBaseURL = normalizeOKCDNBaseURL(apiBaseURL)

	// Шаг 4: OK.ru auth.anonymLogin с auth_token в session_data -> session_key
	deviceID := uuid.New().String()
	sessionDataBytes, _ := json.Marshal(map[string]interface{}{
		"version":        3,
		"device_id":      deviceID,
		"client_version": vkAuthedClientVersion,
		"client_type":    "SDK_JS",
		"auth_token":     authToken,
	})
	loginResp, err := doForm(
		apiBaseURL,
		neturl.Values{
			"method":          {"auth.anonymLogin"},
			"application_key": {appKey},
			"format":          {"JSON"},
			"session_data":    {string(sessionDataBytes)},
		},
		"",
		"",
	)
	if err != nil {
		return "", "", nil, fmt.Errorf("auth.anonymLogin: %w", err)
	}
	if okErr := vkCallsOKError(loginResp); okErr != nil {
		return "", "", nil, fmt.Errorf("auth.anonymLogin: %w", okErr)
	}
	sessionKey, err := extractVKCallsStr(loginResp, "session_key")
	if err != nil || sessionKey == "" {
		return "", "", nil, fmt.Errorf("auth.anonymLogin: missing session_key (resp: %s)", truncateVKCallsResp(loginResp))
	}

	// Шаг 5: OK.ru vchat.joinConversationByLink только с session_key (без anonymToken)
	joinResp, err := doForm(
		apiBaseURL,
		neturl.Values{
			"method":          {"vchat.joinConversationByLink"},
			"session_key":     {sessionKey},
			"application_key": {appKey},
			"format":          {"JSON"},
			"joinLink":        {joinLink},
			"isVideo":         {"false"},
			"isAudio":         {"false"},
			"protocolVersion": {"5"},
			"capabilities":    {"2F7F"},
		},
		"",
		"",
	)
	if err != nil {
		return "", "", nil, fmt.Errorf("vchat.joinConversationByLink: %w", err)
	}
	if okErr := vkCallsOKError(joinResp); okErr != nil {
		return "", "", nil, fmt.Errorf("vchat.joinConversationByLink: %w (resp: %s)", okErr, truncateVKCallsResp(joinResp))
	}

	user, err := extractVKCallsStr(joinResp, "turn_server", "username")
	if err != nil {
		return "", "", nil, fmt.Errorf("vchat.joinConversationByLink: parse username: %w (resp: %s)", err, truncateVKCallsResp(joinResp))
	}
	pass, err := extractVKCallsStr(joinResp, "turn_server", "credential")
	if err != nil {
		return "", "", nil, fmt.Errorf("vchat.joinConversationByLink: parse credential: %w", err)
	}
	addrs := parseVKCallsTURNAddresses(joinResp)
	if len(addrs) == 0 {
		return "", "", nil, fmt.Errorf("vchat.joinConversationByLink: turn_server.urls empty")
	}

	log.Printf("[STREAM %d] [VK Authed] SUCCESS, TURN urls=%d", streamID, len(addrs))
	return user, pass, addrs, nil
}

func normalizeOKCDNBaseURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return vkAuthedDefaultOKURL
	}
	s = strings.TrimRight(s, "/")
	if !strings.HasSuffix(s, "/fb.do") {
		s += "/fb.do"
	}
	return s
}

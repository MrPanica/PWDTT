package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// VKProfileInfo — информация об авторизованном профиле ВКонтакте.
type VKProfileInfo struct {
	Authorized bool   `json:"authorized"`
	UserID     int64  `json:"userId,omitempty"`
	UserName   string `json:"userName,omitempty"`
	Token      string `json:"token,omitempty"`
}

// GetVKAuthURL возвращает ссылку для официальной авторизации ВКонтакте через браузер.
// По умолчанию используются официальные «VK Звонки» (7799655), либо указанный пользователем Client ID.
func GetVKAuthURL(clientID string) string {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		clientID = "7799655"
	}
	return fmt.Sprintf("https://oauth.vk.com/authorize?client_id=%s&display=page&redirect_uri=https://oauth.vk.com/blank.html&scope=messages,offline&response_type=token&v=5.199", clientID)
}

// ExtractVKToken извлекает access_token из произвольной строки:
// полного редирект-URL, фрагмента хэша или чистого токена.
func ExtractVKToken(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "vk1.a.") {
		return raw
	}
	if idx := strings.Index(raw, "access_token="); idx != -1 {
		token := raw[idx+len("access_token="):]
		if end := strings.IndexAny(token, "&# \t\r\n"); end != -1 {
			token = token[:end]
		}
		return token
	}
	return raw
}

// FetchVKUserProfile проверяет токен через метод users.get и возвращает имя и ID пользователя.
func FetchVKUserProfile(ctx context.Context, token string) (int64, string, error) {
	token = ExtractVKToken(token)
	if token == "" {
		return 0, "", fmt.Errorf("токен не указан")
	}

	endpoint := "https://api.vk.com/method/users.get"
	data := url.Values{}
	data.Set("v", "5.199")
	data.Set("access_token", token)

	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(data.Encode()))
	if err != nil {
		return 0, "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, "", fmt.Errorf("read response: %w", err)
	}

	var parsed struct {
		Error *struct {
			ErrorCode int    `json:"error_code"`
			ErrorMsg  string `json:"error_msg"`
		} `json:"error"`
		Response []struct {
			ID        int64  `json:"id"`
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
		} `json:"response"`
	}

	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0, "", fmt.Errorf("parse response: %w", err)
	}

	if parsed.Error != nil {
		return 0, "", fmt.Errorf("VK API ошибка (%d): %s", parsed.Error.ErrorCode, parsed.Error.ErrorMsg)
	}

	if len(parsed.Response) == 0 {
		return 0, "", fmt.Errorf("пользователь не найден")
	}

	u := parsed.Response[0]
	name := strings.TrimSpace(fmt.Sprintf("%s %s", u.FirstName, u.LastName))
	return u.ID, name, nil
}

// CreateSingleVKCall создает одну комнату видеозвонка ВКонтакте через API и возвращает хэш ссылки.
func CreateSingleVKCall(ctx context.Context, token string) (string, error) {
	token = ExtractVKToken(token)
	if token == "" {
		return "", fmt.Errorf("токен не указан")
	}

	client := &http.Client{Timeout: 25 * time.Second}

	// Попытка 1: метод calls.start
	// Попытка 2: метод messages.startCall
	methods := []string{"calls.start", "messages.startCall"}
	var lastErr error

	for _, method := range methods {
		endpoint := "https://api.vk.com/method/" + method
		data := url.Values{}
		data.Set("v", "5.199")
		data.Set("access_token", token)

		var resp *http.Response
		var reqErr error
		for try := 0; try < 2; try++ {
			req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(data.Encode()))
			if err != nil {
				reqErr = err
				break
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			resp, reqErr = client.Do(req)
			if reqErr == nil || ctx.Err() != nil {
				break
			}
		}
		if reqErr != nil {
			lastErr = reqErr
			continue
		}

		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}

		var result struct {
			Error *struct {
				ErrorCode int    `json:"error_code"`
				ErrorMsg  string `json:"error_msg"`
			} `json:"error"`
			Response struct {
				JoinLink string `json:"join_link"`
				CallID   string `json:"call_id"`
			} `json:"response"`
		}

		if err := json.Unmarshal(body, &result); err != nil {
			lastErr = fmt.Errorf("unmarshal %s: %w", method, err)
			continue
		}

		if result.Error != nil {
			lastErr = fmt.Errorf("VK %s (%d): %s", method, result.Error.ErrorCode, result.Error.ErrorMsg)
			continue
		}

		if result.Response.JoinLink != "" {
			hash := extractHashFromJoinLink(result.Response.JoinLink)
			if hash != "" {
				return hash, nil
			}
		}
	}

	if lastErr != nil {
		return "", lastErr
	}
	return "", fmt.Errorf("не удалось получить ссылку на звонок")
}

// CreateSingleVKCallAutoAPI создаёт комнату звонка по схеме csqttr Auto JS:
// api.vk.ru (messages.getCallToken) -> calls.okcdn.ru (auth.anonymLogin -> vchat.startConversation).
func CreateSingleVKCallAutoAPI(ctx context.Context, token string) (string, error) {
	return createSingleVKCallAutoAPIWithEndpoints(
		ctx,
		token,
		"https://api.vk.ru/method/messages.getCallToken?v=5.285&client_id=6287487",
		"https://calls.okcdn.ru/fb.do",
		&http.Client{Timeout: 20 * time.Second},
	)
}

func createSingleVKCallAutoAPIWithEndpoints(
	ctx context.Context,
	token, vkCallTokenURL, defaultOKURL string,
	client *http.Client,
) (string, error) {
	token = ExtractVKToken(token)
	if token == "" {
		return "", fmt.Errorf("токен не указан")
	}

	const okAppKey = "CGMMEJLGDIHBABABA"
	postFormRetry := func(endpoint string, form url.Values) (map[string]interface{}, error) {
		var lastErr error
		encoded := form.Encode()
		for attempt := 0; attempt < 3; attempt++ {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(encoded))
			if err != nil {
				return nil, err
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			resp, err := client.Do(req)
			if err != nil {
				lastErr = err
				continue
			}
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr != nil {
				lastErr = readErr
				continue
			}
			var parsed map[string]interface{}
			if err := json.Unmarshal(body, &parsed); err != nil {
				lastErr = fmt.Errorf("unmarshal %s: %w", endpoint, err)
				continue
			}
			return parsed, nil
		}
		return nil, lastErr
	}

	// Шаг 1: messages.getCallToken на api.vk.ru
	tokForm := url.Values{}
	tokForm.Set("env", "production")
	tokForm.Set("access_token", token)
	tokResp, err := postFormRetry(vkCallTokenURL, tokForm)
	if err != nil {
		return "", fmt.Errorf("messages.getCallToken: %w", err)
	}
	if errObj, ok := tokResp["error"].(map[string]interface{}); ok {
		code, _ := errObj["error_code"].(float64)
		msg, _ := errObj["error_msg"].(string)
		if int(code) == 5 {
			return "", fmt.Errorf("токен VK устарел (error_code=5: %s) — войдите заново в Настройках → ВКонтакте", msg)
		}
		return "", fmt.Errorf("VK messages.getCallToken (%d): %s", int(code), msg)
	}
	respMap, _ := tokResp["response"].(map[string]interface{})
	callToken, _ := respMap["token"].(string)
	if callToken == "" {
		return "", fmt.Errorf("messages.getCallToken: отсутствует token")
	}
	apiURL, _ := respMap["api_base_url"].(string)
	if strings.TrimSpace(apiURL) == "" {
		apiURL = defaultOKURL
	}

	// Шаг 2: auth.anonymLogin на calls.okcdn.ru
	deviceID := uuid.NewString()
	sessDataBytes, _ := json.Marshal(map[string]interface{}{
		"auth_token":     callToken,
		"version":        3,
		"device_id":      deviceID,
		"client_version": "1.0.1",
	})
	loginForm := url.Values{}
	loginForm.Set("session_data", string(sessDataBytes))
	loginForm.Set("device_id", deviceID)
	loginForm.Set("verification_supported", "true")
	loginForm.Set("verification_supported_v", "1")
	loginForm.Set("client", "test")
	loginForm.Set("gen_token", "true")
	loginForm.Set("method", "auth.anonymLogin")
	loginForm.Set("format", "JSON")
	loginForm.Set("application_key", okAppKey)

	loginResp, err := postFormRetry(apiURL, loginForm)
	if err != nil {
		return "", fmt.Errorf("auth.anonymLogin: %w", err)
	}
	if errCode, ok := loginResp["error_code"].(float64); ok && errCode != 0 {
		errMsg, _ := loginResp["error_msg"].(string)
		return "", fmt.Errorf("OK auth.anonymLogin (%d): %s", int(errCode), errMsg)
	}
	sessionKey, _ := loginResp["session_key"].(string)
	if sessionKey == "" {
		return "", fmt.Errorf("auth.anonymLogin: отсутствует session_key")
	}

	// Шаг 3: vchat.startConversation на calls.okcdn.ru
	convID := uuid.NewString()
	payloadBytes, _ := json.Marshal(map[string]interface{}{
		"is_video":          true,
		"with_join_link":    true,
		"join_by_link":      true,
		"community_user_id": 0,
		"caller_app_id":     6287487,
	})
	startForm := url.Values{}
	startForm.Set("conversationId", convID)
	startForm.Set("isVideo", "true")
	startForm.Set("protocolVersion", "5")
	startForm.Set("createJoinLink", "true")
	startForm.Set("payload", string(payloadBytes))
	startForm.Set("onlyAdminCanShareMovie", "false")
	startForm.Set("externalIds", "")
	startForm.Set("method", "vchat.startConversation")
	startForm.Set("format", "JSON")
	startForm.Set("application_key", okAppKey)
	startForm.Set("session_key", sessionKey)

	callResp, err := postFormRetry(apiURL, startForm)
	if err != nil {
		return "", fmt.Errorf("vchat.startConversation: %w", err)
	}
	if errCode, ok := callResp["error_code"].(float64); ok && errCode != 0 {
		errMsg, _ := callResp["error_msg"].(string)
		return "", fmt.Errorf("OK vchat.startConversation (%d): %s", int(errCode), errMsg)
	}
	joinLink, _ := callResp["join_link"].(string)
	if hash := extractHashFromJoinLink(joinLink); hash != "" {
		return hash, nil
	}
	return "", fmt.Errorf("vchat.startConversation: отсутствует join_link")
}

func extractHashFromJoinLink(link string) string {
	link = strings.TrimSpace(link)
	if idx := strings.Index(link, "/call/join/"); idx != -1 {
		hash := link[idx+len("/call/join/"):]
		hash = strings.Split(hash, "?")[0]
		hash = strings.Split(hash, "#")[0]
		return strings.Trim(hash, "/")
	}
	return link
}

type cdpTarget struct {
	ID                   string `json:"id"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	Type                 string `json:"type"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

// ExtractVKCookie нормализует строку с cookie сессии VK (должна содержать remixsid=).
func ExtractVKCookie(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "Cookie:")
	raw = strings.TrimPrefix(raw, "cookie:")
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "remixsid=") {
		return ""
	}
	return raw
}

// ExchangeVKCookieToWebToken обменивает cookie веб-сессии VK (remixsid=...) на web access_token.
func ExchangeVKCookieToWebToken(ctx context.Context, cookie string) (string, error) {
	cookie = ExtractVKCookie(cookie)
	if cookie == "" {
		return "", fmt.Errorf("cookie не содержит remixsid")
	}

	form := url.Values{}
	form.Set("version", "1")
	form.Set("app_id", "6287487")

	req, err := http.NewRequestWithContext(ctx, "POST", "https://login.vk.ru/?act=web_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Origin", "https://vk.ru")
	req.Header.Set("Referer", "https://vk.ru/")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	var parsed struct {
		Data struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("parse response: %w", err)
	}
	if strings.TrimSpace(parsed.Data.AccessToken) == "" {
		return "", fmt.Errorf("VK отклонил cookie (сессия устарела или невалидна)")
	}
	return parsed.Data.AccessToken, nil
}

func closeBrowserViaCDP(wsURL string) {
	if strings.TrimSpace(wsURL) == "" {
		return
	}
	dialCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	conn, _, err := websocket.DefaultDialer.DialContext(dialCtx, wsURL, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(1 * time.Second))
	_ = conn.WriteJSON(map[string]interface{}{
		"id":     99,
		"method": "Browser.close",
	})
}

func fetchWebTokenViaCDP(ctx context.Context, wsURL string) (string, error) {
	if strings.TrimSpace(wsURL) == "" {
		return "", fmt.Errorf("empty websocket debugger url")
	}
	dialCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	conn, _, err := websocket.DefaultDialer.DialContext(dialCtx, wsURL, nil)
	if err != nil {
		return "", fmt.Errorf("cdp dial: %w", err)
	}
	defer conn.Close()

	js := `(async () => {
		try {
			const r = await fetch("https://login.vk.ru/?act=web_token", {
				method: "POST",
				credentials: "include",
				headers: {"Content-Type": "application/x-www-form-urlencoded"},
				body: "version=1&app_id=6287487"
			});
			return await r.text();
		} catch (e) {
			return "";
		}
	})()`

	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if err := conn.WriteJSON(map[string]interface{}{
		"id":     2,
		"method": "Runtime.evaluate",
		"params": map[string]interface{}{
			"expression":    js,
			"awaitPromise":  true,
			"returnByValue": true,
		},
	}); err != nil {
		return "", fmt.Errorf("cdp write: %w", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return "", fmt.Errorf("cdp read: %w", err)
		}
		var resp struct {
			ID     int `json:"id"`
			Result struct {
				Result struct {
					Value string `json:"value"`
				} `json:"result"`
			} `json:"result"`
		}
		if err := json.Unmarshal(msg, &resp); err != nil || resp.ID != 2 {
			continue
		}
		var parsed struct {
			Type string `json:"type"`
			Data struct {
				AccessToken string `json:"access_token"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(resp.Result.Result.Value), &parsed); err != nil {
			return "", fmt.Errorf("parse web_token: %w", err)
		}
		if strings.TrimSpace(parsed.Data.AccessToken) == "" {
			return "", fmt.Errorf("empty web_token")
		}
		return parsed.Data.AccessToken, nil
	}
}

func fetchVKCookiesViaCDP(ctx context.Context, wsURL string) (string, error) {
	if strings.TrimSpace(wsURL) == "" {
		return "", fmt.Errorf("empty websocket debugger url")
	}
	dialCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	conn, _, err := websocket.DefaultDialer.DialContext(dialCtx, wsURL, nil)
	if err != nil {
		return "", fmt.Errorf("cdp dial: %w", err)
	}
	defer conn.Close()

	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if err := conn.WriteJSON(map[string]interface{}{
		"id":     1,
		"method": "Storage.getCookies",
	}); err != nil {
		return "", fmt.Errorf("cdp write: %w", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return "", fmt.Errorf("cdp read: %w", err)
		}
		var resp struct {
			ID     int `json:"id"`
			Result struct {
				Cookies []struct {
					Name   string `json:"name"`
					Value  string `json:"value"`
					Domain string `json:"domain"`
				} `json:"cookies"`
			} `json:"result"`
		}
		if err := json.Unmarshal(msg, &resp); err != nil || resp.ID != 1 {
			continue
		}
		var parts []string
		hasRemixsid := false
		for _, c := range resp.Result.Cookies {
			dom := strings.ToLower(strings.TrimPrefix(c.Domain, "."))
			if dom != "vk.com" && dom != "vk.ru" && !strings.HasSuffix(dom, ".vk.com") && !strings.HasSuffix(dom, ".vk.ru") {
				continue
			}
			if c.Name == "" || c.Value == "" {
				continue
			}
			if c.Name == "remixsid" {
				hasRemixsid = true
			}
			parts = append(parts, c.Name+"="+c.Value)
		}
		if !hasRemixsid {
			return "", fmt.Errorf("remixsid cookie not found")
		}
		return strings.Join(parts, "; "), nil
	}
}

// FindBrowserExecutable ищет установленный Edge или Chrome для открытия окна авторизации в app-mode.
func FindBrowserExecutable() string {
	candidates := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// InAppVKAuth запускает изолированное окно авторизации VK (app-mode) и перехватывает access_token.
func InAppVKAuth(ctx context.Context, clientID string, dataDir string) (string, error) {
	token, _, err := InAppVKAuthWithCookies(ctx, clientID, dataDir)
	return token, err
}

// InAppVKAuthWithCookies запускает изолированное окно авторизации VK (app-mode),
// перехватывает access_token и извлекает cookie веб-сессии (remixsid) через CDP.
func InAppVKAuthWithCookies(ctx context.Context, clientID string, dataDir string) (string, string, error) {
	browserPath := FindBrowserExecutable()
	if browserPath == "" {
		return "", "", fmt.Errorf("браузер Edge или Chrome не найден для встроенной авторизации")
	}

	authURL := "https://vk.ru/"
	debugPort := 19222
	profileDir := filepath.Join(dataDir, "vk_auth_profile")
	_ = os.MkdirAll(profileDir, 0700)

	args := []string{
		fmt.Sprintf("--app=%s", authURL),
		fmt.Sprintf("--remote-debugging-port=%d", debugPort),
		"--remote-allow-origins=*",
		fmt.Sprintf("--user-data-dir=%s", profileDir),
		"--window-size=520,680",
		"--no-first-run",
		"--no-default-browser-check",
	}

	cmd := exec.Command(browserPath, args...)
	if err := cmd.Start(); err != nil {
		return "", "", fmt.Errorf("запуск окна авторизации: %w", err)
	}

	processExited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(processExited)
	}()

	lastWSURL := ""
	defer func() {
		if lastWSURL != "" {
			closeBrowserViaCDP(lastWSURL)
		}
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()

	client := &http.Client{Timeout: 800 * time.Millisecond}
	ticker := time.NewTicker(600 * time.Millisecond)
	defer ticker.Stop()

	endpoint := fmt.Sprintf("http://127.0.0.1:%d/json", debugPort)
	cdpSeen := false
	cdpMisses := 0
	var procExitedAt time.Time

	for {
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-processExited:
			processExited = nil
			procExitedAt = time.Now()
		case <-ticker.C:
			req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
			if err != nil {
				continue
			}
			resp, err := client.Do(req)
			if err != nil {
				if cdpSeen {
					cdpMisses++
					if cdpMisses >= 3 {
						return "", "", fmt.Errorf("окно авторизации было закрыто")
					}
				} else if !procExitedAt.IsZero() && time.Since(procExitedAt) > 12*time.Second {
					return "", "", fmt.Errorf("окно авторизации было закрыто (CDP недоступен)")
				}
				continue
			}
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				continue
			}

			var targets []cdpTarget
			if err := json.Unmarshal(body, &targets); err != nil {
				continue
			}
			cdpSeen = true
			cdpMisses = 0

			wsURL := ""
			for _, candidate := range targets {
				if candidate.WebSocketDebuggerURL != "" && (candidate.Type == "page" || candidate.Type == "") {
					if lastWSURL == "" {
						lastWSURL = candidate.WebSocketDebuggerURL
					}
					if strings.Contains(candidate.URL, "vk.ru") {
						wsURL = candidate.WebSocketDebuggerURL
						lastWSURL = wsURL
						break
					}
				}
			}
			if wsURL != "" {
				if webToken, wtErr := fetchWebTokenViaCDP(ctx, wsURL); wtErr == nil && webToken != "" {
					cookie, _ := fetchVKCookiesViaCDP(ctx, wsURL)
					return webToken, cookie, nil
				}
			}
		}
	}
}

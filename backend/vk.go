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

	client := &http.Client{Timeout: 15 * time.Second}

	// Попытка 1: метод calls.start
	// Попытка 2: метод messages.startCall
	methods := []string{"calls.start", "messages.startCall"}
	var lastErr error

	for _, method := range methods {
		endpoint := "https://api.vk.com/method/" + method
		data := url.Values{}
		data.Set("v", "5.199")
		data.Set("access_token", token)

		req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(data.Encode()))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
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
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Type  string `json:"type"`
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
	browserPath := FindBrowserExecutable()
	if browserPath == "" {
		return "", fmt.Errorf("браузер Edge или Chrome не найден для встроенной авторизации")
	}

	authURL := GetVKAuthURL(clientID)
	debugPort := 19222
	profileDir := filepath.Join(dataDir, "vk_auth_profile")
	_ = os.MkdirAll(profileDir, 0700)

	args := []string{
		fmt.Sprintf("--app=%s", authURL),
		fmt.Sprintf("--remote-debugging-port=%d", debugPort),
		fmt.Sprintf("--user-data-dir=%s", profileDir),
		"--window-size=520,680",
		"--no-first-run",
		"--no-default-browser-check",
	}

	cmd := exec.Command(browserPath, args...)
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("запуск окна авторизации: %w", err)
	}

	processExited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(processExited)
	}()

	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()

	client := &http.Client{Timeout: 800 * time.Millisecond}
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()

	endpoint := fmt.Sprintf("http://127.0.0.1:%d/json", debugPort)

	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-processExited:
			return "", fmt.Errorf("окно авторизации было закрыто")
		case <-ticker.C:
			req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
			if err != nil {
				continue
			}
			resp, err := client.Do(req)
			if err != nil {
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

			for _, t := range targets {
				if strings.Contains(t.URL, "access_token=") {
					token := ExtractVKToken(t.URL)
					if token != "" {
						return token, nil
					}
				}
			}
		}
	}
}

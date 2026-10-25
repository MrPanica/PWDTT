package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

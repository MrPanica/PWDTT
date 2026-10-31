package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	neturl "net/url"
	"strings"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	tlsclient "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
	"github.com/google/uuid"
)

// HashCheckResult представляет результат проверки одного VK-хеша.
type HashCheckResult struct {
	Hash    string `json:"hash"`
	Status  string `json:"status"` // "valid", "invalid", "unavailable"
	Message string `json:"message,omitempty"`
}

// NormalizeVKHash нормализует ссылку или хеш звонка VK.
func NormalizeVKHash(v string) string {
	lower := strings.ToLower(v)
	if idx := strings.Index(lower, "/call/join/"); idx != -1 {
		v = v[idx+len("/call/join/"):]
	}
	for _, sep := range []string{"?", "#", "/"} {
		if idx := strings.Index(v, sep); idx != -1 {
			v = v[:idx]
		}
	}
	return strings.TrimSpace(v)
}

func isFatalVKCallCode(code int, message string) bool {
	if code == 951 || code == 954 || (code >= 9000 && code <= 9999) {
		return true
	}
	norm := strings.ToLower(message)
	return strings.Contains(norm, "call not found") || strings.Contains(norm, "invalid call join link")
}

// ValidateVKHash проверяет валидность одного VK хеша через анонимное API VK Calls.
func ValidateVKHash(ctx context.Context, rawHash string) HashCheckResult {
	hash := NormalizeVKHash(rawHash)
	if hash == "" {
		return HashCheckResult{Hash: rawHash, Status: "invalid", Message: "Пустой хеш"}
	}
	if len(hash) < 16 {
		return HashCheckResult{Hash: hash, Status: "invalid", Message: "Минимум 16 символов"}
	}

	client, err := tlsclient.NewHttpClient(tlsclient.NewNoopLogger(),
		tlsclient.WithTimeoutSeconds(15),
		tlsclient.WithClientProfile(profiles.Chrome_146),
		tlsclient.WithCookieJar(tlsclient.NewCookieJar()),
	)
	if err != nil {
		return HashCheckResult{Hash: hash, Status: "unavailable", Message: fmt.Sprintf("TLS client init: %v", err)}
	}

	deviceID := uuid.New().String()
	name := generateName()
	profile := vkCallsProfile
	linkURL := neturl.QueryEscape("https://vk.com/call/join/" + hash)
	nameEnc := neturl.QueryEscape(name)

	doReq := func(url string) (map[string]interface{}, error) {
		req, err := fhttp.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(nil))
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", profile.UserAgent)
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Accept-Language", "en-GB,en;q=0.9")

		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		var parsed map[string]interface{}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, err
		}
		return parsed, nil
	}

	// Шаг 1: auth.getAnonymToken
	step1URL := fmt.Sprintf(
		"https://%s/method/auth.getAnonymToken?v=%s&client_id=%s&link=%s&device_id=%s&anonymName=%s&lang=en",
		vkCallsAPIHost, vkCallsAnonAPIVersion, vkConnectClientID,
		linkURL, deviceID, nameEnc,
	)
	resp1, err := doReq(step1URL)
	if err != nil {
		return HashCheckResult{Hash: hash, Status: "unavailable", Message: err.Error()}
	}

	if callErr := fatalCallError(resp1); callErr != nil {
		return HashCheckResult{Hash: hash, Status: "invalid", Message: "Хеш недействителен"}
	}
	if errObj, ok := resp1["error"].(map[string]interface{}); ok {
		code := vkErrorCode(errObj["error_code"])
		msg, _ := errObj["error_msg"].(string)
		if isFatalVKCallCode(code, msg) {
			return HashCheckResult{Hash: hash, Status: "invalid", Message: "Хеш недействителен"}
		}
		if code == 14 {
			return HashCheckResult{Hash: hash, Status: "valid", Message: "Активен"}
		}
		return HashCheckResult{Hash: hash, Status: "unavailable", Message: msg}
	}

	token, _ := extractVKCallsStr(resp1, "response", "token")
	if token == "" {
		return HashCheckResult{Hash: hash, Status: "unavailable", Message: "Не получен токен звонка"}
	}

	// Шаг 2: messages.getCallPreview
	tokenEnc := neturl.QueryEscape(token)
	step2URL := fmt.Sprintf(
		"https://%s/method/messages.getCallPreview?v=%s&anonymous_token=%s&device_id=%s&extended=1&fields=first_name,last_name,photo_200&lang=en&link=%s",
		vkCallsAPIHost, vkCallsAnonAPIVersion, tokenEnc, deviceID, linkURL,
	)
	resp2, err := doReq(step2URL)
	if err != nil {
		return HashCheckResult{Hash: hash, Status: "unavailable", Message: err.Error()}
	}

	if callErr := fatalCallError(resp2); callErr != nil {
		return HashCheckResult{Hash: hash, Status: "invalid", Message: "Хеш недействителен"}
	}
	if errObj, ok := resp2["error"].(map[string]interface{}); ok {
		code := vkErrorCode(errObj["error_code"])
		msg, _ := errObj["error_msg"].(string)
		if isFatalVKCallCode(code, msg) {
			return HashCheckResult{Hash: hash, Status: "invalid", Message: "Хеш недействителен"}
		}
		if code == 14 {
			return HashCheckResult{Hash: hash, Status: "valid", Message: "Активен"}
		}
		return HashCheckResult{Hash: hash, Status: "unavailable", Message: msg}
	}

	_, errUID := extractVKCallsFloat(resp2, "response", "user_id")
	secret, errSec := extractVKCallsStr(resp2, "response", "secret")
	if errUID == nil && errSec == nil && secret != "" {
		return HashCheckResult{Hash: hash, Status: "valid", Message: "Активен"}
	}

	return HashCheckResult{Hash: hash, Status: "invalid", Message: "Не удалось получить параметры звонка"}
}

// ValidateVKHashes проверяет список хешей последовательно с небольшой паузой.
func ValidateVKHashes(ctx context.Context, hashes []string) []HashCheckResult {
	results := make([]HashCheckResult, len(hashes))
	for i, h := range hashes {
		if strings.TrimSpace(h) == "" {
			results[i] = HashCheckResult{Hash: "", Status: ""}
			continue
		}
		results[i] = ValidateVKHash(ctx, h)
		if i+1 < len(hashes) {
			select {
			case <-time.After(200 * time.Millisecond):
			case <-ctx.Done():
				return results
			}
		}
	}
	return results
}

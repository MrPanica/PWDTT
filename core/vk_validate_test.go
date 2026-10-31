package core

import (
	"testing"
)

func TestNormalizeVKHash(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"https://vk.com/call/join/abcdef1234567890", "abcdef1234567890"},
		{"https://vk.ru/call/join/abcdef1234567890?extra=1", "abcdef1234567890"},
		{"/call/join/my_call_hash_12345#ref", "my_call_hash_12345"},
		{"just_hash_value_123", "just_hash_value_123"},
		{"", ""},
	}

	for _, tt := range tests {
		got := NormalizeVKHash(tt.input)
		if got != tt.expected {
			t.Errorf("NormalizeVKHash(%q) = %q; want %q", tt.input, got, tt.expected)
		}
	}
}

func TestValidateVKHash_EmptyAndShort(t *testing.T) {
	resEmpty := ValidateVKHash(nil, "")
	if resEmpty.Status != "invalid" || resEmpty.Message != "Пустой хеш" {
		t.Errorf("expected empty hash to be invalid, got %+v", resEmpty)
	}

	resShort := ValidateVKHash(nil, "short123")
	if resShort.Status != "invalid" || resShort.Message != "Минимум 16 символов" {
		t.Errorf("expected short hash to be invalid, got %+v", resShort)
	}
}

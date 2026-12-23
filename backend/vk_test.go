package backend

import "testing"

func TestExtractVKCookie(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"vk1.a.some_token", ""},
		{"remixsid=abc123; remixnsid=xyz", "remixsid=abc123; remixnsid=xyz"},
		{"Cookie: remixsid=abc123", "remixsid=abc123"},
		{"  cookie:  remixsid=abc123; foo=bar  ", "remixsid=abc123; foo=bar"},
	}
	for _, tc := range cases {
		if got := ExtractVKCookie(tc.in); got != tc.want {
			t.Errorf("ExtractVKCookie(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

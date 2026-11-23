package toolhost

import "testing"

func TestNormalizeBrowserURL(t *testing.T) {
	tests := []struct{ in, want string }{
		{"localhost:3000", "http://localhost:3000"},
		{"  localhost:3000/app?x=1#top ", "http://localhost:3000/app?x=1#top"},
		{"localhost", "http://localhost"},
		{"127.0.0.1:8080/path", "http://127.0.0.1:8080/path"},
		{"[::1]:5173", "http://[::1]:5173"},
		{"http://localhost:3000", "http://localhost:3000"},
		{"http://127.0.0.1", "http://127.0.0.1"},
		{"http://[::1]:3000/", "http://[::1]:3000/"},
		{"http://192.168.1.20:5173", "http://192.168.1.20:5173"},
		{"http://10.0.0.5", "http://10.0.0.5"},
		{"http://172.16.4.2", "http://172.16.4.2"},
		{"http://[fe80::1]:3000", "http://[fe80::1]:3000"},
		{"http://myhost.local:8080", "http://myhost.local:8080"},
		{"http://app.localhost:3000", "http://app.localhost:3000"},
		{"192.168.1.20:3000", "http://192.168.1.20:3000"},
		{"example.com", "https://example.com"},
		{"example.com:8443/docs", "https://example.com:8443/docs"},
		{"https://example.com/a", "https://example.com/a"},
		{"HTTPS://Example.com", "https://Example.com"},
	}
	for _, tt := range tests {
		got, err := NormalizeBrowserURL(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("NormalizeBrowserURL(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
}

func TestNormalizeBrowserURLRejects(t *testing.T) {
	for _, in := range []string{
		"", "   ",
		"file:///etc/passwd", "FILE:///etc/passwd",
		"javascript:alert(1)", "JavaScript:alert(1)",
		"data:text/html,<b>x</b>", "about:blank", "blob:https://example.com/x",
		"ftp://example.com", "mailto:a@b.c",
		"http://example.com", "http://172.32.0.1", "http://8.8.8.8", "example.com:80:80",
		"https://",
	} {
		if got, err := NormalizeBrowserURL(in); err == nil {
			t.Errorf("NormalizeBrowserURL(%q) = %q; want an error", in, got)
		}
	}
}

package notify

import (
	"strings"
	"testing"
)

func TestCheckWebhookAddress(t *testing.T) {
	ownNames := []string{"panel.example.com", "old-panel.example.com"}
	// "https://", a name of 9 bytes and a path that fills the rest of 2048 bytes.
	longest := "https://a.example/" + strings.Repeat("a", 2048-len("https://a.example/"))
	tests := []struct {
		address string
		taken   bool
	}{
		{"https://ntfy.example.net/server-panel", true},
		{"https://ntfy.example.net", true},
		{"https://ntfy.example.net/", true},
		{"https://ntfy.example.net:8443/server-panel", true},
		{"https://ntfy.example.net:1/x", true},
		{"https://ntfy.example.net:65535/x", true},
		{"https://ntfy.example.net/topic?priority=high&tags=warning", true},
		{"https://ntfy.example.net?topic=panel", true},
		{"https://hooks.panel.example.com/x", true},
		{longest, true},

		{"", false},
		{"ntfy.example.net/server-panel", false},
		{"http://ntfy.example.net/server-panel", false},
		{"HTTPS://ntfy.example.net/server-panel", false},
		{"https:/ntfy.example.net/server-panel", false},
		{"ftp://ntfy.example.net/server-panel", false},
		{"https://", false},
		{"https:///server-panel", false},
		{"https://localhost/server-panel", false},
		{"https://Ntfy.example.net/server-panel", false},
		{"https://ntfy.example.net./server-panel", false},
		{"https://127.0.0.1/server-panel", false},
		{"https://10.0.0.1:8080/server-panel", false},
		{"https://[::1]/server-panel", false},
		{"https://[2606:4700:4700::1111]/server-panel", false},
		{"https://user@ntfy.example.net/server-panel", false},
		{"https://user:secret@ntfy.example.net/server-panel", false},
		{"https://ntfy.example.net@evil.example/server-panel", false},
		{"https://ntfy.example.net:/server-panel", false},
		{"https://ntfy.example.net:0/server-panel", false},
		{"https://ntfy.example.net:65536/server-panel", false},
		{"https://ntfy.example.net:080/server-panel", false},
		{"https://ntfy.example.net:+80/server-panel", false},
		{"https://ntfy.example.net:80:80/server-panel", false},
		{"https://ntfy.example.net/server-panel#top", false},
		{"https://ntfy.example.net#top", false},
		{"https://ntfy.example.net/server panel", false},
		{"https://ntfy.example.net/server-panel ", false},
		{" https://ntfy.example.net/server-panel", false},
		{"https://ntfy.example.net/server\tpanel", false},
		{"https://ntfy.example.net/server-panel\r\nTitle: x", false},
		{"https://ntfy.example.net/server-panel\x00", false},
		{"https://ntfy.example.net/server-panel\x7f", false},
		{"https://ntfy.example.net/bücher", false},
		{"https://bücher.example/server-panel", false},
		{"https://ntfy.example.net/%zz", false},
		{`https://ntfy.example.net\@evil.example/x`, false},
		{longest + "a", false},

		{"https://panel.example.com/server-panel", false},
		{"https://panel.example.com:2222/sign-in", false},
		{"https://old-panel.example.com", false},
	}
	for _, test := range tests {
		if err := CheckWebhookAddress(test.address, ownNames); (err == nil) != test.taken {
			t.Errorf("CheckWebhookAddress(%q) = %v, want taken %v", test.address, err, test.taken)
		}
	}
}

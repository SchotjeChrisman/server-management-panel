package notify

import (
	"net/netip"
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

func TestIsPublicAddress(t *testing.T) {
	tests := []struct {
		address  string
		isPublic bool
	}{
		{"1.1.1.1", true},
		{"100.63.255.255", true},
		{"100.128.0.0", true},
		{"172.15.255.255", true},
		{"172.32.0.0", true},
		{"198.17.255.255", true},
		{"198.20.0.0", true},
		{"223.255.255.255", true},
		{"2606:4700:4700::1111", true},
		{"2a01:4f8::1", true},
		{"::ffff:1.1.1.1", true},

		{"0.0.0.0", false},
		{"127.0.0.1", false},
		{"10.0.0.1", false},
		{"169.254.169.254", false},
		{"100.64.1.5", false},
		{"100.100.100.100", false},
		{"172.16.0.1", false},
		{"172.31.255.255", false},
		{"192.0.0.8", false},
		{"192.0.2.1", false},
		{"192.88.99.1", false},
		{"192.168.1.1", false},
		{"198.18.0.1", false},
		{"198.19.255.255", false},
		{"198.51.100.1", false},
		{"203.0.113.1", false},
		{"224.0.0.1", false},
		{"240.0.0.1", false},
		{"255.255.255.255", false},
		{"::", false},
		{"::1", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:10.0.0.1", false},
		{"::7f00:1", false},
		{"fe80::1", false},
		{"fe80::1%eth0", false},
		{"fec0::1", false},
		{"fd12::1", false},
		{"64:ff9b::7f00:1", false},
		{"64:ff9b:1::1", false},
		{"100::1", false},
		{"2002:7f00:1::1", false},
		{"2001::1", false},
		{"2001:db8::1", false},
		{"3fff::1", false},
		{"4000::1", false},
		{"ff02::1", false},
	}
	for _, test := range tests {
		if got := IsPublicAddress(netip.MustParseAddr(test.address)); got != test.isPublic {
			t.Errorf("IsPublicAddress(%s) = %v, want %v", test.address, got, test.isPublic)
		}
	}
	if IsPublicAddress(netip.Addr{}) {
		t.Error("no address at all counts as public")
	}
}

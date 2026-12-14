package siterules

import "testing"

func TestCheckAddress(t *testing.T) {
	taken := []string{
		"203.0.113.10",
		"10.0.0.146",
		"192.168.1.1",
		"1.1.1.1",
		"100.64.0.1",
		"192.0.2.255",
		"223.255.255.255",
		"128.0.0.1",
		"169.253.255.255",
		"169.255.0.0",
	}
	refused := []string{
		"",
		"0.0.0.0",
		"127.0.0.1",
		"127.255.255.254",
		"169.254.0.1",
		"169.254.255.255",
		"224.0.0.1",
		"239.255.255.255",
		"255.255.255.255",
		"010.0.0.1",
		"10.0.0.01",
		"10.00.0.1",
		"10.0.0",
		"10.0.0.0.1",
		"10.0.0.256",
		"10.0.0.-1",
		"10.0.0.1.",
		"10..0.1",
		" 10.0.0.1",
		"10.0.0.1 ",
		"10.0.0.1\n",
		"10.0.0.1/24",
		"10.0.0.1:80",
		"0x0a.0.0.1",
		"167772161",
		"１０.0.0.1",
		"::1",
		"::ffff:10.0.0.1",
		"2001:db8::1",
		"fe80::1%eth0",
		"example.com",
		"*",
		`10.0.0.1"`,
		`10.0.0.1\`,
		"${APACHE_RUN_USER}",
		"10.0.0.1\x00",
	}
	checkEach(t, "CheckAddress", CheckAddress, taken, refused)
}

func TestParseNetmask(t *testing.T) {
	taken := []struct {
		netmask string
		oneBits int
	}{
		{"255.0.0.0", 8},
		{"255.128.0.0", 9},
		{"255.255.0.0", 16},
		{"255.255.240.0", 20},
		{"255.255.255.0", 24},
		{"255.255.255.252", 30},
		{"255.255.255.254", 31},
		{"255.255.255.255", 32},
	}
	for _, test := range taken {
		oneBits, err := ParseNetmask(test.netmask)
		if err != nil || oneBits != test.oneBits {
			t.Errorf("ParseNetmask(%q) = %d, %v; want %d", test.netmask, oneBits, err, test.oneBits)
		}
	}

	refused := []string{
		"",
		"0.0.0.0",
		"128.0.0.0",
		"254.0.0.0",
		"255.0.255.0",
		"255.255.0.255",
		"255.255.255.1",
		"255.255.253.0",
		"0.255.255.255",
		"0.0.0.255",
		"255.255.255",
		"255.255.255.0.0",
		"255.255.255.00",
		"255.255.255.0 ",
		"255.255.255.0\n",
		"24",
		"/24",
		"ffff:ff00::",
		"0xff.0.0.0",
	}
	for _, netmask := range refused {
		if oneBits, err := ParseNetmask(netmask); err == nil {
			t.Errorf("ParseNetmask(%q) = %d, want it refused", netmask, oneBits)
		}
	}
}

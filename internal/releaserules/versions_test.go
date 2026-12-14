package releaserules

import (
	"strings"
	"testing"
)

func TestVersionRule(t *testing.T) {
	taken := []string{"0.10.0", "0.11.0-alpha.1", "0.11.0-beta.12", "rolling-20261210153000-0a1b2c3", "123456789.0.0", "1.2.0-beta.999999999"}
	for _, text := range taken {
		if !IsVersion(text) {
			t.Errorf("IsVersion(%q) = false, want true", text)
		}
	}
	refused := []string{
		"0.10.1", "01.2.0", "0.10.0-rc.1", "0.10.0-beta.0", "0.10.0-beta.01", "1234567890.0.0", "0.1234567890.0",
		"rolling-20261210153000-0A1B2C3", "rolling-20261210153000-0a1b2c", "rolling-2026121015300-0a1b2c3",
		"0.10.0\n", "rolling-20261210153000-0a1b2c3\n", "dev", "", "v0.10.0", "0.10", "0.10.0-beta", "0.10.0-beta.1.2",
		"rolling", "rolling-20261210153000-0a1b2c3d", "rolling-2026121015300a-0a1b2c3", " 0.10.0", "-1.0.0", "+1.0.0",
	}
	for _, text := range refused {
		if IsVersion(text) {
			t.Errorf("IsVersion(%q) = true, want false", text)
		}
	}
}

func TestOrderOfVersions(t *testing.T) {
	// In order: each comes before every one after it.
	ordered := []string{"0.9.0", "0.10.0-alpha.2", "0.10.0-alpha.10", "0.10.0-beta.1", "0.10.0-beta.12", "0.10.0", "0.11.0-alpha.1", "0.11.0", "1.0.0", "10.0.0"}
	for first, firstText := range ordered {
		for second, secondText := range ordered {
			a, _ := ParseVersion(firstText)
			b, _ := ParseVersion(secondText)
			if got, want := a.Before(b), first < second; got != want {
				t.Errorf("%s before %s = %v, want %v", firstText, secondText, got, want)
			}
		}
	}
	rolling, _ := ParseVersion("rolling-20261210153000-0a1b2c3")
	numbered, _ := ParseVersion("0.10.0")
	if rolling.Before(numbered) || numbered.Before(rolling) {
		t.Error("a rolling version has a place in the order")
	}
}

func TestTags(t *testing.T) {
	for text, tag := range map[string]string{"0.10.0": "v0.10.0", "0.11.0-beta.2": "v0.11.0-beta.2", "rolling-20261210153000-0a1b2c3": "rolling"} {
		version, _ := ParseVersion(text)
		if version.Tag() != tag {
			t.Errorf("tag of %s = %q, want %q", text, version.Tag(), tag)
		}
	}
}

func TestBuildMomentRule(t *testing.T) {
	for _, text := range []string{"1", "1765380000", "99999999999"} {
		if _, isMoment := ParseBuilt(text); !isMoment {
			t.Errorf("ParseBuilt(%q) refused", text)
		}
	}
	for _, text := range []string{"", "0", "01765380000", "100000000000", "-1", "17653 80000", strings.Repeat("9", 12)} {
		if _, isMoment := ParseBuilt(text); isMoment {
			t.Errorf("ParseBuilt(%q) taken", text)
		}
	}
}

package releaserules

import "testing"

// releaseOf is a release with its three files.
func releaseOf(tag, version string) Release {
	return Release{Tag: tag, Assets: []Asset{{ID: 1, Name: SumsName}, {ID: 2, Name: SignatureName}, {ID: 3, Name: TarballName(version)}}}
}

const rollingVersion = "rolling-20261210153000-0a1b2c3"

func TestChannelsTakeTheirRelease(t *testing.T) {
	withoutSignature := releaseOf("v0.13.0", "0.13.0")
	withoutSignature.Assets = withoutSignature.Assets[:1]
	draft := releaseOf("v0.14.0", "0.14.0")
	draft.IsDraft = true
	releases := []Release{
		releaseOf("v0.10.0", "0.10.0"),
		releaseOf("v0.11.0", "0.11.0"),
		releaseOf("v0.12.0-beta.1", "0.12.0-beta.1"),
		releaseOf(RollingTag, rollingVersion),
		withoutSignature,
		draft,
		releaseOf("v0.15.0", "0.15.0"), releaseOf("v0.15.0", "0.15.0"),
		releaseOf("v0.16.0-rc.1", "0.16.0-rc.1"),
		releaseOf("not-a-tag", "0.17.0"),
		// The tarball of another version than the tag's.
		releaseOf("v0.18.0", "0.18.1"),
	}
	for channel, want := range map[string]string{Stable: "0.11.0", Testing: "0.12.0-beta.1", Rolling: rollingVersion} {
		taken, isFound := Choose(channel, releases)
		if !isFound || taken.Version.Text != want {
			t.Errorf("%s took %q (found %v), want %q", channel, taken.Version.Text, isFound, want)
		}
	}
	taken, _ := Choose(Stable, releases)
	if taken.Sums.ID != 1 || taken.Signature.ID != 2 || taken.Tarball.ID != 3 {
		t.Errorf("the files of the taken release are %+v", taken)
	}
}

func TestStableTakesNoPrereleaseWhateverGitHubMarks(t *testing.T) {
	releases := []Release{releaseOf("v0.11.0-beta.1", "0.11.0-beta.1"), releaseOf("v0.11.0-alpha.3", "0.11.0-alpha.3"), releaseOf(RollingTag, rollingVersion)}
	if taken, isFound := Choose(Stable, releases); isFound {
		t.Errorf("Stable took %s", taken.Version.Text)
	}
	if taken, _ := Choose(Testing, releases); taken.Version.Text != "0.11.0-beta.1" {
		t.Errorf("Testing took %s", taken.Version.Text)
	}
	if taken, isFound := Choose(Testing, []Release{releaseOf(RollingTag, rollingVersion)}); isFound {
		t.Errorf("Testing took %s", taken.Version.Text)
	}
	if taken, isFound := Choose(Rolling, []Release{releaseOf("v0.11.0", "0.11.0")}); isFound {
		t.Errorf("Rolling took %s", taken.Version.Text)
	}
}

func TestRollingNeedsExactlyOneRollingTarball(t *testing.T) {
	twice := releaseOf(RollingTag, rollingVersion)
	twice.Assets = append(twice.Assets, Asset{ID: 4, Name: TarballName("rolling-20261211153000-1a1b2c3")})
	if _, isFound := Choose(Rolling, []Release{twice}); isFound {
		t.Error("a rolling release with two tarballs was taken")
	}
}

func TestOffer(t *testing.T) {
	const rollingOld, rollingNew = "rolling-20261201000000-aaaaaaa", "rolling-20261210000000-bbbbbbb"
	cases := []struct {
		name             string
		running, release Build
		want             Decision
	}{
		{"newer stable", Build{"0.10.0", 100, 1}, Build{"0.11.0", 200, 1}, Offered},
		{"the same version", Build{"0.11.0", 200, 1}, Build{"0.11.0", 200, 1}, UpToDate},
		{"an older numbered version", Build{"0.11.0-beta.2", 300, 1}, Build{"0.10.0", 400, 1}, NewerThanChannel},
		{"built before", Build{"0.10.0", 300, 1}, Build{"0.11.0", 299, 1}, NewerThanChannel},
		{"an old rolling build after a numbered one", Build{"0.11.0", 300, 1}, Build{rollingOld, 200, 1}, NewerThanChannel},
		{"an old numbered release after a rolling build", Build{rollingNew, 300, 1}, Build{"0.11.0", 200, 1}, NewerThanChannel},
		{"rolling moved on", Build{rollingOld, 200, 1}, Build{rollingNew, 300, 1}, Offered},
		{"equal build moments", Build{rollingOld, 200, 1}, Build{rollingNew, 200, 1}, Offered},
		{"a higher deploy number", Build{"0.10.0", 100, 1}, Build{"0.11.0", 200, 2}, NeedsInstallSteps},
		{"a lower deploy number", Build{"0.10.0", 100, 2}, Build{"0.11.0", 200, 1}, Offered},
		{"built by hand", Build{DevVersion, 0, 1}, Build{"0.11.0", 200, 1}, BuiltByHand},
	}
	for _, c := range cases {
		if got := Decide(c.running, c.release); got != c.want {
			t.Errorf("%s: Decide = %d, want %d", c.name, got, c.want)
		}
	}
	if err := MayInstall(Build{"0.10.0", 100, 1}, Build{"0.11.0", 200, 2}); err != ErrInstallSteps {
		t.Errorf("a higher deploy number: %v", err)
	}
	if err := MayInstall(Build{"0.11.0", 100, 1}, Build{"0.11.0", 100, 1}); err != ErrNotNewer {
		t.Errorf("its own version: %v", err)
	}
	if err := MayInstall(Build{"0.10.0", 100, 1}, Build{"0.11.0", 200, 1}); err != nil {
		t.Errorf("a newer release: %v", err)
	}
}

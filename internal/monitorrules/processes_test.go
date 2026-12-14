package monitorrules

import "testing"

// Rule: a process is a pid from 2 to 4194304 and a start from 0 to 9223372036854775807, each in
// decimal digits without sign, space or leading zero.
func TestParseProcess(t *testing.T) {
	taken := map[[2]string]Process{
		{"2", "0"}:                         {ID: 2, Start: 0},
		{"4194304", "9223372036854775807"}: {ID: 4194304, Start: 9223372036854775807},
		{"48213", "60856858"}:              {ID: 48213, Start: 60856858},
	}
	for texts, want := range taken {
		if got, err := ParseProcess(texts[0], texts[1]); err != nil || got != want {
			t.Errorf("ParseProcess(%q, %q) = %+v, %v; want %+v", texts[0], texts[1], got, err, want)
		}
	}
	refused := [][2]string{
		{"0", "1"}, {"1", "1"}, {"4194305", "1"}, {"12 34", "1"}, {"-5", "1"}, {"1e3", "1"}, {"+5", "1"},
		{"05", "1"}, {"", "1"}, {" 5", "1"}, {"5 ", "1"}, {"٥", "1"},
		{"5", "9223372036854775808"}, {"5", "99999999999999999999"}, {"5", "-1"}, {"5", ""}, {"5", "01"},
	}
	for _, texts := range refused {
		if got, err := ParseProcess(texts[0], texts[1]); err == nil {
			t.Errorf("ParseProcess(%q, %q) = %+v, want it refused", texts[0], texts[1], got)
		}
	}
}

// Rule: the two numbers that came as numbers follow the same ranges.
func TestProcessCheck(t *testing.T) {
	for _, process := range []Process{{2, 0}, {4194304, 9223372036854775807}} {
		if err := process.Check(); err != nil {
			t.Errorf("%+v refused: %v", process, err)
		}
	}
	for _, process := range []Process{{0, 0}, {1, 0}, {4194305, 0}, {-5, 0}, {5, -1}} {
		if err := process.Check(); err == nil {
			t.Errorf("%+v taken, want it refused", process)
		}
	}
}

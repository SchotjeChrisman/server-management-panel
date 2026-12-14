package serverbackups

import (
	"slices"
	"testing"
	"time"
)

// nightly is one scheduled run a night at 03:00 UTC from Monday 2026-11-02 on, numbered from 1,
// with the states given night by night.
func nightly(states ...RunState) []Run {
	first := time.Date(2026, time.November, 2, 3, 0, 0, 0, time.UTC)
	runs := make([]Run, len(states))
	for night, state := range states {
		runs[night] = Run{Number: int64(night + 1), Started: first.AddDate(0, 0, night), State: state, IsScheduled: true}
	}
	return runs
}

func repeated(state RunState, count int) []RunState {
	return slices.Repeat([]RunState{state}, count)
}

func kept(runs []Run, toDelete []int64) []int64 {
	var numbers []int64
	for _, run := range runs {
		if !slices.Contains(toDelete, run.Number) {
			numbers = append(numbers, run.Number)
		}
	}
	return numbers
}

// Rule: what is kept, over made-up lists of scheduled runs.
func TestWhatIsKept(t *testing.T) {
	tests := []struct {
		about         string
		runs          []Run
		daily, weekly int
		want          []int64
	}{
		{"fewer runs than N", nightly(repeated(RunComplete, 3)...), 14, 8, []int64{1, 2, 3}},
		{
			// 21 nights from Monday 2 November: the newest 3 Complete are 19 to 21; of the older ones
			// the newest of each week, Monday first: 18 (week of 16 November), 14 (of 9 November).
			"daily and weekly", nightly(repeated(RunComplete, 21)...), 3, 2, []int64{14, 18, 19, 20, 21},
		},
		{
			// The newest 3 scheduled runs are 19 (failed), 20 and 21: 19 is kept as one of them.
			// The newest 3 Complete are 18, 20 and 21; of the older ones 17 is the newest of its
			// week, 16 November.
			"failed runs between", nightly(append(append(repeated(RunComplete, 18), RunFailed), RunComplete, RunComplete)...), 3, 1,
			[]int64{17, 18, 19, 20, 21},
		},
		{"nothing but failed runs", nightly(repeated(RunFailed, 10)...), 3, 8, []int64{8, 9, 10}},
		{
			// Week of 9 November (nights 8 to 14) has no Complete run: the weekly ones are 7 (week
			// of 2 November) and nothing more, since there is no older week.
			"a week without a Complete run",
			nightly(append(append(repeated(RunComplete, 7), repeated(RunFailed, 7)...), repeated(RunComplete, 3)...)...), 3, 4,
			[]int64{7, 15, 16, 17},
		},
		{"M of 0", nightly(repeated(RunComplete, 10)...), 2, 0, []int64{9, 10}},
		{"a run that runs", nightly(RunComplete, RunComplete, RunRunning), 1, 0, []int64{2, 3}},
	}
	for _, test := range tests {
		got := kept(test.runs, RunsToDelete(test.runs, test.daily, test.weekly))
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: kept %v, want %v", test.about, got, test.want)
		}
	}
}

// Rule: at most 2N + M scheduled runs are kept, whatever the states.
func TestAtMostTwoNPlusMAreKept(t *testing.T) {
	states := []RunState{RunComplete, RunFailed, RunStopped}
	for seed := range 200 {
		var nights []RunState
		for night := range 60 + seed%40 {
			nights = append(nights, states[(seed*7+night*night*3+night/5)%len(states)])
		}
		runs := nightly(nights...)
		daily, weekly := 1+seed%10, seed%6
		if count := len(kept(runs, RunsToDelete(runs, daily, weekly))); count > 2*daily+weekly {
			t.Fatalf("seed %d: kept %d runs, more than 2*%d+%d", seed, count, daily, weekly)
		}
	}
}

func TestMondayOf(t *testing.T) {
	for day, want := range map[int]int{2: 2, 4: 2, 8: 2, 9: 9} {
		got := mondayOf(time.Date(2026, time.November, day, 23, 0, 0, 0, time.UTC))
		if got.Day() != want || got.Hour() != 0 {
			t.Errorf("the Monday of %d November is %v, want %d November", day, got, want)
		}
	}
}

package serverlogs

import (
	"context"
	"errors"
	"slices"
	"testing"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

// standIn answers read_log with lines or with an error, and keeps what it was asked.
type standIn struct {
	lines rootapi.LogLines
	err   error
	asked []rootapi.LogFields
}

func (fake *standIn) ReadLog(_ context.Context, fields rootapi.LogFields) (rootapi.LogLines, error) {
	fake.asked = append(fake.asked, fields)
	return fake.lines, fake.err
}

func TestReadHandsOnTheFieldsAndTheLines(t *testing.T) {
	root := &standIn{lines: rootapi.LogLines{Lines: []string{"one", "two"}, HasMore: true}}
	fields := rootapi.LogFields{Log: "mail", Since: 3600, Contains: "refused"}
	lines, err := New(root).Read(context.Background(), fields)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(lines.Lines, []string{"one", "two"}) || !lines.HasMore {
		t.Errorf("lines %+v, want the root service's", lines)
	}
	if !slices.Equal(root.asked, []rootapi.LogFields{fields}) {
		t.Errorf("asked %+v, want %+v", root.asked, fields)
	}
}

func TestReadNamesTheRefusalsThePageAnswers(t *testing.T) {
	failure := errors.New("the socket is gone")
	otherRefusal := &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	tests := []struct {
		name string
		err  error
		want error
	}{
		{"missing", &rootapi.RefusedError{Reason: rootapi.CodeMissing}, ErrMissing},
		{"busy", &rootapi.RefusedError{Reason: rootapi.CodeBusy}, sites.ErrBusy},
		{"another refusal", otherRefusal, otherRefusal},
		{"no answer", failure, failure},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := New(&standIn{err: test.err}).Read(context.Background(), rootapi.LogFields{Log: "mail"})
			if !errors.Is(err, test.want) {
				t.Errorf("error %v, want %v", err, test.want)
			}
		})
	}
}

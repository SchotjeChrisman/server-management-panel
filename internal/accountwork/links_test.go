package accountwork

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"serverpanel/internal/rootapi"
)

// homeWithLinks makes a home beside a folder outside it, with links in the home:
// out -> ../outside, a relative link that leads out;
// abs -> <outside>, an absolute link out;
// rel -> a/sub, a relative link that stays in;
// absin -> <home>/a/sub, an absolute link that would stay in.
func homeWithLinks(t *testing.T) (home, outside string) {
	t.Helper()
	home = newHome(t)
	outside = filepath.Join(filepath.Dir(home), "outside")
	put(t, outside+"/secret", "not the account's")
	os.Chmod(outside+"/secret", 0o644)
	put(t, home+"/a/sub/file", "the account's")
	for link, target := range map[string]string{"out": "../outside", "abs": outside, "rel": "a/sub", "absin": home + "/a/sub"} {
		if err := os.Symlink(target, filepath.Join(home, link)); err != nil {
			t.Fatal(err)
		}
	}
	return home, outside
}

func TestALinkThatLeadsOutLeadsNowhere(t *testing.T) {
	for _, link := range []string{"out", "abs"} {
		t.Run(link, func(t *testing.T) {
			home, outside := homeWithLinks(t)
			inTheMiddle := link + "/secret"
			refusals := []struct {
				about     string
				operation rootapi.Operation
				fields    any
			}{
				{"reading through it", rootapi.ReadFile, rootapi.ReadFileFields{Path: inTheMiddle, IdleSeconds: 1}},
				{"writing into it", rootapi.WriteFile, rootapi.WriteFileFields{Folder: link, Name: "new", MaxBytes: 10, IdleSeconds: 1}},
				{"writing over a file through it", rootapi.WriteFile, rootapi.WriteFileFields{Folder: link, Name: "secret", MaxBytes: 10, IdleSeconds: 1}},
				{"listing it as the last name", rootapi.ListFolder, rootapi.PathFields{Path: link}},
				{"making a folder in it", rootapi.MakeFolder, rootapi.EntryFields{Folder: link, Name: "new"}},
				{"duplicating through it", rootapi.DuplicateFile, rootapi.EntryFields{Folder: link, Name: "secret"}},
				{"renaming through it", rootapi.RenameEntry, rootapi.RenameFields{Folder: link, Name: "secret", NewName: "mine"}},
				{"copying into it", rootapi.CopyEntries, rootapi.TransferFields{Folder: "a/sub", Names: []string{"file"}, To: link}},
				{"moving into it", rootapi.MoveEntries, rootapi.TransferFields{Folder: "a/sub", Names: []string{"file"}, To: link}},
			}
			for _, refusal := range refusals {
				lines := run(t, home, refusal.operation, refusal.fields, piece("x"), end)
				if last := lastAnswer(t, lines); last.OK || last.Error != rootapi.CodeOutside {
					t.Errorf("%s: answered %+v, want %q", refusal.about, last, rootapi.CodeOutside)
				}
			}
			outsideRow := []rootapi.NotDone{{Name: "secret", Code: rootapi.CodeOutside}}
			rows := []struct {
				about     string
				operation rootapi.Operation
				fields    any
			}{
				{"copying from it", rootapi.CopyEntries, rootapi.TransferFields{Folder: link, Names: []string{"secret"}, To: "a"}},
				{"moving from it", rootapi.MoveEntries, rootapi.TransferFields{Folder: link, Names: []string{"secret"}, To: "a"}},
				{"deleting through it", rootapi.DeleteEntries, rootapi.EntriesFields{Folder: link, Names: []string{"secret"}}},
				{"setting a permission through it", rootapi.SetPermission, rootapi.PermissionFields{Folder: link, Names: []string{"secret"}, Mode: "777"}},
			}
			for _, row := range rows {
				if outcome := outcomeOf(t, run(t, home, row.operation, row.fields)); outcome.Done != 0 || !slices.Equal(outcome.NotDone, outsideRow) {
					t.Errorf("%s: outcome %+v, want the row named as outside", row.about, outcome)
				}
			}

			// The link itself is the account's: it is renamed, has no permission of its own and is deleted.
			mustBeDone(t, run(t, home, rootapi.RenameEntry, rootapi.RenameFields{Name: link, NewName: "renamed"}))
			if outcome := outcomeOf(t, run(t, home, rootapi.SetPermission, rootapi.PermissionFields{Names: []string{"renamed"}, Mode: "777"})); outcome.Done != 0 {
				t.Errorf("setting the permission of the link: outcome %+v, want it left", outcome)
			}
			if outcome := outcomeOf(t, run(t, home, rootapi.DeleteEntries, rootapi.EntriesFields{Names: []string{"renamed"}})); outcome.Done != 1 {
				t.Errorf("deleting the link: outcome %+v, want it done", outcome)
			}
			if tree := treeOf(t, outside); !slices.Equal(tree, []string{"", "/secret"}) || contentOf(t, outside+"/secret") != "not the account's" || modeOf(t, outside+"/secret") != 0o644 {
				t.Errorf("outside holds %q, want it as it was", tree)
			}
		})
	}
}

func TestALinkThatStaysInsideIsFollowedOnlyWithARelativeTarget(t *testing.T) {
	home, _ := homeWithLinks(t)

	lines := run(t, home, rootapi.ReadFile, rootapi.ReadFileFields{Path: "rel/file", IdleSeconds: 1})
	if mustBeDone(t, lines); string(lines[1].Data) != "the account's" {
		t.Errorf("reading through the relative link: answered %+v", lines)
	}
	if listing := mustBeDone(t, run(t, home, rootapi.ListFolder, rootapi.PathFields{Path: "rel"})); !listing.End {
		t.Errorf("listing through the relative link: answered %+v", listing)
	}
	mustBeRefused(t, run(t, home, rootapi.ReadFile, rootapi.ReadFileFields{Path: "absin/file", IdleSeconds: 1}), rootapi.CodeOutside)
	mustBeRefused(t, run(t, home, rootapi.ListFolder, rootapi.PathFields{Path: "absin"}), rootapi.CodeOutside)
}

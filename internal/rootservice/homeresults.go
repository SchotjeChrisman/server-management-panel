package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// The copy runs as the account, so the root service takes nothing it says on trust: every answer
// and result is read strictly, checked against the request and written anew.

// copyAnswerOf checks a line of the copy that must be an answer: ok, or a refusal with a code
// from the fixed list and nothing else.
func copyAnswerOf(line rootapi.Line) (rootapi.Answer, error) {
	if !line.IsAnswer() || line.Output != nil {
		return rootapi.Answer{}, errCopyLine
	}
	if line.OK {
		if line.Error != "" {
			return rootapi.Answer{}, errCopyLine
		}
		return rootapi.Answer{OK: true, End: line.End, Result: line.Result}, nil
	}
	if !rootapi.IsCopyCode(line.Error) || line.End || line.Result != nil {
		return rootapi.Answer{}, errCopyCode
	}
	return rootapi.Answer{Error: line.Error}, nil
}

// checkOutcome checks the outcome of work on ticked rows: it names only rows of the request, each
// once, with a code from the list, and counts no more rows than there are.
func checkOutcome(result jsontext.Value, request homeRequest) (jsontext.Value, error) {
	var outcome rootapi.Outcome
	if err := json.Unmarshal(result, &outcome, json.RejectUnknownMembers(true)); err != nil {
		return nil, errCopyResult
	}
	maxSkipped := 0
	if request.operation == rootapi.CopyEntries {
		maxSkipped = filerules.MaxCopiedEntries
	}
	if outcome.Done < 0 || outcome.Done+len(outcome.NotDone) > len(request.names) || outcome.Skipped < 0 || outcome.Skipped > maxSkipped {
		return nil, errCopyResult
	}
	named := make([]string, 0, len(outcome.NotDone))
	for _, notDone := range outcome.NotDone {
		if !slices.Contains(request.names, notDone.Name) || slices.Contains(named, notDone.Name) || !rootapi.IsCopyCode(notDone.Code) {
			return nil, errCopyResult
		}
		named = append(named, notDone.Name)
	}
	if outcome.NotDone == nil {
		outcome.NotDone = []rootapi.NotDone{}
	}
	return json.Marshal(outcome)
}

// checkFileHeader checks read_file's header: a size within the request's cap and a mode as the
// panel writes it.
func checkFileHeader(first rootapi.Answer, maxBytes int64) (rootapi.FileHeader, error) {
	var header rootapi.FileHeader
	if first.End || json.Unmarshal(first.Result, &header, json.RejectUnknownMembers(true)) != nil {
		return header, errCopyResult
	}
	const noLimit = 0
	if header.Size < 0 || (maxBytes != noLimit && header.Size > maxBytes) || !filerules.IsShownPermission(header.Mode) {
		return header, errCopyResult
	}
	return header, nil
}

// answerWithResult is an answer that says ok with a result the root service checked and writes
// anew.
func answerWithResult(result any) rootapi.Answer {
	encoded, err := json.Marshal(result)
	if err != nil {
		return rootapi.Answer{Error: rootapi.CodeFailed}
	}
	return rootapi.Answer{OK: true, Result: encoded}
}

// checkListingEnd checks list_folder's last result against the entries that were listed.
func checkListingEnd(result jsontext.Value, listed int) (jsontext.Value, error) {
	var end rootapi.ListingEnd
	if err := json.Unmarshal(result, &end, json.RejectUnknownMembers(true)); err != nil {
		return nil, errCopyResult
	}
	if end.Unshown < 0 || listed+end.Unshown > filerules.MaxListedEntries {
		return nil, errCopyResult
	}
	return json.Marshal(end)
}

var entryKinds = []string{rootapi.KindFolder, rootapi.KindFile, rootapi.KindLink, rootapi.KindSpecial}

// isUnfitEntry says whether an entry of a listing breaks what an entry is.
func isUnfitEntry(entry rootapi.Entry) bool {
	return !filerules.IsFileName(entry.Name) || !slices.Contains(entryKinds, entry.Kind) || entry.Size < 0 ||
		!filerules.IsShownPermission(entry.Mode)
}

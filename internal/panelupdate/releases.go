package panelupdate

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/releaserules"
)

// A request to GitHub carries these two headers and nothing else of the server: no cookie, no
// token.
const (
	userAgent       = "server-panel"
	acceptJSON      = "application/vnd.github+json"
	acceptAssetFile = "application/octet-stream"
)

// The bounds of what is read from GitHub.
const (
	releasesPerPage = 100
	maxPages        = 10
	maxPageBytes    = 4194304
	smallFileWait   = 10 * time.Second
	tarballWait     = 600 * time.Second
)

// ReachError is GitHub Releases not answering as it should; Cause is one of a few fixed texts.
type ReachError struct {
	Cause string
}

func (reach *ReachError) Error() string {
	return "GitHub Releases could not be reached: " + reach.Cause + "."
}

func reachError(cause string) error {
	return &ReachError{Cause: cause}
}

// listedRelease is one release of GitHub's list, as far as a check reads it; the rest of the
// answer, release notes included, is not read.
type listedRelease struct {
	TagName string        `json:"tag_name"`
	Draft   bool          `json:"draft"`
	Assets  []listedAsset `json:"assets"`
}

type listedAsset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// listReleases reads the repository's releases, page by page, following the Link header's next
// page only to an address under the releases address and only up to the page bound.
func (service *Service) listReleases(ctx context.Context) ([]releaserules.Release, error) {
	address := service.reach.Source.Address
	next := address + "/repos/" + service.reach.Source.Repository + "/releases?per_page=" + strconv.Itoa(releasesPerPage)
	var releases []releaserules.Release
	for page := 0; page < maxPages && next != ""; page++ {
		var body bytes.Buffer
		header, err := service.get(ctx, next, acceptJSON, maxPageBytes, smallFileWait, &body)
		if err != nil {
			return nil, err
		}
		var listed []listedRelease
		if err := json.Unmarshal(body.Bytes(), &listed); err != nil {
			return nil, reachError("the answer was not a list of releases")
		}
		for _, release := range listed {
			releases = append(releases, releaseOf(release))
		}
		next = nextPage(header.Get("Link"), address)
	}
	return releases, nil
}

func releaseOf(listed listedRelease) releaserules.Release {
	release := releaserules.Release{Tag: listed.TagName, IsDraft: listed.Draft}
	for _, asset := range listed.Assets {
		release.Assets = append(release.Assets, releaserules.Asset{ID: asset.ID, Name: asset.Name, Size: asset.Size})
	}
	return release
}

// nextPage reads the address of rel="next" from a Link header, or nothing when there is none or
// it lies outside the releases address.
func nextPage(link, address string) string {
	for part := range strings.SplitSeq(link, ",") {
		target, parameters, hasParameters := strings.Cut(strings.TrimSpace(part), ";")
		target, isBracketed := strings.CutPrefix(target, "<")
		target, isClosed := strings.CutSuffix(target, ">")
		if !hasParameters || !isBracketed || !isClosed || strings.TrimSpace(parameters) != `rel="next"` {
			continue
		}
		if strings.HasPrefix(target, address+"/") {
			return target
		}
	}
	return ""
}

// fetchAsset writes one file of a release, read through the API's asset address, to the writer.
// A file listed above its bound is refused before it is asked for, and one whose bytes are not
// the size the list gives is refused after.
func (service *Service) fetchAsset(ctx context.Context, asset releaserules.Asset, bound int64, wait time.Duration, to io.Writer) error {
	if asset.Size > bound {
		return releaserules.ErrTooLarge
	}
	address := service.reach.Source.Address + "/repos/" + service.reach.Source.Repository + "/releases/assets/" + strconv.FormatInt(asset.ID, 10)
	counted := &countingWriter{writer: to}
	if _, err := service.get(ctx, address, acceptAssetFile, asset.Size, wait, counted); err != nil {
		return err
	}
	if counted.count != asset.Size {
		return reachError("the answer was not of the size the list gives")
	}
	return nil
}

// get asks for one address and writes the body to the writer, at most bound bytes and within the
// wait, request and body together.
func (service *Service) get(ctx context.Context, address, accept string, bound int64, wait time.Duration, to io.Writer) (http.Header, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	waitCause := fmt.Sprintf("no answer within %d seconds", int(wait/time.Second))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header = http.Header{"User-Agent": {userAgent}, "Accept": {accept}}
	answer, err := service.reach.Client.Do(request)
	if err != nil {
		return nil, causeOf(err, waitCause)
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return nil, reachError("status " + strconv.Itoa(answer.StatusCode))
	}
	written, err := io.Copy(failingWriter{to}, io.LimitReader(answer.Body, bound+1))
	var failedWrite *writeError
	if errors.As(err, &failedWrite) {
		return nil, failedWrite.err
	}
	if err != nil {
		return nil, causeOf(err, waitCause)
	}
	if written > bound {
		return nil, reachError("the answer was too large")
	}
	return answer.Header, nil
}

// causeOf turns a failed request into its fixed cause.
func causeOf(err error, waitCause string) error {
	switch {
	case errors.Is(err, errRedirectRefused):
		return reachError("a redirect was refused")
	case errors.Is(err, errAddressRefused):
		return reachError("an address that is not public was refused")
	case errors.Is(err, context.DeadlineExceeded):
		return reachError(waitCause)
	}
	return reachError("no connection could be made")
}

// failingWriter marks what fails on this side, such as a full disk, apart from what fails on the
// way from GitHub.
type failingWriter struct {
	writer io.Writer
}

type writeError struct {
	err error
}

func (failed *writeError) Error() string {
	return failed.err.Error()
}

func (failing failingWriter) Write(buffer []byte) (int, error) {
	written, err := failing.writer.Write(buffer)
	if err != nil {
		return written, &writeError{err: err}
	}
	return written, nil
}

type countingWriter struct {
	writer io.Writer
	count  int64
}

func (counting *countingWriter) Write(buffer []byte) (int, error) {
	written, err := counting.writer.Write(buffer)
	counting.count += int64(written)
	return written, err
}

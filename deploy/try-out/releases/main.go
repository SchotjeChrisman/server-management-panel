// Command releases stands in for GitHub Releases in the try-out container, for walk-updates.sh:
// a try-out build of the panel asks https://localhost:8443 instead of api.github.com. It serves
// the releases of one repository from a folder, one folder per tag holding the release's files,
// newest folder first as GitHub lists them, a few to a page with the next page behind a Link
// header, and each file by a number made from its tag and name. Every request goes into a log
// file. A real install has no copy of it.
package main

import (
	"encoding/json/v2"
	"flag"
	"fmt"
	"hash/fnv"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// releasesPerPage is small on purpose, so that a handful of releases already takes two pages.
const releasesPerPage = 3

type release struct {
	TagName    string  `json:"tag_name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []asset `json:"assets"`
}

type asset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type standIn struct {
	folder     string
	repository string
	address    string
	requests   *log.Logger
}

func main() {
	folder := flag.String("folder", "/root/releases", "the folder of releases, one folder per tag")
	repository := flag.String("repository", "try-out/server-panel", "the repository the releases belong to")
	listen := flag.String("listen", "127.0.0.1:8443", "where to listen")
	address := flag.String("address", "https://localhost:8443", "the address the panel asks, for the Link header")
	certificate := flag.String("certificate", "/root/releases-tls/cert.pem", "the certificate")
	key := flag.String("key", "/root/releases-tls/key.pem", "the certificate's key")
	requestLog := flag.String("log", "/root/releases-requests.log", "the file every request is written to")
	flag.Parse()

	logFile, err := os.OpenFile(*requestLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Fatal(err)
	}
	stand := &standIn{
		folder:     *folder,
		repository: *repository,
		address:    *address,
		requests:   log.New(logFile, "", log.LstdFlags),
	}
	prefix := "/repos/" + *repository + "/releases"
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+prefix, stand.serveList)
	mux.HandleFunc("GET "+prefix+"/assets/{id}", stand.serveAsset)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stand.requests.Printf("%s %s Accept=%q Accept-Encoding=%q", r.Method, r.URL.RequestURI(), r.Header.Get("Accept"), r.Header.Get("Accept-Encoding"))
		mux.ServeHTTP(w, r)
	})
	log.Fatal(http.ListenAndServeTLS(*listen, *certificate, *key, handler))
}

// serveList answers one page of the list, newest release first.
func (stand *standIn) serveList(w http.ResponseWriter, r *http.Request) {
	releases, err := stand.releases()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	first := min((page-1)*releasesPerPage, len(releases))
	last := min(first+releasesPerPage, len(releases))
	if last < len(releases) {
		next := fmt.Sprintf("%s/repos/%s/releases?per_page=%s&page=%d", stand.address, stand.repository, r.URL.Query().Get("per_page"), page+1)
		w.Header().Set("Link", "<"+next+`>; rel="next"`)
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.MarshalWrite(w, releases[first:last]); err != nil {
		log.Print(err)
	}
}

// serveAsset answers one file of a release by its number.
func (stand *standIn) serveAsset(w http.ResponseWriter, r *http.Request) {
	releases, err := stand.releases()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for _, each := range releases {
		for _, file := range each.Assets {
			if strconv.FormatInt(file.ID, 10) == r.PathValue("id") {
				w.Header().Set("Content-Type", "application/octet-stream")
				http.ServeFile(w, r, filepath.Join(stand.folder, each.TagName, file.Name))
				return
			}
		}
	}
	http.NotFound(w, r)
}

// releases reads the folder anew for every request, so that the walk publishes a release by
// copying its folder in.
func (stand *standIn) releases() ([]release, error) {
	tags, err := os.ReadDir(stand.folder)
	if err != nil {
		return nil, err
	}
	type dated struct {
		release  release
		modified time.Time
	}
	var found []dated
	for _, tag := range tags {
		if !tag.IsDir() {
			continue
		}
		info, err := tag.Info()
		if err != nil {
			return nil, err
		}
		files, err := os.ReadDir(filepath.Join(stand.folder, tag.Name()))
		if err != nil {
			return nil, err
		}
		each := release{TagName: tag.Name(), Prerelease: isPrerelease(tag.Name()), Assets: []asset{}}
		for _, file := range files {
			fileInfo, err := os.Stat(filepath.Join(stand.folder, tag.Name(), file.Name()))
			if err != nil {
				return nil, err
			}
			each.Assets = append(each.Assets, asset{ID: assetID(tag.Name(), file.Name()), Name: file.Name(), Size: fileInfo.Size()})
		}
		found = append(found, dated{release: each, modified: info.ModTime()})
	}
	slices.SortFunc(found, func(a, b dated) int { return b.modified.Compare(a.modified) })
	releases := make([]release, len(found))
	for index, each := range found {
		releases[index] = each.release
	}
	return releases, nil
}

func isPrerelease(tag string) bool {
	return tag == "rolling" || strings.Contains(tag, "-alpha.") || strings.Contains(tag, "-beta.")
}

// assetID is the same number for the same tag and name in every answer, as GitHub's are, so
// that a check and the update after it name the same file.
func assetID(tag, name string) int64 {
	sum := fnv.New64a()
	sum.Write([]byte(tag + "/" + name))
	return int64(sum.Sum64() >> 12)
}

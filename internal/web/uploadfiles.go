package web

import (
	"context"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/files"
	"serverpanel/internal/settings"
)

// This file holds Upload files of User level (096): files from the browser into the folder
// shown, each under its own name and over a file of that name. The request is read part by part
// as it comes, so a file of any size passes through in pieces; its caps stand here in place of
// maxBodyBytes.

const (
	uploadPath = filesPath + "/upload"

	fieldFiles = "files"
	// formFieldBytes is the most that anything of an upload's form that is not a file may hold,
	// and what each part of the form may take besides its content.
	formFieldBytes = 4096
)

// errUploadUnreadable is a request that is no upload of this form: no folder before the files,
// or the folder twice.
var errUploadUnreadable = errors.New("the upload names no folder before its files, or names it twice")

// browserFileName undoes what browsers do to a file name in a form, as the HTML standard has them
// do it: a quote is sent as %22, a carriage return as %0D and a line feed as %0A. Go's reader
// leaves them as they came, so a file named say "hi".txt would be stored as say %22hi%22.txt.
var browserFileName = strings.NewReplacer("%22", `"`, "%0D", "\r", "%0A", "\n")

// uploadFormPath is Upload files into the folder at path.
func uploadFormPath(path string) string {
	if path == "" {
		return uploadPath
	}
	return uploadPath + "?" + url.Values{fieldPath: {path}}.Encode()
}

// FileUpload is the data of the page "upload-files".
type FileUpload struct {
	Trail  []Link
	Action string
	// Path is the folder the files go to, which the form posts first.
	Path string
	// MaxBytes and MaxText are the largest file the upload takes, in bytes and as a size is
	// written; the page marks a chosen file that is larger.
	MaxBytes   int64
	MaxText    string
	CancelPath string
}

func (site *site) maxUploadBytes() int64 {
	return int64(site.settings.Current().Number(settings.MaxUploadBytes))
}

func (site *site) uploadForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showUploadForm(w, r, actor, http.StatusOK, r.URL.Query().Get(fieldPath), Alert{})
}

// showUploadForm shows the upload into the folder at path, which must be a folder that is there.
func (site *site) showUploadForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, path string, message Alert) {
	if _, err := site.files.List(r.Context(), actor.Username, path); err != nil {
		answerFilesError(w, err)
		return
	}
	maxBytes := site.maxUploadBytes()
	maxText := files.SizeText(maxBytes)
	showInFrame(w, r, status, actor, accounts.LevelUser, "upload-files", Page{
		Title:       "Upload files",
		Description: "A file may be at most " + maxText + ". The admin sets that limit.",
		Breadcrumb:  []Link{UserLevel, {Name: fileManagerTitle, Path: folderPath(path)}},
		Message:     message,
		Content: FileUpload{
			Trail: fileTrail(path), Action: uploadPath, Path: path,
			MaxBytes: maxBytes, MaxText: maxText, CancelPath: folderPath(path),
		},
	})
}

// uploadLimits are what one upload may hold.
type uploadLimits struct {
	maxFileBytes int64
	idleSeconds  int
}

// bodyBytes is the most an upload's body may hold: its files, each with what its part takes
// besides, and the rest of the form.
func (limits uploadLimits) bodyBytes() int64 {
	return files.MaxUploadFiles*(limits.maxFileBytes+formFieldBytes) + formFieldBytes
}

// uploadFiles stores the files of the request one after the other. At the first that fails
// nothing more is stored, and the page says which were and why that one was not.
func (site *site) uploadFiles(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	limits := uploadLimits{maxFileBytes: site.maxUploadBytes(), idleSeconds: site.idleSeconds()}
	deadline := readDeadline(w, limits.idleSeconds)
	if err := deadline.moveOn(); err != nil {
		fail(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, movingBody{ReadCloser: r.Body, deadline: deadline}, limits.bodyBytes())
	parts, err := r.MultipartReader()
	if err != nil {
		answerUnreadable(w)
		return
	}
	received, err := site.receiveUpload(r.Context(), actor.Username, parts, limits)
	var tooLarge *http.MaxBytesError
	var refused *files.RefusedError
	switch {
	case err == nil:
		sendOnWithNotice(w, r, folderPath(received.folder), noticeFilesUploaded)
	case errors.As(err, &tooLarge):
		answerTooLarge(w)
	case errors.Is(err, errUploadUnreadable):
		answerUnreadable(w)
	case errors.As(err, &refused):
		readToTheEnd(r)
		site.showUploadForm(w, r, actor, statusRefusedForm, received.folder, Alert{Kind: Failure, Title: refused.Sentence, Text: received.storedText()})
	case errors.Is(err, files.ErrStopped):
		readToTheEnd(r)
		site.showUploadForm(w, r, actor, http.StatusInternalServerError, received.folder, Alert{Kind: Failure, Title: err.Error(), Text: received.storedText()})
	default:
		answerFilesError(w, err)
	}
}

// readToTheEnd reads what is left of a request without keeping it, so that the browser, which is
// still sending, gets the page that answers it.
func readToTheEnd(r *http.Request) {
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		log.Printf("the rest of an upload could not be read: %v", err)
	}
}

// upload is how far an upload came.
type upload struct {
	folder        string
	isFolderGiven bool
	stored        []string
}

// receiveUpload reads the parts of an upload: the folder first, then the files, each written as
// it comes.
func (site *site) receiveUpload(ctx context.Context, username string, parts *multipart.Reader, limits uploadLimits) (upload, error) {
	var received upload
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return received, err
		}
		// A file field with no file chosen comes without a file name, empty, like any other field.
		name := browserFileName.Replace(part.FileName())
		if name == "" {
			if err := received.readField(part); err != nil {
				return received, err
			}
			continue
		}
		if !received.isFolderGiven {
			return received, errUploadUnreadable
		}
		if len(received.stored) == files.MaxUploadFiles {
			return received, &files.RefusedError{Sentence: "At most " + strconv.Itoa(files.MaxUploadFiles) + " files go up at one time. " + name + " and the files after it were not stored."}
		}
		if err := site.files.Upload(ctx, username, received.folder, name, limits.maxFileBytes, limits.idleSeconds, part); err != nil {
			return received, err
		}
		received.stored = append(received.stored, name)
	}
	if !received.isFolderGiven {
		return received, errUploadUnreadable
	}
	if len(received.stored) == 0 {
		return received, &files.RefusedError{Sentence: "Choose at least one file."}
	}
	return received, nil
}

// readField reads a part that is no file: the folder, which comes once, or anything else, which
// is dropped.
func (received *upload) readField(part *multipart.Part) error {
	value, err := io.ReadAll(io.LimitReader(part, formFieldBytes+1))
	if err != nil {
		return err
	}
	if len(value) > formFieldBytes {
		return &http.MaxBytesError{Limit: formFieldBytes}
	}
	if part.FormName() != fieldPath {
		return nil
	}
	if received.isFolderGiven {
		return errUploadUnreadable
	}
	received.folder, received.isFolderGiven = string(value), true
	return nil
}

// storedText names the files an upload stored before it stopped.
func (received upload) storedText() string {
	if len(received.stored) == 0 {
		return "Nothing was stored."
	}
	return "Stored: " + strings.Join(received.stored, ", ") + "."
}

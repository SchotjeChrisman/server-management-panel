package web

import (
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/files"
	"serverpanel/internal/settings"
)

// This file holds the download of a file of the home, and the deadlines that keep the
// connection of a transfer open while its pieces move, which the upload shares.

const downloadPath = filesPath + "/download"

// downloadFilePath downloads the file at path.
func downloadFilePath(path string) string {
	return downloadPath + "?" + url.Values{fieldPath: {path}}.Encode()
}

// idleSeconds is how long a transfer may stand still, by the Timeout setting.
func (site *site) idleSeconds() int {
	return files.IdleSeconds(site.settings.Current().Number(settings.TimeoutSeconds))
}

// idleDeadline moves one deadline of a transfer's connection on by the idle time whenever a
// piece has moved: the read deadline of an upload, which the server would otherwise cut after its
// readTimeout, and the write deadline of a download, which would otherwise wait for ever on a
// browser that stopped reading.
type idleDeadline struct {
	set  func(time.Time) error
	idle time.Duration
}

func readDeadline(w http.ResponseWriter, idleSeconds int) idleDeadline {
	return idleDeadline{set: http.NewResponseController(w).SetReadDeadline, idle: time.Duration(idleSeconds) * time.Second}
}

func writeDeadline(w http.ResponseWriter, idleSeconds int) idleDeadline {
	return idleDeadline{set: http.NewResponseController(w).SetWriteDeadline, idle: time.Duration(idleSeconds) * time.Second}
}

// moveOn sets the deadline to the idle time from now. A writer without a connection of its own,
// such as a test's recorder, has no deadline to move.
func (deadline idleDeadline) moveOn() error {
	err := deadline.set(time.Now().Add(deadline.idle))
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}

// movingBody is a request body that moves its deadline on with every piece read.
type movingBody struct {
	io.ReadCloser
	deadline idleDeadline
}

func (body movingBody) Read(piece []byte) (int, error) {
	count, err := body.ReadCloser.Read(piece)
	if count == 0 {
		return count, err
	}
	// The error is handed on as it is: a reader of the body compares it with io.EOF.
	if moveErr := body.deadline.moveOn(); moveErr != nil {
		return count, moveErr
	}
	return count, err
}

// movingWriter is an answer that moves its deadline on with every piece written.
type movingWriter struct {
	writer   io.Writer
	deadline idleDeadline
}

func (answer movingWriter) Write(piece []byte) (int, error) {
	count, err := answer.writer.Write(piece)
	if err != nil {
		return count, err
	}
	return count, answer.deadline.moveOn()
}

// downloadFile sends a file as an attachment, so the browser stores it and never shows it as a
// page of the panel.
func (site *site) downloadFile(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	idleSeconds := site.idleSeconds()
	download, err := site.files.Download(r.Context(), actor.Username, r.URL.Query().Get(fieldPath), idleSeconds)
	if err != nil {
		answerFilesError(w, err)
		return
	}
	defer download.Content.Close()
	deadline := writeDeadline(w, idleSeconds)
	if err := deadline.moveOn(); err != nil {
		fail(w, err)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/octet-stream")
	header.Set("Content-Length", strconv.FormatInt(download.Size, 10))
	header.Set("Content-Disposition", attachmentNamed(download.Name))
	if _, err := io.Copy(movingWriter{writer: w, deadline: deadline}, download.Content); err != nil {
		log.Printf("a download was cut: %v", err)
		// The browser has been told the length already; only a cut connection tells it that the
		// file did not arrive whole.
		panic(http.ErrAbortHandler)
	}
}

// attachmentNamed is the Content-Disposition of a download of a file of that name.
func attachmentNamed(name string) string {
	const attachment = "attachment"
	if disposition := mime.FormatMediaType(attachment, map[string]string{"filename": name}); disposition != "" {
		return disposition
	}
	return attachment
}

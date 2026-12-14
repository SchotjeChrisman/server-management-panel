package files

import (
	"context"
	"io"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// maxIdleSeconds is the longest a transfer of the file manager may stand still. A transfer holds
// one of the places every account shares in the root service, so the Timeout setting counts only
// up to here.
const maxIdleSeconds = 60

// IdleSeconds is how long a transfer may stand still before it is cut, for the Timeout setting.
func IdleSeconds(timeoutSeconds int) int {
	return min(timeoutSeconds, maxIdleSeconds)
}

// MaxUploadFiles is the most files one upload holds.
const MaxUploadFiles = 50

// Download is a file on its way out of the home. Content holds exactly Size bytes, or ends in an
// error; the caller closes it.
type Download struct {
	Name    string
	Size    int64
	Content io.ReadCloser
}

// Download opens the file at path to be sent whatever its size. A path that breaks its rule, or
// is not a file that is there, is not found.
func (manager *Manager) Download(ctx context.Context, username, path string, idleSeconds int) (Download, error) {
	if path == "" || checkFolder(path) != nil {
		return Download{}, notFound()
	}
	const noLimit = 0
	header, content, err := manager.root.ReadFile(ctx, rootapi.ReadFileFields{
		Username: username, Path: path, MaxBytes: noLimit, IdleSeconds: idleSeconds,
	})
	_, name := Split(path)
	if code, _ := codeOf(err); code == rootapi.CodeMissing || code == rootapi.CodeNotFile || code == rootapi.CodeNotFolder {
		return Download{}, notFound()
	}
	if err != nil {
		return Download{}, answerOf(err, name, "read")
	}
	return Download{Name: name, Size: header.Size, Content: content}, nil
}

// Upload writes one file of an upload into a folder, over a file of that name, as its content
// comes. A file larger than maxBytes is refused and leaves the name as it was.
func (manager *Manager) Upload(ctx context.Context, username, folder, name string, maxBytes int64, idleSeconds int, content io.Reader) error {
	if err := checkFolder(folder); err != nil {
		return err
	}
	if err := filerules.CheckFileName(name); err != nil {
		return refused(err.Error())
	}
	err := manager.root.WriteFile(ctx, rootapi.WriteFileFields{
		Username: username, Folder: folder, Name: name, MaxBytes: maxBytes, IdleSeconds: idleSeconds,
	}, content)
	code, _ := codeOf(err)
	switch code {
	case rootapi.CodeMissing, rootapi.CodeNotFolder:
		return notFound()
	case rootapi.CodeTooLarge:
		return refused(name + " is larger than " + SizeText(maxBytes) + ".")
	case rootapi.CodeNotFile:
		return refused(name + " is a folder or no regular file there and cannot be replaced.")
	}
	return answerOf(err, name, "stored")
}

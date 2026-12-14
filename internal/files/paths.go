package files

import (
	"strings"

	"serverpanel/internal/filerules"
)

// A path is counted from the home folder, "" being the home folder itself (filerules.CheckPath).
// A page shows it with "/" in front, as the trail draws it.

const separator = "/"

// Join is the path of an entry of a folder.
func Join(folder, name string) string {
	if folder == "" {
		return name
	}
	return folder + separator + name
}

// Split returns the folder an entry lies in and its name. The home folder has neither.
func Split(path string) (folder, name string) {
	lastSeparator := strings.LastIndex(path, separator)
	if lastSeparator < 0 {
		return "", path
	}
	return path[:lastSeparator], path[lastSeparator+1:]
}

// Shown is a path as the pages write it: "/domains/example.com", and "/" for the home folder.
func Shown(path string) string {
	return separator + path
}

// Step is one part of the trail of a folder: its name and the path of the folder it names.
type Step struct {
	Name string
	Path string
}

// Trail names a folder from the home folder down: "/" first, then each name in the path. path
// follows the path rule.
func Trail(path string) []Step {
	trail := []Step{{Name: separator}}
	if path == "" {
		return trail
	}
	walked := ""
	for _, name := range strings.Split(path, separator) {
		walked = Join(walked, name)
		trail = append(trail, Step{Name: name, Path: walked})
	}
	return trail
}

// Destination reads the folder that "Move to" and "Copy to" are typed into. Exactly one "/" in
// front is taken off and nothing else is changed: "/domains/x" and "domains/x" name the same
// folder, "/" and an empty box the home folder, and "//x" breaks the path rule.
func Destination(typed string) (string, error) {
	path := strings.TrimPrefix(typed, separator)
	if filerules.CheckPath(path) != nil {
		return "", refused("Type a folder from the home folder down, such as /domains/example.com/public_html.")
	}
	return path, nil
}

// checkFolder is the rule of a path a request names: one that breaks it is no page.
func checkFolder(path string) error {
	if !CanOpen(path) {
		return notFound()
	}
	return nil
}

// isInsideTicked says whether a destination is one of the ticked entries of the folder or lies
// inside one of them.
func isInsideTicked(folder string, names []string, destination string) bool {
	for _, name := range names {
		ticked := Join(folder, name)
		if destination == ticked || strings.HasPrefix(destination, ticked+separator) {
			return true
		}
	}
	return false
}

// CanOpen says whether the file manager can open a path: a folder deeper than the path rule
// allows is listed, but neither opened nor named in a request.
func CanOpen(path string) bool {
	return filerules.CheckPath(path) == nil
}

package rootapi

import (
	"encoding/json/jsontext"
	"slices"
)

// The home operations work in the home folder of the account named by Username, as that account,
// through the account-work copy. A path is counted from the home folder, "" being the home itself;
// a folder and a name are a folder by that rule and one name in it. Every rule is package
// filerules'.

// PathFields are the fields of list_folder and remove_empty_folder.
type PathFields struct {
	Username string `json:"username"`
	Path     string `json:"path"`
}

// ReadFileFields are the fields of read_file. MaxBytes 0 is no limit. IdleSeconds is how long the
// transfer may stand still before it is cut, 1 to 60.
type ReadFileFields struct {
	Username    string `json:"username"`
	Path        string `json:"path"`
	MaxBytes    int64  `json:"max_bytes"`
	IdleSeconds int    `json:"idle_seconds"`
}

// WriteFileFields are the fields of write_file. MaxBytes is 1 or more.
type WriteFileFields struct {
	Username    string `json:"username"`
	Folder      string `json:"folder"`
	Name        string `json:"name"`
	MaxBytes    int64  `json:"max_bytes"`
	IdleSeconds int    `json:"idle_seconds"`
}

// EntryFields are the fields of make_folder and duplicate_file.
type EntryFields struct {
	Username string `json:"username"`
	Folder   string `json:"folder"`
	Name     string `json:"name"`
}

// MakeFileFields are the fields of make_file. With Template the new file holds the HTML template.
type MakeFileFields struct {
	Username string `json:"username"`
	Folder   string `json:"folder"`
	Name     string `json:"name"`
	Template bool   `json:"template"`
}

// RenameFields are the fields of rename_entry. Without Overwrite a new name that exists is refused.
type RenameFields struct {
	Username  string `json:"username"`
	Folder    string `json:"folder"`
	Name      string `json:"name"`
	NewName   string `json:"new_name"`
	Overwrite bool   `json:"overwrite"`
}

// EntriesFields are the fields of delete_entries: ticked rows of one folder.
type EntriesFields struct {
	Username string   `json:"username"`
	Folder   string   `json:"folder"`
	Names    []string `json:"names"`
}

// TransferFields are the fields of copy_entries and move_entries. To is the folder they go to.
type TransferFields struct {
	Username string   `json:"username"`
	Folder   string   `json:"folder"`
	Names    []string `json:"names"`
	To       string   `json:"to"`
}

// PermissionFields are the fields of set_permission. Mode is three octal digits.
type PermissionFields struct {
	Username string   `json:"username"`
	Folder   string   `json:"folder"`
	Names    []string `json:"names"`
	Mode     string   `json:"mode"`
}

// AnonymousFoldersFields are the fields of make_anonymous_folders.
type AnonymousFoldersFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Upload   bool   `json:"upload"`
}

// HomeTask is the line the root service hands the account-work copy of a home operation: the
// operation and its fields as the root service checked them.
type HomeTask struct {
	// Uid is the account the work is for. A copy that runs as anyone else does nothing.
	Uid       uint32         `json:"uid"`
	Home      string         `json:"home"`
	Operation Operation      `json:"operation"`
	Fields    jsontext.Value `json:"fields"`
}

// The kinds of entry of a folder, told apart without following a link.
const (
	KindFolder  = "folder"
	KindFile    = "file"
	KindLink    = "link"
	KindSpecial = "special"
)

// Entry is one entry of a folder in a listing. Mode is the permission as filerules.ShowPermission
// writes it.
type Entry struct {
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Size         int64  `json:"size"`
	Mode         string `json:"mode"`
	ModifiedUnix int64  `json:"modified_unix"`
}

// ListingEnd is the result of list_folder's last line. More says the folder holds more entries
// than a listing does; Unshown counts the entries whose names the panel cannot show.
type ListingEnd struct {
	More    bool `json:"more"`
	Unshown int  `json:"unshown"`
}

// FileHeader is the result of read_file's first answer: what is sent after it.
type FileHeader struct {
	Size int64  `json:"size"`
	Mode string `json:"mode"`
}

// Outcome is the result of the operations on ticked rows: how many were done, and for each that
// was not, its name and a code. Skipped counts the links and special files a copy left out.
type Outcome struct {
	Done    int       `json:"done"`
	NotDone []NotDone `json:"not_done"`
	Skipped int       `json:"skipped"`
}

type NotDone struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

// What a home operation is refused with. The copy runs as the account, whose other processes can
// stop or kill it, so its word is a code from this list and never a sentence: the web part shows
// its own sentence for each.
const (
	CodeMissing   = "missing"
	CodeExists    = "exists"
	CodeDenied    = "denied"
	CodeNotFolder = "not_folder"
	CodeNotFile   = "not_file"
	CodeNotEmpty  = "not_empty"
	// CodeOutside is a path through a link that leads out of the home or has an absolute target.
	CodeOutside  = "outside"
	CodeTooLarge = "too_large"
	CodeTooMany  = "too_many"
	CodeNotText  = "not_text"
	CodeChanged  = "changed"
	CodeDiskFull = "disk_full"
	CodeFailed   = "failed"
)

// The root service's own codes for a home operation.
const (
	// CodeBusy: too many home operations run already, of the account or of the server.
	CodeBusy = "busy"
	// CodeStopped: the operation took longer than it may, or its transfer stood still, and was ended.
	CodeStopped = "stopped"
)

var copyCodes = []string{
	CodeMissing, CodeExists, CodeDenied, CodeNotFolder, CodeNotFile, CodeNotEmpty, CodeOutside,
	CodeTooLarge, CodeTooMany, CodeNotText, CodeChanged, CodeDiskFull, CodeFailed,
	CodeOverThreshold, CodeUnmeasured, CodeLowSpace, CodeNotBackup,
}

// IsCopyCode says whether a code is one the account-work copy may answer with.
func IsCopyCode(code string) bool {
	return slices.Contains(copyCodes, code)
}

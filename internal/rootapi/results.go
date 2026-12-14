package rootapi

// What the three operations that read answer with.

// ErrorPages is the result of read_error_pages.
type ErrorPages struct {
	// Codes are the codes that have a page of the account's own, in rising order.
	Codes []int `json:"codes"`
}

// ErrorPage is the result of read_error_page.
type ErrorPage struct {
	Exists bool `json:"exists"`
	// IsEditable is false for a file that is there but was not made on the page: it is no regular
	// file, is too large or is not text the page takes.
	IsEditable bool   `json:"is_editable"`
	Text       string `json:"text"`
}

// FolderList is the result of list_folders.
type FolderList struct {
	// Exists says whether the asked folder itself is there, as a folder.
	Exists bool `json:"exists"`
	// Folders are the folders in it that can be protected, by name.
	Folders []Folder `json:"folders"`
	// Unprotectable counts the folders whose names the panel cannot protect.
	Unprotectable int `json:"unprotectable"`
	// IsCut is true when the folder holds more than was read or listed.
	IsCut bool `json:"is_cut"`
}

type Folder struct {
	Name string `json:"name"`
	// Mode holds the permission bits, 0755 and the like.
	Mode uint32 `json:"mode"`
	// ModifiedUnix is the moment of the last change, in seconds since 1970.
	ModifiedUnix int64 `json:"modified_unix"`
}

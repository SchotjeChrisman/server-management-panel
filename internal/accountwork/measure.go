package accountwork

import (
	"context"
	"errors"
	"io/fs"
	"os"

	"serverpanel/internal/rootapi"
)

// measureHome adds up the sizes of the regular files in the home, without following a link, and
// refuses at maxBytes or more. A folder that cannot be read leaves the figure unknown, which
// refuses too. The figure is the account's own word: the copy runs as the account.
func measureHome(ctx context.Context, home *os.Root, maxBytes int64) error {
	var total int64
	return fs.WalkDir(home.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return codeError(rootapi.CodeUnmeasured)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		// A file that went while the home was measured holds nothing any more.
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return codeError(rootapi.CodeUnmeasured)
		}
		total += info.Size()
		if total >= maxBytes {
			return codeError(rootapi.CodeOverThreshold)
		}
		return nil
	})
}

package usage

import (
	"context"

	"serverpanel/internal/rootapi"
)

// FileSystems returns the mounted file systems on the server's disks, as df reports them.
func (service *Service) FileSystems(ctx context.Context) ([]rootapi.FileSystem, error) {
	read, err := service.rootService.ReadFileSystems(ctx)
	if err != nil {
		return nil, err
	}
	return read.Rows, nil
}

// UsePercent is how full a file system is as df shows it: its used bytes of used plus
// available, rounded up to a whole per cent. The part root keeps for itself counts as neither.
func UsePercent(fileSystem rootapi.FileSystem) int {
	usable := fileSystem.UsedBytes + fileSystem.AvailableBytes
	if usable == 0 {
		return 0
	}
	return int((fileSystem.UsedBytes*100 + usable - 1) / usable)
}

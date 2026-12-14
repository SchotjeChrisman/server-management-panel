package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
)

// This file holds the look every hour at the partitions. When the period of Server settings has
// passed since the last check, each partition at the setting's per cent or above that the admins
// were not warned of yet gets one message from "The server"; the next one for that partition
// comes after a check found it below the per cent again.

// CheckPartitionsWhenDue checks the partitions when the period has passed since the last check
// of this run of the panel, the first look after a start included.
func (service *Service) CheckPartitionsWhenDue(ctx context.Context) error {
	service.partitionLock.Lock()
	defer service.partitionLock.Unlock()
	percent, every := service.reach.PartitionWarning()
	now := service.now()
	if !service.lastPartitionCheck.IsZero() && now.Sub(service.lastPartitionCheck) < every {
		return nil
	}
	service.lastPartitionCheck = now
	fileSystems, err := service.FileSystems(ctx)
	if err != nil {
		return err
	}
	warned, err := service.warnedPartitions(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, fileSystem := range fileSystems {
		used := UsePercent(fileSystem)
		switch {
		case used < percent && warned[fileSystem.MountPoint]:
			failures = append(failures, service.forgetPartitionWarning(ctx, fileSystem.MountPoint))
		case used >= percent && !warned[fileSystem.MountPoint]:
			failures = append(failures, service.warnOfPartition(ctx, fileSystem.MountPoint, used))
		}
	}
	return errors.Join(failures...)
}

func (service *Service) warnOfPartition(ctx context.Context, mountPoint string, used int) error {
	text := "Partition " + mountPoint + " is " + strconv.Itoa(used) + " % full"
	if err := service.reach.TellAdmins(ctx, text, text+"."); err != nil {
		return fmt.Errorf("warn the admins of partition %s: %w", mountPoint, err)
	}
	if _, err := service.database.ExecContext(ctx, "INSERT INTO partition_warnings (mount_point) VALUES (?)", mountPoint); err != nil {
		return fmt.Errorf("write the warning of partition %s: %w", mountPoint, err)
	}
	return nil
}

func (service *Service) forgetPartitionWarning(ctx context.Context, mountPoint string) error {
	if _, err := service.database.ExecContext(ctx, "DELETE FROM partition_warnings WHERE mount_point = ?", mountPoint); err != nil {
		return fmt.Errorf("remove the warning of partition %s: %w", mountPoint, err)
	}
	return nil
}

func (service *Service) warnedPartitions(ctx context.Context) (map[string]bool, error) {
	warned := map[string]bool{}
	err := service.eachRow(ctx, func(rows *sql.Rows) error {
		var mountPoint string
		if err := rows.Scan(&mountPoint); err != nil {
			return err
		}
		warned[mountPoint] = true
		return nil
	}, "SELECT mount_point FROM partition_warnings")
	if err != nil {
		return nil, fmt.Errorf("read the warnings of the partitions: %w", err)
	}
	return warned, nil
}

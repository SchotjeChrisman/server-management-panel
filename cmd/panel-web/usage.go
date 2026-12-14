package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/ips"
	"serverpanel/internal/mail"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
	"serverpanel/internal/usage"
)

// nameOwnersOf hands the count of usage the owners of the domains and pointers.
func nameOwnersOf(domains *sites.Service) func(ctx context.Context) (map[string]usage.Owner, error) {
	return func(ctx context.Context) (map[string]usage.Owner, error) {
		read, err := domains.NameOwners(ctx)
		if err != nil {
			return nil, err
		}
		owners := make(map[string]usage.Owner, len(read))
		for name, owner := range read {
			owners[name] = usage.Owner(owner)
		}
		return owners, nil
	}
}

// networkInterfaceOf returns the interface whose bytes 022 counts: the one that carries the
// server's address, or else the first that is up and no loopback; empty when there is none.
func networkInterfaceOf(addresses *ips.Service) func(ctx context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		serverAddress, isListed, err := addresses.ServerAddress(ctx)
		if err != nil {
			return "", err
		}
		interfaces, err := net.Interfaces()
		if err != nil {
			return "", fmt.Errorf("read the network interfaces: %w", err)
		}
		firstUp := ""
		for _, each := range interfaces {
			if each.Flags&net.FlagUp == 0 || each.Flags&net.FlagLoopback != 0 {
				continue
			}
			if firstUp == "" {
				firstUp = each.Name
			}
			if !isListed {
				continue
			}
			isCarried, err := carriesAddress(each, serverAddress)
			if err != nil {
				return "", err
			}
			if isCarried {
				return each.Name, nil
			}
		}
		return firstUp, nil
	}
}

func carriesAddress(networkInterface net.Interface, address string) (bool, error) {
	carried, err := networkInterface.Addrs()
	if err != nil {
		return false, fmt.Errorf("read the addresses of %s: %w", networkInterface.Name, err)
	}
	for _, each := range carried {
		if prefix, err := netip.ParsePrefix(each.String()); err == nil && prefix.Addr().String() == address {
			return true, nil
		}
	}
	return false, nil
}

// suspendedByPanel hands the count of usage the suspension of an account by the panel, written
// to Activity as a person's is, started by "Panel".
func suspendedByPanel(service *accounts.Service, store *accounts.Store, activityLog *activity.Log) func(ctx context.Context, username string, suspended bool) (bool, error) {
	return func(ctx context.Context, username string, suspended bool) (bool, error) {
		account, found, err := store.Account(ctx, username)
		if err != nil || !found {
			return false, err
		}
		started := time.Now()
		hasChanged, err := service.SetSuspendedByPanel(ctx, username, suspended)
		if !hasChanged {
			return false, err
		}
		verb, result := "Suspend", activity.Done
		if !suspended {
			verb = "Unsuspend"
		}
		if err != nil {
			result = activity.Failed
		}
		entry := activity.Entry{
			What: verb + " " + string(account.Role) + " " + username, For: username, StartedBy: activity.StartedByPanel,
			Started: started, Took: time.Since(started), Result: result,
		}
		return true, errors.Join(err, activityLog.Record(ctx, entry))
	}
}

// mailWhenServerSends hands the count of usage the panel's mail, which does nothing while the
// server sends no mail.
func mailWhenServerSends(mailService *mail.Service) func(ctx context.Context, to, subject, text string) error {
	return func(ctx context.Context, to, subject, text string) error {
		err := mailService.Send(ctx, to, subject, text)
		if errors.Is(err, mail.ErrCannotSend) {
			return nil
		}
		return err
	}
}

// partitionPeriods are how long the choices of "checked every" are.
var partitionPeriods = map[string]time.Duration{
	settings.EveryHour: time.Hour,
	settings.EveryDay:  24 * time.Hour,
	settings.EveryWeek: 7 * 24 * time.Hour,
}

// partitionWarningOf hands the count of usage the partition warning of Server settings.
func partitionWarningOf(settingsStore *settings.Store) func() (int, time.Duration) {
	return func() (int, time.Duration) {
		current := settingsStore.Current()
		return current.Number(settings.PartitionWarningPercent), partitionPeriods[current.Text(settings.PartitionCheckEvery)]
	}
}

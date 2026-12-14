package serverbackups

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"serverpanel/internal/settings"
)

// Schedule is Edit schedule of Backups (032), five settings: whether a run starts every night,
// at which whole hour of the server's time, how many daily and weekly runs are kept, and the
// storage the runs are sent to.
type Schedule struct {
	IsOn       bool
	Hour       int
	DailyKept  int
	WeeklyKept int
	Storage    int64
}

// The schedule's form fields, as settings.FieldError.Field carries them.
const (
	FieldScheduleOn = settings.BackupScheduleOn
	FieldHour       = settings.BackupHour
	FieldDailyKept  = settings.BackupDailyKept
	FieldWeeklyKept = settings.BackupWeeklyKept
	FieldStorage    = settings.BackupStorage
)

var errNoStorageChosen = errors.New("Choose one from the list.")

// ScheduleNow is the schedule as it is saved.
func (service *Service) ScheduleNow() Schedule {
	current := service.settings.Current()
	return Schedule{
		IsOn: current.IsOn(settings.BackupScheduleOn), Hour: current.Number(settings.BackupHour),
		DailyKept: current.Number(settings.BackupDailyKept), WeeklyKept: current.Number(settings.BackupWeeklyKept),
		Storage: int64(current.Number(settings.BackupStorage)),
	}
}

// SaveSchedule handles Edit schedule: typed holds the form's fields by key as settings.Store.Save
// takes them, and the storage must be one of the list.
func (service *Service) SaveSchedule(ctx context.Context, typed map[settings.Key]string) error {
	return service.alone(ctx, func(ctx context.Context) error {
		storages, err := service.All(ctx)
		if err != nil {
			return err
		}
		isListed := slices.ContainsFunc(storages, func(storage Storage) bool {
			return strconv.FormatInt(storage.Number, 10) == typed[settings.BackupStorage]
		})
		if !isListed {
			return &settings.FieldError{Field: settings.BackupStorage, Message: errNoStorageChosen.Error()}
		}
		return service.settings.Save(ctx, settings.CardSchedule, typed)
	})
}

// IsDue says whether a scheduled run is to start at the moment now, in the server's time zone:
// the schedule is on, now is at or past today's hour, and no scheduled run started today, the
// newest having started at lastScheduled (zero before the first). So a panel that was down at
// the hour backs up when it is up again that day, and a run that failed is not started again.
func IsDue(schedule Schedule, now, lastScheduled time.Time) bool {
	if !schedule.IsOn || now.Hour() < schedule.Hour {
		return false
	}
	if lastScheduled.IsZero() {
		return true
	}
	year, month, day := now.Date()
	lastYear, lastMonth, lastDay := lastScheduled.In(now.Location()).Date()
	return year != lastYear || month != lastMonth || day != lastDay
}

// StartIfDue starts a scheduled run when one is due; the minute's look of the panel calls it.
// startedBy is who the row says started it, watcher its Activity entry. A run of "Back up now"
// that runs at the hour keeps it waiting: the next look starts it once that run ended.
func (service *Service) StartIfDue(ctx context.Context, startedBy string, watcher Watcher) error {
	lastScheduled, err := service.lastScheduledStart(ctx)
	if err != nil {
		return err
	}
	if !IsDue(service.ScheduleNow(), service.now().In(time.Local), lastScheduled) {
		return nil
	}
	return service.Start(ctx, startedBy, true, watcher)
}

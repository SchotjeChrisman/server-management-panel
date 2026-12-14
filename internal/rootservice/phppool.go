package rootservice

import (
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// poolView is what the pool template is filled with.
type poolView struct {
	Username       string
	Domain         string
	Socket         string
	Home           string
	TmpFolder      string
	SessionsFolder string
	MemoryMB       int
	UploadMB       int
	RunSeconds     int
	OPcache        bool
	ShowErrors     bool
	Extra          []extraSettingView
}

type extraSettingView struct {
	Name  string
	Value string
	// IsSwitch settings are written as php_admin_flag, the others as php_admin_value.
	IsSwitch bool
}

// writePHPPool stages the pool file of a domain. Nothing is loaded before reload_php.
func (job *job) writePHPPool(pool rootapi.PHPPoolFields) error {
	if err := checkPool(pool); err != nil {
		return err
	}
	if _, err := job.panelAccount(pool.Username); err != nil {
		return err
	}
	if err := job.checkDomainIsNotAnothers(pool.Username, pool.Domain); err != nil {
		return err
	}
	content, err := poolFileContent(pool)
	if err != nil {
		return err
	}
	if err := job.writeRecord(pool.Username, pool.Domain); err != nil {
		return err
	}
	return job.stage(poolFile(pool.Domain), content)
}

func checkPool(pool rootapi.PHPPoolFields) error {
	if err := siterules.CheckDomain(pool.Domain); err != nil {
		return err
	}
	if err := siterules.CheckMemoryMegabytes(pool.MemoryMB); err != nil {
		return err
	}
	if err := siterules.CheckUploadMegabytes(pool.UploadMB); err != nil {
		return err
	}
	if err := siterules.CheckRunSeconds(pool.RunSeconds); err != nil {
		return err
	}
	extra := make([]siterules.ExtraSetting, 0, len(pool.Extra))
	for _, setting := range pool.Extra {
		extra = append(extra, siterules.ExtraSetting{Name: setting.Name, Value: setting.Value})
	}
	return siterules.CheckExtraSettings(extra)
}

// poolFileContent returns the pool file of a request that passed checkPool.
func poolFileContent(pool rootapi.PHPPoolFields) ([]byte, error) {
	view := poolView{
		Username:       pool.Username,
		Domain:         pool.Domain,
		Socket:         phpSocket(pool.Domain),
		Home:           homeFolders + pool.Username,
		TmpFolder:      tmpFolder,
		SessionsFolder: sessionsFolder(pool.Domain),
		MemoryMB:       pool.MemoryMB,
		UploadMB:       pool.UploadMB,
		RunSeconds:     pool.RunSeconds,
		OPcache:        pool.OPcache,
		ShowErrors:     pool.ShowErrors,
	}
	for _, setting := range pool.Extra {
		view.Extra = append(view.Extra, extraSettingView{
			Name:     setting.Name,
			Value:    setting.Value,
			IsSwitch: siterules.ExtraSettingIsSwitch(setting.Name),
		})
	}
	return render(poolTemplate, view)
}

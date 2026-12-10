package entity

type SiteDTO struct {
	ID       uint     `json:"id"`
	Name     string   `json:"name"`
	Urls     []string `json:"urls"`
	UrlsRaw  string   `json:"urls_raw"`
	FirstUrl string   `json:"first_url"`

	QuietHoursEnabled  bool   `json:"quiet_hours_enabled"`
	QuietHoursStart    string `json:"quiet_hours_start"`
	QuietHoursEnd      string `json:"quiet_hours_end"`
	QuietHoursTimezone string `json:"quiet_hours_timezone,omitempty"`

	// Compatibility aliases used by some task samples and admin clients.
	DoNotDisturb        bool   `json:"do_not_disturb"`
	DoNotDisturbEnabled bool   `json:"do_not_disturb_enabled"`
	QuietStart          string `json:"quiet_start,omitempty"`
	QuietEnd            string `json:"quiet_end,omitempty"`
}

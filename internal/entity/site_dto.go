package entity

type SiteDTO struct {
	ID       uint     `json:"id"`
	Name     string   `json:"name"`
	Urls     []string `json:"urls"`
	UrlsRaw  string   `json:"urls_raw"`
	FirstUrl string   `json:"first_url"`
	AdminIDs []uint   `json:"admin_ids,omitempty"`
}

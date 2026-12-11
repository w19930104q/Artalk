package comments_get

import (
	"slices"

	"github.com/artalkjs/artalk/v2/internal/entity"
)

// Site Scope Query Tag
type SiteScopeType string

const (
	SiteAll     SiteScopeType = "all"
	SitePending SiteScopeType = "pending"
)

type SitePayload struct {
	Type             SiteScopeType
	SiteName         string
	AllowedSiteNames []string
}

// Site Scope (for message center & admin)
func SiteScopeQuery(payload SitePayload, user entity.User) func(liteDB) liteDB {
	return func(q liteDB) liteDB {
		if !user.IsAdmin {
			// only admin can query sites
			return q.Where("1 = 0")
		}

		if payload.AllowedSiteNames != nil {
			if payload.SiteName != "" {
				if !slices.Contains(payload.AllowedSiteNames, payload.SiteName) {
					return q.Where("1 = 0")
				}
				q.Where("site_name = ?", payload.SiteName)
			} else if len(payload.AllowedSiteNames) == 0 {
				q.Where("1 = 0")
			} else {
				q.Where("site_name IN ?", payload.AllowedSiteNames)
			}
		} else if payload.SiteName != "" {
			// within a specific site
			q.Where("site_name = ?", payload.SiteName)
		}

		scopes := map[SiteScopeType]func(liteDB) liteDB{
			SiteAll: func(d liteDB) liteDB {
				return q
			},
			SitePending: func(d liteDB) liteDB {
				return q.Where("is_pending = ?", true)
			},
		}

		if scope, ok := scopes[payload.Type]; ok {
			q.Scopes(scope)
		}

		return q
	}
}

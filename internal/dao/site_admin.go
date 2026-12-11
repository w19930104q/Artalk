package dao

import (
	"github.com/artalkjs/artalk/v2/internal/entity"
	"gorm.io/gorm"
)

// ReplaceSiteAdmins replaces the administrator assignments for one site.
func (dao *Dao) ReplaceSiteAdmins(siteID uint, userIDs []uint) error {
	return dao.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("site_id = ?", siteID).Delete(&entity.SiteAdmin{}).Error; err != nil {
			return err
		}
		return createSiteAdmins(tx, siteID, userIDs)
	})
}

// ReplaceUserSiteAdmins replaces the site assignments for one administrator.
func (dao *Dao) ReplaceUserSiteAdmins(userID uint, siteIDs []uint) error {
	return dao.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", userID).Delete(&entity.SiteAdmin{}).Error; err != nil {
			return err
		}
		rows := make([]entity.SiteAdmin, 0, len(siteIDs))
		seen := make(map[uint]struct{}, len(siteIDs))
		for _, siteID := range siteIDs {
			if siteID == 0 {
				continue
			}
			if _, ok := seen[siteID]; ok {
				continue
			}
			seen[siteID] = struct{}{}
			rows = append(rows, entity.SiteAdmin{SiteID: siteID, UserID: userID})
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Create(&rows).Error
	})
}

func createSiteAdmins(tx *gorm.DB, siteID uint, userIDs []uint) error {
	rows := make([]entity.SiteAdmin, 0, len(userIDs))
	seen := make(map[uint]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if userID == 0 {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		rows = append(rows, entity.SiteAdmin{SiteID: siteID, UserID: userID})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

func (dao *Dao) FindUserManagedSiteIDs(userID uint) []uint {
	if userID == 0 {
		return nil
	}
	var ids []uint
	dao.DB().Model(&entity.SiteAdmin{}).Where("user_id = ?", userID).
		Order("site_id ASC").Pluck("site_id", &ids)
	return ids
}

func (dao *Dao) FindUserManagedSiteNames(userID uint) []string {
	if userID == 0 {
		return nil
	}
	siteTable := dao.GetTableName(&entity.Site{})
	assignmentTable := dao.GetTableName(&entity.SiteAdmin{})
	var sites []entity.Site
	dao.DB().Model(&entity.Site{}).
		Joins("JOIN "+assignmentTable+" ON "+assignmentTable+".site_id = "+siteTable+".id").
		Where(assignmentTable+".user_id = ?", userID).
		Order(siteTable + ".name ASC").
		Find(&sites)
	names := make([]string, 0, len(sites))
	for _, site := range sites {
		names = append(names, site.Name)
	}
	return names
}

func (dao *Dao) FindSiteAdminUserIDs(siteID uint) []uint {
	if siteID == 0 {
		return nil
	}
	var ids []uint
	dao.DB().Model(&entity.SiteAdmin{}).Where("site_id = ?", siteID).
		Order("user_id ASC").Pluck("user_id", &ids)
	return ids
}

func (dao *Dao) FindSitesByIDs(ids []uint) []entity.Site {
	if len(ids) == 0 {
		return nil
	}
	var sites []entity.Site
	dao.DB().Where("id IN ?", ids).Order("name ASC").Find(&sites)
	return sites
}

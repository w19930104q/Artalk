package entity

import "gorm.io/gorm"

// ImageUpload records one unique image a user has uploaded inside a site.
//
// The same content (identified by its SHA-256 digest) uploaded again by the
// same user on the same site reuses the record, so repeated uploads never
// consume the daily quota. The unique index is also the cross-process
// guarantee that concurrent uploads cannot create duplicate quota records.
type ImageUpload struct {
	gorm.Model

	SiteName string `gorm:"uniqueIndex:idx_image_uploads_dedup;index:idx_image_uploads_owner;size:255"` // 站点
	UserID   uint   `gorm:"uniqueIndex:idx_image_uploads_dedup;index:idx_image_uploads_owner"`          // 上传用户
	Hash     string `gorm:"uniqueIndex:idx_image_uploads_dedup;size:64"`                                // 图片内容 SHA-256
	FileName string `gorm:"size:255"`                                                                   // 存储文件名

	// The unique index on (site_name, user_id, hash) is the cross-process
	// guarantee that identical content never occupies the quota twice and that
	// concurrent uploads cannot create duplicate quota records.
}

func (u ImageUpload) IsEmpty() bool {
	return u.ID == 0
}

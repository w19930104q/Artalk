package entity

// ImageUploadLock is a per-(site, user) row that quota transactions lock to
// serialize concurrent uploads across processes. It holds no business data;
// a SELECT ... FOR UPDATE on the matching row is enough to make client/server
// databases (MySQL, PostgreSQL, SQL Server) order check-and-insert sequences.
// SQLite ignores row locks but allows only one writer at a time anyway.
type ImageUploadLock struct {
	ID       uint   `gorm:"primarykey"`
	SiteName string `gorm:"uniqueIndex:idx_image_upload_locks_owner;size:255"`
	UserID   uint   `gorm:"uniqueIndex:idx_image_upload_locks_owner"`
}

// TableName keeps the lock table next to the image upload records table.
func (ImageUploadLock) TableName() string {
	return "atk_image_upload_locks"
}

package dal

import (
	"context"
	_ "embed"
	"errors"

	"forgeturl-server/dal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

//go:embed gensql/public_profile.sql
var profileSchema string

// Content is a JSON document made solely from user-entered public fields.
// Accounts and bookmarks are never serialized into a profile.
type Profile struct {
	UID       int64  `gorm:"primaryKey;autoIncrement:false"`
	Handle    string `gorm:"uniqueIndex"`
	Content   string
	Published bool
	Revision  int64
}

func (Profile) TableName() string { return "public_profile" }

var ErrStaleProfile = errors.New("profile changed")

type ProfileStore struct{ DB *gorm.DB }

func Profiles() ProfileStore { return ProfileStore{db} }

func (s ProfileStore) ByOwner(ctx context.Context, uid int64) (Profile, error) {
	var p Profile
	err := s.DB.WithContext(ctx).Where("uid = ?", uid).Take(&p).Error
	return p, err
}

func (s ProfileStore) Public(ctx context.Context, handle string) (Profile, error) {
	var p Profile
	active := s.DB.Model(&model.User{}).Select("id").Where("status = 0")
	err := s.DB.WithContext(ctx).Select("handle", "content").
		Where("handle = ? AND published = ? AND uid IN (?)", handle, true, active).Take(&p).Error
	return p, err
}

// Serialize writes per owner, including the first publish. The unique handle
// constraint arbitrates between owners. Never upsert on a duplicate handle.
func (s ProfileStore) Save(ctx context.Context, p Profile, hide bool) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var owner model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
			Where("id = ? AND status = 0", p.UID).Take(&owner).Error; err != nil {
			return err
		}
		if !hide && p.Revision == 0 {
			var count int64
			if err := tx.Model(&Profile{}).Where("uid = ?", p.UID).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return ErrStaleProfile
			}
			p.Revision = 1
			return tx.Create(&p).Error
		}
		changes := map[string]any{"published": !hide, "revision": p.Revision + 1}
		if !hide {
			changes["handle"], changes["content"] = p.Handle, p.Content
		}
		result := tx.Model(&Profile{}).Where("uid = ? AND revision = ?", p.UID, p.Revision).Updates(changes)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrStaleProfile
		}
		return nil
	})
}

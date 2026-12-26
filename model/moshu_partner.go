package model

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	PartnerPending  = "pending"
	PartnerActive   = "active"
	PartnerRejected = "rejected"
	PartnerDisabled = "disabled"
)

var (
	ErrPartnerConflict  = errors.New("partner already exists or state changed")
	ErrPartnerForbidden = errors.New("partner access denied")
	ErrPartnerInvalid   = errors.New("invalid partner parameters")
)

type MoshuPartner struct {
	Rates         []PartnerRate  `gorm:"-" json:"rates,omitempty"`
	States        []PartnerState `gorm:"-" json:"states,omitempty"`
	ID            int            `json:"id" gorm:"primaryKey"`
	UserID        int            `json:"user_id" gorm:"not null;uniqueIndex"`
	Kind          string         `json:"kind" gorm:"size:16;not null"`
	Status        string         `json:"status" gorm:"size:16;not null;default:pending"`
	CommissionBPS int            `json:"commission_bps" gorm:"column:commission_bps;not null;default:0"`
	ReviewerID    *int           `json:"reviewer_id,omitempty"`
	ReviewedAt    *int64         `json:"reviewed_at,omitempty"`
	CreatedAt     int64          `json:"created_at"`
	UpdatedAt     int64          `json:"updated_at"`
}

func ApplyMoshuPartner(userID int, kind string) error {
	if kind != "individual" && kind != "enterprise" {
		return ErrPartnerInvalid
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id", "aff_code").Where("id = ? AND status = ?", userID, common.UserStatusEnabled).Take(&user).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&MoshuPartner{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrPartnerConflict
		}
		// Older accounts may not have received an invitation code at signup.
		if user.AffCode == "" {
			if err := tx.Model(&user).UpdateColumn("aff_code", common.GetRandomString(8)).Error; err != nil {
				return err
			}
		}
		return tx.Create(&MoshuPartner{UserID: userID, Kind: kind, Status: PartnerPending}).Error
	})
}

func MoshuPartnerForUser(userID int) (*MoshuPartner, error) {
	var p MoshuPartner
	err := DB.Where("user_id = ?", userID).Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	items := []MoshuPartner{p}
	if err := partnerRateView(items); err != nil {
		return nil, err
	}
	return &items[0], nil
}

func MoshuPartnerReferral(userID int) (string, int, error) {
	active := DB.Model(&MoshuPartner{}).Select("user_id").Where("user_id = ? AND status = ?", userID, PartnerActive)
	var user User
	err := DB.Select("aff_code", "aff_count").Where("id IN (?) AND status = ?", active, common.UserStatusEnabled).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && user.AffCode == "") {
		return "", 0, ErrPartnerForbidden
	}
	return user.AffCode, user.AffCount, err
}

func ListMoshuPartners(page *common.PageInfo) error {
	var total int64
	var items []MoshuPartner
	if err := DB.Model(&MoshuPartner{}).Count(&total).Error; err != nil {
		return err
	}
	if err := DB.Order("id DESC").Limit(page.GetPageSize()).Offset(page.GetStartIdx()).Find(&items).Error; err != nil {
		return err
	}
	if err := partnerRateView(items); err != nil {
		return err
	}
	page.SetTotal(int(total))
	page.SetItems(items)
	return nil
}

func ManageMoshuPartner(actorID, id int, action string, bps *int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var actor User
		err := lockForUpdate(tx).Select("role", "status").Where("id = ?", actorID).Take(&actor).Error
		if err != nil {
			return err
		}
		if actor.Status != common.UserStatusEnabled || actor.Role < common.RoleAdminUser {
			return ErrPartnerForbidden
		}
		if action == "commission" {
			if err := requirePartnerCash(tx); err != nil {
				return err
			}
		}
		var p MoshuPartner
		if err := lockForUpdate(tx).Where("id = ?", id).Take(&p).Error; err != nil {
			return err
		}
		if p.UserID == actorID {
			return ErrPartnerForbidden
		}
		changes := map[string]any{}
		now := time.Now().In(financeZone)
		switch action {
		case "approve", "reject":
			if p.Status != PartnerPending {
				return ErrPartnerConflict
			}
			changes["status"] = PartnerActive
			if action == "reject" {
				changes["status"] = PartnerRejected
			}
			changes["reviewer_id"] = actorID
			changes["reviewed_at"] = now.Unix()
		case "enable":
			if p.Status != PartnerDisabled {
				return ErrPartnerConflict
			}
			changes["status"] = PartnerActive
		case "disable":
			if p.Status != PartnerActive {
				return ErrPartnerConflict
			}
			changes["status"] = PartnerDisabled
		case "commission":
			if bps == nil || *bps < 0 || *bps > 10000 {
				return ErrPartnerInvalid
			}
			if p.Status != PartnerActive {
				return ErrPartnerConflict
			}
			var last PartnerRate
			err := tx.Where("partner_id = ?", id).Order("effective_at DESC").Take(&last).Error
			effective := now.Unix()
			if err == nil {
				if last.EffectiveAt > effective || last.BPS == *bps {
					return ErrPartnerConflict
				}
				effective = time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, financeZone).Unix()
			} else if errors.Is(err, gorm.ErrRecordNotFound) {
				// Existing accounts without a timeline start here, never at their historical approval.
				var count int64
				if err := tx.Model(&PartnerState{}).Where("partner_id = ?", id).Count(&count).Error; err != nil {
					return err
				}
				if count == 0 {
					if err := tx.Create(&PartnerState{PartnerID: id, Status: p.Status, EffectiveAt: effective, ActorID: actorID}).Error; err != nil {
						return err
					}
				}
				if err := tx.Model(&p).Update("commission_bps", *bps).Error; err != nil {
					return err
				}
			} else {
				return err
			}
			return tx.Create(&PartnerRate{PartnerID: id, EffectiveAt: effective, BPS: *bps, ActorID: actorID}).Error
		default:
			return ErrPartnerInvalid
		}
		if err := tx.Create(&PartnerState{PartnerID: id, EffectiveAt: now.Unix(), Status: changes["status"].(string), ActorID: actorID}).Error; err != nil {
			return err
		}
		result := tx.Model(&p).Where("status = ?", p.Status).Updates(changes)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrPartnerConflict
		}
		return nil
	})
}

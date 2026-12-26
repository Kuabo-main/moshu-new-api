package model

import (
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Append only. A rate is fixed for its effective month after the initial activation.
type PartnerRate struct {
	ID          int   `gorm:"primaryKey" json:"id"`
	PartnerID   int   `gorm:"not null;uniqueIndex:idx_partner_rate_time" json:"partner_id"`
	EffectiveAt int64 `gorm:"not null;uniqueIndex:idx_partner_rate_time" json:"effective_at"`
	BPS         int   `gorm:"column:bps;not null" json:"bps"`
	ActorID     int   `json:"actor_id"`
	CreatedAt   int64 `json:"created_at"`
}
type PartnerState struct {
	ID          int    `gorm:"primaryKey" json:"id"`
	PartnerID   int    `gorm:"not null;index:idx_partner_state_time" json:"partner_id"`
	EffectiveAt int64  `gorm:"not null;index:idx_partner_state_time" json:"effective_at"`
	Status      string `gorm:"size:16;not null" json:"status"`
	ActorID     int    `json:"actor_id"`
}
type PartnerCashControl struct {
	ID      int  `gorm:"primaryKey;autoIncrement:false"`
	Enabled bool `gorm:"not null"`
}

func PartnerCashEnabled(tx *gorm.DB) (bool, error) {
	var gate PartnerCashControl
	err := tx.Where("id = ?", 1).Take(&gate).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return gate.Enabled, err
}

func requirePartnerCash(tx *gorm.DB) error {
	enabled, err := PartnerCashEnabled(lockForUpdate(tx))
	if err != nil {
		return err
	}
	if !enabled {
		return ErrPartnerForbidden
	}
	return nil
}

func SetPartnerCash(actor int, enabled bool) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var u User
		if err := lockForUpdate(tx).Select("role", "status").Where("id = ?", actor).Take(&u).Error; err != nil {
			return err
		}
		if u.Status != common.UserStatusEnabled || u.Role < common.RoleAdminUser {
			return ErrPartnerForbidden
		}
		var gate PartnerCashControl
		err := lockForUpdate(tx).Where("id = ?", 1).Take(&gate).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			if !enabled {
				return ErrPartnerConflict
			}
			if err := tx.Create(&PartnerCashControl{ID: 1, Enabled: true}).Error; err != nil {
				return err
			}
		case err != nil:
			return err
		case gate.Enabled == enabled:
			return ErrPartnerConflict
		default:
			if err := financeUpdate(tx.Model(&gate).Where("enabled = ?", !enabled).Update("enabled", enabled)); err != nil {
				return err
			}
		}
		action := "cash.disable"
		if enabled {
			action = "cash.enable"
		}
		return tx.Create(&MoshuPartnerFinanceEvent{ActorID: actor, Action: action}).Error
	})
}

// Intervals are inclusive Unix seconds in the statement month. A gap must be
// split into separate amounts; the operator attests to the underlying receipts.
type PartnerUsageInterval struct {
	From    int64 `json:"from"`
	Through int64 `json:"through"`
	NetFen  int64 `json:"net_fen"`
}

func hasPartnerEvidence(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

func (c *MoshuPartnerCommission) verifyStatement(tx *gorm.DB) error {
	if !c.RefundsVerified || !hasPartnerEvidence(c.Basis) || !partnerVoucher.MatchString(c.StatementID) || !hasPartnerEvidence(c.StatementID) {
		return ErrPartnerInvalid
	}
	start, err := time.ParseInLocation("2006-01", c.Period, financeZone)
	if err != nil {
		return ErrPartnerInvalid
	}
	var lines []PartnerUsageInterval
	if common.UnmarshalJsonStr(c.Intervals, &lines) != nil || len(lines) == 0 {
		return ErrPartnerInvalid
	}
	var link MoshuPartnerCustomer
	if err := tx.Where("partner_id = ? AND customer_id = ?", c.PartnerID, c.CustomerID).Take(&link).Error; err != nil {
		return err
	}
	end := start.AddDate(0, 1, 0).Unix()
	var rate PartnerRate
	if err := tx.Where("partner_id = ? AND effective_at < ?", c.PartnerID, end).Order("effective_at DESC").Take(&rate).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrPartnerInvalid
		}
		return err
	}
	if rate.BPS < 1 || rate.BPS > 10000 {
		return ErrPartnerInvalid
	}
	var states []PartnerState
	if err := tx.Where("partner_id = ? AND effective_at < ?", c.PartnerID, end).Order("effective_at, id").Find(&states).Error; err != nil {
		return err
	}
	earliest := max(start.Unix(), rate.EffectiveAt, link.BoundAt)
	latest := min(end-1, common.GetTimestamp())
	var sum int64
	active := false
	i := 0
	for _, line := range lines {
		if line.From < earliest || line.Through < line.From || line.Through > latest || line.NetFen <= 0 || line.NetFen > maxPartnerFen-sum {
			return ErrPartnerInvalid
		}
		for i < len(states) && states[i].EffectiveAt <= line.From {
			active = states[i].Status == PartnerActive
			i++
		}
		if !active || i < len(states) && states[i].EffectiveAt <= line.Through {
			return ErrPartnerInvalid
		}
		sum += line.NetFen
		earliest = line.Through + 1
	}
	net := c.VerifiedNetFen
	if c.ReversalOf != nil {
		net = -net
	}
	if sum != net {
		return ErrPartnerInvalid
	}
	if c.ID == 0 && c.ReversalOf == nil {
		c.CommissionBPS = rate.BPS
	}
	if c.CommissionBPS != rate.BPS {
		return ErrPartnerConflict
	}
	return nil
}

func (c *MoshuPartnerCommission) settlementReady(tx *gorm.DB) error {
	if c.CreatedBy <= 0 || c.ReviewerID == nil || *c.ReviewerID == c.CreatedBy || c.ReviewedAt == nil {
		return ErrPartnerConflict
	}
	if err := c.verifyStatement(tx); err != nil {
		return err
	}
	bps := int64(c.CommissionBPS)
	net := c.VerifiedNetFen
	if c.ReversalOf != nil {
		net = -net
	}
	expected := net/10000*bps + (net%10000*bps+5000)/10000
	if c.ReversalOf != nil {
		expected = -expected
	}
	if expected == 0 || expected != c.AmountFen {
		return ErrPartnerConflict
	}
	return nil
}

func partnerRateView(items []MoshuPartner) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int, len(items))
	positions := make(map[int]int, len(items))
	for i, p := range items {
		ids[i] = p.ID
		positions[p.ID] = i
		items[i].CommissionBPS = 0
	}
	var rates []PartnerRate
	if err := DB.Where("partner_id IN ?", ids).Order("effective_at, id").Find(&rates).Error; err != nil {
		return err
	}
	now := common.GetTimestamp()
	for _, r := range rates {
		p := &items[positions[r.PartnerID]]
		p.Rates = append(p.Rates, r)
		if r.EffectiveAt <= now {
			p.CommissionBPS = r.BPS
		}
	}
	var states []PartnerState
	if err := DB.Where("partner_id IN ?", ids).Order("effective_at, id").Find(&states).Error; err != nil {
		return err
	}
	for _, s := range states {
		p := &items[positions[s.PartnerID]]
		p.States = append(p.States, s)
	}
	return nil
}

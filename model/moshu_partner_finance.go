package model

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	maxPartnerFen   int64 = 1<<53 - 1
	partnerCurrency       = "CNY"
)

var financeZone = time.FixedZone("UTC+08:00", 8*3600)
var partnerVoucher = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._/-]{0,63}$`)

type MoshuPartnerCommission struct {
	StatementID     string `json:"statement_id,omitempty" gorm:"column:statement_id;size:64"`
	Intervals       string `json:"intervals,omitempty" gorm:"type:text"`
	ID              int    `json:"id" gorm:"primaryKey"`
	PartnerID       int    `json:"partner_id" gorm:"not null;index:idx_commission_period,priority:1"`
	CustomerID      int    `json:"customer_id" gorm:"not null;index"`
	Period          string `json:"period" gorm:"size:7;not null;index:idx_commission_period,priority:3"`
	Currency        string `json:"currency" gorm:"size:3;not null"`
	VerifiedNetFen  int64  `json:"verified_net_fen" gorm:"not null"`
	CommissionBPS   int    `json:"commission_bps" gorm:"column:commission_bps;not null"`
	AmountFen       int64  `json:"amount_fen" gorm:"not null"`
	RefundsVerified bool   `json:"refunds_verified" gorm:"not null"`
	Basis           string `json:"basis,omitempty" gorm:"type:text;not null"`
	Status          string `json:"status" gorm:"size:16;not null;index:idx_commission_period,priority:2"`
	// A rejected or fully reversed entry frees this slot without erasing its history.
	EntryKey     *string `json:"-" gorm:"size:96;uniqueIndex"`
	ReversalOf   *int    `json:"reversal_of,omitempty" gorm:"index"`
	SettlementID *int    `json:"settlement_id,omitempty" gorm:"index"`
	CreatedBy    int     `json:"created_by,omitempty"`
	ReviewerID   *int    `json:"reviewer_id,omitempty"`
	ReviewedAt   *int64  `json:"reviewed_at,omitempty"`
	CreatedAt    int64   `json:"created_at"`
	UpdatedAt    int64   `json:"updated_at"`
}

type MoshuPartnerSettlement struct {
	ID         int     `json:"id" gorm:"primaryKey"`
	PartnerID  int     `json:"partner_id" gorm:"not null;index:idx_settlement_period,priority:1"`
	Period     string  `json:"period" gorm:"size:7;not null;index:idx_settlement_period,priority:2"`
	Currency   string  `json:"currency" gorm:"size:3;not null"`
	AmountFen  int64   `json:"amount_fen" gorm:"not null"`
	Status     string  `json:"status" gorm:"size:16;not null"`
	ActiveKey  *string `json:"-" gorm:"size:64;uniqueIndex"`
	AppliedAt  int64   `json:"applied_at" gorm:"autoCreateTime"`
	ReviewerID *int    `json:"reviewer_id,omitempty"`
	ReviewedAt *int64  `json:"reviewed_at,omitempty"`
	PaidAt     *int64  `json:"paid_at,omitempty"`
	PaidBy     *int    `json:"paid_by,omitempty"`
	Voucher    *string `json:"voucher,omitempty" gorm:"size:64;uniqueIndex"`
}

// Stored in the primary database so failed audit writes roll back the cash transition.
type MoshuPartnerFinanceEvent struct {
	ID           int    `json:"id" gorm:"primaryKey"`
	PartnerID    int    `json:"partner_id" gorm:"index;not null"`
	CommissionID int    `json:"commission_id" gorm:"index"`
	SettlementID int    `json:"settlement_id" gorm:"index"`
	ActorID      int    `json:"actor_id"`
	Action       string `json:"action" gorm:"size:40;not null"`
	CreatedAt    int64  `json:"created_at"`
}

type PartnerCommissionInput struct {
	StatementID     string                 `json:"statement_id"`
	Intervals       []PartnerUsageInterval `json:"intervals"`
	CustomerID      int                    `json:"customer_id"`
	Period          string                 `json:"period"`
	Currency        string                 `json:"currency"`
	VerifiedNetFen  int64                  `json:"verified_net_fen"`
	RefundsVerified bool                   `json:"refunds_verified"`
	Basis           string                 `json:"basis"`
}

type partnerLedger struct {
	tx      *gorm.DB
	actor   int
	partner MoshuPartner
}

// Always lock the actor, then the partner, before reading the month's balance.
func partnerFinanceTx(ctx context.Context, actor, partnerID int, admin bool, fn func(partnerLedger) error) error {
	if actor <= 0 || (admin && partnerID <= 0) {
		return ErrPartnerForbidden
	}
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id", "role", "status").Where("id = ?", actor).Take(&user).Error; err != nil {
			return err
		}
		if user.Status != common.UserStatusEnabled || (admin && user.Role < common.RoleAdminUser) {
			return ErrPartnerForbidden
		}
		if err := requirePartnerCash(tx); err != nil {
			return err
		}
		q := lockForUpdate(tx)
		if admin {
			q = q.Where("id = ?", partnerID)
		} else {
			q = q.Where("user_id = ?", actor)
		}
		var p MoshuPartner
		if err := q.Take(&p).Error; err != nil {
			return err
		}
		if (admin && actor == p.UserID) || (p.Status != PartnerActive && p.Status != PartnerDisabled) {
			return ErrPartnerForbidden
		}
		return fn(partnerLedger{tx: tx, actor: actor, partner: p})
	})
}

func (l partnerLedger) event(action string, commission, settlement int) error {
	return l.tx.Create(&MoshuPartnerFinanceEvent{PartnerID: l.partner.ID, ActorID: l.actor, CommissionID: commission, SettlementID: settlement, Action: action}).Error
}

func financeUpdate(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrPartnerConflict
	}
	return nil
}

func (l partnerLedger) enter(c *MoshuPartnerCommission, key string) error {
	c.Basis = strings.TrimSpace(c.Basis)
	if !hasPartnerEvidence(c.Basis) || utf8.RuneCountInString(c.Basis) > 1000 {
		return ErrPartnerInvalid
	}
	var count int64
	if err := l.tx.Model(&MoshuPartnerCommission{}).Where("entry_key = ?", key).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return ErrPartnerConflict
	}
	c.EntryKey = &key
	c.CreatedBy = l.actor
	c.Status = "pending"
	if err := l.tx.Create(c).Error; err != nil {
		return err
	}
	if c.ReversalOf != nil {
		return l.event("commission.reverse", c.ID, 0)
	}
	return l.event("commission.submit", c.ID, 0)
}

func EnterPartnerCommission(ctx context.Context, actor, partnerID int, in PartnerCommissionInput) (MoshuPartnerCommission, error) {
	var c MoshuPartnerCommission
	start, err := time.ParseInLocation("2006-01", in.Period, financeZone)
	if err != nil || start.After(time.Now()) || in.CustomerID <= 0 || !in.RefundsVerified || in.Currency != partnerCurrency || in.VerifiedNetFen <= 0 || in.VerifiedNetFen > maxPartnerFen {
		return c, ErrPartnerInvalid
	}
	err = partnerFinanceTx(ctx, actor, partnerID, true, func(l partnerLedger) error {
		if l.partner.Status != PartnerActive || l.partner.ReviewedAt == nil {
			return ErrPartnerForbidden
		}
		var link MoshuPartnerCustomer
		if err := l.tx.Where("partner_id = ? AND customer_id = ?", partnerID, in.CustomerID).Take(&link).Error; err != nil {
			return err
		}
		if link.BoundAt < *l.partner.ReviewedAt || link.BoundAt >= start.AddDate(0, 1, 0).Unix() || link.BoundAt > common.GetTimestamp() {
			return ErrPartnerInvalid
		}
		encoded, err := common.Marshal(in.Intervals)
		if err != nil {
			return err
		}
		c = MoshuPartnerCommission{PartnerID: partnerID, CustomerID: in.CustomerID, Period: in.Period, Currency: partnerCurrency, VerifiedNetFen: in.VerifiedNetFen, RefundsVerified: in.RefundsVerified, Basis: in.Basis, StatementID: strings.ToUpper(strings.TrimSpace(in.StatementID)), Intervals: string(encoded)}
		if err := c.verifyStatement(l.tx); err != nil {
			return err
		}
		bps := int64(c.CommissionBPS)
		if bps < 1 || bps > 10000 {
			return ErrPartnerInvalid
		}
		// Round half up once per customer-month. Split before multiplying to avoid int64 overflow.
		net := in.VerifiedNetFen
		amount := net/10000*bps + (net%10000*bps+5000)/10000
		if amount == 0 {
			return ErrPartnerInvalid
		}
		c.AmountFen = amount
		return l.enter(&c, fmt.Sprintf("earn/%d/%d/%s", partnerID, in.CustomerID, in.Period))
	})
	return c, err
}

func (l partnerLedger) commission(id int) (MoshuPartnerCommission, error) {
	var c MoshuPartnerCommission
	err := lockForUpdate(l.tx).Where("partner_id = ? AND id = ?", l.partner.ID, id).Take(&c).Error
	return c, err
}

func ReversePartnerCommission(ctx context.Context, actor, partnerID, id int, basis string) (MoshuPartnerCommission, error) {
	var reversal MoshuPartnerCommission
	err := partnerFinanceTx(ctx, actor, partnerID, true, func(l partnerLedger) error {
		c, err := l.commission(id)
		if err != nil {
			return err
		}
		if c.ReversalOf != nil || (c.Status != "available" && c.Status != "paid") {
			return ErrPartnerConflict
		}
		if err := c.settlementReady(l.tx); err != nil {
			return err
		}
		if c.Status == "available" {
			if err := financeUpdate(l.tx.Model(&c).Where("status = ?", "available").Update("status", "held")); err != nil {
				return err
			}
		}
		reversal = MoshuPartnerCommission{PartnerID: partnerID, CustomerID: c.CustomerID, Period: c.Period, Currency: c.Currency, VerifiedNetFen: -c.VerifiedNetFen, RefundsVerified: c.RefundsVerified, CommissionBPS: c.CommissionBPS, AmountFen: -c.AmountFen, Basis: basis, StatementID: c.StatementID, Intervals: c.Intervals, ReversalOf: &c.ID}
		return l.enter(&reversal, fmt.Sprintf("reverse/%d", id))
	})
	return reversal, err
}

func ReviewPartnerCommission(ctx context.Context, actor, partnerID, id int, decision string) error {
	if decision != "approve" && decision != "reject" {
		return ErrPartnerInvalid
	}
	return partnerFinanceTx(ctx, actor, partnerID, true, func(l partnerLedger) error {
		c, err := l.commission(id)
		if err != nil {
			return err
		}
		if c.CreatedBy == actor {
			return ErrPartnerForbidden
		}
		if c.Status != "pending" {
			return ErrPartnerConflict
		}
		approve := decision == "approve"
		if approve {
			if c.CreatedBy <= 0 {
				return ErrPartnerInvalid
			}
			if err := c.verifyStatement(l.tx); err != nil {
				return err
			}
		}
		changes := map[string]any{"reviewer_id": actor, "reviewed_at": common.GetTimestamp(), "status": "available"}
		if !approve {
			changes["status"] = "rejected"
			changes["entry_key"] = nil
		}
		if c.ReversalOf == nil {
			if approve && l.partner.Status != PartnerActive {
				return ErrPartnerForbidden
			}
		} else {
			original, err := l.commission(*c.ReversalOf)
			if err != nil {
				return err
			}
			if original.Status != "held" && original.Status != "paid" {
				return ErrPartnerConflict
			}
			update := map[string]any{}
			if approve {
				update["entry_key"] = nil
				if original.Status == "held" {
					update["status"] = "reversed"
					changes["status"] = "offset"
				}
				// A paid original remains paid. The negative entry offsets the next application.
			} else if original.Status == "held" {
				update["status"] = "available"
			}
			if len(update) > 0 {
				if err := financeUpdate(l.tx.Model(&original).Where("status = ?", original.Status).Updates(update)); err != nil {
					return err
				}
			}
		}
		if err := financeUpdate(l.tx.Model(&c).Where("status = ?", "pending").Updates(changes)); err != nil {
			return err
		}
		return l.event("commission."+decision, c.ID, 0)
	})
}

// Include all outstanding paid reversals, regardless of the requested month.
func settlementEntries(tx *gorm.DB, partnerID int, period string) ([]MoshuPartnerCommission, decimal.Decimal, error) {
	var entries []MoshuPartnerCommission
	err := tx.Where("partner_id = ? AND currency = ? AND status = ? AND settlement_id IS NULL", partnerID, partnerCurrency, "available").Where("(period = ? OR amount_fen < 0)", period).Find(&entries).Error
	if err != nil {
		return nil, decimal.Zero, err
	}
	sum := decimal.Zero
	for _, c := range entries {
		if err := c.settlementReady(tx.Session(&gorm.Session{NewDB: true})); err != nil {
			return nil, decimal.Zero, err
		}
		sum = sum.Add(decimal.NewFromInt(c.AmountFen))
	}
	return entries, sum, nil
}

func ApplyPartnerSettlement(ctx context.Context, actor int, period, currency string, amount int64) (MoshuPartnerSettlement, error) {
	var s MoshuPartnerSettlement
	if _, err := time.Parse("2006-01", period); err != nil || amount <= 0 || amount > maxPartnerFen || currency != partnerCurrency {
		return s, ErrPartnerInvalid
	}
	err := partnerFinanceTx(ctx, actor, 0, false, func(l partnerLedger) error {
		if l.partner.Status != PartnerActive {
			return ErrPartnerForbidden
		}
		key := fmt.Sprintf("settle/%d", l.partner.ID)
		var count int64
		if err := l.tx.Model(&MoshuPartnerSettlement{}).Where("active_key = ?", key).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrPartnerConflict
		}
		entries, sum, err := settlementEntries(lockForUpdate(l.tx), l.partner.ID, period)
		if err != nil {
			return err
		}
		if !sum.Equal(decimal.NewFromInt(amount)) {
			return ErrPartnerConflict
		}
		s = MoshuPartnerSettlement{PartnerID: l.partner.ID, Period: period, Currency: currency, AmountFen: amount, ActiveKey: &key, Status: "pending"}
		if err := l.tx.Create(&s).Error; err != nil {
			return err
		}
		for len(entries) > 0 {
			batch := entries[:min(100, len(entries))]
			ids := make([]int, len(batch))
			events := make([]MoshuPartnerFinanceEvent, len(batch))
			for i, c := range batch {
				ids[i] = c.ID
				events[i] = MoshuPartnerFinanceEvent{PartnerID: l.partner.ID, ActorID: actor, CommissionID: c.ID, SettlementID: s.ID, Action: "commission.reserve"}
			}
			result := l.tx.Model(&MoshuPartnerCommission{}).Where("partner_id = ? AND id IN ? AND status = ? AND settlement_id IS NULL", l.partner.ID, ids, "available").Updates(map[string]any{"status": "reserved", "settlement_id": s.ID})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(len(ids)) {
				return ErrPartnerConflict
			}
			if err := l.tx.Create(&events).Error; err != nil {
				return err
			}
			entries = entries[len(batch):]
		}
		return l.event("settlement.apply", 0, s.ID)
	})
	return s, err
}

func ManagePartnerSettlement(ctx context.Context, actor, partnerID, id int, action, voucher string) error {
	voucher = strings.ToUpper(strings.TrimSpace(voucher))
	if action == "pay" && !partnerVoucher.MatchString(voucher) {
		return ErrPartnerInvalid
	}
	if action != "pay" && voucher != "" {
		return ErrPartnerInvalid
	}
	return partnerFinanceTx(ctx, actor, partnerID, true, func(l partnerLedger) error {
		var s MoshuPartnerSettlement
		if err := lockForUpdate(l.tx).Where("id = ? AND partner_id = ?", id, partnerID).Take(&s).Error; err != nil {
			return err
		}
		changes := map[string]any{}
		now := common.GetTimestamp()
		switch action {
		case "approve", "reject":
			if s.Status != "pending" && !(action == "reject" && s.Status == "approved") {
				return ErrPartnerConflict
			}
			if s.Status == "pending" {
				changes["reviewer_id"] = actor
				changes["reviewed_at"] = now
			}
			changes["status"] = "approved"
			if action == "reject" {
				changes["status"] = "rejected"
				changes["active_key"] = nil
			}
		case "pay":
			if s.Status != "approved" {
				return ErrPartnerConflict
			}
			var count int64
			if err := l.tx.Model(&MoshuPartnerSettlement{}).Where("voucher = ?", voucher).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return ErrPartnerConflict
			}
			changes = map[string]any{"status": "paid", "paid_at": now, "paid_by": actor, "voucher": voucher, "active_key": nil}
		default:
			return ErrPartnerInvalid
		}
		if action != "reject" {
			var debt int64
			if err := l.tx.Model(&MoshuPartnerCommission{}).Where("partner_id = ? AND status = ? AND amount_fen < 0", partnerID, "available").Count(&debt).Error; err != nil {
				return err
			}
			if debt > 0 {
				return ErrPartnerConflict
			}
		}
		var reserved []MoshuPartnerCommission
		if err := lockForUpdate(l.tx).Where("partner_id = ? AND settlement_id = ? AND status = ? AND currency = ?", partnerID, id, "reserved", s.Currency).Find(&reserved).Error; err != nil {
			return err
		}
		sum := decimal.Zero
		for _, c := range reserved {
			if action != "reject" {
				if err := c.settlementReady(l.tx); err != nil {
					return err
				}
			}
			sum = sum.Add(decimal.NewFromInt(c.AmountFen))
		}
		if s.AmountFen <= 0 || !sum.Equal(decimal.NewFromInt(s.AmountFen)) {
			return ErrPartnerConflict
		}
		if err := financeUpdate(l.tx.Model(&s).Where("status = ?", s.Status).Updates(changes)); err != nil {
			return err
		}
		if action != "approve" {
			state := map[string]any{"status": "paid"}
			if action == "reject" {
				state = map[string]any{"status": "available", "settlement_id": nil}
			}
			result := l.tx.Model(&MoshuPartnerCommission{}).Where("partner_id = ? AND settlement_id = ? AND status = ?", partnerID, id, "reserved").Updates(state)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(len(reserved)) {
				return ErrPartnerConflict
			}
		}
		return l.event("settlement."+action, 0, s.ID)
	})
}

type PartnerFinanceQuery struct {
	PartnerID int
	Period    string
	Admin     bool
}

func (q PartnerFinanceQuery) scope(tx *gorm.DB) *gorm.DB {
	if q.PartnerID != 0 {
		tx = tx.Where("partner_id = ?", q.PartnerID)
	}
	if q.Period != "" {
		tx = tx.Where("period = ?", q.Period)
	}
	return tx
}

func (q PartnerFinanceQuery) Page(ctx context.Context, kind string, page *common.PageInfo) error {
	if !q.Admin && q.PartnerID <= 0 {
		return ErrPartnerForbidden
	}
	var dest any
	tx := DB.WithContext(ctx)
	switch kind {
	case "commissions":
		dest = &[]MoshuPartnerCommission{}
		if !q.Admin {
			tx = tx.Omit("basis", "statement_id", "intervals", "created_by", "reviewer_id")
		}
	case "settlements":
		dest = &[]MoshuPartnerSettlement{}
		if !q.Admin {
			tx = tx.Omit("voucher", "paid_by", "reviewer_id")
		}
	case "events":
		if !q.Admin {
			return ErrPartnerForbidden
		}
		if q.Period != "" {
			return ErrPartnerInvalid
		}
		dest = &[]MoshuPartnerFinanceEvent{}
	default:
		return ErrPartnerInvalid
	}
	tx = q.scope(tx.Model(dest))
	var count int64
	if err := tx.Count(&count).Error; err != nil {
		return err
	}
	if err := tx.Order("id DESC").Offset(page.GetStartIdx()).Limit(page.PageSize).Find(dest).Error; err != nil {
		return err
	}
	page.SetTotal(int(count))
	page.SetItems(dest)
	return nil
}

func (q PartnerFinanceQuery) Summary(ctx context.Context) (map[string]decimal.Decimal, error) {
	if !q.Admin && q.PartnerID <= 0 {
		return nil, ErrPartnerForbidden
	}
	out := map[string]decimal.Decimal{"pending": decimal.Zero, "available": decimal.Zero, "paid": decimal.Zero, "held": decimal.Zero, "reserved": decimal.Zero}
	rows, err := q.scope(DB.WithContext(ctx).Model(&MoshuPartnerCommission{})).Select("status,amount_fen").Where("currency = ? AND status IN ?", partnerCurrency, []string{"pending", "available", "paid", "held", "reserved"}).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var amount int64
		if err := rows.Scan(&status, &amount); err != nil {
			return nil, err
		}
		out[status] = out[status].Add(decimal.NewFromInt(amount))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if q.Period != "" && q.PartnerID > 0 {
		out["requestable"] = decimal.Zero
		var active int64
		pending := DB.Model(&MoshuPartnerSettlement{}).Select("partner_id").Where("active_key IS NOT NULL AND partner_id = ?", q.PartnerID)
		if err := DB.WithContext(ctx).Model(&MoshuPartner{}).Where("id = ? AND status = ? AND id NOT IN (?)", q.PartnerID, PartnerActive, pending).Count(&active).Error; err != nil {
			return nil, err
		}
		enabled, err := PartnerCashEnabled(DB.WithContext(ctx))
		if err != nil {
			return nil, err
		}
		if active > 0 && enabled {
			_, amount, err := settlementEntries(DB.WithContext(ctx), q.PartnerID, q.Period)
			if errors.Is(err, ErrPartnerInvalid) || errors.Is(err, ErrPartnerConflict) || errors.Is(err, gorm.ErrRecordNotFound) {
				return out, nil
			}
			if err != nil {
				return nil, err
			}
			if amount.IsPositive() && amount.LessThanOrEqual(decimal.NewFromInt(maxPartnerFen)) {
				out["requestable"] = amount
			}
		}
	}
	return out, nil
}

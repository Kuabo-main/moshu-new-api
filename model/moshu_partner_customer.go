package model

import (
	"context"
	"errors"
	"math"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Created only in the signup transaction. Approval and re-enabling never backfill invitations.
type MoshuPartnerCustomer struct {
	CustomerID int   `gorm:"primaryKey;autoIncrement:false;index:idx_partner_customer,priority:2" json:"customer_id"`
	PartnerID  int   `gorm:"not null;index:idx_partner_bound,priority:1;index:idx_partner_customer,priority:1" json:"partner_id"`
	BoundAt    int64 `gorm:"not null;index:idx_partner_bound,priority:2;index" json:"bound_at"`
}

func recordPartnerCustomer(tx *gorm.DB, customerID, inviterID int) error {
	if customerID == inviterID || inviterID < 1 {
		return ErrPartnerInvalid
	}
	var inviter User
	if err := lockForUpdate(tx).Select("id", "status").Where("id = ?", inviterID).Take(&inviter).Error; err != nil {
		return err
	}
	if inviter.Status != common.UserStatusEnabled {
		return nil
	}
	var partner MoshuPartner
	err := lockForUpdate(tx).Select("id", "status", "reviewed_at").Where("user_id = ?", inviterID).Take(&partner).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := common.GetTimestamp()
	if partner.Status != PartnerActive || partner.ReviewedAt == nil || *partner.ReviewedAt > now {
		return nil
	}
	return tx.Create(&MoshuPartnerCustomer{CustomerID: customerID, PartnerID: partner.ID, BoundAt: now}).Error
}

type PartnerReportFilter struct {
	PartnerID               int
	Search                  string
	From, Until             int64
	JoinedFrom, JoinedUntil int64
}

type PartnerActivity struct {
	// Money is a legacy float without a currency column. Never add different providers together.
	TopUps      map[string]decimal.Decimal `json:"top_up_money_by_provider"`
	CashRefunds *decimal.Decimal           `json:"cash_refunds"`
	Quota       decimal.Decimal            `json:"consumed_quota"`
	Refund      decimal.Decimal            `json:"refunded_quota"`
	Count       int64                      `json:"consume_count"`
	Last        int64                      `json:"last_consumed_at"`
}

type PartnerCustomerRow struct {
	MoshuPartnerCustomer
	PartnerActivity
}

type PartnerTotals struct {
	PartnerActivity
	Customers int64 `json:"customer_count"`
	New       int64 `json:"new_customer_count"`
	Paying    int64 `json:"paying_customer_count"`
}

func (f PartnerReportFilter) customers(ctx context.Context) *gorm.DB {
	q := DB.WithContext(ctx).Model(&MoshuPartnerCustomer{}).Where("bound_at < ?", f.Until)
	if f.PartnerID != 0 {
		q = q.Where("partner_id = ?", f.PartnerID)
	}
	if f.JoinedFrom != 0 {
		q = q.Where("bound_at >= ? AND bound_at < ?", f.JoinedFrom, f.JoinedUntil)
	}
	if f.Search != "" {
		if id, err := strconv.Atoi(f.Search); err == nil {
			q = q.Where("customer_id = ?", id)
		} else {
			q = q.Where("customer_id IN (?)", DB.Model(&User{}).Select("id").Where("username = ?", f.Search))
		}
	}
	return q
}

func (f PartnerReportFilter) CustomerPage(ctx context.Context, page *common.PageInfo) error {
	var count int64
	if err := f.customers(ctx).Count(&count).Error; err != nil {
		return err
	}
	var bindings []MoshuPartnerCustomer
	if err := f.customers(ctx).Order("customer_id DESC").Offset(page.GetStartIdx()).Limit(page.PageSize).Find(&bindings).Error; err != nil {
		return err
	}
	items, err := f.activity(ctx, bindings)
	if err != nil {
		return err
	}
	page.SetTotal(int(count))
	page.SetItems(items)
	return nil
}

// Read primary and log databases separately, even when both use the same engine.
func (f PartnerReportFilter) activity(ctx context.Context, bindings []MoshuPartnerCustomer) ([]PartnerCustomerRow, error) {
	result := make([]PartnerCustomerRow, len(bindings))
	if len(bindings) == 0 {
		return result, nil
	}
	earliest := bindings[0].BoundAt
	ids := make([]int, len(bindings))
	byID := make(map[int]*PartnerCustomerRow, len(bindings))
	for i, b := range bindings {
		earliest = min(earliest, b.BoundAt)
		ids[i] = b.CustomerID
		result[i].MoshuPartnerCustomer = b
		result[i].TopUps = make(map[string]decimal.Decimal)
		byID[b.CustomerID] = &result[i]
	}
	since := max(f.From, earliest)
	// amount=0 marks subscription mirrors. Internal balance transfers are not cash.
	rows, err := DB.WithContext(ctx).Model(&TopUp{}).Select("user_id, complete_time, payment_provider, money").
		Where("user_id IN ? AND status = ? AND amount > 0 AND money > 0", ids, common.TopUpStatusSuccess).
		Where("complete_time >= ? AND complete_time < ? AND payment_provider <> ? AND payment_method <> ?", since, f.Until, PaymentProviderBalance, PaymentMethodBalance).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var completed int64
		var provider string
		var money float64
		if err := rows.Scan(&id, &completed, &provider, &money); err != nil {
			return nil, err
		}
		row := byID[id]
		if completed < row.BoundAt {
			continue
		}
		if math.IsNaN(money) || math.IsInf(money, 0) {
			return nil, errors.New("invalid top-up money")
		}
		switch provider {
		case PaymentProviderStripe, PaymentProviderEpay, PaymentProviderCreem, PaymentProviderWaffo, PaymentProviderWaffoPancake:
		default:
			provider = "unknown"
		}
		row.TopUps[provider] = row.TopUps[provider].Add(decimal.NewFromFloat(money))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Enforce the individual attribution boundary without joining across databases.
	logs := LOG_DB.WithContext(ctx).Model(&Log{}).Where("user_id IN ? AND created_at >= ? AND created_at < ?", ids, since, f.Until).
		Where("type IN ? AND quota > 0", []int{LogTypeConsume, LogTypeRefund})
	for _, b := range bindings {
		if b.BoundAt > since {
			logs = logs.Where("(user_id <> ? OR created_at >= ?)", b.CustomerID, b.BoundAt)
		}
	}
	var groups []struct {
		UserID  int
		Type    int
		Total   decimal.Decimal
		Entries int64
		Latest  int64
	}
	err = logs.Select("user_id, type, SUM(quota) AS total, COUNT(*) AS entries, MAX(created_at) AS latest").Group("user_id, type").Scan(&groups).Error
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		row := byID[g.UserID]
		if g.Type == LogTypeRefund {
			row.Refund = g.Total
			continue
		}
		row.Quota = g.Total
		row.Count = g.Entries
		row.Last = g.Latest
	}
	return result, nil
}

func (t *PartnerTotals) add(row PartnerCustomerRow, from int64) {
	t.Customers++
	if row.BoundAt >= from {
		t.New++
	}
	if len(row.TopUps) > 0 {
		t.Paying++
	}
	for provider, v := range row.TopUps {
		t.TopUps[provider] = t.TopUps[provider].Add(v)
	}
	t.Quota = t.Quota.Add(row.Quota)
	t.Refund = t.Refund.Add(row.Refund)
	t.Count += row.Count
	t.Last = max(t.Last, row.Last)
}

// Keyset pagination keeps the working set and number of SQL parameters bounded.
func (f PartnerReportFilter) aggregate(ctx context.Context, customers *gorm.DB, add func(PartnerCustomerRow)) error {
	var bindings []MoshuPartnerCustomer
	return customers.FindInBatches(&bindings, 100, func(_ *gorm.DB, _ int) error {
		rows, err := f.activity(ctx, bindings)
		if err != nil {
			return err
		}
		for _, row := range rows {
			add(row)
		}
		return nil
	}).Error
}

func (f PartnerReportFilter) Totals(ctx context.Context) (PartnerTotals, error) {
	total := PartnerTotals{PartnerActivity: PartnerActivity{TopUps: make(map[string]decimal.Decimal)}}
	err := f.aggregate(ctx, f.customers(ctx), func(row PartnerCustomerRow) { total.add(row, f.From) })
	return total, err
}

type PartnerSummary struct {
	PartnerID int    `json:"partner_id"`
	Status    string `json:"status"`
	PartnerTotals
}

// Page partners first so partners with no qualifying customers are still represented.
func (f PartnerReportFilter) PartnerPage(ctx context.Context, page *common.PageInfo) error {
	q := DB.WithContext(ctx).Model(&MoshuPartner{})
	if f.PartnerID > 0 {
		q = q.Where("id = ?", f.PartnerID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return err
	}
	var partners []MoshuPartner
	if err := q.Select("id", "status").Order("id DESC").Limit(page.PageSize).Offset(page.GetStartIdx()).Find(&partners).Error; err != nil {
		return err
	}
	items := make([]PartnerSummary, len(partners))
	ids := make([]int, len(items))
	byID := make(map[int]*PartnerTotals, len(items))
	for i, p := range partners {
		items[i].PartnerID = p.ID
		items[i].Status = p.Status
		items[i].TopUps = make(map[string]decimal.Decimal)
		ids[i] = p.ID
		byID[p.ID] = &items[i].PartnerTotals
	}
	if len(ids) > 0 {
		customers := f.customers(ctx).Where("partner_id IN ?", ids)
		if err := f.aggregate(ctx, customers, func(row PartnerCustomerRow) { byID[row.PartnerID].add(row, f.From) }); err != nil {
			return err
		}
	}
	page.SetTotal(int(count))
	page.SetItems(items)
	return nil
}

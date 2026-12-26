package controller

import (
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// Financial writes accept only the fields defined for the selected operation.
func financeBody(c *gin.Context, fields map[string]any) bool {
	var input map[string]common.RawMessage
	if c.ContentType() != "application/json" || common.DecodeJsonBody(http.MaxBytesReader(c.Writer, c.Request.Body, 8192), &input) != nil || input == nil || len(input) != len(fields) {
		partnerError(c, model.ErrPartnerInvalid)
		return false
	}
	for name, dest := range fields {
		value, ok := input[name]
		if !ok || common.Unmarshal(value, dest) != nil {
			partnerError(c, model.ErrPartnerInvalid)
			return false
		}
	}
	return true
}

func financeAdminTarget(c *gin.Context) (int, int, bool) {
	if c.GetInt("role") < common.RoleAdminUser || c.GetInt("id") <= 0 {
		partnerError(c, model.ErrPartnerForbidden)
		return 0, 0, false
	}
	partnerID, err := strconv.Atoi(c.Param("partner_id"))
	if err != nil || partnerID <= 0 {
		partnerError(c, model.ErrPartnerInvalid)
		return 0, 0, false
	}
	if c.Param("action") == "" {
		return partnerID, 0, true
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		partnerError(c, model.ErrPartnerInvalid)
		return 0, 0, false
	}
	return partnerID, id, true
}

func EnterPartnerCommission(c *gin.Context) {
	partnerID, _, ok := financeAdminTarget(c)
	if !ok {
		return
	}
	var in model.PartnerCommissionInput
	if !financeBody(c, map[string]any{"period": &in.Period, "currency": &in.Currency, "customer_id": &in.CustomerID, "verified_net_fen": &in.VerifiedNetFen, "refunds_verified": &in.RefundsVerified, "statement_id": &in.StatementID, "intervals": &in.Intervals, "basis": &in.Basis}) {
		return
	}
	entry, err := model.EnterPartnerCommission(c.Request.Context(), c.GetInt("id"), partnerID, in)
	if err != nil {
		partnerError(c, err)
		return
	}
	common.ApiSuccess(c, entry)
}

func ManagePartnerCommission(c *gin.Context) {
	partnerID, id, ok := financeAdminTarget(c)
	if !ok {
		return
	}
	action := c.Param("action")
	if action == "reverse" {
		var basis string
		if !financeBody(c, map[string]any{"basis": &basis}) {
			return
		}
		entry, err := model.ReversePartnerCommission(c.Request.Context(), c.GetInt("id"), partnerID, id, basis)
		if err != nil {
			partnerError(c, err)
			return
		}
		common.ApiSuccess(c, entry)
		return
	}
	if !financeBody(c, nil) {
		return
	}
	if err := model.ReviewPartnerCommission(c.Request.Context(), c.GetInt("id"), partnerID, id, action); err != nil {
		partnerError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func ApplyPartnerSettlement(c *gin.Context) {
	var period, currency string
	var amount int64
	if !financeBody(c, map[string]any{"period": &period, "currency": &currency, "amount_fen": &amount}) {
		return
	}
	s, err := model.ApplyPartnerSettlement(c.Request.Context(), c.GetInt("id"), period, currency, amount)
	if err != nil {
		partnerError(c, err)
		return
	}
	common.ApiSuccess(c, s)
}

func ManagePartnerSettlement(c *gin.Context) {
	partnerID, id, ok := financeAdminTarget(c)
	if !ok {
		return
	}
	action := c.Param("action")
	var voucher string
	var fields map[string]any
	if action == "pay" {
		fields = map[string]any{"voucher": &voucher}
	}
	if !financeBody(c, fields) {
		return
	}
	if err := model.ManagePartnerSettlement(c.Request.Context(), c.GetInt("id"), partnerID, id, action, voucher); err != nil {
		partnerError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func PartnerFinanceList(kind string, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := model.PartnerFinanceQuery{Admin: admin, Period: c.Query("period")}
		if c.GetInt("id") <= 0 || (admin && c.GetInt("role") < common.RoleAdminUser) {
			partnerError(c, model.ErrPartnerForbidden)
			return
		}
		if q.Period != "" {
			if _, err := time.Parse("2006-01", q.Period); err != nil {
				partnerError(c, model.ErrPartnerInvalid)
				return
			}
		}
		if raw, ok := c.GetQuery("partner_id"); ok {
			if !admin {
				partnerError(c, model.ErrPartnerForbidden)
				return
			}
			id, err := strconv.Atoi(raw)
			if err != nil || id <= 0 {
				partnerError(c, model.ErrPartnerInvalid)
				return
			}
			q.PartnerID = id
		}
		if !admin {
			p, err := model.MoshuPartnerForUser(c.GetInt("id"))
			if err != nil {
				partnerError(c, err)
				return
			}
			if p == nil || (p.Status != model.PartnerActive && p.Status != model.PartnerDisabled) {
				partnerError(c, model.ErrPartnerForbidden)
				return
			}
			q.PartnerID = p.ID
		}
		if kind == "summary" {
			totals, err := q.Summary(c.Request.Context())
			if err != nil {
				partnerError(c, err)
				return
			}
			enabled, err := model.PartnerCashEnabled(model.DB.WithContext(c.Request.Context()))
			if err != nil {
				partnerError(c, err)
				return
			}
			common.ApiSuccess(c, gin.H{"cash_enabled": enabled, "currency": "CNY", "unit": "fen", "totals": totals})
			return
		}
		page, err := partnerPage(c)
		if err != nil {
			partnerError(c, err)
			return
		}
		if err := q.Page(c.Request.Context(), kind, page); err != nil {
			partnerError(c, err)
			return
		}
		common.ApiSuccess(c, page)
	}
}

func PartnerCashSwitch(c *gin.Context) {
	if c.GetInt("role") < common.RoleAdminUser || c.GetInt("id") <= 0 {
		partnerError(c, model.ErrPartnerForbidden)
		return
	}
	if c.Request.Method == "PUT" {
		var enabled *bool
		if !financeBody(c, map[string]any{"enabled": &enabled}) {
			return
		}
		if enabled == nil {
			partnerError(c, model.ErrPartnerInvalid)
			return
		}
		if err := model.SetPartnerCash(c.GetInt("id"), *enabled); err != nil {
			partnerError(c, err)
			return
		}
		common.ApiSuccess(c, gin.H{"enabled": *enabled})
		return
	}
	enabled, err := model.PartnerCashEnabled(model.DB.WithContext(c.Request.Context()))
	if err != nil {
		partnerError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"enabled": enabled})
}

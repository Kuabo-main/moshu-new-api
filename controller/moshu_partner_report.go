package controller

import (
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

var partnerZone = time.FixedZone("UTC+08:00", 8*60*60)

func partnerDates(from, to string) (int64, int64, error) {
	start, err := time.ParseInLocation(time.DateOnly, from, partnerZone)
	if err != nil || start.Unix() <= 0 {
		return 0, 0, model.ErrPartnerInvalid
	}
	end, err := time.ParseInLocation(time.DateOnly, to, partnerZone)
	if err != nil || end.Before(start) {
		return 0, 0, model.ErrPartnerInvalid
	}
	return start.Unix(), end.AddDate(0, 0, 1).Unix(), nil
}

func partnerReportFilter(c *gin.Context, admin bool) (model.PartnerReportFilter, error) {
	var f model.PartnerReportFilter
	if c.GetInt("id") <= 0 {
		return f, model.ErrPartnerForbidden
	}
	if admin {
		if c.GetInt("role") < common.RoleAdminUser {
			return f, model.ErrPartnerForbidden
		}
		if id, ok := c.GetQuery("partner_id"); ok {
			n, err := strconv.Atoi(id)
			if err != nil || n <= 0 {
				return f, model.ErrPartnerInvalid
			}
			f.PartnerID = n
		}
	} else {
		if _, ok := c.GetQuery("partner_id"); ok {
			return f, model.ErrPartnerForbidden
		}
		partner, err := model.MoshuPartnerForUser(c.GetInt("id"))
		if err != nil {
			return f, err
		}
		if partner == nil || partner.Status != model.PartnerActive {
			return f, model.ErrPartnerForbidden
		}
		f.PartnerID = partner.ID
	}
	f.Search = strings.TrimSpace(c.Query("q"))
	if len(f.Search) > 80 {
		return f, model.ErrPartnerInvalid
	}
	now := time.Now().In(partnerZone)
	f.Until = now.Unix() + 1
	period := c.DefaultQuery("period", "all")
	if period != "custom" && (c.Query("from") != "" || c.Query("to") != "") {
		return f, model.ErrPartnerInvalid
	}
	switch period {
	case "all":
	case "today":
		f.From = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, partnerZone).Unix()
	case "month":
		f.From = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, partnerZone).Unix()
	case "custom":
		from, until, err := partnerDates(c.Query("from"), c.Query("to"))
		if err != nil {
			return f, err
		}
		f.From = from
		f.Until = min(f.Until, until)
	default:
		return f, model.ErrPartnerInvalid
	}
	if c.Query("joined_from") != "" || c.Query("joined_to") != "" {
		from, until, err := partnerDates(c.Query("joined_from"), c.Query("joined_to"))
		if err != nil {
			return f, err
		}
		f.JoinedFrom, f.JoinedUntil = from, until
	}
	return f, nil
}

func MyPartnerCustomers(c *gin.Context)    { partnerCustomerPage(c, false) }
func AdminPartnerCustomers(c *gin.Context) { partnerCustomerPage(c, true) }
func MyPartnerStats(c *gin.Context)        { partnerStats(c, false) }
func AdminPartnerStats(c *gin.Context)     { partnerStats(c, true) }

func partnerCustomerPage(c *gin.Context, admin bool) {
	f, err := partnerReportFilter(c, admin)
	if err != nil {
		partnerError(c, err)
		return
	}
	page, err := partnerPage(c)
	if err != nil {
		partnerError(c, err)
		return
	}
	if err := f.CustomerPage(c.Request.Context(), page); err != nil {
		partnerError(c, err)
		return
	}
	common.ApiSuccess(c, page)
}

func partnerPage(c *gin.Context) (*common.PageInfo, error) {
	for _, name := range []string{"p", "page_size", "ps", "size"} {
		if value, ok := c.GetQuery(name); ok {
			n, err := strconv.Atoi(value)
			if err != nil || n <= 0 || n > 1_000_000 || (name != "p" && n > 100) {
				return nil, model.ErrPartnerInvalid
			}
		}
	}
	return common.GetPageQuery(c), nil
}

func partnerStats(c *gin.Context, admin bool) {
	f, err := partnerReportFilter(c, admin)
	if err != nil {
		partnerError(c, err)
		return
	}
	if group := c.Query("group_by"); group != "" {
		if !admin || group != "partner" {
			partnerError(c, model.ErrPartnerInvalid)
			return
		}
		page, err := partnerPage(c)
		if err != nil {
			partnerError(c, err)
			return
		}
		if err := f.PartnerPage(c.Request.Context(), page); err != nil {
			partnerError(c, err)
			return
		}
		common.ApiSuccess(c, page)
		return
	}
	total, err := f.Totals(c.Request.Context())
	if err != nil {
		partnerError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"from": f.From, "until_exclusive": f.Until, "timezone": "UTC+08:00", "quota_unit": "quota", "money_unit": "provider_order_money", "currency_known": false, "cash_refunds_available": false, "totals": total})
}

package controller

import (
	"errors"

	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func partnerError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrPartnerInvalid):
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
	case errors.Is(err, model.ErrPartnerForbidden):
		common.ApiErrorStatus(c, http.StatusForbidden, common.NewMessage("Unauthorized, insufficient privileges"))
	case errors.Is(err, model.ErrPartnerConflict):
		common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("Operation failed"))
	case errors.Is(err, gorm.ErrRecordNotFound):
		common.ApiErrorStatus(c, http.StatusNotFound, common.NewMessage("Operation failed"))
	default:
		common.ApiErrorStatus(c, http.StatusInternalServerError, common.NewMessage("Database error, please contact the administrator"))
	}
}

func ApplyMoshuPartner(c *gin.Context) {
	var body map[string]string
	if c.ContentType() != "application/json" || common.DecodeJsonBody(http.MaxBytesReader(c.Writer, c.Request.Body, 1024), &body) != nil || len(body) != 1 {
		partnerError(c, model.ErrPartnerInvalid)
		return
	}
	if err := model.ApplyMoshuPartner(c.GetInt("id"), body["kind"]); err != nil {
		partnerError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"status": model.PartnerPending})
}

func GetMoshuPartner(c *gin.Context) {
	p, err := model.MoshuPartnerForUser(c.GetInt("id"))
	if err != nil {
		partnerError(c, err)
		return
	}
	if p == nil {
		common.ApiSuccess(c, nil)
		return
	}
	common.ApiSuccess(c, gin.H{"kind": p.Kind, "status": p.Status, "commission_bps": p.CommissionBPS, "created_at": p.CreatedAt, "updated_at": p.UpdatedAt, "reviewed_at": p.ReviewedAt})
}

func GetMoshuPartnerLink(c *gin.Context) {
	code, count, err := model.MoshuPartnerReferral(c.GetInt("id"))
	if err != nil {
		partnerError(c, err)
		return
	}
	link := strings.TrimRight(system_setting.ServerAddress, "/") + "/sign-up?aff=" + url.QueryEscape(code)
	common.ApiSuccess(c, gin.H{"link": link, "aff_count": count})
}

func ListMoshuPartners(c *gin.Context) {
	if c.GetInt("role") < common.RoleAdminUser {
		partnerError(c, model.ErrPartnerForbidden)
		return
	}
	page := common.GetPageQuery(c)
	if page.Page < 1 || page.PageSize < 1 || page.Page > 1_000_000_000 {
		partnerError(c, model.ErrPartnerInvalid)
		return
	}
	if err := model.ListMoshuPartners(page); err != nil {
		partnerError(c, err)
		return
	}
	common.ApiSuccess(c, page)
}

func ManageMoshuPartner(c *gin.Context) {
	if c.GetInt("role") < common.RoleAdminUser {
		partnerError(c, model.ErrPartnerForbidden)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 || c.ContentType() != "application/json" {
		partnerError(c, model.ErrPartnerInvalid)
		return
	}
	var body map[string]*int
	if err := common.DecodeJsonBody(http.MaxBytesReader(c.Writer, c.Request.Body, 1024), &body); err != nil || body == nil {
		partnerError(c, model.ErrPartnerInvalid)
		return
	}
	action := c.Param("action")
	bps := body["commission_bps"]
	if (action == "commission" && (len(body) != 1 || bps == nil)) || (action != "commission" && len(body) != 0) {
		partnerError(c, model.ErrPartnerInvalid)
		return
	}
	if err := model.ManageMoshuPartner(c.GetInt("id"), id, action, bps); err != nil {
		partnerError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

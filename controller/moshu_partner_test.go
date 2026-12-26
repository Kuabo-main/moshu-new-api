package controller

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMoshuPartnerLifecycle(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	oldDB, oldType, oldAddress := model.DB, common.MainDatabaseType(), system_setting.ServerAddress
	t.Cleanup(func() {
		model.DB = oldDB
		common.SetMainDatabaseType(oldType)
		system_setting.ServerAddress = oldAddress
		require.NoError(t, conn.Close())
	})
	model.DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	system_setting.ServerAddress = "https://example.org/"
	var version string
	require.NoError(t, db.Raw("SELECT sqlite_version()").Scan(&version).Error)
	t.Log("SQLite", version)
	require.NoError(t, db.AutoMigrate(&model.User{}))
	users := []model.User{
		{Id: 1, Username: "applicant", Role: common.RoleCommonUser, AffCode: "A+B", AffCount: 7, InviterId: 2},
		{Id: 2, Username: "admin", Role: common.RoleAdminUser, AffCode: "admin"},
		{Id: 3, Username: "reviewer", Role: common.RoleAdminUser, AffCode: "other"},
	}
	require.NoError(t, db.Create(&users).Error)
	require.NoError(t, db.AutoMigrate(&model.MoshuPartner{}, &model.PartnerState{}, &model.PartnerRate{}, &model.PartnerCashControl{}, &model.MoshuPartnerFinanceEvent{}))
	engine := gin.New()
	engine.GET("/anonymous/me", middleware.UserAuth(), GetMoshuPartner)
	engine.GET("/anonymous/list", middleware.AdminAuth(), ListMoshuPartners)
	engine.Use(func(c *gin.Context) {
		id, _ := strconv.Atoi(c.GetHeader("Test-Actor"))
		c.Set("id", id)
		c.Set("role", users[id-1].Role)
	})
	engine.POST("/apply", ApplyMoshuPartner)
	engine.GET("/me", GetMoshuPartner)
	engine.GET("/link", GetMoshuPartnerLink)
	engine.GET("/list", ListMoshuPartners)
	engine.PUT("/:id/:action", ManageMoshuPartner)
	for _, target := range []string{"/anonymous/me", "/anonymous/list"} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest("GET", target, nil))
		require.Equal(t, 401, w.Code)
	}
	call := func(actor int, path, body string, want int) string {
		t.Helper()
		method := "GET"
		if path == "/apply" {
			method = "POST"
		} else if body != "" {
			method = "PUT"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Test-Actor", strconv.Itoa(actor))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, "%s %s", path, w.Body.String())
		return w.Body.String()
	}
	individual := `{"kind":"individual"}`
	assert.Contains(t, call(1, "/me", "", 200), `"data":null`)
	call(1, "/apply", `{"kind":"individual","commission_bps":999}`, 400)
	call(1, "/apply", `{"kind":"other"}`, 400)
	call(1, "/apply", individual, 200)
	call(1, "/apply", individual, 409)
	call(1, "/link", "", 403)
	call(1, "/list", "", 403)
	call(1, "/1/approve", "{}", 403)
	require.ErrorIs(t, model.ManageMoshuPartner(1, 1, "approve", nil), model.ErrPartnerForbidden)
	call(2, "/1/approve", `{"commission_bps":500}`, 400)
	call(1, "/1/commission", `{"commission_bps":123}`, 403)
	call(2, "/1/enable", "{}", 409)
	call(2, "/1/approve", "{}", 200)
	call(2, "/1/reject", "{}", 409)
	call(2, "/1/commission", `{"commission_bps":123}`, 403)
	require.ErrorIs(t, model.SetPartnerCash(1, true), model.ErrPartnerForbidden)
	require.NoError(t, model.SetPartnerCash(2, true))
	call(2, "/1/commission", `{"commission_bps":10001}`, 400)
	call(2, "/1/commission", `{"commission_bps":-1}`, 400)
	call(2, "/1/commission", `{"commission_bps":0.5}`, 400)
	call(2, "/1/commission", `{"commission_bps":null}`, 400)
	call(2, "/1/commission", `{"commission_bps":123}`, 200)
	require.NoError(t, db.AutoMigrate(&model.MoshuPartner{}, &model.PartnerState{}, &model.PartnerRate{}, &model.PartnerCashControl{}, &model.MoshuPartnerFinanceEvent{}))
	p, err := model.MoshuPartnerForUser(1)
	require.NoError(t, err)
	require.NotNil(t, p)
	require.NotNil(t, p.ReviewerID)
	assert.Equal(t, 2, *p.ReviewerID)
	assert.NotNil(t, p.ReviewedAt)
	assert.Equal(t, 123, p.CommissionBPS)
	assert.Error(t, db.Create(&model.MoshuPartner{UserID: 1, Kind: "enterprise"}).Error)
	assert.JSONEq(t, `{"success":true,"message":"","data":{"link":"https://example.org/sign-up?aff=A%2BB","aff_count":7}}`, call(1, "/link", "", 200))
	assert.Contains(t, call(2, "/me?user_id=1", "", 200), `"data":null`)
	call(2, "/link?user_id=1", "", 403)
	call(2, "/1/disable", "{}", 200)
	call(1, "/link", "", 403)
	call(2, "/1/enable", "{}", 200)
	call(2, "/1/commission", `{"commission_bps":0}`, 200)
	self := call(1, "/me", "", 200)
	assert.Contains(t, self, `"commission_bps":123`)
	var history []model.PartnerRate
	require.NoError(t, db.Order("effective_at").Find(&history).Error)
	require.Len(t, history, 2)
	first := time.Unix(history[0].EffectiveAt, 0).In(partnerZone)
	assert.Equal(t, time.Date(first.Year(), first.Month()+1, 1, 0, 0, 0, 0, partnerZone).Unix(), history[1].EffectiveAt)
	call(2, "/1/commission", `{"commission_bps":111}`, 409)
	assert.NotContains(t, self, "reviewer_id")
	call(2, "/apply", `{"kind":"enterprise"}`, 200)
	second, err := model.MoshuPartnerForUser(2)
	require.NoError(t, err)
	require.NotNil(t, second)
	path := "/" + strconv.Itoa(second.ID)
	call(2, path+"/approve", "{}", 403)
	call(3, path+"/reject", "{}", 200)
	call(3, path+"/enable", "{}", 409)
	call(2, "/apply", individual, 409)
	assert.Contains(t, call(3, "/list", "", 200), `"total":2`)
	var original model.User
	require.NoError(t, db.First(&original, 1).Error)
	assert.Equal(t, 2, original.InviterId)
	assert.Equal(t, 7, original.AffCount)
	assert.Equal(t, "A+B", original.AffCode)
}

func TestMoshuPartnerAttributionAndReports(t *testing.T) {
	oldDB, oldLog := model.DB, model.LOG_DB
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	t.Cleanup(func() { model.DB, model.LOG_DB = oldDB, oldLog; common.SetDatabaseTypes(oldMainType, oldLogType) })
	db, mainType := openTaskDialectDatabase(t, &model.User{}, &model.TopUp{}, &model.MoshuPartner{}, &model.PartnerState{}, &model.PartnerRate{})
	logs, logType := openTaskDialectDatabase(t, &model.Log{})
	model.DB, model.LOG_DB = db, logs
	common.SetDatabaseTypes(mainType, logType)
	t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&model.MoshuPartnerCustomer{})) })
	require.NoError(t, db.Create(&[]model.User{
		{Username: "first", AffCode: "first"},
		{Username: "second", AffCode: "second"},
		{Username: "hq", Role: common.RoleAdminUser, AffCode: "hq"},
		{Username: "historical", InviterId: 1, AffCode: "old"},
	}).Error)
	require.NoError(t, db.AutoMigrate(&model.MoshuPartnerCustomer{}))
	signup := func(name, code string) model.User {
		t.Helper()
		u := model.User{Username: name}
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			return u.RegisterWithInviteTx(tx, code)
		}))
		return u
	}
	signup("ordinary", "first")
	require.NoError(t, model.ApplyMoshuPartner(1, "individual"))
	signup("pending", "first")
	require.NoError(t, model.ManageMoshuPartner(3, 1, "approve", nil))
	alice := signup("alice", "first")
	require.Equal(t, 1, alice.InviterId)
	require.NoError(t, model.ManageMoshuPartner(3, 1, "disable", nil))
	disabled := signup("disabled", "first")
	assert.Equal(t, 1, disabled.InviterId)
	require.NoError(t, model.ManageMoshuPartner(3, 1, "enable", nil))
	bob := signup("bob", "first")
	require.NoError(t, model.ApplyMoshuPartner(2, "enterprise"))
	require.NoError(t, model.ManageMoshuPartner(3, 2, "approve", nil))
	other := signup("foreign", "second")
	require.NoError(t, db.AutoMigrate(&model.MoshuPartnerCustomer{}))
	require.Error(t, db.Create(&model.MoshuPartnerCustomer{CustomerID: alice.Id, PartnerID: 2}).Error)
	alice.InviterId = 2
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return alice.UpdateWithTx(tx, false) }))
	assert.Equal(t, 1, alice.InviterId)
	require.ErrorIs(t, db.Transaction(func(tx *gorm.DB) error {
		u := model.User{Id: 900, Username: "self"}
		return u.InsertWithTx(tx, 900)
	}), model.ErrPartnerInvalid)
	abort := errors.New("oauth binding failed")
	require.ErrorIs(t, db.Transaction(func(tx *gorm.DB) error {
		u := model.User{Username: "rollback"}
		if err := u.RegisterWithInviteTx(tx, "first"); err != nil {
			return err
		}
		return abort
	}), abort)
	var n int64
	require.NoError(t, db.Model(&model.User{}).Where("username IN ?", []string{"self", "rollback"}).Count(&n).Error)
	assert.Zero(t, n)
	require.NoError(t, db.Model(&model.MoshuPartnerCustomer{}).Count(&n).Error)
	require.EqualValues(t, 3, n)

	start := time.Date(2020, 2, 1, 0, 0, 0, 0, partnerZone).Unix()
	require.NoError(t, db.Model(&model.MoshuPartnerCustomer{}).Where("customer_id = ?", alice.Id).Update("bound_at", start-10).Error)
	require.NoError(t, db.Model(&model.MoshuPartnerCustomer{}).Where("customer_id = ?", bob.Id).Update("bound_at", start+5).Error)
	orders := []model.TopUp{
		{UserId: alice.Id, Money: 0.1, Status: common.TopUpStatusSuccess, CompleteTime: start, Amount: 1},
		{UserId: alice.Id, Money: 0.2, Status: common.TopUpStatusSuccess, CompleteTime: start + 5, Amount: 1},
		{UserId: alice.Id, Money: 99, Status: common.TopUpStatusPending, CompleteTime: start, Amount: 1},
		{UserId: alice.Id, Money: 99, Status: common.TopUpStatusFailed, CompleteTime: start, Amount: 1},
		{UserId: alice.Id, Money: 99, Status: common.TopUpStatusSuccess, CompleteTime: start},
		{UserId: alice.Id, Money: 7, Status: common.TopUpStatusSuccess, CompleteTime: start + 86400, Amount: 1},
		{UserId: bob.Id, Money: 99, Status: common.TopUpStatusSuccess, CompleteTime: start + 1, Amount: 1},
		{UserId: other.Id, Money: 99, Status: common.TopUpStatusSuccess, CompleteTime: start, Amount: 1},
	}
	for i := range orders {
		orders[i].TradeNo = "secret-" + strconv.Itoa(i)
		orders[i].PaymentProvider = model.PaymentProviderStripe
	}
	require.NoError(t, db.Create(&orders).Error)
	require.NoError(t, model.LOG_DB.Create(&[]model.Log{
		{UserId: alice.Id, CreatedAt: start, Type: model.LogTypeConsume, Quota: 33, TokenName: "secret-key"},
		{UserId: alice.Id, CreatedAt: start + 1, Type: model.LogTypeRefund, Quota: 10},
		{UserId: alice.Id, CreatedAt: start + 2, Type: model.LogTypeError, Quota: 99},
		{UserId: alice.Id, CreatedAt: start + 3, Type: model.LogTypeSystem, Quota: 500},
		{UserId: alice.Id, CreatedAt: start + 86400, Type: model.LogTypeConsume, Quota: 12},
		{UserId: bob.Id, CreatedAt: start + 1, Type: model.LogTypeConsume, Quota: 80},
		{UserId: bob.Id, CreatedAt: start + 6, Type: model.LogTypeConsume, Quota: 22},
		{UserId: other.Id, CreatedAt: start + 2, Type: model.LogTypeConsume, Quota: 99},
	}).Error)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		id, _ := strconv.Atoi(c.GetHeader("Test-Actor"))
		c.Set("id", id)
		role := common.RoleCommonUser
		if id == 3 {
			role = common.RoleAdminUser
		}
		c.Set("role", role)
	})
	engine.GET("/customers", MyPartnerCustomers)
	engine.GET("/stats", MyPartnerStats)
	engine.GET("/admin", AdminPartnerStats)
	engine.GET("/all", AdminPartnerCustomers)
	get := func(actor int, path string, status int) string {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Test-Actor", strconv.Itoa(actor))
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s", path, w.Body.String())
		assert.NotContains(t, w.Body.String(), "secret")
		return w.Body.String()
	}
	period := "?period=custom&from=2020-02-01&to=2020-02-01"
	var response struct {
		Data struct {
			Totals model.PartnerTotals `json:"totals"`
		} `json:"data"`
	}
	require.NoError(t, common.UnmarshalJsonStr(get(1, "/stats"+period, 200), &response))
	total := response.Data.Totals
	assert.EqualValues(t, 2, total.Customers)
	assert.EqualValues(t, 1, total.New)
	assert.EqualValues(t, 1, total.Paying)
	assert.Equal(t, "0.3", total.TopUps["stripe"].String())
	assert.Nil(t, total.CashRefunds)
	assert.Equal(t, "55", total.Quota.String())
	assert.Equal(t, "10", total.Refund.String())
	assert.EqualValues(t, 2, total.Count)
	assert.Equal(t, start+6, total.Last)
	assert.Contains(t, get(1, "/customers"+period+"&q=alice", 200), `"total":1`)
	assert.Contains(t, get(1, "/customers?q=foreign", 200), `"total":0`)
	assert.Contains(t, get(1, "/customers?joined_from=2020-02-01&joined_to=2020-02-01", 200), `"total":1`)
	assert.Contains(t, get(1, "/customers?page_size=1&p=2", 200), `"customer_id":`+strconv.Itoa(alice.Id))
	assert.Contains(t, get(3, "/admin", 200), `"customer_count":3`)
	assert.Contains(t, get(3, "/all?partner_id=2", 200), `"total":1`)
	assert.Contains(t, get(3, "/admin?partner_id=1", 200), `"customer_count":2`)
	grouped := get(3, "/admin?group_by=partner&page_size=1&p=2", 200)
	assert.Contains(t, grouped, `"partner_id":1`)
	assert.Contains(t, grouped, `"customer_count":2`)
	assert.Contains(t, grouped, `"total":2`)
	get(1, "/admin", 403)
	get(1, "/all", 403)
	get(1, "/customers?partner_id=2", 403)
	get(1, "/stats?partner_id=2", 403)
	get(1, "/customers?page_size=-1", 400)
	get(1, "/stats?period=custom&from=2020-02-02&to=2020-02-01", 400)
	assert.Contains(t, get(1, "/stats?period=today", 200), `"new_customer_count":0`)
	assert.Contains(t, get(1, "/stats?period=month", 200), `"new_customer_count":0`)
	assert.Contains(t, get(1, "/stats", 200), `"stripe":"7.3"`)
	assert.Contains(t, get(1, "/stats", 200), `"consumed_quota":"67"`)
	require.NoError(t, model.ManageMoshuPartner(3, 1, "disable", nil))
	get(1, "/stats", 403)
	get(1, "/customers", 403)
}

func setupPartnerFinance(t *testing.T, db *gorm.DB, dialect common.DatabaseType) {
	t.Helper()
	oldDB, oldType := model.DB, common.MainDatabaseType()
	model.DB = db
	common.SetMainDatabaseType(dialect)
	t.Cleanup(func() { model.DB = oldDB; common.SetMainDatabaseType(oldType) })
	users := []model.User{
		{Username: "owner", Role: common.RoleAdminUser, AffCode: "a"},
		{Username: "accountant", Role: common.RoleAdminUser, AffCode: "b"},
		{Username: "reviewer", Role: common.RoleAdminUser, AffCode: "c"},
		{Username: "customer", InviterId: 1, AffCode: "d"},
		{Username: "historical", InviterId: 1, AffCode: "e"},
		{Username: "other", AffCode: "f"},
	}
	require.NoError(t, db.Create(&users).Error)
	approved := time.Date(2024, 1, 1, 0, 0, 0, 0, partnerZone).Unix()
	require.NoError(t, db.Create(&[]model.MoshuPartner{
		{UserID: 1, Kind: "individual", CommissionBPS: 1250, ReviewedAt: &approved, Status: model.PartnerActive},
		{UserID: 6, Kind: "enterprise", CommissionBPS: 1000, ReviewedAt: &approved, Status: model.PartnerActive},
	}).Error)
	require.NoError(t, db.Create(&model.MoshuPartnerCustomer{PartnerID: 1, CustomerID: 4, BoundAt: approved + 60}).Error)
	require.NoError(t, db.Create(&[]model.PartnerRate{
		{PartnerID: 1, BPS: 1250, EffectiveAt: approved + 120},
		{PartnerID: 1, BPS: 2000, EffectiveAt: time.Date(2024, 2, 1, 0, 0, 0, 0, partnerZone).Unix()},
		{PartnerID: 1, BPS: 10000, EffectiveAt: time.Date(2024, 3, 1, 0, 0, 0, 0, partnerZone).Unix()},
	}).Error)
	require.NoError(t, db.Create(&[]model.PartnerState{{PartnerID: 1, Status: "active", EffectiveAt: approved}, {PartnerID: 1, Status: "disabled", EffectiveAt: approved + 200}, {PartnerID: 1, Status: "active", EffectiveAt: approved + 400}}).Error)
	require.NoError(t, model.SetPartnerCash(2, true))
}

func TestMoshuPartnerFinance(t *testing.T) {
	tables := []any{&model.User{}, &model.MoshuPartner{}, &model.PartnerRate{}, &model.PartnerState{}, &model.PartnerCashControl{}, &model.MoshuPartnerCustomer{}, &model.MoshuPartnerCommission{}, &model.MoshuPartnerSettlement{}, &model.MoshuPartnerFinanceEvent{}}
	db, dialect := openTaskDialectDatabase(t, tables...)
	setupPartnerFinance(t, db, dialect)
	ctx := t.Context()
	r := gin.New()
	r.Use(func(c *gin.Context) {
		actor, _ := strconv.Atoi(c.GetHeader("Test-Actor"))
		c.Set("id", actor)
		role := common.RoleCommonUser
		if actor <= 3 {
			role = common.RoleAdminUser
		}
		c.Set("role", role)
	})
	r.POST("/admin/:partner_id/commissions", EnterPartnerCommission)
	r.POST("/admin/:partner_id/commissions/:id/:action", ManagePartnerCommission)
	r.POST("/admin/:partner_id/settlements/:id/:action", ManagePartnerSettlement)
	r.POST("/apply", ApplyPartnerSettlement)
	r.GET("/summary", PartnerFinanceList("summary", false))
	r.GET("/details", PartnerFinanceList("commissions", false))
	r.GET("/history", PartnerFinanceList("settlements", false))
	r.GET("/events", PartnerFinanceList("events", true))
	r.GET("/admin", PartnerFinanceList("commissions", true))
	call := func(actor int, path, body string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-Actor", strconv.Itoa(actor))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s", path, w.Body.String())
		return w.Body.String()
	}
	const enter = "/admin/1/commissions"
	const in = `{"customer_id":4,"period":"2024-01","currency":"CNY","verified_net_fen":10004,"refunds_verified":true,"statement_id":"QA-01","intervals":[{"from":1704124800,"through":1704124801,"net_fen":10004}],"basis":"private-proof"}`
	const apply = `{"period":"2024-01","currency":"CNY","amount_fen":1251}`
	call(4, enter, in, 403)
	call(1, enter, in, 403)
	call(2, enter, strings.Replace(in, "true", "false", 1), 400)
	call(2, enter, strings.Replace(in, "CNY", "USD", 1), 400)
	call(2, enter, strings.Replace(in, "10004", "-5", 1), 400)
	call(2, enter, strings.Replace(in, "10004", "9007199254740992", 1), 400)
	call(2, enter, strings.Replace(in, "2024-01", "2023-12", 1), 400)
	call(2, enter, strings.Replace(in, ":4,", ":5,", 1), 404)
	call(2, "/admin/2/commissions", in, 404)
	call(2, enter, strings.Replace(in, "10004", "10004,\"commission_bps\":9999", 1), 400)
	call(2, enter, strings.Replace(in, "QA-01", "", 1), 400)
	call(2, enter, strings.Replace(in, "private-proof", "---", 1), 400)
	call(2, enter, strings.ReplaceAll(in, "170412480", "170403840"), 400)
	call(2, enter, strings.ReplaceAll(in, "170412480", "170403849"), 400)
	call(2, enter, strings.ReplaceAll(in, "170412480", "170403870"), 400)
	call(2, enter, strings.Replace(in, "1704124800", "1704038550", 1), 400)
	call(2, enter, strings.Replace(in, "10004", "10005", 1), 400)
	assert.Contains(t, call(2, enter, in, 200), `"amount_fen":1251`)
	call(2, enter, in, 409)
	call(2, enter+"/1/approve", "{}", 403)
	call(1, enter+"/1/approve", "{}", 403)
	call(3, "/admin/2/commissions/1/approve", "{}", 404)
	call(1, "/apply", apply, 409)
	assert.Contains(t, call(1, "/summary", "", 200), `"pending":"1251"`)
	rate := 2000
	require.NoError(t, model.ManageMoshuPartner(2, 1, "commission", &rate))
	require.NoError(t, model.ManageMoshuPartner(2, 1, "disable", nil))
	call(3, enter+"/1/approve", "{}", 403)
	call(2, enter, strings.Replace(in, "2024-01", "2024-02", 1), 403)
	require.NoError(t, model.ManageMoshuPartner(2, 1, "enable", nil))
	call(3, enter+"/1/approve", "{}", 200)
	call(3, enter+"/1/approve", "{}", 409)
	require.NoError(t, db.AutoMigrate(&model.MoshuPartnerCommission{}, &model.MoshuPartnerSettlement{}, &model.MoshuPartnerFinanceEvent{}))
	details := call(1, "/details", "", 200)
	assert.Contains(t, details, `"commission_bps":1250`)
	assert.NotContains(t, details, "private-proof")
	assert.Contains(t, call(2, "/admin?partner_id=1", "", 200), "private-proof")
	assert.Contains(t, call(6, "/details", "", 200), `"total":0`)
	call(6, "/admin", "", 403)
	call(6, "/details?partner_id=1", "", 403)
	call(6, "/apply", apply, 409)
	call(1, "/apply", strings.Replace(apply, "1251", "-1", 1), 400)
	call(1, "/apply", strings.Replace(apply, "1251", "1252", 1), 409)
	require.NoError(t, model.ManageMoshuPartner(2, 1, "disable", nil))
	assert.Contains(t, call(1, "/summary", "", 200), `"available":"1251"`)
	call(1, "/apply", apply, 403)
	require.NoError(t, model.ManageMoshuPartner(2, 1, "enable", nil))
	require.NoError(t, model.SetPartnerCash(2, false))
	call(1, "/apply", apply, 403)
	call(2, enter, in, 403)
	call(1, "/summary", "", 200)
	require.NoError(t, model.SetPartnerCash(2, true))
	call(1, "/apply", apply, 200)
	call(1, "/apply", apply, 409)
	const settle = "/admin/1/settlements/"
	const proof = `{"voucher":"BANK-001"}`
	call(1, settle+"1/approve", "{}", 403)
	call(3, settle+"1/pay", proof, 409)
	call(2, enter+"/1/reverse", `{"basis":"held"}`, 409)
	call(2, settle+"1/reject", "{}", 200)
	call(1, "/apply", apply, 200)
	call(2, settle+"2/approve", "{}", 200)
	call(2, settle+"2/pay", `{"voucher":""}`, 400)
	require.NoError(t, model.SetPartnerCash(2, false))
	call(3, settle+"2/pay", proof, 403)
	require.NoError(t, model.SetPartnerCash(2, true))
	call(3, settle+"2/pay", proof, 200)
	call(3, settle+"2/pay", proof, 409)
	call(1, "/apply", apply, 409)
	assert.NotContains(t, call(1, "/history", "", 200), "BANK-001")
	assert.Contains(t, call(1, "/summary", "", 200), `"paid":"1251"`)
	reversal := call(2, enter+"/1/reverse", `{"basis":"refund"}`, 200)
	assert.Contains(t, reversal, `"amount_fen":-1251`)
	call(2, enter+"/1/reverse", `{"basis":"duplicate"}`, 409)
	call(2, enter+"/2/approve", "{}", 403)
	call(3, enter+"/2/approve", "{}", 200)
	assert.Contains(t, call(1, "/summary", "", 200), `"available":"-1251"`)
	call(2, enter, strings.ReplaceAll(strings.Replace(in, "2024-01", "2024-02", 1), "170412480", "170680320"), 200)
	call(3, enter+"/3/approve", "{}", 200)
	assert.Contains(t, call(1, "/summary?period=2024-02", "", 200), `"requestable":"750"`)
	_, err := model.ApplyPartnerSettlement(ctx, 1, "2024-02", "CNY", 2001)
	require.ErrorIs(t, err, model.ErrPartnerConflict)
	s, err := model.ApplyPartnerSettlement(ctx, 1, "2024-02", "CNY", 750)
	require.NoError(t, err)
	require.NoError(t, model.ManagePartnerSettlement(ctx, 2, 1, s.ID, "approve", ""))
	require.ErrorIs(t, model.ManagePartnerSettlement(ctx, 2, 1, s.ID, "pay", "bank-001"), model.ErrPartnerConflict)
	require.NoError(t, model.ManagePartnerSettlement(ctx, 2, 1, s.ID, "pay", "BANK-002"))
	assert.Contains(t, call(1, "/summary", "", 200), `"paid":"2001"`)
	assert.Contains(t, call(3, "/events?page_size=100", "", 200), "settlement.pay")
	call(6, "/events", "", 403)
	var original model.MoshuPartnerCommission
	require.NoError(t, db.First(&original, 1).Error)
	assert.EqualValues(t, 1251, original.AmountFen)
	assert.Equal(t, "paid", original.Status)
	assert.True(t, original.RefundsVerified)
	fullRate := 10000
	require.ErrorIs(t, model.ManageMoshuPartner(2, 1, "commission", &fullRate), model.ErrPartnerConflict)
	high := model.PartnerCommissionInput{CustomerID: 4, Period: "2024-03", Currency: "CNY", VerifiedNetFen: 9007199254740991, RefundsVerified: true, Basis: "limit", StatementID: "QA-03", Intervals: []model.PartnerUsageInterval{{From: 1709308800, Through: 1709308801, NetFen: 9007199254740991}}}
	large, err := model.EnterPartnerCommission(ctx, 2, 1, high)
	require.NoError(t, err)
	assert.Equal(t, high.VerifiedNetFen, large.AmountFen)
	require.NoError(t, model.ReviewPartnerCommission(ctx, 3, 1, large.ID, "reject"))
	_, err = model.EnterPartnerCommission(ctx, 2, 1, high)
	require.NoError(t, err)
}

func TestMoshuPartnerConcurrentSettlement(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "partner.db")+"?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&_txlock=immediate"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(2)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.MoshuPartner{}, &model.PartnerRate{}, &model.PartnerState{}, &model.PartnerCashControl{}, &model.MoshuPartnerCustomer{}, &model.MoshuPartnerCommission{}, &model.MoshuPartnerSettlement{}, &model.MoshuPartnerFinanceEvent{}))
	setupPartnerFinance(t, db, common.DatabaseTypeSQLite)
	ctx := t.Context()
	in := model.PartnerCommissionInput{CustomerID: 4, Period: "2024-01", Currency: "CNY", VerifiedNetFen: 800, RefundsVerified: true, Basis: "verified", StatementID: "QA-04", Intervals: []model.PartnerUsageInterval{{From: 1704124800, Through: 1704124801, NetFen: 800}}}
	c, err := model.EnterPartnerCommission(ctx, 2, 1, in)
	require.NoError(t, err)
	require.NoError(t, model.ReviewPartnerCommission(ctx, 3, 1, c.ID, "approve"))
	reverse, err := model.ReversePartnerCommission(ctx, 2, 1, c.ID, "adjustment")
	require.NoError(t, err)
	_, err = model.ApplyPartnerSettlement(ctx, 1, in.Period, "CNY", 100)
	require.ErrorIs(t, err, model.ErrPartnerConflict)
	require.NoError(t, model.ReviewPartnerCommission(ctx, 3, 1, reverse.ID, "reject"))
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wg.Go(func() {
			<-start
			_, results[i] = model.ApplyPartnerSettlement(ctx, 1, in.Period, "CNY", 100)
		})
	}
	close(start)
	wg.Wait()
	require.NotEqual(t, results[0] == nil, results[1] == nil, fmt.Sprint(results))
	require.ErrorIs(t, errors.Join(results...), model.ErrPartnerConflict)
	var settlements []model.MoshuPartnerSettlement
	require.NoError(t, db.Find(&settlements).Error)
	require.Len(t, settlements, 1)
	s := settlements[0]
	require.NoError(t, model.ManagePartnerSettlement(ctx, 2, 1, s.ID, "reject", ""))
	reverse, err = model.ReversePartnerCommission(ctx, 2, 1, c.ID, "correction")
	require.NoError(t, err)
	require.NoError(t, model.ReviewPartnerCommission(ctx, 3, 1, reverse.ID, "approve"))
	_, err = model.ApplyPartnerSettlement(ctx, 1, in.Period, "CNY", 100)
	require.ErrorIs(t, err, model.ErrPartnerConflict)
	require.NoError(t, db.Migrator().DropTable(&model.MoshuPartnerFinanceEvent{}))
	_, err = model.EnterPartnerCommission(ctx, 2, 1, in)
	require.Error(t, err)
	var n int64
	require.NoError(t, db.Model(&model.MoshuPartnerCommission{}).Where("status = ?", "pending").Count(&n).Error)
	assert.Zero(t, n)
}

func TestMoshuPartnerRewards(t *testing.T) {
	prevRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = prevRedis })
	db, dialect := openTaskDialectDatabase(t, &model.User{}, &model.MoshuPartner{}, &model.MoshuPartnerCustomer{}, &model.Log{})
	oldDB, oldLog := model.DB, model.LOG_DB
	mainType, logType := common.MainDatabaseType(), common.LogDatabaseType()
	settings := operation_setting.GetPaymentSetting()
	prev := *settings
	a, b, c := common.QuotaForInviter, common.QuotaForInvitee, common.QuotaForNewUser
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLog
		common.SetDatabaseTypes(mainType, logType)
		*settings = prev
		common.QuotaForInviter, common.QuotaForInvitee, common.QuotaForNewUser = a, b, c
	})
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(dialect, dialect)
	settings.ComplianceConfirmed = true
	settings.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	common.QuotaForInviter, common.QuotaForInvitee, common.QuotaForNewUser = 100, 20, 0
	require.NoError(t, db.Create(&[]model.User{{Username: "agent", AffCode: "agent", AffQuota: 42, AffHistoryQuota: 50}, {Username: "normal", AffCode: "normal"}}).Error)
	at := int64(1)
	require.NoError(t, db.Create(&model.MoshuPartner{UserID: 1, Kind: "individual", Status: "active", ReviewedAt: &at}).Error)
	for _, code := range []string{"agent", "normal"} {
		child := model.User{Username: "new" + code}
		require.NoError(t, child.RegisterWithInvite(code))
		var after model.User
		require.NoError(t, db.First(&after, child.Id).Error)
		assert.Equal(t, 20, after.Quota)
	}
	var users []model.User
	require.NoError(t, db.Order("id").Find(&users).Error)
	assert.Equal(t, 1, users[0].AffCount)
	assert.Equal(t, 1, users[1].AffCount)
	assert.Equal(t, 42, users[0].AffQuota)
	assert.Equal(t, 50, users[0].AffHistoryQuota)
	assert.Equal(t, 100, users[1].AffQuota)
}

func TestMoshuPartnerPolicy(t *testing.T) {
	db, dialect := openTaskDialectDatabase(t, &model.User{}, &model.MoshuPartner{}, &model.PartnerRate{}, &model.PartnerState{}, &model.PartnerCashControl{}, &model.MoshuPartnerCustomer{}, &model.MoshuPartnerCommission{}, &model.MoshuPartnerSettlement{}, &model.MoshuPartnerFinanceEvent{})
	setupPartnerFinance(t, db, dialect)
	ctx := t.Context()
	in := model.PartnerCommissionInput{CustomerID: 4, Period: "2024-01", Currency: "CNY", StatementID: "S-1", Basis: "verified", RefundsVerified: true, VerifiedNetFen: 800, Intervals: []model.PartnerUsageInterval{{From: 1704038550, Through: 1704038599, NetFen: 300}, {From: 1704038800, Through: 1704039000, NetFen: 500}}}
	entry, err := model.EnterPartnerCommission(ctx, 2, 1, in)
	require.NoError(t, err)
	assert.EqualValues(t, 100, entry.AmountFen)
	require.NoError(t, model.SetPartnerCash(2, false))
	require.ErrorIs(t, model.ReviewPartnerCommission(ctx, 3, 1, entry.ID, "approve"), model.ErrPartnerForbidden)
	require.NoError(t, model.SetPartnerCash(3, true))
	require.NoError(t, db.Model(&entry).Update("basis", " ").Error)
	require.ErrorIs(t, model.ReviewPartnerCommission(ctx, 3, 1, entry.ID, "approve"), model.ErrPartnerInvalid)
	require.NoError(t, db.Model(&entry).Update("basis", "proof").Error)
	require.NoError(t, model.ReviewPartnerCommission(ctx, 3, 1, entry.ID, "approve"))
	require.NoError(t, db.Where("partner_id = ? AND bps = ?", 1, 1250).Delete(&model.PartnerRate{}).Error)
	_, err = model.ApplyPartnerSettlement(ctx, 1, in.Period, "CNY", 100)
	require.ErrorIs(t, err, model.ErrPartnerInvalid)
	var events []model.MoshuPartnerFinanceEvent
	require.NoError(t, db.Where("action IN ?", []string{"cash.enable", "cash.disable"}).Find(&events).Error)
	assert.Len(t, events, 3)
}

package router

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var tokenQuotaToolsRouterSequence atomic.Uint64

type tokenQuotaToolsRouterFixture struct {
	engine            *gin.Engine
	ordinaryToken     string
	adminToken        string
	db                *gorm.DB
	adminID           int
	expectedAuditLogs atomic.Int64
}

func setupTokenQuotaToolsRouter(t *testing.T) *tokenQuotaToolsRouterFixture {
	t.Helper()

	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMainDBType, previousLogDBType := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis := common.RedisEnabled
	previousGlobalRateLimit := common.GlobalApiRateLimitEnable
	previousCriticalRateLimit := common.CriticalRateLimitEnable

	gin.SetMode(gin.TestMode)
	dsn := fmt.Sprintf("file:token-quota-tools-router-%s-%d?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "-"), tokenQuotaToolsRouterSequence.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Log{}))
	fixture := &tokenQuotaToolsRouterFixture{db: db}
	model.DB = db
	model.LOG_DB = db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.GlobalApiRateLimitEnable = false
	common.CriticalRateLimitEnable = true
	t.Cleanup(func() {
		fixture.waitForExpectedAuditLogs(t)
		model.DB = previousDB
		model.LOG_DB = previousLogDB
		common.SetDatabaseTypes(previousMainDBType, previousLogDBType)
		common.RedisEnabled = previousRedis
		common.GlobalApiRateLimitEnable = previousGlobalRateLimit
		common.CriticalRateLimitEnable = previousCriticalRateLimit
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})

	ordinary := &model.User{
		Username:    "quota-route-ordinary",
		Password:    "unused-password",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		AuthVersion: 1,
		AffCode:     "quota-route-ordinary",
	}
	ordinary.SetAccessToken("quota-route-ordinary-token")
	require.NoError(t, db.Create(ordinary).Error)

	admin := &model.User{
		Username:    "quota-route-admin",
		Password:    "unused-password",
		Role:        common.RoleAdminUser,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		AuthVersion: 1,
		AffCode:     "quota-route-admin",
	}
	admin.SetAccessToken("quota-route-admin-token")
	require.NoError(t, db.Create(admin).Error)

	fixture.engine = gin.New()
	fixture.ordinaryToken = ordinary.GetAccessToken()
	fixture.adminToken = admin.GetAccessToken()
	fixture.adminID = admin.Id
	SetApiRouter(fixture.engine)
	return fixture
}

func (fixture *tokenQuotaToolsRouterFixture) expectAdminAudit() {
	fixture.expectedAuditLogs.Add(1)
}

func (fixture *tokenQuotaToolsRouterFixture) waitForExpectedAuditLogs(t *testing.T) {
	t.Helper()
	expectedAuditLogs := fixture.expectedAuditLogs.Load()
	if expectedAuditLogs == 0 {
		return
	}

	var persistedAuditLogs int64
	require.Eventually(t, func() bool {
		persistedAuditLogs = 0
		err := fixture.db.Model(&model.Log{}).
			Where("type = ? AND user_id = ?", model.LogTypeManage, fixture.adminID).
			Count(&persistedAuditLogs).Error
		return err == nil && persistedAuditLogs >= expectedAuditLogs
	}, 2*time.Second, 10*time.Millisecond,
		"expected %d fallback admin audit log(s), persisted %d", expectedAuditLogs, persistedAuditLogs)
}

func newTokenQuotaToolRequest(method string, target string, body string, accessToken string) *http.Request {
	var requestBody io.Reader
	if body != "" {
		requestBody = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, target, requestBody)
	request.Header.Set("Authorization", "Bearer "+accessToken)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	return request
}

func TestTokenQuotaToolRoutesRequireAdminAndReachStaticHandlers(t *testing.T) {
	fixture := setupTokenQuotaToolsRouter(t)

	protectedRoutes := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{name: "quota reset", method: http.MethodPost, target: "/api/token/quota/reset", body: `{"password":""}`},
		{name: "usage export", method: http.MethodGet, target: "/api/token/usage/export?start_time=-1&end_time=1"},
	}

	for _, route := range protectedRoutes {
		t.Run("ordinary user is denied "+route.name, func(t *testing.T) {
			request := newTokenQuotaToolRequest(route.method, route.target, route.body, fixture.ordinaryToken)
			response := httptest.NewRecorder()
			fixture.engine.ServeHTTP(response, request)

			require.Equal(t, http.StatusForbidden, response.Code)
			require.Contains(t, response.Body.String(), "AUTH_INSUFFICIENT_PRIVILEGE")
		})
	}

	for _, route := range protectedRoutes {
		t.Run("admin reaches static "+route.name+" handler", func(t *testing.T) {
			if route.method == http.MethodPost {
				fixture.expectAdminAudit()
			}
			request := newTokenQuotaToolRequest(route.method, route.target, route.body, fixture.adminToken)
			response := httptest.NewRecorder()
			fixture.engine.ServeHTTP(response, request)

			require.Equal(t, http.StatusOK, response.Code)
			require.Contains(t, response.Body.String(), `"success":false`)
			require.NotContains(t, response.Body.String(), "invalid syntax")
		})
	}
}

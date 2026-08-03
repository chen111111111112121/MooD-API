package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupTokenQuotaToolsRouter(t *testing.T) (*gin.Engine, string, string) {
	t.Helper()

	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMainDBType, previousLogDBType := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis := common.RedisEnabled
	previousGlobalRateLimit := common.GlobalApiRateLimitEnable
	previousCriticalRateLimit := common.CriticalRateLimitEnable

	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:token-quota-tools-router?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Log{}))
	model.DB = db
	model.LOG_DB = db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.GlobalApiRateLimitEnable = false
	common.CriticalRateLimitEnable = true
	t.Cleanup(func() {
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

	engine := gin.New()
	SetApiRouter(engine)
	return engine, ordinary.GetAccessToken(), admin.GetAccessToken()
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
	engine, ordinaryToken, adminToken := setupTokenQuotaToolsRouter(t)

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
			request := newTokenQuotaToolRequest(route.method, route.target, route.body, ordinaryToken)
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)

			require.Equal(t, http.StatusForbidden, response.Code)
			require.Contains(t, response.Body.String(), "AUTH_INSUFFICIENT_PRIVILEGE")
		})
	}

	for _, route := range protectedRoutes {
		t.Run("admin reaches static "+route.name+" handler", func(t *testing.T) {
			request := newTokenQuotaToolRequest(route.method, route.target, route.body, adminToken)
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)

			require.Equal(t, http.StatusOK, response.Code)
			require.Contains(t, response.Body.String(), `"success":false`)
			require.NotContains(t, response.Body.String(), "invalid syntax")
		})
	}
}

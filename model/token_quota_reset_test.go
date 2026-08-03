package model

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupTokenQuotaResetTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	originalDB := DB
	originalLogDB := LOG_DB
	originalRedisEnabled := common.RedisEnabled
	originalBatchUpdateEnabled := common.BatchUpdateEnabled

	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	batchUpdateLocks[BatchUpdateTypeTokenQuota].Lock()
	originalTokenQuotaStore := batchUpdateStores[BatchUpdateTypeTokenQuota]
	batchUpdateStores[BatchUpdateTypeTokenQuota] = make(map[int]int)
	batchUpdateLocks[BatchUpdateTypeTokenQuota].Unlock()

	dsn := fmt.Sprintf(
		"file:%s?mode=memory&cache=shared",
		strings.ReplaceAll(t.Name(), "/", "_"),
	)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Token{}))
	DB = db
	LOG_DB = db

	t.Cleanup(func() {
		sqlDB, dbErr := db.DB()
		if dbErr == nil {
			_ = sqlDB.Close()
		}
		DB = originalDB
		LOG_DB = originalLogDB
		common.RedisEnabled = originalRedisEnabled
		common.BatchUpdateEnabled = originalBatchUpdateEnabled
		batchUpdateLocks[BatchUpdateTypeTokenQuota].Lock()
		batchUpdateStores[BatchUpdateTypeTokenQuota] = originalTokenQuotaStore
		batchUpdateLocks[BatchUpdateTypeTokenQuota].Unlock()
	})

	return db
}

func TestResetUserTokenQuotasResetsOnlyOwnedKeys(t *testing.T) {
	db := setupTokenQuotaResetTestDB(t)

	tokens := []Token{
		{
			Id:          1,
			UserId:      10,
			Key:         "exhausted-key",
			Name:        "exhausted",
			Status:      common.TokenStatusExhausted,
			RemainQuota: 0,
			UsedQuota:   100,
		},
		{
			Id:          2,
			UserId:      10,
			Key:         "disabled-key",
			Name:        "disabled",
			Status:      common.TokenStatusDisabled,
			RemainQuota: 40,
			UsedQuota:   10,
		},
		{
			Id:          3,
			UserId:      10,
			Key:         "expired-key",
			Name:        "expired",
			Status:      common.TokenStatusExpired,
			RemainQuota: 20,
			UsedQuota:   5,
		},
		{
			Id:             4,
			UserId:         10,
			Key:            "unlimited-key",
			Name:           "unlimited",
			Status:         common.TokenStatusEnabled,
			RemainQuota:    -15,
			UsedQuota:      15,
			UnlimitedQuota: true,
		},
		{
			Id:          5,
			UserId:      11,
			Key:         "other-user-key",
			Name:        "other-user",
			Status:      common.TokenStatusExhausted,
			RemainQuota: 0,
			UsedQuota:   90,
		},
	}
	require.NoError(t, db.Create(&tokens).Error)

	result, err := ResetUserTokenQuotas(10)
	require.NoError(t, err)
	require.Equal(t, TokenQuotaResetResult{
		ResetCount:    4,
		RestoredQuota: 130,
	}, result)

	var actual []Token
	require.NoError(t, db.Order("id").Find(&actual).Error)
	require.Len(t, actual, 5)

	require.Equal(t, 100, actual[0].RemainQuota)
	require.Zero(t, actual[0].UsedQuota)
	require.Equal(t, common.TokenStatusEnabled, actual[0].Status)

	require.Equal(t, 50, actual[1].RemainQuota)
	require.Zero(t, actual[1].UsedQuota)
	require.Equal(t, common.TokenStatusDisabled, actual[1].Status)

	require.Equal(t, 25, actual[2].RemainQuota)
	require.Zero(t, actual[2].UsedQuota)
	require.Equal(t, common.TokenStatusExpired, actual[2].Status)

	require.Zero(t, actual[3].RemainQuota)
	require.Zero(t, actual[3].UsedQuota)
	require.True(t, actual[3].UnlimitedQuota)

	require.Zero(t, actual[4].RemainQuota)
	require.Equal(t, 90, actual[4].UsedQuota)
	require.Equal(t, common.TokenStatusExhausted, actual[4].Status)
}

func TestResetUserTokenQuotasRejectsInvalidUser(t *testing.T) {
	setupTokenQuotaResetTestDB(t)

	_, err := ResetUserTokenQuotas(0)
	require.Error(t, err)
}

func TestResetUserTokenQuotasIncludesPendingBatchUsage(t *testing.T) {
	db := setupTokenQuotaResetTestDB(t)
	token := Token{
		Id:          1,
		UserId:      10,
		Key:         "batch-key",
		Name:        "batch",
		Status:      common.TokenStatusEnabled,
		RemainQuota: 900,
		UsedQuota:   100,
	}
	require.NoError(t, db.Create(&token).Error)

	common.BatchUpdateEnabled = true
	require.NoError(t, DecreaseTokenQuota(token.Id, token.Key, 50))

	result, err := ResetUserTokenQuotas(10)
	require.NoError(t, err)
	require.Equal(t, 150, result.RestoredQuota)

	var actual Token
	require.NoError(t, db.First(&actual, token.Id).Error)
	require.Equal(t, 1000, actual.RemainQuota)
	require.Zero(t, actual.UsedQuota)
	require.NotContains(t, batchUpdateStores[BatchUpdateTypeTokenQuota], token.Id)
}

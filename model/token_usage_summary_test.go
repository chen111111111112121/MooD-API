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

func openTokenUsageSummaryTestDB(t *testing.T, suffix string) *gorm.DB {
	t.Helper()

	dsn := fmt.Sprintf(
		"file:%s_%s?mode=memory&cache=shared",
		strings.ReplaceAll(t.Name(), "/", "_"),
		suffix,
	)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	return db
}

func setupTokenUsageSummaryTestDBs(t *testing.T) (*gorm.DB, *gorm.DB) {
	t.Helper()

	originalDB := DB
	originalLogDB := LOG_DB
	originalRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false

	mainDB := openTokenUsageSummaryTestDB(t, "main")
	logDB := openTokenUsageSummaryTestDB(t, "logs")
	require.NoError(t, mainDB.AutoMigrate(&Token{}))
	require.NoError(t, logDB.AutoMigrate(&Log{}))
	DB = mainDB
	LOG_DB = logDB

	t.Cleanup(func() {
		for _, db := range []*gorm.DB{mainDB, logDB} {
			sqlDB, err := db.DB()
			if err == nil {
				_ = sqlDB.Close()
			}
		}
		DB = originalDB
		LOG_DB = originalLogDB
		common.RedisEnabled = originalRedisEnabled
	})

	return mainDB, logDB
}

func TestGetUserTokenUsageSummaryMergesSplitDatabases(t *testing.T) {
	mainDB, logDB := setupTokenUsageSummaryTestDBs(t)

	current := []Token{
		{
			Id:        1,
			UserId:    10,
			Key:       "current-key-0001",
			Name:      "current-name",
			Status:    common.TokenStatusEnabled,
			DeletedAt: gorm.DeletedAt{},
		},
		{
			Id:     2,
			UserId: 10,
			Key:    "zero-use-key-0002",
			Name:   "zero-use",
			Status: common.TokenStatusEnabled,
		},
		{
			Id:     4,
			UserId: 11,
			Key:    "other-user-key-0004",
			Name:   "other-user",
			Status: common.TokenStatusEnabled,
		},
	}
	require.NoError(t, mainDB.Create(&current).Error)

	deleted := Token{
		Id:     3,
		UserId: 10,
		Key:    "deleted-key-0003",
		Name:   "deleted-current-name",
		Status: common.TokenStatusEnabled,
	}
	require.NoError(t, mainDB.Create(&deleted).Error)
	require.NoError(t, mainDB.Delete(&deleted).Error)

	logs := []Log{
		{
			UserId:           10,
			CreatedAt:        100,
			Type:             LogTypeConsume,
			TokenId:          1,
			TokenName:        "old-name",
			Quota:            50,
			PromptTokens:     10,
			CompletionTokens: 20,
		},
		{
			UserId:    10,
			CreatedAt: 150,
			Type:      LogTypeRefund,
			TokenId:   1,
			TokenName: "old-name",
			Quota:     15,
		},
		{
			UserId:           10,
			CreatedAt:        120,
			Type:             LogTypeConsume,
			TokenId:          3,
			TokenName:        "deleted-historical-name",
			Quota:            20,
			PromptTokens:     3,
			CompletionTokens: 7,
		},
		{
			UserId:    10,
			CreatedAt: 200,
			Type:      LogTypeConsume,
			TokenId:   1,
			TokenName: "outside-end",
			Quota:     999,
		},
		{
			UserId:    11,
			CreatedAt: 110,
			Type:      LogTypeConsume,
			TokenId:   4,
			TokenName: "other-user",
			Quota:     777,
		},
	}
	require.NoError(t, logDB.Create(&logs).Error)

	rows, err := GetUserTokenUsageSummary(10, 100, 200)
	require.NoError(t, err)
	require.Len(t, rows, 3)

	require.Equal(t, TokenUsageSummary{
		TokenID:          1,
		TokenName:        "current-name",
		MaskedKey:        MaskTokenKey("current-key-0001"),
		ConsumedQuota:    50,
		RefundedQuota:    15,
		NetQuota:         35,
		RequestCount:     1,
		PromptTokens:     10,
		CompletionTokens: 20,
		TotalTokens:      30,
	}, rows[0])

	require.Equal(t, TokenUsageSummary{
		TokenID:   2,
		TokenName: "zero-use",
		MaskedKey: MaskTokenKey("zero-use-key-0002"),
	}, rows[1])

	require.Equal(t, TokenUsageSummary{
		TokenID:          3,
		TokenName:        "deleted-historical-name",
		Deleted:          true,
		ConsumedQuota:    20,
		NetQuota:         20,
		RequestCount:     1,
		PromptTokens:     3,
		CompletionTokens: 7,
		TotalTokens:      10,
	}, rows[2])
}

func TestGetUserTokenUsageSummaryRejectsInvalidRange(t *testing.T) {
	setupTokenUsageSummaryTestDBs(t)

	_, err := GetUserTokenUsageSummary(10, 200, 100)
	require.Error(t, err)
}

package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

type TokenQuotaResetResult struct {
	ResetCount    int `json:"reset_count"`
	RestoredQuota int `json:"restored_quota"`
}

func ResetUserTokenQuotas(userID int) (TokenQuotaResetResult, error) {
	if userID <= 0 {
		return TokenQuotaResetResult{}, errors.New("user ID is invalid")
	}

	tokenQuotaMutationGuard.Lock()
	defer tokenQuotaMutationGuard.Unlock()
	tokenQuotaCacheUpdates.Wait()

	var tokens []Token
	result := TokenQuotaResetResult{}

	batchUpdateLocks[BatchUpdateTypeTokenQuota].Lock()
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.
			Select([]string{"id", "key", "used_quota"}).
			Where("user_id = ?", userID).
			Find(&tokens).Error; err != nil {
			return err
		}

		result.ResetCount = len(tokens)
		for _, token := range tokens {
			pendingQuotaDelta :=
				batchUpdateStores[BatchUpdateTypeTokenQuota][token.Id]
			result.RestoredQuota += token.UsedQuota - pendingQuotaDelta
		}

		if len(tokens) == 0 {
			return nil
		}

		if err := tx.Model(&Token{}).
			Where("user_id = ?", userID).
			Updates(map[string]interface{}{
				"remain_quota": gorm.Expr("remain_quota + used_quota"),
				"used_quota":   0,
			}).Error; err != nil {
			return err
		}

		if err := tx.Model(&Token{}).
			Where(
				"user_id = ? AND status = ? AND remain_quota > 0",
				userID,
				common.TokenStatusExhausted,
			).
			Update("status", common.TokenStatusEnabled).Error; err != nil {
			return err
		}

		return nil
	})
	if err == nil {
		for _, token := range tokens {
			delete(batchUpdateStores[BatchUpdateTypeTokenQuota], token.Id)
		}
	}
	batchUpdateLocks[BatchUpdateTypeTokenQuota].Unlock()
	if err != nil {
		return TokenQuotaResetResult{}, err
	}

	if common.RedisEnabled {
		for _, token := range tokens {
			if cacheErr := cacheDeleteToken(token.Key); cacheErr != nil {
				common.SysLog("failed to invalidate token cache after quota reset: " + cacheErr.Error())
			}
		}
	}

	return result, nil
}

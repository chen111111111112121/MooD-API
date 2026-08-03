package model

import (
	"errors"
	"sort"
)

type TokenUsageSummary struct {
	TokenID          int    `json:"token_id"`
	TokenName        string `json:"token_name"`
	MaskedKey        string `json:"masked_key"`
	Deleted          bool   `json:"deleted"`
	ConsumedQuota    int    `json:"consumed_quota"`
	RefundedQuota    int    `json:"refunded_quota"`
	NetQuota         int    `json:"net_quota"`
	RequestCount     int    `json:"request_count"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
}

type tokenUsageLogAggregate struct {
	TokenID          int    `gorm:"column:token_id"`
	TokenName        string `gorm:"column:token_name"`
	ConsumedQuota    int    `gorm:"column:consumed_quota"`
	RefundedQuota    int    `gorm:"column:refunded_quota"`
	RequestCount     int    `gorm:"column:request_count"`
	PromptTokens     int    `gorm:"column:prompt_tokens"`
	CompletionTokens int    `gorm:"column:completion_tokens"`
}

func GetUserTokenUsageSummary(userID int, startTime, endTime int64) ([]TokenUsageSummary, error) {
	if userID <= 0 {
		return nil, errors.New("user ID is invalid")
	}
	if startTime < 0 || endTime <= startTime {
		return nil, errors.New("time range is invalid")
	}

	var tokens []Token
	if err := DB.
		Select([]string{"id", "name", "key"}).
		Where("user_id = ?", userID).
		Order("id").
		Find(&tokens).Error; err != nil {
		return nil, err
	}

	var aggregates []tokenUsageLogAggregate
	if err := LOG_DB.
		Table("logs").
		Select(
			`token_id,
			MAX(token_name) AS token_name,
			SUM(CASE WHEN type = ? THEN quota ELSE 0 END) AS consumed_quota,
			SUM(CASE WHEN type = ? THEN quota ELSE 0 END) AS refunded_quota,
			SUM(CASE WHEN type = ? THEN 1 ELSE 0 END) AS request_count,
			SUM(CASE WHEN type = ? THEN prompt_tokens ELSE 0 END) AS prompt_tokens,
			SUM(CASE WHEN type = ? THEN completion_tokens ELSE 0 END) AS completion_tokens`,
			LogTypeConsume,
			LogTypeRefund,
			LogTypeConsume,
			LogTypeConsume,
			LogTypeConsume,
		).
		Where("user_id = ?", userID).
		Where("created_at >= ? AND created_at < ?", startTime, endTime).
		Where("token_id > 0").
		Where("type IN ?", []int{LogTypeConsume, LogTypeRefund}).
		Group("token_id").
		Scan(&aggregates).Error; err != nil {
		return nil, err
	}

	rowsByTokenID := make(map[int]*TokenUsageSummary, len(tokens)+len(aggregates))
	for _, token := range tokens {
		rowsByTokenID[token.Id] = &TokenUsageSummary{
			TokenID:   token.Id,
			TokenName: token.Name,
			MaskedKey: token.GetMaskedKey(),
		}
	}

	for _, aggregate := range aggregates {
		row, exists := rowsByTokenID[aggregate.TokenID]
		if !exists {
			row = &TokenUsageSummary{
				TokenID:   aggregate.TokenID,
				TokenName: aggregate.TokenName,
				Deleted:   true,
			}
			rowsByTokenID[aggregate.TokenID] = row
		}
		row.ConsumedQuota = aggregate.ConsumedQuota
		row.RefundedQuota = aggregate.RefundedQuota
		row.NetQuota = aggregate.ConsumedQuota - aggregate.RefundedQuota
		row.RequestCount = aggregate.RequestCount
		row.PromptTokens = aggregate.PromptTokens
		row.CompletionTokens = aggregate.CompletionTokens
		row.TotalTokens = aggregate.PromptTokens + aggregate.CompletionTokens
	}

	tokenIDs := make([]int, 0, len(rowsByTokenID))
	for tokenID := range rowsByTokenID {
		tokenIDs = append(tokenIDs, tokenID)
	}
	sort.Ints(tokenIDs)

	rows := make([]TokenUsageSummary, 0, len(tokenIDs))
	for _, tokenID := range tokenIDs {
		rows = append(rows, *rowsByTokenID[tokenID])
	}
	return rows, nil
}

package db

import (
	"context"
	"fmt"
)

// GetUsageHistoryForKeySince returns usageHistory rows attributed to one client
// API key (masked form in clientKey, raw or masked form in apiKey), newest
// first. A user dashboard reads only its own rows through this; no aggregate
// table carries the client-key dimension.
func (r *Repo) GetUsageHistoryForKeySince(ctx context.Context, cutoff, rawKey, maskedKey string) ([]UsageHistoryRow, error) {
	query := usageHistoryColumns + `
		WHERE (COALESCE(clientKey, '') = ? OR COALESCE(apiKey, '') = ? OR COALESCE(apiKey, '') = ?)`
	args := []any{maskedKey, rawKey, maskedKey}
	if cutoff != "" {
		query += ` AND timestamp >= ?`
		args = append(args, cutoff)
	}
	query += ` ORDER BY timestamp DESC LIMIT 50000`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query usageHistory for api key: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var res []UsageHistoryRow
	for rows.Next() {
		var row UsageHistoryRow
		if err := rows.Scan(
			&row.Timestamp, &row.Provider, &row.Model, &row.ConnectionID,
			&row.APIKey, &row.Endpoint, &row.PromptTokens, &row.CompletionTokens,
			&row.Cost, &row.Status, &row.Tokens,
		); err != nil {
			return nil, fmt.Errorf("scan usageHistory for api key: %w", err)
		}
		res = append(res, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usageHistory for api key: %w", err)
	}
	return res, nil
}

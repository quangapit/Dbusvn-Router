package dashboard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"dbusvn/router/internal/auth"
	"dbusvn/router/internal/db"
	"dbusvn/router/internal/handlers/chat"
	"dbusvn/router/internal/handlerutil"
	"dbusvn/router/internal/keikey"
	"dbusvn/router/internal/models"
)

// ---------------------------------------------------------------------------
// Per-user API key: admin issues it on the account, the user sees it read-only
// on their Endpoint & Key page and its spend on their own Usage page.
// ---------------------------------------------------------------------------

func userKeyRefreshDuration(days, hours int) time.Duration {
	if days < 0 {
		days = 0
	}
	if hours < 0 {
		hours = 0
	}
	total := days*24 + hours
	if total <= 0 {
		return 0
	}
	return time.Duration(total) * time.Hour
}

func nextUserKeyRefresh(refreshDays, refreshHours int, refreshedAt string) string {
	dur := userKeyRefreshDuration(refreshDays, refreshHours)
	if dur <= 0 {
		return ""
	}
	base, err := time.Parse(time.RFC3339, strings.TrimSpace(refreshedAt))
	if err != nil {
		return ""
	}
	return base.Add(dur).UTC().Format(time.RFC3339)
}

// ensureUserAPIKey creates the account's linked key on first use. An empty
// allowlist means every model is allowed; the admin restricts it per user from
// Key settings.
func (h *DashboardHandler) ensureUserAPIKey(ctx context.Context, user *db.DashboardUser) (*models.APIKey, error) {
	if user.APIKeyID != "" {
		if k, err := h.Repo.GetApiKeyByID(user.APIKeyID); err != nil {
			return nil, err
		} else if k != nil {
			return k, nil
		}
	}
	id := uuid.NewString()
	secret := "sk-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	now := time.Now().UTC().Format(time.RFC3339)
	params := db.CreateApiKeyParams{
		ID:         id,
		Key:        secret,
		Name:       "user:" + user.Username,
		MachineID:  "dashboard-user:" + user.ID,
		KeyDisplay: keikey.Mask(secret),
	}
	if err := h.Repo.CreateApiKeyWithLimits(ctx, params); err != nil {
		return nil, fmt.Errorf("create user api key: %w", err)
	}
	if err := h.Repo.SetDashboardUserAPIKey(ctx, user.ID, id, user.APIKeyRefreshDays, user.APIKeyRefreshHours, now); err != nil {
		_ = h.Repo.DeleteApiKey(id)
		return nil, fmt.Errorf("link user api key: %w", err)
	}
	_ = h.setKeyMeta(ctx, id, user.ID, "", user.APIKeyRefreshDays, user.APIKeyRefreshHours, now)
	user.APIKeyID = id
	user.APIKeyRefreshedAt = now
	return h.Repo.GetApiKeyByID(id)
}

func (h *DashboardHandler) rotateUserAPIKey(ctx context.Context, user *db.DashboardUser) (*models.APIKey, error) {
	key, err := h.ensureUserAPIKey(ctx, user)
	if err != nil || key == nil {
		return key, err
	}
	plaintext := "sk-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := h.Repo.RotateApiKeySecret(key.ID, plaintext, keikey.Mask(plaintext)); err != nil {
		return nil, fmt.Errorf("rotate user api key: %w", err)
	}
	keikey.DefaultAuthCache().InvalidateByID(key.ID)
	now := time.Now().UTC().Format(time.RFC3339)
	if err := h.Repo.SetDashboardUserAPIKey(ctx, user.ID, key.ID, user.APIKeyRefreshDays, user.APIKeyRefreshHours, now); err != nil {
		return nil, fmt.Errorf("stamp user key refresh: %w", err)
	}
	meta, _ := h.keyMeta(ctx, key.ID)
	refreshDays, refreshHours := meta.RefreshDays, meta.RefreshHours
	if refreshDays == 0 && refreshHours == 0 {
		refreshDays, refreshHours = user.APIKeyRefreshDays, user.APIKeyRefreshHours
	}
	_ = h.setKeyMeta(ctx, key.ID, user.ID, meta.ParentKeyID, refreshDays, refreshHours, now)
	user.APIKeyRefreshedAt = now
	return h.Repo.GetApiKeyByID(key.ID)
}

// refreshUserAPIKeyIfDue rotates a key whose automatic refresh interval has
// elapsed and returns the (possibly new) key.
func (h *DashboardHandler) refreshUserAPIKeyIfDue(ctx context.Context, user *db.DashboardUser) (*models.APIKey, bool, error) {
	if user == nil || user.APIKeyID == "" {
		return nil, false, nil
	}
	key, err := h.Repo.GetApiKeyByID(user.APIKeyID)
	if err != nil || key == nil {
		return key, false, err
	}
	if dur := userKeyRefreshDuration(user.APIKeyRefreshDays, user.APIKeyRefreshHours); dur <= 0 {
		return key, false, nil
	}
	baseStr := user.APIKeyRefreshedAt
	if baseStr == "" {
		baseStr = user.CreatedAt
	}
	base, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(baseStr))
	if parseErr != nil {
		base = time.Now()
	}
	if time.Now().Before(base.Add(userKeyRefreshDuration(user.APIKeyRefreshDays, user.APIKeyRefreshHours))) {
		return key, false, nil
	}
	rotated, err := h.rotateUserAPIKey(ctx, user)
	return rotated, err == nil, err
}

// StartUserAPIKeyRotation runs the scheduled key rotation for account-linked
// keys. Lazy checks on the dashboard request paths also catch a due key
// between ticks.
func StartUserAPIKeyRotation(ctx context.Context, repo *db.Repo) {
	if repo == nil {
		return
	}
	go func() {
		run := func() {
			runUserAPIKeyRotation(ctx, repo)
		}
		run()
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}

// changeAccountPassword changes the signed-in account's own password and bumps
// its per-account token version. The caller re-signs its cookie with the new
// UTV so the session that made the change stays signed in.
func (h *DashboardHandler) changeAccountPassword(ctx context.Context, claims *auth.SessionClaims, currentPassword, newPassword string) error {
	if claims == nil || claims.UserID == "" {
		return errors.New("Account session required")
	}
	if len(strings.TrimSpace(newPassword)) < 6 {
		return errors.New("Password must be at least 6 characters")
	}
	user, err := h.Repo.GetDashboardUserByID(ctx, claims.UserID)
	if err != nil || user == nil || user.IsActive != 1 {
		return errors.New("Account is disabled or missing")
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(currentPassword)) != nil {
		return errors.New("Invalid current password")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := h.Repo.UpdateDashboardUserPassword(ctx, user.ID, string(hash)); err != nil {
		return err
	}
	updated, err := h.Repo.GetDashboardUserByID(ctx, user.ID)
	if err != nil || updated == nil {
		return errors.New("Failed to reload account")
	}
	claims.UTV = updated.TokenVersion
	claims.Username = updated.Username
	claims.Role = updated.Role
	return nil
}

func (h *DashboardHandler) deleteLinkedAPIKey(ctx context.Context, user *db.DashboardUser) {
	if user == nil {
		return
	}
	h.deleteAllUserKeys(ctx, user)
}

func (h *DashboardHandler) accountKeyView(ctx context.Context, user *db.DashboardUser, key *models.APIKey, includeSecret bool) map[string]any {
	if key == nil {
		return nil
	}
	allowed := []string{}
	unrestricted := false
	if patterns, err := h.Repo.GetAllowedModelsContext(ctx, key.ID); err == nil {
		if len(patterns) == 0 {
			unrestricted = true
		}
		for _, p := range patterns {
			if p == db.SentinelDenyAll {
				continue
			}
			allowed = append(allowed, p)
		}
	}
	used, err := h.Repo.GetApiKeyTokenUsageByID(ctx, key.ID)
	if err != nil {
		used = 0
	}
	secret := ""
	if includeSecret && !db.IsHashedKeyRow(key) {
		secret = key.Key
	}
	meta, _ := h.keyMeta(ctx, key.ID)
	refreshDays, refreshHours, refreshedAt := meta.RefreshDays, meta.RefreshHours, meta.RefreshedAt
	if key.ID == user.APIKeyID && refreshDays == 0 && refreshHours == 0 && refreshedAt == "" {
		refreshDays, refreshHours, refreshedAt = user.APIKeyRefreshDays, user.APIKeyRefreshHours, user.APIKeyRefreshedAt
	}
	createdBy := "admin"
	if meta.ParentKeyID != "" {
		createdBy = "user"
	}
	view := map[string]any{
		"id":            key.ID,
		"name":          stringOrEmpty(key.Name),
		"keyDisplay":    apiKeyDisplay(key),
		"isActive":      key.IsActive == 1,
		"allowedModels": allowed,
		"unrestricted":  unrestricted,
		"tokenQuota":    intOrZero(key.TokenQuota),
		"contextLimit":  intOrZero(key.ContextLimit),
		"usedTokens":    used,
		"expiresAt":     stringOrEmpty(key.ExpiresAt),
		"refreshDays":   refreshDays,
		"refreshHours":  refreshHours,
		"refreshedAt":   refreshedAt,
		"nextRefreshAt": nextUserKeyRefresh(refreshDays, refreshHours, refreshedAt),
		"isPrimary":     key.ID == user.APIKeyID,
		"createdBy":     createdBy,
	}
	if includeSecret {
		view["key"] = secret
	}
	return view
}

// accountViewWithKey decorates a base account row for the admin list.
func (h *DashboardHandler) accountViewWithKey(ctx context.Context, user db.DashboardUser) map[string]any {
	view := accountView(user)
	ids, _ := h.ownedKeyIDs(ctx, user.ID)
	count := len(ids)
	if user.APIKeyID != "" {
		found := false
		for _, id := range ids {
			if id == user.APIKeyID {
				found = true
				break
			}
		}
		if !found {
			count++
		}
		if key, _, err := h.refreshUserAPIKeyIfDue(ctx, &user); err == nil && key != nil {
			view["apiKey"] = h.accountKeyView(ctx, &user, key, false)
		}
	}
	view["apiKeyCount"] = count
	return view
}

// HandleGetAccountAPIKey handles GET /api/accounts/{id}/api-key (admin only).
func (h *DashboardHandler) HandleGetAccountAPIKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	user, err := h.Repo.GetDashboardUserByID(r.Context(), id)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if user == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Account not found")
		return
	}
	primary, err := h.ensurePrimaryMeta(r.Context(), user)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if primary == nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "Failed to issue primary API key")
		return
	}
	key, _, err := h.refreshKeyIfDue(r.Context(), primary.ID)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if key == nil {
		key = primary
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"account": h.accountViewWithKey(r.Context(), *user),
		"apiKey":  h.accountKeyView(r.Context(), user, key, true),
	})
}

// HandleSaveAccountAPIKey handles PUT /api/accounts/{id}/api-key (admin only):
// allowed models, token limit, expiry and automatic refresh interval.
func (h *DashboardHandler) HandleSaveAccountAPIKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	user, err := h.Repo.GetDashboardUserByID(r.Context(), id)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if user == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Account not found")
		return
	}
	var body struct {
		AllowedModels []string `json:"allowedModels"`
		TokenQuota    *int     `json:"tokenQuota"`
		ExpiresAt     *string  `json:"expiresAt"`
		RefreshDays   *int     `json:"refreshDays"`
		RefreshHours  *int     `json:"refreshHours"`
		RotateNow     bool     `json:"rotateNow"`
	}
	if err := readLimitedJSON(r, &body); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	patterns := cleanModelPatterns(body.AllowedModels)
	patterns, err = validateModelAllowlist(patterns)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	// An empty list is the gateway's established "every model allowed" state.
	quota := intOrZero(userQuotaOf(body.TokenQuota))
	if quota < 0 {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "tokenQuota must be zero or a positive count")
		return
	}
	expiresAt := ""
	if body.ExpiresAt != nil {
		expiresAt = strings.TrimSpace(*body.ExpiresAt)
		if err := validateAPIKeyExpiry(expiresAt); err != nil {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	refreshDays := user.APIKeyRefreshDays
	if body.RefreshDays != nil {
		refreshDays = *body.RefreshDays
		if refreshDays < 0 || refreshDays > 3650 {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "refreshDays must be between 0 and 3650")
			return
		}
	}
	refreshHours := user.APIKeyRefreshHours
	if body.RefreshHours != nil {
		refreshHours = *body.RefreshHours
		if refreshHours < 0 || refreshHours > 87600 {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "refreshHours must be between 0 and 87600")
			return
		}
	}
	if refreshDays*24+refreshHours > 3650*24 {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "total refresh interval is too large")
		return
	}
	key, err := h.ensurePrimaryMeta(r.Context(), user)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	existing, err := h.Repo.GetApiKeyByID(key.ID)
	if err != nil || existing == nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to reload api key")
		return
	}
	if err := h.Repo.SetApiKeyBudget(key.ID, quota, intOrZero(existing.QueueTimeoutMs)); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.Repo.SetApiKeyExpiry(key.ID, expiresAt); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.Repo.SetAllowedModels(key.ID, patterns); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Policy writes must drop any cached auth row, otherwise a newly restricted
	// or expired key keeps authenticating until the cache TTL lapses.
	keikey.DefaultAuthCache().InvalidateByID(key.ID)
	refreshedAt := user.APIKeyRefreshedAt
	refreshChanged := refreshDays != user.APIKeyRefreshDays || refreshHours != user.APIKeyRefreshHours
	if (refreshDays > 0 || refreshHours > 0) && (refreshedAt == "" || refreshChanged) {
		refreshedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if err := h.Repo.SetDashboardUserAPIKey(r.Context(), user.ID, key.ID, refreshDays, refreshHours, refreshedAt); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = h.setKeyMeta(r.Context(), key.ID, user.ID, "", refreshDays, refreshHours, refreshedAt)
	h.propagatePrimaryPolicy(r.Context(), key.ID, patterns, quota, expiresAt, intOrZero(key.ContextLimit))
	user.APIKeyRefreshDays = refreshDays
	user.APIKeyRefreshHours = refreshHours
	user.APIKeyRefreshedAt = refreshedAt
	if body.RotateNow {
		key, err = h.rotateUserAPIKey(r.Context(), user)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		user.APIKeyRefreshedAt = time.Now().UTC().Format(time.RFC3339)
	}
	reloaded, err := h.Repo.GetApiKeyByID(key.ID)
	if err != nil || reloaded == nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to reload api key")
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"apiKey":  h.accountKeyView(r.Context(), user, reloaded, true),
	})
}

func userQuotaOf(v *int) *int {
	if v == nil {
		zero := 0
		return &zero
	}
	return v
}

// HandleGetUserEndpoint handles GET /api/user/endpoint: the signed-in
// account's own endpoint, admin-issued key and allowed models.
func (h *DashboardHandler) HandleGetUserEndpoint(w http.ResponseWriter, r *http.Request) {
	claims := auth.SessionClaimSet(r)
	if claims == nil || claims.UserID == "" {
		handlerutil.WriteJSONError(w, http.StatusUnauthorized, "Account login required")
		return
	}
	user, err := h.Repo.GetDashboardUserByID(r.Context(), claims.UserID)
	if err != nil || user == nil || user.IsActive != 1 {
		handlerutil.WriteJSONError(w, http.StatusUnauthorized, "Account is disabled or missing")
		return
	}
	key, _, err := h.refreshUserAPIKeyIfDue(r.Context(), user)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if key == nil {
		key, err = h.ensurePrimaryMeta(r.Context(), user)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"username":     user.Username,
		"role":         user.Role,
		"endpointPath": "/v1",
		"apiKey":       h.accountKeyView(r.Context(), user, key, true),
	})
}

func userAnalyticsWindow(raw string, now time.Time) (string, string) {
	raw = strings.TrimSpace(strings.ToLower(raw))
	switch raw {
	case "today":
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		return start.UTC().Format(time.RFC3339), "today"
	case "24h":
		return now.Add(-24 * time.Hour).UTC().Format(time.RFC3339), "24h"
	case "30d":
		return now.AddDate(0, 0, -30).UTC().Format(time.RFC3339), "30d"
	case "90d":
		return now.AddDate(0, 0, -90).UTC().Format(time.RFC3339), "90d"
	case "all":
		return "", "all"
	}
	if n, err := strconv.Atoi(strings.TrimSuffix(raw, "d")); err == nil && n > 0 && strings.HasSuffix(raw, "d") && n <= 3650 {
		return now.AddDate(0, 0, -n).UTC().Format(time.RFC3339), raw
	}
	return now.AddDate(0, 0, -7).UTC().Format(time.RFC3339), "7d"
}

func (h *DashboardHandler) allUserKeys(ctx context.Context, user *db.DashboardUser) ([]*models.APIKey, error) {
	primary, err := h.ensurePrimaryMeta(ctx, user)
	if err != nil {
		return nil, err
	}
	ids, err := h.ownedKeyIDs(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if primary != nil {
		found := false
		for _, id := range ids {
			if id == primary.ID {
				found = true
				break
			}
		}
		if !found {
			ids = append([]string{primary.ID}, ids...)
		}
	}
	keys := make([]*models.APIKey, 0, len(ids))
	for _, id := range ids {
		key, _, err := h.refreshKeyIfDue(ctx, id)
		if err != nil || key == nil {
			continue
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func (h *DashboardHandler) buildUserAnalytics(ctx context.Context, user *db.DashboardUser, period string) (map[string]any, error) {
	cutoff, label := userAnalyticsWindow(period, time.Now())
	keys, err := h.allUserKeys(ctx, user)
	if err != nil {
		return nil, err
	}
	rows := make([]db.UsageHistoryRow, 0, 128)
	for _, key := range keys {
		keyRows, err := h.Repo.GetUsageHistoryForKeySince(ctx, cutoff, key.Key, apiKeyDisplay(key))
		if err != nil {
			return nil, err
		}
		rows = append(rows, keyRows...)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].Timestamp > rows[j].Timestamp
	})
	type modelRow struct {
		Model            string  `json:"model"`
		Provider         string  `json:"provider"`
		Requests         int     `json:"requests"`
		PromptTokens     int     `json:"promptTokens"`
		CompletionTokens int     `json:"completionTokens"`
		Cost             float64 `json:"cost"`
	}
	byModel := map[string]*modelRow{}
	totalReq, totalErr, totalPrompt, totalCompletion := 0, 0, 0, 0
	totalCost := 0.0
	recent := make([]map[string]any, 0, 20)
	for _, row := range rows {
		totalReq++
		status := strings.ToLower(strings.TrimSpace(row.Status))
		if status != "" && status != "ok" && status != "success" {
			totalErr++
		}
		totalPrompt += row.PromptTokens
		totalCompletion += row.CompletionTokens
		totalCost += row.Cost
		mk := row.Model + "|" + row.Provider
		m := byModel[mk]
		if m == nil {
			m = &modelRow{Model: row.Model, Provider: row.Provider}
			byModel[mk] = m
		}
		m.Requests++
		m.PromptTokens += row.PromptTokens
		m.CompletionTokens += row.CompletionTokens
		m.Cost += row.Cost
		if len(recent) < 20 {
			recent = append(recent, map[string]any{
				"timestamp":        row.Timestamp,
				"model":            row.Model,
				"provider":         row.Provider,
				"status":           row.Status,
				"promptTokens":     row.PromptTokens,
				"completionTokens": row.CompletionTokens,
				"cost":             row.Cost,
			})
		}
	}
	models := make([]modelRow, 0, len(byModel))
	for _, m := range byModel {
		models = append(models, *m)
	}
	sort.Slice(models, func(i, j int) bool {
		ti := models[i].PromptTokens + models[i].CompletionTokens
		tj := models[j].PromptTokens + models[j].CompletionTokens
		if ti != tj {
			return ti > tj
		}
		return models[i].Model < models[j].Model
	})
	return map[string]any{
		"period":           label,
		"requests":         totalReq,
		"errors":           totalErr,
		"promptTokens":     totalPrompt,
		"completionTokens": totalCompletion,
		"totalTokens":      totalPrompt + totalCompletion,
		"cost":             totalCost,
		"byModel":          models,
		"recent":           recent,
	}, nil
}

// HandleGetUserModels handles GET /api/user/models: the model ids the signed-in
// account may call. Restricted keys list their allowed patterns/ids; an
// unrestricted key lists what this gateway currently publishes.
func (h *DashboardHandler) HandleGetUserModels(w http.ResponseWriter, r *http.Request) {
	claims := auth.SessionClaimSet(r)
	if claims == nil || claims.UserID == "" {
		handlerutil.WriteJSONError(w, http.StatusUnauthorized, "Account login required")
		return
	}
	user, err := h.Repo.GetDashboardUserByID(r.Context(), claims.UserID)
	if err != nil || user == nil || user.IsActive != 1 {
		handlerutil.WriteJSONError(w, http.StatusUnauthorized, "Account is disabled or missing")
		return
	}
	key, _, err := h.refreshUserAPIKeyIfDue(r.Context(), user)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if key == nil {
		key, err = h.ensurePrimaryMeta(r.Context(), user)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	allowed := []string{}
	unrestricted := false
	if patterns, err := h.Repo.GetAllowedModelsContext(r.Context(), key.ID); err == nil {
		if len(patterns) == 0 {
			unrestricted = true
		}
		for _, pattern := range patterns {
			if pattern == db.SentinelDenyAll {
				continue
			}
			allowed = append(allowed, pattern)
		}
	}
	modelsList := allowed
	if unrestricted {
		modelsList = h.routableModelIDs(r)
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"unrestricted":  unrestricted,
		"allowedModels": allowed,
		"models":        modelsList,
	})
}

func (h *DashboardHandler) routableModelIDs(r *http.Request) []string {
	ch := h.ChatH
	if ch == nil {
		ch = chat.NewChatHandler(h.Repo)
	}
	result := ch.BuildModelsListResult(r.Context(), chat.ListModeConnected)
	ids := make([]string, 0, len(result.Models))
	for _, m := range result.Models {
		if m.ID != "" {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

// HandleGetUserAnalytics handles GET /api/user/analytics: only rows attributed
// to the signed-in account's own issued key.
func (h *DashboardHandler) HandleGetUserAnalytics(w http.ResponseWriter, r *http.Request) {
	claims := auth.SessionClaimSet(r)
	if claims == nil || claims.UserID == "" {
		handlerutil.WriteJSONError(w, http.StatusUnauthorized, "Account login required")
		return
	}
	user, err := h.Repo.GetDashboardUserByID(r.Context(), claims.UserID)
	if err != nil || user == nil || user.IsActive != 1 {
		handlerutil.WriteJSONError(w, http.StatusUnauthorized, "Account is disabled or missing")
		return
	}
	key, _, err := h.refreshUserAPIKeyIfDue(r.Context(), user)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if key == nil {
		key, err = h.ensurePrimaryMeta(r.Context(), user)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	_ = key
	resp, err := h.buildUserAnalytics(r.Context(), user, r.URL.Query().Get("period"))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, resp)
}

// HandleAccountUsage handles GET /api/accounts/{id}/usage (admin only).
func (h *DashboardHandler) HandleAccountUsage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	user, err := h.Repo.GetDashboardUserByID(r.Context(), id)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if user == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Account not found")
		return
	}
	key, _, err := h.refreshUserAPIKeyIfDue(r.Context(), user)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if key == nil {
		key, err = h.ensurePrimaryMeta(r.Context(), user)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	_ = key
	resp, err := h.buildUserAnalytics(r.Context(), user, r.URL.Query().Get("period"))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp["username"] = user.Username
	handlerutil.WriteJSON(w, http.StatusOK, resp)
}

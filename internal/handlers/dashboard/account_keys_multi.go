package dashboard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"dbusvn/router/internal/auth"
	"dbusvn/router/internal/db"
	"dbusvn/router/internal/handlerutil"
	"dbusvn/router/internal/keikey"
	"dbusvn/router/internal/log"
	"dbusvn/router/internal/models"
)

// ---------------------------------------------------------------------------
// Multi-key support for dashboard user accounts.
//
// Every key owned by a user carries ownerUserId in apiKeys. The admin-issued
// primary key (dashboard_users.apiKeyId) is the parent for keys the user
// creates themselves: those child keys copy the primary key's model allowlist,
// token quota and expiry, and follow later primary-policy changes. Admin can
// create any number of additional keys for a user; each has its own policy and
// refresh schedule.
// ---------------------------------------------------------------------------

type apiKeyMeta struct {
	OwnerUserID  string
	ParentKeyID  string
	RefreshDays  int
	RefreshHours int
	RefreshedAt  string
}

func (h *DashboardHandler) keyMeta(ctx context.Context, keyID string) (apiKeyMeta, error) {
	var m apiKeyMeta
	err := h.Repo.RawDB().QueryRowContext(ctx,
		`SELECT COALESCE(ownerUserId, ''), COALESCE(parentKeyId, ''), COALESCE(refreshDays, 0),
		        COALESCE(refreshHours, 0), COALESCE(refreshedAt, '')
		   FROM apiKeys WHERE id = ?`, keyID).
		Scan(&m.OwnerUserID, &m.ParentKeyID, &m.RefreshDays, &m.RefreshHours, &m.RefreshedAt)
	if err != nil {
		return m, fmt.Errorf("read api key meta %s: %w", keyID, err)
	}
	return m, nil
}

func (h *DashboardHandler) setKeyMeta(ctx context.Context, keyID, ownerUserID, parentKeyID string, refreshDays, refreshHours int, refreshedAt string) error {
	_, err := h.Repo.RawDB().ExecContext(ctx,
		`UPDATE apiKeys SET ownerUserId = ?, parentKeyId = ?, refreshDays = ?, refreshHours = ?, refreshedAt = ? WHERE id = ?`,
		ownerUserID, parentKeyID, refreshDays, refreshHours, refreshedAt, keyID)
	if err != nil {
		return fmt.Errorf("write api key meta %s: %w", keyID, err)
	}
	return nil
}

func (h *DashboardHandler) setChildRequestedLimits(ctx context.Context, keyID string, quota, contextLimit int) error {
	_, err := h.Repo.RawDB().ExecContext(ctx,
		`UPDATE apiKeys SET requestedTokenQuota = ?, requestedContextLimit = ? WHERE id = ?`,
		quota, contextLimit, keyID)
	if err != nil {
		return fmt.Errorf("write child key limits %s: %w", keyID, err)
	}
	return nil
}

func (h *DashboardHandler) childRequestedLimits(ctx context.Context, keyID string) (int, int) {
	var quota, contextLimit int
	if err := h.Repo.RawDB().QueryRowContext(ctx,
		`SELECT COALESCE(requestedTokenQuota, 0), COALESCE(requestedContextLimit, 0) FROM apiKeys WHERE id = ?`,
		keyID).Scan(&quota, &contextLimit); err != nil {
		return 0, 0
	}
	return quota, contextLimit
}

// cappedLimit clamps a user-requested ceiling to the admin-issued key's limit.
// Zero on the admin key means unlimited, so the user's own cap is kept; zero on
// the requested side means inherit the admin key's ceiling.
func cappedLimit(requested, admin int) int {
	if admin <= 0 {
		return requested
	}
	if requested <= 0 || requested > admin {
		return admin
	}
	return requested
}

func (h *DashboardHandler) ownedKeyIDs(ctx context.Context, ownerUserID string) ([]string, error) {
	rows, err := h.Repo.RawDB().QueryContext(ctx,
		`SELECT id FROM apiKeys WHERE ownerUserId = ? ORDER BY createdAt ASC`, ownerUserID)
	if err != nil {
		return nil, fmt.Errorf("list owned api keys: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan owned api key: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ensurePrimaryMeta guarantees the primary admin-issued key exists, belongs to
// the user, and has migrated any legacy refresh schedule from dashboard_users.
func (h *DashboardHandler) ensurePrimaryMeta(ctx context.Context, user *db.DashboardUser) (*models.APIKey, error) {
	key, err := h.ensureUserAPIKey(ctx, user)
	if err != nil || key == nil {
		return key, err
	}
	meta, metaErr := h.keyMeta(ctx, key.ID)
	if metaErr != nil {
		meta = apiKeyMeta{}
	}
	changed := false
	if meta.OwnerUserID != user.ID {
		meta.OwnerUserID = user.ID
		changed = true
	}
	if meta.ParentKeyID != "" {
		meta.ParentKeyID = ""
		changed = true
	}
	if meta.RefreshDays == 0 && meta.RefreshHours == 0 {
		if user.APIKeyRefreshDays > 0 || user.APIKeyRefreshHours > 0 {
			meta.RefreshDays = user.APIKeyRefreshDays
			meta.RefreshHours = user.APIKeyRefreshHours
			changed = true
		}
	}
	if meta.RefreshedAt == "" && (meta.RefreshDays > 0 || meta.RefreshHours > 0) {
		meta.RefreshedAt = user.APIKeyRefreshedAt
		if meta.RefreshedAt == "" {
			meta.RefreshedAt = key.CreatedAt
		}
		changed = true
	}
	if changed {
		if err := h.setKeyMeta(ctx, key.ID, meta.OwnerUserID, meta.ParentKeyID, meta.RefreshDays, meta.RefreshHours, meta.RefreshedAt); err != nil {
			return nil, err
		}
	}
	return key, nil
}

func (h *DashboardHandler) rotateKeyByID(ctx context.Context, keyID string) (*models.APIKey, error) {
	key, err := h.Repo.GetApiKeyByID(keyID)
	if err != nil || key == nil {
		return key, err
	}
	meta, _ := h.keyMeta(ctx, keyID)
	plaintext := "sk-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := h.Repo.RotateApiKeySecret(keyID, plaintext, keikey.Mask(plaintext)); err != nil {
		return nil, fmt.Errorf("rotate api key: %w", err)
	}
	keikey.DefaultAuthCache().InvalidateByID(keyID)
	now := time.Now().UTC().Format(time.RFC3339)
	if err := h.setKeyMeta(ctx, keyID, meta.OwnerUserID, meta.ParentKeyID, meta.RefreshDays, meta.RefreshHours, now); err != nil {
		return nil, err
	}
	_, _ = h.Repo.RawDB().ExecContext(ctx,
		`UPDATE dashboard_users SET apiKeyRefreshedAt = ?, updatedAt = ? WHERE apiKeyId = ?`,
		now, now, keyID)
	return h.Repo.GetApiKeyByID(keyID)
}

func (h *DashboardHandler) refreshKeyIfDue(ctx context.Context, keyID string) (*models.APIKey, bool, error) {
	key, err := h.Repo.GetApiKeyByID(keyID)
	if err != nil || key == nil {
		return key, false, err
	}
	meta, metaErr := h.keyMeta(ctx, keyID)
	if metaErr != nil {
		return key, false, nil
	}
	dur := userKeyRefreshDuration(meta.RefreshDays, meta.RefreshHours)
	if dur <= 0 {
		return key, false, nil
	}
	baseStr := meta.RefreshedAt
	if baseStr == "" {
		baseStr = key.CreatedAt
	}
	base, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(baseStr))
	if parseErr != nil {
		base = time.Now()
	}
	if time.Now().Before(base.Add(dur)) {
		return key, false, nil
	}
	rotated, err := h.rotateKeyByID(ctx, keyID)
	return rotated, err == nil, err
}

func (h *DashboardHandler) createOwnedKey(ctx context.Context, user *db.DashboardUser, name string, patterns []string, quota, contextLimit int, expiresAt string, refreshDays, refreshHours int, parentKeyID string, requestedQuota, requestedContext int) (*models.APIKey, error) {
	id := uuid.NewString()
	secret := "sk-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	params := db.CreateApiKeyParams{
		ID:         id,
		Key:        secret,
		Name:       name,
		MachineID:  "dashboard-user:" + user.ID,
		KeyDisplay: keikey.Mask(secret),
		TokenQuota: quota,
	}
	if err := h.Repo.CreateApiKeyWithLimits(ctx, params); err != nil {
		return nil, fmt.Errorf("create owned api key: %w", err)
	}
	if err := h.Repo.SetAllowedModels(id, patterns); err != nil {
		_ = h.Repo.DeleteApiKey(id)
		return nil, fmt.Errorf("set owned api key models: %w", err)
	}
	if err := h.Repo.SetApiKeyExpiry(id, expiresAt); err != nil {
		_ = h.Repo.DeleteApiKey(id)
		return nil, fmt.Errorf("set owned api key expiry: %w", err)
	}
	if contextLimit > 0 {
		if err := h.Repo.SetApiKeyContextLimit(ctx, id, contextLimit); err != nil {
			_ = h.Repo.DeleteApiKey(id)
			return nil, fmt.Errorf("set owned api key context limit: %w", err)
		}
	}
	refreshedAt := ""
	if refreshDays > 0 || refreshHours > 0 {
		refreshedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if err := h.setKeyMeta(ctx, id, user.ID, parentKeyID, refreshDays, refreshHours, refreshedAt); err != nil {
		_ = h.Repo.DeleteApiKey(id)
		return nil, err
	}
	if parentKeyID != "" {
		if err := h.setChildRequestedLimits(ctx, id, requestedQuota, requestedContext); err != nil {
			_ = h.Repo.DeleteApiKey(id)
			return nil, err
		}
	}
	return h.Repo.GetApiKeyByID(id)
}

func (h *DashboardHandler) applyOwnedKeyPolicy(ctx context.Context, keyID, name string, patterns []string, quota int, expiresAt string, refreshDays, refreshHours int, refreshedAt, ownerUserID, parentKeyID string) error {
	if name != "" {
		if _, err := h.Repo.RawDB().ExecContext(ctx, `UPDATE apiKeys SET name = ? WHERE id = ?`, name, keyID); err != nil {
			return fmt.Errorf("rename api key: %w", err)
		}
	}
	existing, err := h.Repo.GetApiKeyByID(keyID)
	if err != nil || existing == nil {
		return errors.New("api key not found")
	}
	if err := h.Repo.SetAllowedModels(keyID, patterns); err != nil {
		return fmt.Errorf("set api key models: %w", err)
	}
	if err := h.Repo.SetApiKeyBudget(keyID, quota, intOrZero(existing.QueueTimeoutMs)); err != nil {
		return fmt.Errorf("set api key budget: %w", err)
	}
	if err := h.Repo.SetApiKeyExpiry(keyID, expiresAt); err != nil {
		return fmt.Errorf("set api key expiry: %w", err)
	}
	if err := h.setKeyMeta(ctx, keyID, ownerUserID, parentKeyID, refreshDays, refreshHours, refreshedAt); err != nil {
		return err
	}
	keikey.DefaultAuthCache().InvalidateByID(keyID)
	return nil
}

func (h *DashboardHandler) propagatePrimaryPolicy(ctx context.Context, primaryID string, patterns []string, quota int, expiresAt string, contextLimit int) {
	rows, err := h.Repo.RawDB().QueryContext(ctx, `SELECT id FROM apiKeys WHERE parentKeyId = ?`, primaryID)
	if err != nil {
		return
	}
	var childIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			childIDs = append(childIDs, id)
		}
	}
	_ = rows.Close()
	for _, id := range childIDs {
		existing, err := h.Repo.GetApiKeyByID(id)
		if err != nil || existing == nil {
			continue
		}
		requestedQuota, requestedContext := h.childRequestedLimits(ctx, id)
		_ = h.Repo.SetAllowedModels(id, patterns)
		_ = h.Repo.SetApiKeyBudget(id, cappedLimit(requestedQuota, quota), intOrZero(existing.QueueTimeoutMs))
		_ = h.Repo.SetApiKeyContextLimit(ctx, id, cappedLimit(requestedContext, contextLimit))
		_ = h.Repo.SetApiKeyExpiry(id, expiresAt)
		keikey.DefaultAuthCache().InvalidateByID(id)
	}
}

func (h *DashboardHandler) userKeys(ctx context.Context, user *db.DashboardUser, includeSecret bool) ([]map[string]any, error) {
	primary, err := h.ensurePrimaryMeta(ctx, user)
	if err != nil {
		return nil, err
	}
	ids, err := h.ownedKeyIDs(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if primary != nil {
		seen := false
		for _, id := range ids {
			if id == primary.ID {
				seen = true
				break
			}
		}
		if !seen {
			ids = append([]string{primary.ID}, ids...)
		}
	}
	views := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		key, _, err := h.refreshKeyIfDue(ctx, id)
		if err != nil || key == nil {
			continue
		}
		views = append(views, h.accountKeyView(ctx, user, key, includeSecret))
	}
	return views, nil
}

func (h *DashboardHandler) deleteAllUserKeys(ctx context.Context, user *db.DashboardUser) {
	ids, _ := h.ownedKeyIDs(ctx, user.ID)
	if user.APIKeyID != "" {
		found := false
		for _, id := range ids {
			if id == user.APIKeyID {
				found = true
				break
			}
		}
		if !found {
			ids = append(ids, user.APIKeyID)
		}
	}
	for _, id := range ids {
		_ = h.Repo.DeleteApiKey(id)
		keikey.DefaultAuthCache().InvalidateByID(id)
	}
}

func (h *DashboardHandler) setUserKeysActive(ctx context.Context, user *db.DashboardUser, active bool) {
	ids, _ := h.ownedKeyIDs(ctx, user.ID)
	if user.APIKeyID != "" {
		ids = append(ids, user.APIKeyID)
	}
	for _, id := range ids {
		_ = h.Repo.SetApiKeyStatus(id, active)
		keikey.DefaultAuthCache().InvalidateByID(id)
	}
}

type ownedKeyPayload struct {
	Name          string   `json:"name"`
	AllowedModels []string `json:"allowedModels"`
	TokenQuota    *int     `json:"tokenQuota"`
	ExpiresAt     *string  `json:"expiresAt"`
	RefreshDays   *int     `json:"refreshDays"`
	RefreshHours  *int     `json:"refreshHours"`
	RotateNow     bool     `json:"rotateNow"`
}

func validateOwnedKeyPayload(body ownedKeyPayload, requireName bool) (name string, patterns []string, quota int, expiresAt string, refreshDays, refreshHours int, err error) {
	name = strings.TrimSpace(body.Name)
	if requireName {
		if name == "" {
			return "", nil, 0, "", 0, 0, errors.New("Tên khoá là bắt buộc")
		}
		if len(name) > 100 {
			return "", nil, 0, "", 0, 0, errors.New("Tên khoá tối đa 100 ký tự")
		}
	}
	patterns = cleanModelPatterns(body.AllowedModels)
	patterns, err = validateModelAllowlist(patterns)
	if err != nil {
		return "", nil, 0, "", 0, 0, err
	}
	quota = 0
	if body.TokenQuota != nil {
		quota = *body.TokenQuota
		if quota < 0 {
			return "", nil, 0, "", 0, 0, errors.New("tokenQuota phải là 0 hoặc số dương")
		}
	}
	expiresAt = ""
	if body.ExpiresAt != nil {
		expiresAt = strings.TrimSpace(*body.ExpiresAt)
		if err := validateAPIKeyExpiry(expiresAt); err != nil {
			return "", nil, 0, "", 0, 0, err
		}
	}
	refreshDays = 0
	if body.RefreshDays != nil {
		refreshDays = *body.RefreshDays
		if refreshDays < 0 || refreshDays > 3650 {
			return "", nil, 0, "", 0, 0, errors.New("refreshDays phải từ 0 đến 3650")
		}
	}
	refreshHours = 0
	if body.RefreshHours != nil {
		refreshHours = *body.RefreshHours
		if refreshHours < 0 || refreshHours > 87600 {
			return "", nil, 0, "", 0, 0, errors.New("refreshHours phải từ 0 đến 87600")
		}
	}
	if refreshDays*24+refreshHours > 3650*24 {
		return "", nil, 0, "", 0, 0, errors.New("Tổng thời gian làm mới quá lớn")
	}
	return name, patterns, quota, expiresAt, refreshDays, refreshHours, nil
}

func (h *DashboardHandler) sessionAccount(r *http.Request) (*db.DashboardUser, error) {
	claims := auth.SessionClaimSet(r)
	if claims == nil || claims.UserID == "" {
		return nil, errors.New("Account login required")
	}
	user, err := h.Repo.GetDashboardUserByID(r.Context(), claims.UserID)
	if err != nil {
		return nil, err
	}
	if user == nil || user.IsActive != 1 {
		return nil, errors.New("Account is disabled or missing")
	}
	return user, nil
}

// HandleListAccountAPIKeys handles GET /api/accounts/{id}/api-keys (admin).
func (h *DashboardHandler) HandleListAccountAPIKeys(w http.ResponseWriter, r *http.Request) {
	user, err := h.Repo.GetDashboardUserByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if user == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Account not found")
		return
	}
	keys, err := h.userKeys(r.Context(), user, true)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	primary, _ := h.ensurePrimaryMeta(r.Context(), user)
	primaryID := ""
	if primary != nil {
		primaryID = primary.ID
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"primaryKeyId": primaryID,
		"keys":         keys,
	})
}

// HandleCreateAccountAPIKey handles POST /api/accounts/{id}/api-keys (admin).
func (h *DashboardHandler) HandleCreateAccountAPIKey(w http.ResponseWriter, r *http.Request) {
	user, err := h.Repo.GetDashboardUserByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if user == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Account not found")
		return
	}
	var body ownedKeyPayload
	if err := readLimitedJSON(r, &body); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	name, patterns, quota, expiresAt, refreshDays, refreshHours, err := validateOwnedKeyPayload(body, true)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := h.ensurePrimaryMeta(r.Context(), user); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	key, err := h.createOwnedKey(r.Context(), user, name, patterns, quota, 0, expiresAt, refreshDays, refreshHours, "", 0, 0)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"apiKey":  h.accountKeyView(r.Context(), user, key, true),
	})
}

// HandleUpdateAccountAPIKey handles PUT /api/accounts/{id}/api-keys/{keyId}.
func (h *DashboardHandler) HandleUpdateAccountAPIKey(w http.ResponseWriter, r *http.Request) {
	user, err := h.Repo.GetDashboardUserByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if user == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Account not found")
		return
	}
	keyID := chi.URLParam(r, "keyId")
	key, err := h.Repo.GetApiKeyByID(keyID)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if key == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "API key not found")
		return
	}
	meta, _ := h.keyMeta(r.Context(), keyID)
	if meta.OwnerUserID != user.ID && keyID != user.APIKeyID {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "API key not found for this account")
		return
	}
	var body ownedKeyPayload
	if err := readLimitedJSON(r, &body); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	name, patterns, quota, expiresAt, refreshDays, refreshHours, err := validateOwnedKeyPayload(body, true)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	refreshedAt := meta.RefreshedAt
	refreshChanged := refreshDays != meta.RefreshDays || refreshHours != meta.RefreshHours
	if (refreshDays > 0 || refreshHours > 0) && (refreshedAt == "" || refreshChanged) {
		refreshedAt = time.Now().UTC().Format(time.RFC3339)
	}
	parentID := meta.ParentKeyID
	ownerID := meta.OwnerUserID
	if keyID == user.APIKeyID {
		parentID = ""
		ownerID = user.ID
	}
	if ownerID == "" {
		ownerID = user.ID
	}
	if err := h.applyOwnedKeyPolicy(r.Context(), keyID, name, patterns, quota, expiresAt, refreshDays, refreshHours, refreshedAt, ownerID, parentID); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if keyID == user.APIKeyID {
		// keep legacy primary refresh fields in sync for old clients
		h.propagatePrimaryPolicy(r.Context(), keyID, patterns, quota, expiresAt, intOrZero(key.ContextLimit))
		// update dashboard_users legacy columns
		now := time.Now().UTC().Format(time.RFC3339)
		_, _ = h.Repo.RawDB().ExecContext(r.Context(),
			`UPDATE dashboard_users SET apiKeyRefreshDays = ?, apiKeyRefreshHours = ?, apiKeyRefreshedAt = ?, updatedAt = ? WHERE id = ?`,
			refreshDays, refreshHours, refreshedAt, now, user.ID)
		user.APIKeyRefreshDays = refreshDays
		user.APIKeyRefreshHours = refreshHours
		user.APIKeyRefreshedAt = refreshedAt
	}
	if body.RotateNow {
		key, err = h.rotateKeyByID(r.Context(), keyID)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	reloaded, err := h.Repo.GetApiKeyByID(keyID)
	if err != nil || reloaded == nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "Failed to reload API key")
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"apiKey":  h.accountKeyView(r.Context(), user, reloaded, true),
	})
}

// HandleDeleteAccountAPIKey handles DELETE /api/accounts/{id}/api-keys/{keyId}.
func (h *DashboardHandler) HandleDeleteAccountAPIKey(w http.ResponseWriter, r *http.Request) {
	user, err := h.Repo.GetDashboardUserByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if user == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "Account not found")
		return
	}
	keyID := chi.URLParam(r, "keyId")
	if keyID == user.APIKeyID {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Không thể xoá khoá chính admin đã cấp")
		return
	}
	key, err := h.Repo.GetApiKeyByID(keyID)
	if err != nil || key == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "API key not found")
		return
	}
	meta, _ := h.keyMeta(r.Context(), keyID)
	if meta.OwnerUserID != user.ID {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "API key not found for this account")
		return
	}
	if err := h.Repo.DeleteApiKey(keyID); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	keikey.DefaultAuthCache().InvalidateByID(keyID)
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
}

// HandleListUserKeys handles GET /api/user/keys.
func (h *DashboardHandler) HandleListUserKeys(w http.ResponseWriter, r *http.Request) {
	user, err := h.sessionAccount(r)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusUnauthorized, err.Error())
		return
	}
	keys, err := h.userKeys(r.Context(), user, true)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	primary, _ := h.ensurePrimaryMeta(r.Context(), user)
	primaryID := ""
	if primary != nil {
		primaryID = primary.ID
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"primaryKeyId": primaryID,
		"keys":         keys,
	})
}

// HandleCreateUserKey handles POST /api/user/keys: user creates an additional
// named key. Its model access, expiry and effective token/context ceilings are
// limited by the admin-issued primary key; optional user ceilings can only
// tighten those limits.
func (h *DashboardHandler) HandleCreateUserKey(w http.ResponseWriter, r *http.Request) {
	user, err := h.sessionAccount(r)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusUnauthorized, err.Error())
		return
	}
	var body struct {
		Name         string `json:"name"`
		TokenQuota   *int   `json:"tokenQuota"`
		ContextLimit *int   `json:"contextLimit"`
	}
	if err := readLimitedJSON(r, &body); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Tên khoá là bắt buộc")
		return
	}
	if len(name) > 100 {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Tên khoá tối đa 100 ký tự")
		return
	}
	requestedQuota := 0
	if body.TokenQuota != nil {
		requestedQuota = *body.TokenQuota
		if requestedQuota < 0 {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "tokenQuota phải là 0 hoặc số dương")
			return
		}
	}
	requestedContext := 0
	if body.ContextLimit != nil {
		requestedContext = *body.ContextLimit
		if requestedContext < 0 {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "contextLimit phải là 0 hoặc số dương")
			return
		}
	}
	primary, err := h.ensurePrimaryMeta(r.Context(), user)
	if err != nil || primary == nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "Không đọc được khoá admin đã cấp")
		return
	}
	patterns, err := h.Repo.GetAllowedModelsContext(r.Context(), primary.ID)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	quota := cappedLimit(requestedQuota, intOrZero(primary.TokenQuota))
	contextLimit := cappedLimit(requestedContext, intOrZero(primary.ContextLimit))
	expiresAt := stringOrEmpty(primary.ExpiresAt)
	key, err := h.createOwnedKey(r.Context(), user, name, patterns, quota, contextLimit, expiresAt, 0, 0, primary.ID, requestedQuota, requestedContext)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"apiKey":  h.accountKeyView(r.Context(), user, key, true),
	})
}

// HandleDeleteUserKey handles DELETE /api/user/keys/{keyId}.
func (h *DashboardHandler) HandleDeleteUserKey(w http.ResponseWriter, r *http.Request) {
	user, err := h.sessionAccount(r)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusUnauthorized, err.Error())
		return
	}
	keyID := chi.URLParam(r, "keyId")
	if keyID == user.APIKeyID {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Không thể xoá khoá chính admin đã cấp")
		return
	}
	key, err := h.Repo.GetApiKeyByID(keyID)
	if err != nil || key == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "API key not found")
		return
	}
	meta, _ := h.keyMeta(r.Context(), keyID)
	if meta.OwnerUserID != user.ID || meta.ParentKeyID == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Không thể xoá khoá admin đã cấp")
		return
	}
	if err := h.Repo.DeleteApiKey(keyID); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	keikey.DefaultAuthCache().InvalidateByID(keyID)
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
}

func runUserAPIKeyRotation(ctx context.Context, repo *db.Repo) {
	// Migrate legacy primary-key refresh fields before scanning apiKeys.
	h := &DashboardHandler{Repo: repo}
	if users, err := repo.ListDashboardUsers(ctx); err == nil {
		for i := range users {
			if users[i].APIKeyID != "" {
				_, _ = h.ensurePrimaryMeta(ctx, &users[i])
			}
		}
	}
	rows, err := repo.RawDB().QueryContext(ctx,
		`SELECT id FROM apiKeys WHERE COALESCE(ownerUserId, '') <> '' AND (refreshDays > 0 OR refreshHours > 0)`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	for _, id := range ids {
		if _, rotated, err := h.refreshKeyIfDue(ctx, id); err != nil {
			log.Warn("accounts", "user api key rotation failed", "keyId", id, "error", err)
		} else if rotated {
			log.Info("accounts", "user api key rotated", "keyId", id)
		}
	}
}

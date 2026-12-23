package dashboard

import (
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	json "encoding/json/v2"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"

	"dbusvn/router/internal/auth"
	"dbusvn/router/internal/db"
	"dbusvn/router/internal/handlerutil"
)

var accountUsernameRE = regexp.MustCompile(`^[A-Za-z0-9._-]{3,32}$`)

func rawAccountsEnabled(raw map[string]any) bool {
	v, ok := raw["accountsEnabled"].(bool)
	return ok && v
}

func hasBackupPassword(raw map[string]any) bool {
	s, _ := raw["backupPassword"].(string)
	return strings.TrimSpace(s) != ""
}

func validateAccountUsername(username string) error {
	if !accountUsernameRE.MatchString(strings.TrimSpace(username)) {
		return errors.New("Username must be 3-32 characters (letters, numbers, . _ -)")
	}
	return nil
}

func validateAccountPassword(password string) error {
	if len(strings.TrimSpace(password)) < 8 {
		return errors.New("Password must be at least 8 characters")
	}
	return nil
}

func normalizeAccountRole(role string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "", "user":
		return "user", nil
	case "admin":
		return "admin", nil
	default:
		return "", errors.New("Role must be admin or user")
	}
}

func accountView(u db.DashboardUser) map[string]any {
	return map[string]any{
		"id":        u.ID,
		"username":  u.Username,
		"role":      u.Role,
		"isActive":  u.IsActive == 1,
		"createdAt": u.CreatedAt,
		"updatedAt": u.UpdatedAt,
	}
}

func readLimitedJSON(r *http.Request, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 8192))
	if err != nil {
		return err
	}
	defer func() { _ = r.Body.Close() }()
	if len(body) == 0 {
		return errors.New("empty body")
	}
	return json.Unmarshal(body, dst)
}

// HandleListAccounts handles GET /api/accounts (admin only).
func (h *DashboardHandler) HandleListAccounts(w http.ResponseWriter, r *http.Request) {
	raw := settingsOrEmpty(h)
	users, err := h.Repo.ListDashboardUsers(r.Context())
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	views := make([]map[string]any, 0, len(users))
	for _, u := range users {
		views = append(views, h.accountViewWithKey(r.Context(), u))
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"enabled": rawAccountsEnabled(raw),
		"users":   views,
	})
}

// HandleEnableAccounts handles POST /api/accounts/enable. It creates the first
// admin account and switches dashboard login to account mode.
func (h *DashboardHandler) HandleEnableAccounts(w http.ResponseWriter, r *http.Request) {
	raw := settingsOrEmpty(h)
	if rawAccountsEnabled(raw) {
		handlerutil.WriteJSONError(w, http.StatusConflict, "Account login is already enabled")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readLimitedJSON(r, &body); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	username := strings.TrimSpace(body.Username)
	if username == "" {
		username = "admin"
	}
	if err := validateAccountUsername(username); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateAccountPassword(body.Password); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if existing, err := h.Repo.GetDashboardUserByUsername(r.Context(), username); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	} else if existing != nil {
		handlerutil.WriteJSONError(w, http.StatusConflict, "Username already exists")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "Failed to hash password")
		return
	}
	user := &db.DashboardUser{
		Username:     username,
		PasswordHash: string(hash),
		Role:         "admin",
		IsActive:     1,
	}
	if err := h.Repo.CreateDashboardUser(r.Context(), user); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.Repo.UpdateSettingsRaw(map[string]any{"accountsEnabled": true, "requireLogin": true}); err != nil {
		_ = h.Repo.DeleteDashboardUser(r.Context(), user.ID)
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	auth.LoadSessionEpoch(h.Repo)
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"account": accountView(*user),
	})
}

// HandleDisableAccounts handles POST /api/accounts/disable: removes every
// account and restores master-password login, revoking all existing sessions.
func (h *DashboardHandler) HandleDisableAccounts(w http.ResponseWriter, r *http.Request) {
	raw := settingsOrEmpty(h)
	if !rawAccountsEnabled(raw) {
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
		return
	}
	if users, err := h.Repo.ListDashboardUsers(r.Context()); err == nil {
		for i := range users {
			h.deleteLinkedAPIKey(r.Context(), &users[i])
		}
	}
	if err := h.Repo.DeleteAllDashboardUsers(r.Context()); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	next := auth.SessionTokenVersion(raw) + 1
	if err := h.Repo.UpdateSettingsRaw(map[string]any{
		"accountsEnabled": false,
		"tokenVersion":    next,
	}); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	hash, _ := raw["password"].(string)
	auth.SetSessionEpoch(next, auth.PasswordFingerprint(hash))
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
}

// HandleCreateAccount handles POST /api/accounts (admin only).
func (h *DashboardHandler) HandleCreateAccount(w http.ResponseWriter, r *http.Request) {
	raw := settingsOrEmpty(h)
	if !rawAccountsEnabled(raw) {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Enable account login first")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := readLimitedJSON(r, &body); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	username := strings.TrimSpace(body.Username)
	if err := validateAccountUsername(username); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateAccountPassword(body.Password); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	role, err := normalizeAccountRole(body.Role)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if existing, err := h.Repo.GetDashboardUserByUsername(r.Context(), username); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	} else if existing != nil {
		handlerutil.WriteJSONError(w, http.StatusConflict, "Username already exists")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "Failed to hash password")
		return
	}
	user := &db.DashboardUser{Username: username, PasswordHash: string(hash), Role: role, IsActive: 1}
	if err := h.Repo.CreateDashboardUser(r.Context(), user); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if role == "user" {
		if _, err := h.ensureUserAPIKey(r.Context(), user); err != nil {
			_ = h.Repo.DeleteDashboardUser(r.Context(), user.ID)
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "account": h.accountViewWithKey(r.Context(), *user)})
}

// HandleUpdateAccount handles PATCH /api/accounts/{id} (role, active, password).
func (h *DashboardHandler) HandleUpdateAccount(w http.ResponseWriter, r *http.Request) {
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
		Role     *string `json:"role"`
		IsActive *bool   `json:"isActive"`
		Password *string `json:"password"`
	}
	if err := readLimitedJSON(r, &body); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	claims := auth.SessionClaimSet(r)
	isSelf := claims != nil && claims.UserID == id
	newRole := user.Role
	if body.Role != nil {
		role, err := normalizeAccountRole(*body.Role)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		newRole = role
	}
	active := user.IsActive == 1
	if body.IsActive != nil {
		active = *body.IsActive
	}
	if isSelf && (newRole != "admin" || !active) {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "You cannot demote or disable your own account")
		return
	}
	if user.Role == "admin" && user.IsActive == 1 && (newRole != "admin" || !active) {
		remaining, err := h.Repo.CountActiveAdminDashboardUsers(r.Context(), id)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if remaining == 0 {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "At least one active admin account is required")
			return
		}
	}
	if body.Password != nil && *body.Password != "" {
		if err := validateAccountPassword(*body.Password); err != nil {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(*body.Password), bcrypt.DefaultCost)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, "Failed to hash password")
			return
		}
		if err := h.Repo.UpdateDashboardUserPassword(r.Context(), id, string(hash)); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if newRole != user.Role {
		if err := h.Repo.UpdateDashboardUserRole(r.Context(), id, newRole); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if active != (user.IsActive == 1) {
		value := 0
		if active {
			value = 1
		}
		if err := h.Repo.SetDashboardUserActive(r.Context(), id, value); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.setUserKeysActive(r.Context(), user, active)
	}
	updated, err := h.Repo.GetDashboardUserByID(r.Context(), id)
	if err != nil || updated == nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "Failed to reload account")
		return
	}
	if updated.Role == "user" && updated.APIKeyID == "" {
		_, _ = h.ensureUserAPIKey(r.Context(), updated)
		updated, _ = h.Repo.GetDashboardUserByID(r.Context(), id)
	}
	// A self password reset bumps this account's token version; re-sign the
	// caller's cookie so the admin who made the change stays signed in.
	if isSelf && body.Password != nil && *body.Password != "" {
		if claims := auth.SessionClaimSet(r); claims != nil && updated != nil {
			claims.UTV = updated.TokenVersion
			claims.Username = updated.Username
			claims.Role = updated.Role
			ttl := auth.SessionTTL(h.Repo)
			if token, signErr := auth.SignWith(auth.Secret(), time.Now(), *claims, ttl); signErr == nil {
				auth.SetCookie(w, r, token, ttl)
			}
		}
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "account": h.accountViewWithKey(r.Context(), *updated)})
}

// HandleDeleteAccount handles DELETE /api/accounts/{id}.
func (h *DashboardHandler) HandleDeleteAccount(w http.ResponseWriter, r *http.Request) {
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
	if claims := auth.SessionClaimSet(r); claims != nil && claims.UserID == id {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "You cannot delete your own account")
		return
	}
	if user.Role == "admin" && user.IsActive == 1 {
		remaining, err := h.Repo.CountActiveAdminDashboardUsers(r.Context(), id)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if remaining == 0 {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "At least one active admin account is required")
			return
		}
	}
	h.deleteLinkedAPIKey(r.Context(), user)
	if err := h.Repo.DeleteDashboardUser(r.Context(), id); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
}

// HandleBackupPassword handles POST /api/security/backup-password. The backup
// password is a dedicated password separate from the login password: setting
// it the first time only needs the new password; changing or removing it needs
// the current backup password (never the login password).
func (h *DashboardHandler) HandleBackupPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := readLimitedJSON(r, &body); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	raw := settingsOrEmpty(h)
	storedHash, _ := raw["backupPassword"].(string)
	hasStored := strings.TrimSpace(storedHash) != ""
	if hasStored {
		if bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(body.CurrentPassword)) != nil {
			handlerutil.WriteJSONError(w, http.StatusUnauthorized, "Invalid current backup password")
			return
		}
	}
	if body.NewPassword == "" {
		if !hasStored {
			handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "configured": false})
			return
		}
		if err := h.Repo.UpdateSettingsRaw(map[string]any{"backupPassword": ""}); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "configured": false})
		return
	}
	if err := validateAccountPassword(body.NewPassword); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if h.verifyCurrentPrincipalPassword(r, body.NewPassword) {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "Backup password must be different from the login password")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "Failed to hash password")
		return
	}
	if err := h.Repo.UpdateSettingsRaw(map[string]any{"backupPassword": string(hash)}); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "configured": true})
}

func (h *DashboardHandler) verifyCurrentPrincipalPassword(r *http.Request, password string) bool {
	if claims := auth.SessionClaimSet(r); claims != nil && claims.UserID != "" {
		u, err := h.Repo.GetDashboardUserByID(r.Context(), claims.UserID)
		if err != nil || u == nil || u.IsActive != 1 {
			return false
		}
		return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil
	}
	return h.verifyDashboardPassword(password)
}

func (h *DashboardHandler) verifyBackupPassword(r *http.Request, password string) bool {
	if password == "" {
		return false
	}
	raw := settingsOrEmpty(h)
	if hash, _ := raw["backupPassword"].(string); strings.TrimSpace(hash) != "" {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
	}
	return h.verifyCurrentPrincipalPassword(r, password)
}

func (h *DashboardHandler) accountLoginFailed(w http.ResponseWriter, r *http.Request, ip string) {
	remaining := auth.RecordLoginFail(ip)
	if locked, retryAfter := auth.LoginLocked(ip); locked {
		h.RecordLogin(r, http.StatusTooManyRequests, "")
		writeLoginLocked(w, retryAfter)
		return
	}
	h.RecordLogin(r, http.StatusUnauthorized, "")
	noStore(w)
	handlerutil.WriteJSON(w, http.StatusUnauthorized, map[string]any{
		"error":               "Invalid username or password. " + strconv.Itoa(remaining) + " attempt(s) left before lockout.",
		"remainingBeforeLock": remaining,
	})
}

func (h *DashboardHandler) handleAccountLogin(w http.ResponseWriter, r *http.Request, username, password, totpCode, ip string) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		h.accountLoginFailed(w, r, ip)
		return
	}
	user, err := h.Repo.GetDashboardUserByUsername(r.Context(), username)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "Failed to read account")
		return
	}
	valid := user != nil && user.IsActive == 1 &&
		bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) == nil
	if !valid {
		h.accountLoginFailed(w, r, ip)
		return
	}
	if auth.TotpEnabled(h.Repo) && !auth.TotpVerifyLogin(h.Repo, totpCode) {
		remaining := auth.RecordLoginFail(ip)
		h.RecordLogin(r, http.StatusUnauthorized, "")
		noStore(w)
		handlerutil.WriteJSON(w, http.StatusUnauthorized, map[string]any{
			"error":               "Invalid authenticator code. " + strconv.Itoa(remaining) + " attempt(s) left before lockout.",
			"remainingBeforeLock": remaining,
			"totpRequired":        true,
		})
		return
	}
	auth.RecordLoginSuccess(ip)
	ttl := auth.SessionTTL(h.Repo)
	claims := auth.SessionClaims{
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
		UTV:      user.TokenVersion,
	}
	token, err := auth.SignWith(auth.Secret(), time.Now(), claims, ttl)
	if err != nil {
		writePlainError(w, http.StatusInternalServerError, "Failed to create session")
		return
	}
	auth.SetCookie(w, r, token, ttl)
	h.RecordLogin(r, http.StatusOK, token)
	noStore(w)
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success":            true,
		"mustChangePassword": false,
		"role":               user.Role,
		"username":           user.Username,
	})
}

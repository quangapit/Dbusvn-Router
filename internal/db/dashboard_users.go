package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// DashboardUser is one username/password account for the optional multi-user
// dashboard login (role admin or user). Role user is read-only: it can open
// Usage & Analytics and nothing else.
type DashboardUser struct {
	ID                 string `json:"id"`
	Username           string `json:"username"`
	PasswordHash       string `json:"-"`
	Role               string `json:"role"`
	IsActive           int    `json:"isActive"`
	TokenVersion       int    `json:"-"`
	APIKeyID           string `json:"apiKeyId,omitempty"`
	APIKeyRefreshDays  int    `json:"apiKeyRefreshDays,omitempty"`
	APIKeyRefreshHours int    `json:"apiKeyRefreshHours,omitempty"`
	APIKeyRefreshedAt  string `json:"apiKeyRefreshedAt,omitempty"`
	CreatedAt          string `json:"createdAt"`
	UpdatedAt          string `json:"updatedAt"`
}

const dashboardUserSelect = `SELECT id, username, passwordHash, role, isActive, tokenVersion, apiKeyId, apiKeyRefreshDays, apiKeyRefreshHours, apiKeyRefreshedAt, createdAt, updatedAt FROM dashboard_users`

func scanDashboardUser(scan func(dest ...any) error) (*DashboardUser, error) {
	var u DashboardUser
	if err := scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.IsActive, &u.TokenVersion, &u.APIKeyID, &u.APIKeyRefreshDays, &u.APIKeyRefreshHours, &u.APIKeyRefreshedAt, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *Repo) ListDashboardUsers(ctx context.Context) ([]DashboardUser, error) {
	rows, err := r.RawDB().QueryContext(ctx, dashboardUserSelect+` ORDER BY createdAt ASC`)
	if err != nil {
		return nil, fmt.Errorf("list dashboard users: %w", err)
	}
	defer rows.Close()
	out := []DashboardUser{}
	for rows.Next() {
		u, err := scanDashboardUser(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("list dashboard users scan: %w", err)
		}
		out = append(out, *u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list dashboard users rows: %w", err)
	}
	return out, nil
}

func (r *Repo) GetDashboardUserByUsername(ctx context.Context, username string) (*DashboardUser, error) {
	u, err := scanDashboardUser(r.RawDB().QueryRowContext(ctx, dashboardUserSelect+` WHERE username = ?`, username).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get dashboard user by username: %w", err)
	}
	return u, nil
}

func (r *Repo) GetDashboardUserByID(ctx context.Context, id string) (*DashboardUser, error) {
	u, err := scanDashboardUser(r.RawDB().QueryRowContext(ctx, dashboardUserSelect+` WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get dashboard user by id: %w", err)
	}
	return u, nil
}

func (r *Repo) CreateDashboardUser(ctx context.Context, u *DashboardUser) error {
	if u.ID == "" {
		u.ID = uuid.NewString()
	}
	now := time.Now().UTC().Format(time.RFC3339)
	u.CreatedAt, u.UpdatedAt = now, now
	if u.Role == "" {
		u.Role = "user"
	}
	if u.IsActive == 0 {
		u.IsActive = 1
	}
	_, err := r.RawDB().ExecContext(ctx,
		`INSERT INTO dashboard_users (id, username, passwordHash, role, isActive, tokenVersion, apiKeyId, apiKeyRefreshDays, apiKeyRefreshHours, apiKeyRefreshedAt, createdAt, updatedAt)
		 VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.PasswordHash, u.Role, u.IsActive, u.APIKeyID, u.APIKeyRefreshDays, u.APIKeyRefreshHours, u.APIKeyRefreshedAt, u.CreatedAt, u.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create dashboard user: %w", err)
	}
	return nil
}

func (r *Repo) UpdateDashboardUserPassword(ctx context.Context, id, hash string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := r.RawDB().ExecContext(ctx,
		`UPDATE dashboard_users SET passwordHash = ?, tokenVersion = tokenVersion + 1, updatedAt = ? WHERE id = ?`,
		hash, now, id)
	if err != nil {
		return fmt.Errorf("update dashboard user password: %w", err)
	}
	return nil
}

func (r *Repo) UpdateDashboardUserRole(ctx context.Context, id, role string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := r.RawDB().ExecContext(ctx,
		`UPDATE dashboard_users SET role = ?, tokenVersion = tokenVersion + 1, updatedAt = ? WHERE id = ?`,
		role, now, id)
	if err != nil {
		return fmt.Errorf("update dashboard user role: %w", err)
	}
	return nil
}

func (r *Repo) SetDashboardUserActive(ctx context.Context, id string, active int) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := r.RawDB().ExecContext(ctx,
		`UPDATE dashboard_users SET isActive = ?, tokenVersion = tokenVersion + 1, updatedAt = ? WHERE id = ?`,
		active, now, id)
	if err != nil {
		return fmt.Errorf("set dashboard user active: %w", err)
	}
	return nil
}

func (r *Repo) DeleteDashboardUser(ctx context.Context, id string) error {
	_, err := r.RawDB().ExecContext(ctx, `DELETE FROM dashboard_users WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete dashboard user: %w", err)
	}
	return nil
}

func (r *Repo) DeleteAllDashboardUsers(ctx context.Context) error {
	_, err := r.RawDB().ExecContext(ctx, `DELETE FROM dashboard_users`)
	if err != nil {
		return fmt.Errorf("delete all dashboard users: %w", err)
	}
	return nil
}

func (r *Repo) SetDashboardUserAPIKey(ctx context.Context, id, apiKeyID string, refreshDays, refreshHours int, refreshedAt string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := r.RawDB().ExecContext(ctx,
		`UPDATE dashboard_users SET apiKeyId = ?, apiKeyRefreshDays = ?, apiKeyRefreshHours = ?, apiKeyRefreshedAt = ?, updatedAt = ? WHERE id = ?`,
		apiKeyID, refreshDays, refreshHours, refreshedAt, now, id)
	if err != nil {
		return fmt.Errorf("set dashboard user api key: %w", err)
	}
	return nil
}

func (r *Repo) ClearDashboardUserAPIKey(ctx context.Context, id string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := r.RawDB().ExecContext(ctx,
		`UPDATE dashboard_users SET apiKeyId = '', apiKeyRefreshDays = 0, apiKeyRefreshHours = 0, apiKeyRefreshedAt = '', updatedAt = ? WHERE id = ?`,
		now, id)
	if err != nil {
		return fmt.Errorf("clear dashboard user api key: %w", err)
	}
	return nil
}

func (r *Repo) CountActiveAdminDashboardUsers(ctx context.Context, excludeID string) (int, error) {
	var n int
	var err error
	if excludeID == "" {
		err = r.RawDB().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM dashboard_users WHERE role = 'admin' AND isActive = 1`).Scan(&n)
	} else {
		err = r.RawDB().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM dashboard_users WHERE role = 'admin' AND isActive = 1 AND id <> ?`, excludeID).Scan(&n)
	}
	if err != nil {
		return 0, fmt.Errorf("count active admin users: %w", err)
	}
	return n, nil
}

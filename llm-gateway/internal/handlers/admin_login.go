package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"peave.ai.llm.gateway/internal/adminapi"
	"peave.ai.llm.gateway/internal/db"
	"peave.ai.llm.gateway/internal/services/adminsession"
)

var errAdminPassword = &StatusError{http.StatusBadRequest, "invalid_request_error", "an admin needs a password"}

// hashPassword returns nil without a password.
func hashPassword(password *string) (*string, error) {
	if password == nil {
		return nil, nil
	}
	hash, err := adminsession.HashPassword(*password)
	if errors.Is(err, adminsession.ErrPassword) {
		return nil, &StatusError{http.StatusBadRequest, "invalid_request_error", err.Error()}
	}
	return &hash, err
}

// AdminLogin gives the same answer for an unknown ID, a wrong password and a user
// who is not an admin.
func (a *Admin) AdminLogin(ctx context.Context, req adminapi.AdminLoginRequestObject) (adminapi.AdminLoginResponseObject, error) {
	u, err := a.DB.GetUser(ctx, req.Body.Id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, dbError(err, "user")
	}
	if !adminsession.PasswordMatches(u.PasswordHash, req.Body.Password) || !u.IsAdmin {
		return nil, &StatusError{http.StatusUnauthorized, "authentication_error", "wrong ID or password"}
	}
	token, hash := adminsession.NewToken()
	expires := time.Now().Add(adminsession.Lifetime)
	if err := a.DB.CreateAdminSession(ctx, db.CreateAdminSessionParams{TokenHash: hash, UserID: u.ID, ExpiresAt: expires}); err != nil {
		return nil, err
	}
	return adminapi.AdminLogin200JSONResponse{Body: adminapi.AdminSession{Token: token, ExpiresAt: expires}}, nil
}

func (a *Admin) AdminLogout(ctx context.Context, _ adminapi.AdminLogoutRequestObject) (adminapi.AdminLogoutResponseObject, error) {
	if err := a.DB.DeleteAdminSession(ctx, adminsession.TokenHash(ctx)); err != nil {
		return nil, err
	}
	return adminapi.AdminLogout204Response{}, nil
}

package handlers

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"peave.ai.llm.gateway/internal/adminapi"
	"peave.ai.llm.gateway/internal/db"
	"peave.ai.llm.gateway/internal/services/adminsession"
	"peave.ai.llm.gateway/internal/services/apikey"
)

const (
	defaultPageSize          = 50
	defaultRequestsPerMinute = 60

	// Postgres error codes.
	foreignKeyViolation = "23503"
	uniqueViolation     = "23505"
	invalidText         = "22021" // such as a NUL character
)

var _ adminapi.StrictServerInterface = (*Admin)(nil)

// Admin manages users, teams, team members and gateway keys. Except for
// AdminLogin, the server lets only signed-in admins reach it.
type Admin struct {
	DB db.Querier
}

// StatusError is a failure whose message is safe to show to the caller.
type StatusError struct {
	Status  int
	Type    string
	Message string
}

func (e *StatusError) Error() string { return e.Message }

func notFound(what string) error {
	return &StatusError{http.StatusNotFound, "not_found", what + " not found"}
}

func conflict(message string) error {
	return &StatusError{http.StatusConflict, "conflict", message}
}

// dbError translates the database errors a caller can cause. missing names what
// was not found, or what a foreign key points to.
func dbError(err error, missing string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(missing)
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pg.Code {
		case foreignKeyViolation:
			return notFound(missing)
		case invalidText:
			return &StatusError{http.StatusBadRequest, "invalid_request_error", "text contains a character that cannot be stored"}
		}
	}
	return err
}

// deleted turns the result of a delete into an error unless a row was affected.
func deleted(rows int64, err error, what string) error {
	if err != nil {
		return dbError(err, what)
	}
	if rows == 0 {
		return notFound(what)
	}
	return nil
}

// pageArgs asks for one row more than the page holds, so page can tell whether
// there is another one.
func pageArgs(limit *int, cursor *string) (after string, maxRows int32) {
	return valueOr(cursor, ""), int32(valueOr(limit, defaultPageSize)) + 1
}

func page[Row, Item any](rows []Row, maxRows int32, convert func(Row) Item, id func(Row) string) (items []Item, next *string) {
	if len(rows) == int(maxRows) {
		rows = rows[:len(rows)-1]
		last := id(rows[len(rows)-1])
		next = &last
	}
	items = make([]Item, 0, len(rows))
	for _, r := range rows {
		items = append(items, convert(r))
	}
	return items, next
}

func valueOr[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}

// Users

func (a *Admin) CreateUser(ctx context.Context, req adminapi.CreateUserRequestObject) (adminapi.CreateUserResponseObject, error) {
	isAdmin := valueOr(req.Body.IsAdmin, false)
	if isAdmin && req.Body.Password == nil {
		return nil, errAdminPassword
	}
	hash, err := hashPassword(req.Body.Password)
	if err != nil {
		return nil, err
	}
	u, err := a.DB.CreateUser(ctx, db.CreateUserParams{
		ID:           valueOr(req.Body.Id, "usr_"+rand.Text()),
		Name:         req.Body.Name,
		IsAdmin:      isAdmin,
		PasswordHash: hash,
	})
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == uniqueViolation {
		return nil, conflict("a user with this ID already exists")
	}
	if err != nil {
		return nil, dbError(err, "user")
	}
	return adminapi.CreateUser201JSONResponse{Body: apiUser(u)}, nil
}

func (a *Admin) GetUser(ctx context.Context, req adminapi.GetUserRequestObject) (adminapi.GetUserResponseObject, error) {
	u, err := a.DB.GetUser(ctx, req.UserId)
	if err != nil {
		return nil, dbError(err, "user")
	}
	return adminapi.GetUser200JSONResponse{Body: apiUser(u)}, nil
}

func (a *Admin) ListUsers(ctx context.Context, req adminapi.ListUsersRequestObject) (adminapi.ListUsersResponseObject, error) {
	after, maxRows := pageArgs(req.Params.Limit, req.Params.Cursor)
	rows, err := a.DB.ListUsers(ctx, db.ListUsersParams{After: after, MaxRows: maxRows})
	if err != nil {
		return nil, dbError(err, "user")
	}
	data, next := page(rows, maxRows, apiUser, func(u db.User) string { return u.ID })
	return adminapi.ListUsers200JSONResponse{Body: adminapi.UserList{Data: data, NextCursor: next}}, nil
}

func (a *Admin) UpdateUser(ctx context.Context, req adminapi.UpdateUserRequestObject) (adminapi.UpdateUserResponseObject, error) {
	isAdmin := valueOr(req.Body.IsAdmin, false)
	if !isAdmin && req.UserId == adminsession.UserID(ctx) {
		return nil, conflict("you cannot remove your own admin access")
	}
	if isAdmin && req.Body.Password == nil {
		u, err := a.DB.GetUser(ctx, req.UserId)
		if err != nil {
			return nil, dbError(err, "user")
		}
		if u.PasswordHash == nil {
			return nil, errAdminPassword
		}
	}
	hash, err := hashPassword(req.Body.Password)
	if err != nil {
		return nil, err
	}
	u, err := a.DB.UpdateUser(ctx, db.UpdateUserParams{ID: req.UserId, Name: req.Body.Name, IsAdmin: isAdmin, PasswordHash: hash})
	if err != nil {
		return nil, dbError(err, "user")
	}
	return adminapi.UpdateUser200JSONResponse{Body: apiUser(u)}, nil
}

func (a *Admin) DeleteUser(ctx context.Context, req adminapi.DeleteUserRequestObject) (adminapi.DeleteUserResponseObject, error) {
	if req.UserId == adminsession.UserID(ctx) {
		return nil, conflict("you cannot delete yourself")
	}
	rows, err := a.DB.DeleteUser(ctx, req.UserId)
	if err := deleted(rows, err, "user"); err != nil {
		return nil, err
	}
	return adminapi.DeleteUser204Response{}, nil
}

func apiUser(u db.User) adminapi.GatewayUser {
	return adminapi.GatewayUser{Id: u.ID, Name: u.Name, IsAdmin: u.IsAdmin, CreatedAt: u.CreatedAt}
}

// Teams

func (a *Admin) PutTeam(ctx context.Context, req adminapi.PutTeamRequestObject) (adminapi.PutTeamResponseObject, error) {
	t, err := a.DB.PutTeam(ctx, db.PutTeamParams{
		ID:                req.TeamId,
		Name:              req.Body.Name,
		RequestsPerMinute: valueOr(req.Body.RequestsPerMinute, defaultRequestsPerMinute),
		AllowedModels:     valueOr(req.Body.AllowedModels, nil), // nil allows every model, empty allows none
	})
	if err != nil {
		return nil, dbError(err, "team")
	}
	return adminapi.PutTeam200JSONResponse{Body: apiTeam(t)}, nil
}

func (a *Admin) GetTeam(ctx context.Context, req adminapi.GetTeamRequestObject) (adminapi.GetTeamResponseObject, error) {
	t, err := a.DB.GetTeam(ctx, req.TeamId)
	if err != nil {
		return nil, dbError(err, "team")
	}
	return adminapi.GetTeam200JSONResponse{Body: apiTeam(t)}, nil
}

func (a *Admin) ListTeams(ctx context.Context, req adminapi.ListTeamsRequestObject) (adminapi.ListTeamsResponseObject, error) {
	after, maxRows := pageArgs(req.Params.Limit, req.Params.Cursor)
	rows, err := a.DB.ListTeams(ctx, db.ListTeamsParams{After: after, MaxRows: maxRows})
	if err != nil {
		return nil, dbError(err, "team")
	}
	data, next := page(rows, maxRows, apiTeam, func(t db.Team) string { return t.ID })
	return adminapi.ListTeams200JSONResponse{Body: adminapi.TeamList{Data: data, NextCursor: next}}, nil
}

func (a *Admin) DeleteTeam(ctx context.Context, req adminapi.DeleteTeamRequestObject) (adminapi.DeleteTeamResponseObject, error) {
	rows, err := a.DB.DeleteTeam(ctx, req.TeamId)
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == foreignKeyViolation {
		return nil, conflict("revoke the team's keys before deleting it")
	}
	if err := deleted(rows, err, "team"); err != nil {
		return nil, err
	}
	return adminapi.DeleteTeam204Response{}, nil
}

func apiTeam(t db.Team) adminapi.Team {
	settings := adminapi.TeamSettings{Name: t.Name, RequestsPerMinute: &t.RequestsPerMinute}
	if t.AllowedModels != nil {
		settings.AllowedModels = &t.AllowedModels
	}
	return adminapi.Team{Id: t.ID, Settings: settings, CreatedAt: t.CreatedAt}
}

// Members

func (a *Admin) PutMember(ctx context.Context, req adminapi.PutMemberRequestObject) (adminapi.PutMemberResponseObject, error) {
	m, err := a.DB.PutMember(ctx, db.PutMemberParams{
		RelationID:     "rel_" + rand.Text(), // ignored if the user is already a member
		TeamID:         req.TeamId,
		UserID:         req.UserId,
		Position:       req.Body.Position,
		IsActiveMember: valueOr(req.Body.IsActiveMember, true),
	})
	if err != nil {
		return nil, dbError(err, "team or user")
	}
	return adminapi.PutMember200JSONResponse{Body: apiMember(m)}, nil
}

func (a *Admin) GetMember(ctx context.Context, req adminapi.GetMemberRequestObject) (adminapi.GetMemberResponseObject, error) {
	m, err := a.DB.GetMember(ctx, db.GetMemberParams{TeamID: req.TeamId, UserID: req.UserId})
	if err != nil {
		return nil, dbError(err, "member")
	}
	return adminapi.GetMember200JSONResponse{Body: apiMember(m)}, nil
}

func (a *Admin) ListMembers(ctx context.Context, req adminapi.ListMembersRequestObject) (adminapi.ListMembersResponseObject, error) {
	if _, err := a.DB.GetTeam(ctx, req.TeamId); err != nil {
		return nil, dbError(err, "team")
	}
	after, maxRows := pageArgs(req.Params.Limit, req.Params.Cursor)
	rows, err := a.DB.ListMembers(ctx, db.ListMembersParams{TeamID: req.TeamId, After: after, MaxRows: maxRows})
	if err != nil {
		return nil, dbError(err, "member")
	}
	data, next := page(rows, maxRows, apiMember, func(m db.TeamUserRelation) string { return m.UserID })
	return adminapi.ListMembers200JSONResponse{Body: adminapi.MemberList{Data: data, NextCursor: next}}, nil
}

func (a *Admin) DeleteMember(ctx context.Context, req adminapi.DeleteMemberRequestObject) (adminapi.DeleteMemberResponseObject, error) {
	rows, err := a.DB.DeleteMember(ctx, db.DeleteMemberParams{TeamID: req.TeamId, UserID: req.UserId})
	if err := deleted(rows, err, "member"); err != nil {
		return nil, err
	}
	return adminapi.DeleteMember204Response{}, nil
}

func apiMember(m db.TeamUserRelation) adminapi.Member {
	return adminapi.Member{
		RelationId:     m.RelationID,
		TeamId:         m.TeamID,
		UserId:         m.UserID,
		Position:       m.Position,
		IsActiveMember: m.IsActiveMember,
		CreatedAt:      m.CreatedAt,
	}
}

// Keys

func (a *Admin) CreateKey(ctx context.Context, req adminapi.CreateKeyRequestObject) (adminapi.CreateKeyResponseObject, error) {
	if req.Body.ExpiresAt != nil && !req.Body.ExpiresAt.After(time.Now()) {
		return nil, &StatusError{http.StatusBadRequest, "invalid_request_error", "expires_at must be in the future"}
	}
	secret, id, hash := apikey.New()
	k, err := a.DB.CreateAPIKey(ctx, db.CreateAPIKeyParams{
		ID:         id,
		TeamID:     req.Body.TeamId,
		Name:       req.Body.Name,
		SecretHash: hash,
		ExpiresAt:  req.Body.ExpiresAt,
	})
	if err != nil {
		return nil, dbError(err, "team")
	}
	return adminapi.CreateKey201JSONResponse{Body: adminapi.CreatedKey{Key: apiKey(k), Secret: secret}}, nil
}

func (a *Admin) GetKey(ctx context.Context, req adminapi.GetKeyRequestObject) (adminapi.GetKeyResponseObject, error) {
	k, err := a.DB.GetAPIKey(ctx, req.KeyId)
	if err != nil {
		return nil, dbError(err, "key")
	}
	return adminapi.GetKey200JSONResponse{Body: apiKey(k)}, nil
}

func (a *Admin) ListKeys(ctx context.Context, req adminapi.ListKeysRequestObject) (adminapi.ListKeysResponseObject, error) {
	after, maxRows := pageArgs(req.Params.Limit, req.Params.Cursor)
	rows, err := a.DB.ListAPIKeys(ctx, db.ListAPIKeysParams{TeamID: req.Params.TeamId, After: after, MaxRows: maxRows})
	if err != nil {
		return nil, dbError(err, "key")
	}
	data, next := page(rows, maxRows, apiKey, func(k db.ApiKey) string { return k.ID })
	return adminapi.ListKeys200JSONResponse{Body: adminapi.KeyList{Data: data, NextCursor: next}}, nil
}

func (a *Admin) UpdateKey(ctx context.Context, req adminapi.UpdateKeyRequestObject) (adminapi.UpdateKeyResponseObject, error) {
	k, err := a.DB.UpdateAPIKey(ctx, db.UpdateAPIKeyParams{ID: req.KeyId, Name: req.Body.Name, ExpiresAt: req.Body.ExpiresAt})
	if err != nil {
		return nil, dbError(err, "key")
	}
	return adminapi.UpdateKey200JSONResponse{Body: apiKey(k)}, nil
}

func (a *Admin) RevokeKey(ctx context.Context, req adminapi.RevokeKeyRequestObject) (adminapi.RevokeKeyResponseObject, error) {
	rows, err := a.DB.RevokeAPIKey(ctx, req.KeyId)
	if err := deleted(rows, err, "key"); err != nil {
		return nil, err
	}
	return adminapi.RevokeKey204Response{}, nil
}

func apiKey(k db.ApiKey) adminapi.GatewayKey {
	return adminapi.GatewayKey{
		Id:         k.ID,
		TeamId:     k.TeamID,
		Name:       k.Name,
		CreatedAt:  k.CreatedAt,
		ExpiresAt:  k.ExpiresAt,
		LastUsedAt: k.LastUsedAt,
		RevokedAt:  k.RevokedAt,
	}
}

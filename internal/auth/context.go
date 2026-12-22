package auth

import (
	"context"

	"siteinspect/internal/model"
)

type userContextKey struct{}

// WithUser attaches an authenticated user to ctx.
func WithUser(ctx context.Context, user model.User) context.Context {
	return context.WithValue(ctx, userContextKey{}, user)
}

// UserFromContext extracts the authenticated user from ctx, if present.
func UserFromContext(ctx context.Context) (model.User, bool) {
	user, ok := ctx.Value(userContextKey{}).(model.User)
	return user, ok
}

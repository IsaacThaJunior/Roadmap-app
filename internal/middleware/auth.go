package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/roadmap/internal/sender"
	"github.com/roadmap/internal/service"
)

type contextKey string

const userIDContextKey contextKey = "userID"

func UserIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(userIDContextKey).(uuid.UUID)
	return id, ok
}

// ContextWithUserID injects a userID into a context. Used in tests to simulate
// the value set by RequireAuth middleware.
func ContextWithUserID(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, userIDContextKey, id)
}

func RequireAuth(tokenSecret string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				sender.RespondWithError(r.Context(), w, http.StatusUnauthorized, errors.New("missing authorization header"))
				return
			}

			tokenString, found := strings.CutPrefix(authHeader, "Bearer ")
			if !found || tokenString == "" {
				sender.RespondWithError(r.Context(), w, http.StatusUnauthorized, errors.New("invalid authorization header format"))
				return
			}

			userID, err := service.ValidateJWT(tokenString, tokenSecret)
			if err != nil {
				sender.RespondWithError(r.Context(), w, http.StatusUnauthorized, err)
				return
			}

			ctx := context.WithValue(r.Context(), userIDContextKey, userID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

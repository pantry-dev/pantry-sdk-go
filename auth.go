package pantry

import (
	"context"
	"net/http"
)

// AuthClient is the end-user auth client.
type AuthClient struct{ h *httpClient }

// SignUpInput is the sign-up request body.
type SignUpInput struct {
	Email    string         `json:"email"`
	Password string         `json:"password"`
	Name     string         `json:"name,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// SignInInput is the sign-in request body.
type SignInInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (a *AuthClient) url(path string) string { return a.h.projectURL("auth", path) }

func (a *AuthClient) tokens(ctx context.Context, path string, body any) (TokenPayload, error) {
	var out TokenPayload
	if err := a.h.doJSON(ctx, http.MethodPost, a.url(path), body, &out); err != nil {
		return TokenPayload{}, err
	}
	a.h.emitPayload(out)
	return out, nil
}

// SignUp registers a new end-user.
func (a *AuthClient) SignUp(ctx context.Context, in SignUpInput) (TokenPayload, error) {
	return a.tokens(ctx, "/signup", in)
}

// SignIn authenticates an end-user.
func (a *AuthClient) SignIn(ctx context.Context, in SignInInput) (TokenPayload, error) {
	return a.tokens(ctx, "/login", in)
}

// SignOut revokes the current session.
func (a *AuthClient) SignOut(ctx context.Context) error {
	return a.h.doJSON(ctx, http.MethodPost, a.url("/logout"), nil, nil)
}

// GetUser returns the current end-user.
func (a *AuthClient) GetUser(ctx context.Context) (*User, error) {
	var out struct {
		User *User `json:"user"`
	}
	if err := a.h.doJSON(ctx, http.MethodGet, a.url("/me"), nil, &out); err != nil {
		return nil, err
	}
	return out.User, nil
}

// Refresh exchanges a refresh token for a new token pair.
func (a *AuthClient) Refresh(ctx context.Context, refreshToken string) (TokenPayload, error) {
	return a.tokens(ctx, "/refresh", map[string]any{"refresh_token": refreshToken})
}

// RequestPasswordReset asks for a password-reset email.
func (a *AuthClient) RequestPasswordReset(ctx context.Context, email string) error {
	return a.h.doJSON(ctx, http.MethodPost, a.url("/password-reset/request"), map[string]any{"email": email}, nil)
}

// ResetPassword sets a new password with a reset token.
func (a *AuthClient) ResetPassword(ctx context.Context, token, newPassword string) error {
	return a.h.doJSON(ctx, http.MethodPost, a.url("/password-reset"), map[string]any{"token": token, "new_password": newPassword}, nil)
}

// ChangePassword changes the signed-in user's password.
func (a *AuthClient) ChangePassword(ctx context.Context, currentPassword, newPassword string) error {
	return a.h.doJSON(ctx, http.MethodPost, a.url("/password"), map[string]any{"current_password": currentPassword, "new_password": newPassword}, nil)
}

// VerifyEmail verifies an email address with a token.
func (a *AuthClient) VerifyEmail(ctx context.Context, token string) (*User, error) {
	var out struct {
		User *User `json:"user"`
	}
	if err := a.h.doJSON(ctx, http.MethodPost, a.url("/verify-email"), map[string]any{"token": token}, &out); err != nil {
		return nil, err
	}
	return out.User, nil
}

// ResendVerification resends the verification email.
func (a *AuthClient) ResendVerification(ctx context.Context, email string) error {
	return a.h.doJSON(ctx, http.MethodPost, a.url("/verify-email/resend"), map[string]any{"email": email}, nil)
}

// RequestMagicLink asks for a magic sign-in link email.
func (a *AuthClient) RequestMagicLink(ctx context.Context, email string) error {
	return a.h.doJSON(ctx, http.MethodPost, a.url("/magic-link/request"), map[string]any{"email": email}, nil)
}

// MagicLink exchanges a magic-link token for a token pair.
func (a *AuthClient) MagicLink(ctx context.Context, token string) (TokenPayload, error) {
	return a.tokens(ctx, "/magic-link", map[string]any{"token": token})
}

// Providers lists enabled OAuth providers.
func (a *AuthClient) Providers(ctx context.Context) ([]string, error) {
	var out struct {
		Providers []string `json:"providers"`
	}
	if err := a.h.doJSON(ctx, http.MethodGet, a.url("/oauth/providers"), nil, &out); err != nil {
		return nil, err
	}
	if out.Providers == nil {
		return []string{}, nil
	}
	return out.Providers, nil
}

// OAuthStartURL returns the URL that starts an OAuth round trip.
func (a *AuthClient) OAuthStartURL(provider string) string {
	return a.url("/oauth/" + escapePath(provider) + "/start")
}

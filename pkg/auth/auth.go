package auth

import (
	"errors"
	"net/http"
)

// ErrUnauthorized indicates missing or invalid credentials.
var ErrUnauthorized = errors.New("unauthorized")

// Identity represents an authenticated principal.
type Identity struct {
	Subject string
	Method  string
}

// Authenticator authenticates incoming HTTP/Luxo requests.
type Authenticator interface {
	Authenticate(r *http.Request) (*Identity, error)
}

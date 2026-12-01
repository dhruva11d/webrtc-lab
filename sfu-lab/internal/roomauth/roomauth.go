package roomauth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	RolePublish   = "pub"
	RoleSubscribe = "sub"
	MinSecretLen  = 16
)

type Auth struct {
	secret []byte
	now    func() time.Time
}

// New returns an Auth that checks tokens, or nil when secret is empty (open lab mode).
func New(secret string) (*Auth, error) {
	if secret == "" {
		return nil, nil
	}
	if len(secret) < MinSecretLen {
		return nil, fmt.Errorf("room secret must be at least %d characters", MinSecretLen)
	}
	return &Auth{secret: []byte(secret), now: time.Now}, nil
}

func (a *Auth) mac(role, room, user string, exp int64) string {
	m := hmac.New(sha256.New, a.secret)
	fmt.Fprintf(m, "%s|%s|%s|%d", role, room, user, exp)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Sign makes a token for a publisher (role pub, room, user) or a viewer (role sub, room, empty user).
func (a *Auth) Sign(role, room, user string, ttl time.Duration) string {
	exp := a.now().Add(ttl).Unix()
	return strconv.FormatInt(exp, 10) + "." + a.mac(role, room, user, exp)
}

var ErrDenied = errors.New("invalid or expired token")

func (a *Auth) Verify(token, role, room, user string) error {
	if a == nil {
		return nil
	}
	expStr, sig, ok := strings.Cut(token, ".")
	if !ok {
		return ErrDenied
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || a.now().Unix() > exp {
		return ErrDenied
	}
	if !hmac.Equal([]byte(sig), []byte(a.mac(role, room, user, exp))) {
		return ErrDenied
	}
	return nil
}

// Check writes 401 and returns false when the request's token does not fit.
func (a *Auth) Check(w http.ResponseWriter, r *http.Request, role, room, user string) bool {
	if err := a.Verify(r.URL.Query().Get("token"), role, room, user); err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return false
	}
	return true
}

package router

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"

	"github.com/go-bumbu/userauth/auth/headerauth"
	"github.com/gorilla/mux"
)

// Auth methods. Etna never handles passwords or sessions: it either trusts everyone who
// reaches it, or takes the user name from a reverse proxy.
const (
	// AuthNone accepts every request as noneUser.
	AuthNone = "none"
	// AuthProxy takes the user name from a request header that a trusted reverse proxy sets.
	AuthProxy = "proxy"
)

// AuthMethods lists the accepted values of AuthCfg.Method.
var AuthMethods = []string{AuthNone, AuthProxy}

// noneUser is the user of every request under AuthNone.
const noneUser = "admin"

// AuthCfg selects how API requests are authenticated.
type AuthCfg struct {
	// Method is one of AuthMethods.
	Method string
	// UserHeader is the request header that carries the user name. Required for AuthProxy.
	UserHeader string
	// TrustedProxies are the peers that may set UserHeader. Required for AuthProxy.
	TrustedProxies []netip.Prefix
}

// newAuthGuard returns the middleware that authenticates a request and stores the user
// name in its context, where headerauth.CtxGetRequestData reads it. It refuses an
// incomplete config, because headerauth trusts every peer when the list is empty.
func newAuthGuard(cfg AuthCfg, logger *slog.Logger) (mux.MiddlewareFunc, error) {
	switch cfg.Method {
	case AuthNone:
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				headerauth.CtxSetRequestData(r, headerauth.RequestData{UserName: noneUser})
				next.ServeHTTP(w, r)
			})
		}, nil
	case AuthProxy:
		if cfg.UserHeader == "" {
			return nil, errors.New("auth method \"proxy\" requires a user header")
		}
		if len(cfg.TrustedProxies) == 0 {
			return nil, errors.New("auth method \"proxy\" requires at least one trusted proxy")
		}
		return headerauth.New(headerauth.Cfg{
			UserHeader:     cfg.UserHeader,
			TrustedProxies: cfg.TrustedProxies,
			Logger:         logger,
		}).Middleware, nil
	default:
		return nil, fmt.Errorf("unknown auth method %q: must be one of %s", cfg.Method, strings.Join(AuthMethods, ", "))
	}
}

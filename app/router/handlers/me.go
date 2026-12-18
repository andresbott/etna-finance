package handlrs

import (
	"encoding/json"
	"net/http"

	"github.com/go-bumbu/userauth/auth/headerauth"
)

// meResponse is the payload for GET /me.
type meResponse struct {
	Subject string `json:"subject"`
}

// MeHandler handles GET /me: the name of the user who makes the request.
func MeHandler() http.Handler {
	return identityHandler(func(user string) any { return meResponse{Subject: user} })
}

// userStatus is the payload for GET /auth/status.
type userStatus struct {
	User     string `json:"username"`
	LoggedIn bool   `json:"logged-in"`
}

// AuthStatusHandler handles GET /auth/status, the old path of MeHandler. It is a temporary
// bridge: delete it together with its route once the web UI reads /api/v0/me.
func AuthStatusHandler() http.Handler {
	return identityHandler(func(user string) any { return userStatus{User: user, LoggedIn: true} })
}

// identityHandler answers with the payload for the user that the auth guard stored.
func identityHandler(payload func(user string) any) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := headerauth.CtxGetRequestData(r)
		if err != nil {
			// the route is not behind the auth guard
			http.Error(w, "no identity on the request", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(payload(data.UserName)); err != nil {
			http.Error(w, "failed to encode the identity", http.StatusInternalServerError)
		}
	})
}

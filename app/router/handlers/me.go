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

// MeHandler handles GET /me: the name of the user who makes the request, as the auth guard
// stored it.
func MeHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := headerauth.CtxGetRequestData(r)
		if err != nil {
			// the route is not behind the auth guard
			http.Error(w, "no identity on the request", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(meResponse{Subject: data.UserName}); err != nil {
			http.Error(w, "failed to encode the identity", http.StatusInternalServerError)
		}
	})
}

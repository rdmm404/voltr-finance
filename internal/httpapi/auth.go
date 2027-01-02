package httpapi

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"rdmm404/voltr-finance/internal/api"
)

func BearerAPIKey(apiKey string, next http.Handler) http.Handler {
	return BearerAPIKeys(apiKey, "", next)
}

func BearerAPIKeys(apiKey, readOnlyAPIKey string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if validBearer(request.Header.Values("Authorization"), apiKey) {
			next.ServeHTTP(w, request)
			return
		}
		if readOnlyAPIKey != "" && validBearer(request.Header.Values("Authorization"), readOnlyAPIKey) {
			if request.Method != http.MethodGet && request.Method != http.MethodHead {
				WriteJSON(w, http.StatusForbidden, api.ErrorResponse{Error: api.Error{Code: "forbidden", Message: "read-only API key cannot modify resources"}})
				return
			}
			next.ServeHTTP(w, request)
			return
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		WriteJSON(w, http.StatusUnauthorized, api.ErrorResponse{Error: api.Error{Code: "authentication_error", Message: "authentication required"}})
	})
}

func validBearer(headers []string, configured string) bool {
	if len(headers) != 1 || configured == "" {
		return false
	}
	parts := strings.Fields(headers[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(parts[1]), []byte(configured)) == 1
}

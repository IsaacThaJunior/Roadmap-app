package sender

import (
	"context"
	"encoding/json"
	"net/http"

	pkgErr "github.com/pkg/errors"

	"github.com/roadmap/internal/logctx"
)

func RespondWithError(ctx context.Context, w http.ResponseWriter, status int, err error) {
	logctx.Get(ctx).SetError(pkgErr.WithStack(err))

	var message string
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusInternalServerError:
		message = http.StatusText(status)
	default:
		if err != nil {
			message = err.Error()
		} else {
			message = http.StatusText(status)
		}
	}

	http.Error(w, message, status)
}

func RespondWithJSON(w http.ResponseWriter, code int, payload any) {
	response, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, "An error occured during marshalling", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(response)
}

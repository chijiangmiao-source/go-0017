package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"seed-germination-roll-audit/internal/apperr"
)

const maxBodyBytes = 1 << 20

func decodeJSON(response http.ResponseWriter, request *http.Request, target any) error {
	request.Body = http.MaxBytesReader(response, request.Body, maxBodyBytes)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return apperr.Wrap(apperr.ValidationFailed, "invalid JSON request body", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return apperr.New(apperr.ValidationFailed, "request body must contain one JSON value")
	}
	return nil
}

func writeJSON(response http.ResponseWriter, status int, value any) {
	response.Header().Set("Content-Type", "application/json; charset=utf-8")
	response.WriteHeader(status)
	_ = json.NewEncoder(response).Encode(value)
}

func writeError(response http.ResponseWriter, err error) {
	value := apperr.As(err)
	status := http.StatusInternalServerError
	switch value.Code {
	case apperr.ValidationFailed, apperr.CountConservationFailed, apperr.InvalidObservationDay,
		apperr.ProtocolUnavailable, apperr.GradingUndefined:
		status = http.StatusUnprocessableEntity
	case apperr.Forbidden:
		status = http.StatusForbidden
	case apperr.NotFound:
		status = http.StatusNotFound
	case apperr.IdempotencyKeyReused, apperr.VersionConflict, apperr.InvalidStateTransition, apperr.LateRevision:
		status = http.StatusConflict
	case apperr.PersistenceBusy:
		status = http.StatusServiceUnavailable
	}
	writeJSON(response, status, value)
}

func requiredHeader(request *http.Request, name string) (string, error) {
	value := request.Header.Get(name)
	if value == "" {
		return "", apperr.WithDetails(apperr.ValidationFailed, "required header is missing", map[string]any{"header": name})
	}
	return value, nil
}

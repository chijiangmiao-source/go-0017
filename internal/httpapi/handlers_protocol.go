package httpapi

import (
	"io"
	"net/http"

	"seed-germination-roll-audit/internal/apperr"
)

func (s *Server) createProtocol(response http.ResponseWriter, request *http.Request) {
	request.Body = http.MaxBytesReader(response, request.Body, maxBodyBytes)
	raw, err := io.ReadAll(request.Body)
	if err != nil {
		writeError(response, apperr.Wrap(apperr.ValidationFailed, "invalid protocol request body", err))
		return
	}
	key, err := requiredHeader(request, "Idempotency-Key")
	if err != nil {
		writeError(response, err)
		return
	}
	value, err := s.service.RegisterProtocol(request.Context(), raw, key)
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, map[string]any{"id": value.ID, "version": value.Document.Version, "digest": value.Digest})
}

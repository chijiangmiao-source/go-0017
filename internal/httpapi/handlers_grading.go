package httpapi

import (
	"net/http"

	"seed-germination-roll-audit/internal/grading"
)

func (s *Server) grade(response http.ResponseWriter, request *http.Request) {
	var input struct {
		ExpectedBatchVersion int64 `json:"expected_batch_version"`
	}
	if err := decodeJSON(response, request, &input); err != nil {
		writeError(response, err)
		return
	}
	actor, err := requiredHeader(request, "X-Actor-ID")
	if err != nil {
		writeError(response, err)
		return
	}
	key, err := requiredHeader(request, "Idempotency-Key")
	if err != nil {
		writeError(response, err)
		return
	}
	value, err := s.service.Grade(request.Context(), grading.Command{BatchID: request.PathValue("id"),
		ExpectedBatchVersion: input.ExpectedBatchVersion, ActorID: actor, IdempotencyKey: key})
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) conclusion(response http.ResponseWriter, request *http.Request) {
	value, err := s.service.Conclusion(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, value)
}

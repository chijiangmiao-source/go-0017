package httpapi

import (
	"net/http"

	"seed-germination-roll-audit/internal/batch"
)

func (s *Server) createBatch(response http.ResponseWriter, request *http.Request) {
	var command batch.CreateCommand
	if err := decodeJSON(response, request, &command); err != nil {
		writeError(response, err)
		return
	}
	key, err := requiredHeader(request, "Idempotency-Key")
	if err != nil {
		writeError(response, err)
		return
	}
	value, err := s.service.CreateBatch(request.Context(), command, key)
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, value)
}

func (s *Server) getBatch(response http.ResponseWriter, request *http.Request) {
	value, err := s.service.Batch(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) evaluateDeadline(response http.ResponseWriter, request *http.Request) {
	key, err := requiredHeader(request, "Idempotency-Key")
	if err != nil {
		writeError(response, err)
		return
	}
	value, err := s.service.EvaluateDeadline(request.Context(), request.PathValue("id"), request.Header.Get("X-Actor-ID"), key)
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) transition(response http.ResponseWriter, request *http.Request) {
	var input struct {
		TargetState          batch.State `json:"target_state"`
		ExpectedBatchVersion int64       `json:"expected_batch_version"`
		Reason               string      `json:"reason"`
	}
	if err := decodeJSON(response, request, &input); err != nil {
		writeError(response, err)
		return
	}
	actorID, err := requiredHeader(request, "X-Actor-ID")
	if err != nil {
		writeError(response, err)
		return
	}
	role, err := requiredHeader(request, "X-Actor-Role")
	if err != nil {
		writeError(response, err)
		return
	}
	key, err := requiredHeader(request, "Idempotency-Key")
	if err != nil {
		writeError(response, err)
		return
	}
	if input.TargetState == batch.Frozen {
		value, err := s.service.Freeze(request.Context(), batch.FreezeCommand{BatchID: request.PathValue("id"),
			ExpectedBatchVersion: input.ExpectedBatchVersion, ActorID: actorID, ActorRole: role,
			Reason: input.Reason, IdempotencyKey: key})
		if err != nil {
			writeError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, value)
		return
	}
	value, err := s.service.Transition(request.Context(), batch.TransitionCommand{BatchID: request.PathValue("id"),
		TargetState: input.TargetState, ExpectedBatchVersion: input.ExpectedBatchVersion,
		ActorID: actorID, ActorRole: role, Reason: input.Reason, IdempotencyKey: key})
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) getSnapshot(response http.ResponseWriter, request *http.Request) {
	value, err := s.service.Snapshot(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, value)
}

package httpapi

import (
	"context"
	"net/http"
	"strconv"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/observation"
)

func (s *Server) putObservation(response http.ResponseWriter, request *http.Request) {
	replicate, err := strconv.Atoi(request.PathValue("replicate"))
	if err != nil || replicate < 1 {
		writeError(response, apperr.Field("replicate", "replicate must be a positive integer"))
		return
	}
	var input struct {
		ExpectedBatchVersion       int64  `json:"expected_batch_version"`
		ExpectedObservationVersion int64  `json:"expected_observation_version"`
		ObservationDay             int    `json:"observation_day"`
		Normal                     int64  `json:"normal_count"`
		Abnormal                   int64  `json:"abnormal_count"`
		Hard                       int64  `json:"hard_count"`
		Rotten                     int64  `json:"rotten_count"`
		Ungerminated               int64  `json:"ungerminated_count"`
		RevisionReason             string `json:"revision_reason"`
	}
	if err := decodeJSON(response, request, &input); err != nil {
		writeError(response, err)
		return
	}
	inspector, err := requiredHeader(request, "X-Inspector-ID")
	if err != nil {
		writeError(response, err)
		return
	}
	key, err := requiredHeader(request, "Idempotency-Key")
	if err != nil {
		writeError(response, err)
		return
	}
	command := observation.SubmitCommand{BatchID: request.PathValue("id"), ReplicateNo: replicate,
		ExpectedBatchVersion: input.ExpectedBatchVersion, ExpectedObservationVersion: input.ExpectedObservationVersion,
		ObservationDay: input.ObservationDay, InspectorID: inspector, RevisionReason: input.RevisionReason,
		IdempotencyKey: key, Counts: observation.Counts{Normal: input.Normal, Abnormal: input.Abnormal,
			Hard: input.Hard, Rotten: input.Rotten, Ungerminated: input.Ungerminated}}
	value, err := s.service.SubmitObservation(context.Background(), command)
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) currentObservations(response http.ResponseWriter, request *http.Request) {
	values, err := s.service.CurrentObservations(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"observations": values})
}

func (s *Server) observationHistory(response http.ResponseWriter, request *http.Request) {
	values, err := s.service.ObservationHistory(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"history": values})
}

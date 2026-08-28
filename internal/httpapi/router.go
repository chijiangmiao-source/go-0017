package httpapi

import (
	"net/http"

	"seed-germination-roll-audit/internal/app"
)

type Server struct{ service *app.Service }

func New(service *app.Service) http.Handler {
	server := &Server{service: service}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", server.health)
	mux.HandleFunc("GET /readyz", server.ready)
	mux.HandleFunc("POST /v1/protocols", server.createProtocol)
	mux.HandleFunc("POST /v1/batches", server.createBatch)
	mux.HandleFunc("GET /v1/batches/{id}", server.getBatch)
	mux.HandleFunc("PUT /v1/batches/{id}/replicates/{replicate}/observations", server.putObservation)
	mux.HandleFunc("GET /v1/batches/{id}/observations", server.currentObservations)
	mux.HandleFunc("GET /v1/batches/{id}/observations/history", server.observationHistory)
	mux.HandleFunc("POST /v1/batches/{id}/evaluate-deadline", server.evaluateDeadline)
	mux.HandleFunc("POST /v1/batches/{id}/transitions", server.transition)
	mux.HandleFunc("GET /v1/batches/{id}/snapshot", server.getSnapshot)
	mux.HandleFunc("POST /v1/batches/{id}/grade", server.grade)
	mux.HandleFunc("GET /v1/batches/{id}/conclusion", server.conclusion)
	return requestID(mux)
}

func (s *Server) health(response http.ResponseWriter, _ *http.Request) {
	writeJSON(response, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) ready(response http.ResponseWriter, request *http.Request) {
	if err := s.service.Ready(request.Context()); err != nil {
		writeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]string{"status": "ready"})
}

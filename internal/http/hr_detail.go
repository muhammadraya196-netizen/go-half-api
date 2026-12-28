package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) payrollEmployeeDetail(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	payload, err := s.Store.PayrollEmployeeDetail(r.Context(), actor, r.URL.Query().Get("employeeId"), r.URL.Query().Get("year"), r.URL.Query().Get("month"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) leaveSummary(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	payload, err := s.Store.LeaveSummary(r.Context(), actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) requestAttendanceCorrection(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason     string  `json:"reason"`
		CheckInAt  *string `json:"checkInAt"`
		CheckOutAt *string `json:"checkOutAt"`
		Status     string  `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	if err := s.Store.RequestAttendanceCorrection(r.Context(), actor, chi.URLParam(r, "id"), body.Reason, body.CheckInAt, body.CheckOutAt, body.Status); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
}

func (s *Server) reviewAttendanceCorrection(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	if err := s.Store.ReviewAttendanceCorrection(r.Context(), actor, chi.URLParam(r, "id"), body.Status, body.Note); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) listAttendanceCorrections(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListAttendanceCorrections(r.Context(), actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

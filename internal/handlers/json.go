package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
)

type errorResponse struct {
	Error string `json:"error"`
}

func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func WriteError(w http.ResponseWriter, status int, message string) {
	WriteJSON(w, status, errorResponse{Error: message})
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, models.ErrInvalidInput):
		WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, models.ErrNotFound):
		WriteError(w, http.StatusNotFound, "resource not found")
	case errors.Is(err, models.ErrConflict):
		WriteError(w, http.StatusConflict, "username already registered")
	case errors.Is(err, models.ErrUnauthorized):
		WriteError(w, http.StatusUnauthorized, "invalid credentials or token")
	case errors.Is(err, models.ErrUnavailable):
		WriteError(w, http.StatusServiceUnavailable, "dependency unavailable")
	default:
		WriteError(w, http.StatusInternalServerError, "internal server error")
	}
}

func readJSON[T any](w http.ResponseWriter, r *http.Request) (*T, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		WriteError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var body *T
	if err := decoder.Decode(&body); err != nil {
		writeDecodeError(w, err)
		return nil, false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF || body == nil {
		writeDecodeError(w, err)
		return nil, false
	}
	return body, true
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		WriteError(w, http.StatusRequestEntityTooLarge, "request body exceeds 16 KiB")
		return
	}
	WriteError(w, http.StatusBadRequest, "request body must be one valid JSON object with known fields")
}

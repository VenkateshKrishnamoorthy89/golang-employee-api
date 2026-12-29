package handlers

import (
	"net/http"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/service"
)

type AuthHandler struct {
	service *service.AuthService
}

func NewAuthHandler(service *service.AuthService) *AuthHandler {
	return &AuthHandler{service: service}
}

func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	input, ok := readJSON[models.Credentials](w, r)
	if !ok {
		return
	}
	user, err := h.service.Register(r.Context(), *input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, user)
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	input, ok := readJSON[models.Credentials](w, r)
	if !ok {
		return
	}
	tokens, err := h.service.Login(r.Context(), *input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, tokens)
}

func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	input, ok := readJSON[models.RefreshRequest](w, r)
	if !ok {
		return
	}
	tokens, err := h.service.Refresh(r.Context(), input.RefreshToken)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, tokens)
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	input, ok := readJSON[models.RefreshRequest](w, r)
	if !ok {
		return
	}
	if err := h.service.Logout(r.Context(), input.RefreshToken); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

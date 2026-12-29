package handlers

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/service"
)

type EmployeeHandler struct {
	service *service.EmployeeService
}

func NewEmployeeHandler(service *service.EmployeeService) *EmployeeHandler {
	return &EmployeeHandler{service: service}
}

func (h *EmployeeHandler) List(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		WriteError(w, http.StatusBadRequest, "invalid query string")
		return
	}
	page, pageOK := queryInteger(query, "page", 1)
	limit, limitOK := queryInteger(query, "limit", 20)
	if !pageOK || !limitOK {
		WriteError(w, http.StatusBadRequest, "page and limit must be integers")
		return
	}
	sort := query.Get("sort")
	if sort == "" {
		sort = "id"
	}
	order := query.Get("order")
	if order == "" {
		order = "asc"
	}
	result, err := h.service.List(r.Context(), models.EmployeeQuery{
		Page: page, Limit: limit, Department: query.Get("department"), Sort: sort, Order: order,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, result)
}

func (h *EmployeeHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := employeeID(w, r)
	if !ok {
		return
	}
	employee, err := h.service.Get(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, employee)
}

func (h *EmployeeHandler) Create(w http.ResponseWriter, r *http.Request) {
	input, ok := readJSON[models.EmployeeInput](w, r)
	if !ok {
		return
	}
	employee, err := h.service.Create(r.Context(), *input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Location", fmt.Sprintf("/api/v1/employees/%d", employee.ID))
	WriteJSON(w, http.StatusCreated, employee)
}

func (h *EmployeeHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := employeeID(w, r)
	if !ok {
		return
	}
	input, ok := readJSON[models.EmployeeInput](w, r)
	if !ok {
		return
	}
	employee, err := h.service.Update(r.Context(), id, *input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, employee)
}

func (h *EmployeeHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := employeeID(w, r)
	if !ok {
		return
	}
	if err := h.service.Delete(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func employeeID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 31)
	if err != nil || id == 0 {
		WriteError(w, http.StatusBadRequest, "employee ID must be a positive integer")
		return 0, false
	}
	return int(id), true
}

func queryInteger(query url.Values, key string, fallback int) (int, bool) {
	if !query.Has(key) {
		return fallback, true
	}
	value, err := strconv.Atoi(query.Get(key))
	return value, err == nil
}

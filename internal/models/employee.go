package models

type Employee struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Department string `json:"department"`
	Salary     int    `json:"salary"`
}

type EmployeeInput struct {
	Name       string `json:"name"`
	Department string `json:"department"`
	Salary     *int   `json:"salary"`
}

type EmployeeQuery struct {
	Page       int
	Limit      int
	Department string
	Sort       string
	Order      string
}

type EmployeePage struct {
	Items []Employee `json:"items"`
	Page  int        `json:"page"`
	Limit int        `json:"limit"`
	Total int64      `json:"total"`
}

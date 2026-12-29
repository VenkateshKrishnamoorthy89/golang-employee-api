package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
)

type EmployeeRepository struct {
	db *sql.DB
}

func NewEmployeeRepository(db *sql.DB) *EmployeeRepository {
	return &EmployeeRepository{db: db}
}

func (r *EmployeeRepository) List(ctx context.Context, query models.EmployeeQuery) (models.EmployeePage, error) {
	page := models.EmployeePage{Items: []models.Employee{}, Page: query.Page, Limit: query.Limit}
	column := map[string]string{"id": "id", "name": "name", "department": "department", "salary": "salary"}[query.Sort]
	direction := map[string]string{"asc": "ASC", "desc": "DESC"}[query.Order]
	if column == "" || direction == "" {
		return page, models.ErrInvalidInput
	}
	order := column + " " + direction
	if column != "id" {
		order += ", id ASC"
	}

	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()

	var filter string
	var args []any
	if query.Department != "" {
		filter = " WHERE department = $1"
		args = append(args, query.Department)
	}
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM public.employees"+filter, args...).Scan(&page.Total); err != nil {
		return page, err
	}
	paging := " LIMIT $1 OFFSET $2"
	if filter != "" {
		paging = " LIMIT $2 OFFSET $3"
	}
	args = append(args, query.Limit, (query.Page-1)*query.Limit)
	rows, err := tx.QueryContext(ctx, "SELECT id, name, department, salary FROM public.employees"+filter+" ORDER BY "+order+paging, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		employee, err := scanEmployee(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, employee)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	return page, tx.Commit()
}

func (r *EmployeeRepository) Get(ctx context.Context, id int) (models.Employee, error) {
	return scanEmployee(r.db.QueryRowContext(ctx,
		"SELECT id, name, department, salary FROM public.employees WHERE id = $1", id))
}

func (r *EmployeeRepository) Create(ctx context.Context, employee models.Employee) (models.Employee, error) {
	return scanEmployee(r.db.QueryRowContext(ctx,
		"INSERT INTO public.employees (name, department, salary) VALUES ($1, $2, $3) RETURNING id, name, department, salary",
		employee.Name, employee.Department, employee.Salary))
}

func (r *EmployeeRepository) Update(ctx context.Context, employee models.Employee) (models.Employee, error) {
	return scanEmployee(r.db.QueryRowContext(ctx,
		"UPDATE public.employees SET name = $2, department = $3, salary = $4 WHERE id = $1 RETURNING id, name, department, salary",
		employee.ID, employee.Name, employee.Department, employee.Salary))
}

func (r *EmployeeRepository) Delete(ctx context.Context, id int) error {
	result, err := r.db.ExecContext(ctx, "DELETE FROM public.employees WHERE id = $1", id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return models.ErrNotFound
	}
	return err
}

func scanEmployee(row interface{ Scan(...any) error }) (models.Employee, error) {
	var employee models.Employee
	err := row.Scan(&employee.ID, &employee.Name, &employee.Department, &employee.Salary)
	if errors.Is(err, sql.ErrNoRows) {
		err = models.ErrNotFound
	}
	return employee, err
}

CREATE TABLE public.employees (
    id integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name varchar(120) NOT NULL CHECK (name ~ '[^[:space:]]'),
    department varchar(80) NOT NULL CHECK (department ~ '[^[:space:]]'),
    salary integer NOT NULL CHECK (salary >= 0)
);

CREATE INDEX employees_department_id_idx ON public.employees (department, id);

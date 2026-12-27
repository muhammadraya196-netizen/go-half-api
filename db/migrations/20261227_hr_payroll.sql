-- HR & Payroll. Additive only. Tidak DROP/TRUNCATE tabel POS.
-- Backup operasional dibuat sebelum file ini diterapkan.

BEGIN;

CREATE TABLE IF NOT EXISTS employees (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL UNIQUE REFERENCES users (id) ON DELETE RESTRICT,
  employee_code VARCHAR(30) NOT NULL UNIQUE,
  full_name VARCHAR(100) NOT NULL,
  position VARCHAR(80) NOT NULL,
  phone VARCHAR(30),
  email VARCHAR(254),
  hire_date DATE NOT NULL,
  employment_status TEXT NOT NULL DEFAULT 'active',
  pay_method TEXT NOT NULL DEFAULT 'monthly',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  deactivated_at TIMESTAMPTZ,
  CONSTRAINT employees_name_check CHECK (char_length(btrim(full_name)) >= 1),
  CONSTRAINT employees_code_check CHECK (char_length(btrim(employee_code)) >= 1),
  CONSTRAINT employees_position_check CHECK (char_length(btrim(position)) >= 1),
  CONSTRAINT employees_status_check CHECK (employment_status IN ('active', 'inactive')),
  CONSTRAINT employees_pay_method_check CHECK (pay_method IN ('monthly', 'daily', 'hourly'))
);

CREATE INDEX IF NOT EXISTS employees_status_idx ON employees (employment_status);
CREATE INDEX IF NOT EXISTS employees_name_idx ON employees (lower(full_name));

CREATE TABLE IF NOT EXISTS work_shifts (
  id TEXT PRIMARY KEY,
  name VARCHAR(80) NOT NULL,
  start_time TIME NOT NULL,
  end_time TIME NOT NULL,
  break_minutes INTEGER NOT NULL DEFAULT 60,
  crosses_midnight BOOLEAN NOT NULL DEFAULT FALSE,
  is_active BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT work_shifts_name_check CHECK (char_length(btrim(name)) >= 1),
  CONSTRAINT work_shifts_break_check CHECK (break_minutes >= 0)
);

CREATE TABLE IF NOT EXISTS employee_shift_assignments (
  id TEXT PRIMARY KEY,
  employee_id TEXT NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  shift_id TEXT REFERENCES work_shifts (id) ON DELETE RESTRICT,
  weekday SMALLINT,
  effective_from DATE NOT NULL,
  effective_to DATE,
  is_day_off BOOLEAN NOT NULL DEFAULT FALSE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT employee_shift_weekday_check CHECK (weekday IS NULL OR weekday BETWEEN 0 AND 6),
  CONSTRAINT employee_shift_range_check CHECK (effective_to IS NULL OR effective_to >= effective_from)
);

CREATE INDEX IF NOT EXISTS employee_shift_assignments_emp_idx
  ON employee_shift_assignments (employee_id, effective_from DESC);

CREATE TABLE IF NOT EXISTS work_schedules (
  id TEXT PRIMARY KEY,
  employee_id TEXT NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  work_date DATE NOT NULL,
  shift_id TEXT REFERENCES work_shifts (id) ON DELETE RESTRICT,
  start_time TIME,
  end_time TIME,
  break_minutes INTEGER,
  is_day_off BOOLEAN NOT NULL DEFAULT FALSE,
  note TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT work_schedules_unique UNIQUE (employee_id, work_date),
  CONSTRAINT work_schedules_break_check CHECK (break_minutes IS NULL OR break_minutes >= 0)
);

CREATE INDEX IF NOT EXISTS work_schedules_date_idx ON work_schedules (work_date);

CREATE TABLE IF NOT EXISTS attendance (
  id TEXT PRIMARY KEY,
  employee_id TEXT NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  work_date DATE NOT NULL,
  shift_id TEXT REFERENCES work_shifts (id) ON DELETE SET NULL,
  scheduled_start TIMESTAMPTZ,
  scheduled_end TIMESTAMPTZ,
  check_in_at TIMESTAMPTZ,
  check_out_at TIMESTAMPTZ,
  status TEXT NOT NULL,
  late_minutes INTEGER NOT NULL DEFAULT 0,
  work_minutes INTEGER,
  presence_minutes INTEGER,
  break_minutes INTEGER NOT NULL DEFAULT 0,
  overtime_minutes INTEGER NOT NULL DEFAULT 0,
  overtime_approved BOOLEAN NOT NULL DEFAULT FALSE,
  source TEXT NOT NULL DEFAULT 'self',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT attendance_unique UNIQUE (employee_id, work_date),
  CONSTRAINT attendance_status_check CHECK (
    status IN (
      'scheduled', 'present', 'late', 'working', 'checked_out',
      'permit', 'sick', 'leave', 'urgent', 'absent'
    )
  ),
  CONSTRAINT attendance_late_check CHECK (late_minutes >= 0),
  CONSTRAINT attendance_checkout_check CHECK (
    check_out_at IS NULL OR check_in_at IS NOT NULL
  )
);

CREATE INDEX IF NOT EXISTS attendance_date_idx ON attendance (work_date);
CREATE INDEX IF NOT EXISTS attendance_status_idx ON attendance (status);

CREATE TABLE IF NOT EXISTS attendance_adjustments (
  id TEXT PRIMARY KEY,
  attendance_id TEXT NOT NULL REFERENCES attendance (id) ON DELETE RESTRICT,
  actor_id TEXT NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  actor_name TEXT NOT NULL,
  reason TEXT NOT NULL,
  before_data JSONB NOT NULL,
  after_data JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT attendance_adjustments_reason_check CHECK (char_length(btrim(reason)) >= 3)
);

CREATE INDEX IF NOT EXISTS attendance_adjustments_att_idx
  ON attendance_adjustments (attendance_id, created_at DESC);

CREATE TABLE IF NOT EXISTS leave_requests (
  id TEXT PRIMARY KEY,
  employee_id TEXT NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  request_type TEXT NOT NULL,
  start_date DATE NOT NULL,
  end_date DATE NOT NULL,
  reason TEXT NOT NULL,
  attachment_url TEXT,
  status TEXT NOT NULL DEFAULT 'pending',
  reviewed_by TEXT REFERENCES users (id) ON DELETE RESTRICT,
  reviewed_by_name TEXT,
  review_note TEXT,
  reviewed_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT leave_requests_type_check CHECK (request_type IN ('permit', 'sick', 'leave', 'urgent')),
  CONSTRAINT leave_requests_status_check CHECK (status IN ('pending', 'approved', 'rejected')),
  CONSTRAINT leave_requests_range_check CHECK (end_date >= start_date),
  CONSTRAINT leave_requests_reason_check CHECK (char_length(btrim(reason)) >= 3)
);

CREATE INDEX IF NOT EXISTS leave_requests_status_idx ON leave_requests (status, created_at DESC);
CREATE INDEX IF NOT EXISTS leave_requests_emp_idx ON leave_requests (employee_id, start_date DESC);

CREATE TABLE IF NOT EXISTS leave_request_events (
  id TEXT PRIMARY KEY,
  leave_request_id TEXT NOT NULL REFERENCES leave_requests (id) ON DELETE RESTRICT,
  actor_id TEXT NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  actor_name TEXT NOT NULL,
  action TEXT NOT NULL,
  note TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS payroll_policies (
  id TEXT PRIMARY KEY,
  timezone TEXT NOT NULL DEFAULT 'Asia/Makassar',
  monthly_divisor INTEGER NOT NULL DEFAULT 30,
  late_grace_minutes INTEGER NOT NULL DEFAULT 0,
  overtime_requires_approval BOOLEAN NOT NULL DEFAULT TRUE,
  deduct_unpaid_absence BOOLEAN NOT NULL DEFAULT FALSE,
  deduct_unpaid_leave BOOLEAN NOT NULL DEFAULT FALSE,
  paid_leave_types TEXT[] NOT NULL DEFAULT ARRAY['permit', 'sick', 'leave', 'urgent'],
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_by TEXT,
  CONSTRAINT payroll_policies_divisor_check CHECK (monthly_divisor > 0),
  CONSTRAINT payroll_policies_grace_check CHECK (late_grace_minutes >= 0)
);

CREATE TABLE IF NOT EXISTS employee_salary_settings (
  employee_id TEXT PRIMARY KEY REFERENCES employees (id) ON DELETE RESTRICT,
  base_salary NUMERIC(14, 0) NOT NULL DEFAULT 0,
  daily_rate NUMERIC(14, 0),
  hourly_rate NUMERIC(14, 0),
  pay_method TEXT NOT NULL DEFAULT 'monthly',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_by TEXT,
  CONSTRAINT employee_salary_base_check CHECK (base_salary >= 0),
  CONSTRAINT employee_salary_daily_check CHECK (daily_rate IS NULL OR daily_rate >= 0),
  CONSTRAINT employee_salary_hourly_check CHECK (hourly_rate IS NULL OR hourly_rate >= 0),
  CONSTRAINT employee_salary_method_check CHECK (pay_method IN ('monthly', 'daily', 'hourly'))
);

CREATE TABLE IF NOT EXISTS salary_components (
  id TEXT PRIMARY KEY,
  employee_id TEXT NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  name VARCHAR(80) NOT NULL,
  kind TEXT NOT NULL,
  amount NUMERIC(14, 0) NOT NULL,
  is_fixed BOOLEAN NOT NULL DEFAULT TRUE,
  is_active BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT salary_components_kind_check CHECK (kind IN ('allowance', 'incentive', 'deduction')),
  CONSTRAINT salary_components_amount_check CHECK (amount >= 0),
  CONSTRAINT salary_components_name_check CHECK (char_length(btrim(name)) >= 1)
);

CREATE INDEX IF NOT EXISTS salary_components_emp_idx ON salary_components (employee_id);

CREATE TABLE IF NOT EXISTS payroll_periods (
  id TEXT PRIMARY KEY,
  period_start DATE NOT NULL,
  period_end DATE NOT NULL,
  status TEXT NOT NULL DEFAULT 'DRAFT',
  generated_at TIMESTAMPTZ,
  generated_by TEXT,
  approved_at TIMESTAMPTZ,
  approved_by TEXT,
  paid_at TIMESTAMPTZ,
  notes TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT payroll_periods_range_check CHECK (period_end >= period_start),
  CONSTRAINT payroll_periods_status_check CHECK (status IN ('DRAFT', 'REVIEW', 'APPROVED', 'PAID')),
  CONSTRAINT payroll_periods_unique UNIQUE (period_start, period_end)
);

CREATE TABLE IF NOT EXISTS payroll_details (
  id TEXT PRIMARY KEY,
  period_id TEXT NOT NULL REFERENCES payroll_periods (id) ON DELETE RESTRICT,
  employee_id TEXT NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  pay_method TEXT NOT NULL,
  base_salary NUMERIC(14, 0) NOT NULL,
  allowances NUMERIC(14, 0) NOT NULL DEFAULT 0,
  incentives NUMERIC(14, 0) NOT NULL DEFAULT 0,
  overtime_pay NUMERIC(14, 0) NOT NULL DEFAULT 0,
  deductions NUMERIC(14, 0) NOT NULL DEFAULT 0,
  gross_pay NUMERIC(14, 0) NOT NULL,
  net_pay NUMERIC(14, 0) NOT NULL,
  scheduled_days INTEGER NOT NULL DEFAULT 0,
  present_days INTEGER NOT NULL DEFAULT 0,
  late_days INTEGER NOT NULL DEFAULT 0,
  leave_days INTEGER NOT NULL DEFAULT 0,
  absent_days INTEGER NOT NULL DEFAULT 0,
  work_minutes INTEGER NOT NULL DEFAULT 0,
  overtime_minutes INTEGER NOT NULL DEFAULT 0,
  snapshot JSONB NOT NULL,
  CONSTRAINT payroll_details_unique UNIQUE (period_id, employee_id)
);

CREATE TABLE IF NOT EXISTS payroll_payments (
  id TEXT PRIMARY KEY,
  period_id TEXT NOT NULL REFERENCES payroll_periods (id) ON DELETE RESTRICT,
  employee_id TEXT REFERENCES employees (id) ON DELETE RESTRICT,
  amount NUMERIC(14, 0) NOT NULL,
  method TEXT NOT NULL,
  paid_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  recorded_by TEXT NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  recorded_by_name TEXT NOT NULL,
  note TEXT,
  CONSTRAINT payroll_payments_amount_check CHECK (amount >= 0)
);

CREATE TABLE IF NOT EXISTS payroll_adjustments (
  id TEXT PRIMARY KEY,
  period_id TEXT NOT NULL REFERENCES payroll_periods (id) ON DELETE RESTRICT,
  employee_id TEXT NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  amount NUMERIC(14, 0) NOT NULL,
  reason TEXT NOT NULL,
  created_by TEXT NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT payroll_adjustments_reason_check CHECK (char_length(btrim(reason)) >= 3)
);

CREATE TABLE IF NOT EXISTS hr_audit_logs (
  id TEXT PRIMARY KEY,
  actor_id TEXT NOT NULL,
  actor_name TEXT NOT NULL,
  action TEXT NOT NULL,
  entity_type TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  detail JSONB,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS hr_audit_logs_created_idx ON hr_audit_logs (created_at DESC);

INSERT INTO work_shifts (id, name, start_time, end_time, break_minutes, crosses_midnight, is_active)
VALUES ('shift-default-pagi', 'Shift Pagi', '08:00', '17:00', 60, FALSE, TRUE)
ON CONFLICT (id) DO NOTHING;

INSERT INTO payroll_policies (id)
VALUES ('default')
ON CONFLICT (id) DO NOTHING;

COMMIT;

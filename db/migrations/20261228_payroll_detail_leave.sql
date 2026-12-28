-- Detail gaji, jenis izin/cuti, saldo cuti, dan koreksi absensi.
-- Additive. Tidak menghapus riwayat absensi, payroll, atau pembayaran.

BEGIN;

ALTER TABLE employees
  ADD COLUMN IF NOT EXISTS department VARCHAR(80);

ALTER TABLE payroll_policies
  ADD COLUMN IF NOT EXISTS annual_leave_days INTEGER NOT NULL DEFAULT 12;

ALTER TABLE payroll_policies
  DROP CONSTRAINT IF EXISTS payroll_policies_annual_leave_check;

ALTER TABLE payroll_policies
  ADD CONSTRAINT payroll_policies_annual_leave_check CHECK (annual_leave_days >= 0);

ALTER TABLE leave_requests
  DROP CONSTRAINT IF EXISTS leave_requests_type_check;

ALTER TABLE leave_requests
  ADD CONSTRAINT leave_requests_type_check CHECK (
    request_type IN ('permit', 'sick', 'leave', 'urgent', 'maternity', 'important', 'other')
  );

ALTER TABLE attendance
  DROP CONSTRAINT IF EXISTS attendance_status_check;

ALTER TABLE attendance
  ADD CONSTRAINT attendance_status_check CHECK (
    status IN (
      'scheduled', 'present', 'late', 'working', 'checked_out',
      'permit', 'sick', 'leave', 'urgent', 'maternity', 'important', 'other', 'absent'
    )
  );

CREATE TABLE IF NOT EXISTS attendance_correction_requests (
  id TEXT PRIMARY KEY,
  attendance_id TEXT NOT NULL REFERENCES attendance (id) ON DELETE RESTRICT,
  employee_id TEXT NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  requested_by TEXT NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  requested_by_name TEXT NOT NULL,
  reason TEXT NOT NULL,
  check_in_at TIMESTAMPTZ,
  check_out_at TIMESTAMPTZ,
  status_value TEXT,
  review_status TEXT NOT NULL DEFAULT 'pending',
  reviewed_by TEXT REFERENCES users (id) ON DELETE RESTRICT,
  reviewed_by_name TEXT,
  review_note TEXT,
  reviewed_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT attendance_correction_reason_check CHECK (char_length(btrim(reason)) >= 3),
  CONSTRAINT attendance_correction_review_check CHECK (review_status IN ('pending', 'approved', 'rejected'))
);

CREATE INDEX IF NOT EXISTS attendance_correction_status_idx
  ON attendance_correction_requests (review_status, created_at DESC);

COMMIT;

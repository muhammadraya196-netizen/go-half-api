-- Klasifikasi izin/cuti dibayar dan jenis cuti baru.
-- Additive. Tidak mengubah payroll yang sudah dibayar.

BEGIN;

UPDATE payroll_policies
SET paid_leave_types = (
  SELECT ARRAY(
    SELECT DISTINCT unnest(paid_leave_types || ARRAY['maternity', 'important'])
  )
)
WHERE id = 'default';

UPDATE payroll_policies
SET deduct_unpaid_leave = TRUE
WHERE id = 'default';

COMMIT;

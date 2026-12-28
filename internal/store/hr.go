package store

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"halfpos/internal/domain"

	"github.com/jackc/pgx/v5"
)

func hrAdmin(role string) bool {
	return role == "admin" || role == "manager"
}

func hrSupervisor(role string) bool {
	return hrAdmin(role) || role == "supervisor"
}

func hrFinance(role string) bool {
	return hrAdmin(role) || role == "finance"
}

func makassarNow() time.Time {
	loc, err := time.LoadLocation("Asia/Makassar")
	if err != nil {
		return time.Now().In(time.FixedZone("WITA", 8*3600))
	}
	return time.Now().In(loc)
}

func dateKey(t time.Time) string {
	return t.Format("2006-01-02")
}

func parseDate(value string) (time.Time, error) {
	return time.Parse("2006-01-02", strings.TrimSpace(value))
}

func combineMakassar(day time.Time, clock string, plusDay bool) time.Time {
	loc, _ := time.LoadLocation("Asia/Makassar")
	parsed, err := time.Parse("15:04:05", clock)
	if err != nil {
		parsed, _ = time.Parse("15:04", clock)
	}
	base := time.Date(day.Year(), day.Month(), day.Day(), parsed.Hour(), parsed.Minute(), parsed.Second(), 0, loc)
	if plusDay {
		base = base.Add(24 * time.Hour)
	}
	return base
}

func (s *Store) writeAudit(ctx context.Context, actor Actor, action, entityType, entityID string, detail any) {
	raw, _ := json.Marshal(detail)
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO hr_audit_logs (id, actor_id, actor_name, action, entity_type, entity_id, detail)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
	`, newID("hra-"), actor.ID, actor.Name, action, entityType, entityID, raw)
}

func scanEmployee(row pgx.Row) (domain.Employee, error) {
	var item domain.Employee
	var phone, email, shiftID, shiftName, shiftStart, shiftEnd *string
	var shiftBreak *int32
	var base, daily, hourly *int64
	err := row.Scan(
		&item.ID, &item.UserID, &item.EmployeeCode, &item.FullName, &item.Position,
		&phone, &email, &item.HireDate, &item.EmploymentStatus, &item.PayMethod,
		&item.UserRole, &item.Username, &base, &daily, &hourly, &shiftID, &shiftName,
		&shiftStart, &shiftEnd, &shiftBreak,
		&item.CreatedAt, &item.UpdatedAt,
	)
	item.Phone, item.Email = phone, email
	item.BaseSalary, item.DailyRate, item.HourlyRate = base, daily, hourly
	item.ShiftID, item.ShiftName = shiftID, shiftName
	item.ShiftStartTime, item.ShiftEndTime, item.ShiftBreakMinutes = shiftStart, shiftEnd, shiftBreak
	return item, err
}

const employeeSelect = `
	SELECT e.id, e.user_id, e.employee_code, e.full_name, e.position, e.phone, e.email,
	       e.hire_date, e.employment_status, e.pay_method, u.role, u.username,
	       s.base_salary, s.daily_rate, s.hourly_rate, a.shift_id, sh.name,
	       to_char(sh.start_time, 'HH24:MI'), to_char(sh.end_time, 'HH24:MI'), sh.break_minutes,
	       e.created_at, e.updated_at
	FROM employees e
	JOIN users u ON u.id = e.user_id
	LEFT JOIN employee_salary_settings s ON s.employee_id = e.id
	LEFT JOIN LATERAL (
	  SELECT shift_id FROM employee_shift_assignments
	  WHERE employee_id = e.id AND (effective_to IS NULL OR effective_to >= CURRENT_DATE)
	  ORDER BY effective_from DESC LIMIT 1
	) a ON TRUE
	LEFT JOIN work_shifts sh ON sh.id = a.shift_id
`

func (s *Store) ListEmployees(ctx context.Context, search, position, status string, includeSalary bool) ([]domain.Employee, error) {
	rows, err := s.pool.Query(ctx, employeeSelect+`
		WHERE ($1 = '' OR e.full_name ILIKE '%' || $1 || '%' OR e.employee_code ILIKE '%' || $1 || '%')
		  AND ($2 = '' OR $2 = 'all' OR e.position = $2)
		  AND ($3 = '' OR $3 = 'all' OR e.employment_status = $3)
		ORDER BY e.full_name
	`, strings.TrimSpace(search), position, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Employee{}
	for rows.Next() {
		item, err := scanEmployee(rows)
		if err != nil {
			return nil, err
		}
		if !includeSalary {
			item.BaseSalary, item.DailyRate, item.HourlyRate = nil, nil, nil
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) GetEmployee(ctx context.Context, id string, includeSalary bool) (domain.Employee, error) {
	item, err := scanEmployee(s.pool.QueryRow(ctx, employeeSelect+` WHERE e.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Employee{}, NotFound("Karyawan tidak ditemukan")
	}
	if err != nil {
		return domain.Employee{}, err
	}
	if !includeSalary {
		item.BaseSalary, item.DailyRate, item.HourlyRate = nil, nil, nil
	}
	return item, nil
}

func (s *Store) EmployeeByUser(ctx context.Context, userID string) (domain.Employee, error) {
	item, err := scanEmployee(s.pool.QueryRow(ctx, employeeSelect+` WHERE e.user_id = $1`, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Employee{}, NotFound("Akun ini belum terhubung ke data karyawan")
	}
	return item, err
}

func (s *Store) ListUnlinkedUsers(ctx context.Context) ([]map[string]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.name, u.username, u.email, u.role
		FROM users u
		LEFT JOIN employees e ON e.user_id = u.id
		WHERE e.id IS NULL AND u.status = 'active'
		ORDER BY u.name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]string{}
	for rows.Next() {
		var id, name, username, email, role string
		if err := rows.Scan(&id, &name, &username, &email, &role); err != nil {
			return nil, err
		}
		out = append(out, map[string]string{"id": id, "name": name, "username": username, "email": email, "role": role})
	}
	return out, rows.Err()
}

func (s *Store) CreateEmployee(ctx context.Context, actor Actor, in domain.EmployeeInput) (domain.Employee, error) {
	if !hrAdmin(actor.Role) {
		return domain.Employee{}, Forbidden("Hanya Admin yang dapat menambah karyawan")
	}
	if strings.TrimSpace(in.UserID) == "" || strings.TrimSpace(in.FullName) == "" || strings.TrimSpace(in.Position) == "" {
		return domain.Employee{}, BadRequest("Akun, nama, dan jabatan wajib diisi")
	}
	hire, err := parseDate(in.HireDate)
	if err != nil {
		return domain.Employee{}, BadRequest("Tanggal mulai bekerja tidak valid")
	}
	if in.EmploymentStatus == "" {
		in.EmploymentStatus = "active"
	}
	if in.PayMethod == "" {
		in.PayMethod = "monthly"
	}
	if in.EmployeeCode == "" {
		in.EmployeeCode = "EMP-" + time.Now().Format("060102150405")
	}
	id := newID("emp-")
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Employee{}, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		INSERT INTO employees (id, user_id, employee_code, full_name, position, phone, email, hire_date, employment_status, pay_method)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
	`, id, in.UserID, in.EmployeeCode, strings.TrimSpace(in.FullName), strings.TrimSpace(in.Position), in.Phone, in.Email, hire, in.EmploymentStatus, in.PayMethod)
	if err != nil {
		if mapped := mapUnique(err); mapped != nil {
			return domain.Employee{}, Conflict("Akun atau kode karyawan sudah digunakan")
		}
		if isForeignKey(err) {
			return domain.Employee{}, BadRequest("Akun pengguna tidak ditemukan")
		}
		return domain.Employee{}, err
	}
	base := int64(0)
	if in.BaseSalary != nil {
		base = *in.BaseSalary
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO employee_salary_settings (employee_id, base_salary, daily_rate, hourly_rate, pay_method, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6)
	`, id, base, in.DailyRate, in.HourlyRate, in.PayMethod, actor.ID)
	if err != nil {
		return domain.Employee{}, err
	}
	shiftID := "shift-default-pagi"
	if in.ShiftID != nil && *in.ShiftID != "" {
		shiftID = *in.ShiftID
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO employee_shift_assignments (id, employee_id, shift_id, effective_from)
		VALUES ($1,$2,$3,$4)
	`, newID("esa-"), id, shiftID, hire)
	if err != nil {
		return domain.Employee{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Employee{}, err
	}
	s.writeAudit(ctx, actor, "employee.create", "employee", id, in)
	return s.GetEmployee(ctx, id, true)
}

func (s *Store) UpdateEmployee(ctx context.Context, actor Actor, id string, in domain.EmployeeInput) (domain.Employee, error) {
	if !hrAdmin(actor.Role) {
		return domain.Employee{}, Forbidden("Hanya Admin yang dapat mengubah karyawan")
	}
	current, err := s.GetEmployee(ctx, id, true)
	if err != nil {
		return domain.Employee{}, err
	}
	name := current.FullName
	if strings.TrimSpace(in.FullName) != "" {
		name = strings.TrimSpace(in.FullName)
	}
	position := current.Position
	if strings.TrimSpace(in.Position) != "" {
		position = strings.TrimSpace(in.Position)
	}
	status := current.EmploymentStatus
	if in.EmploymentStatus != "" {
		status = in.EmploymentStatus
	}
	method := current.PayMethod
	if in.PayMethod != "" {
		method = in.PayMethod
	}
	code := current.EmployeeCode
	if strings.TrimSpace(in.EmployeeCode) != "" {
		code = strings.TrimSpace(in.EmployeeCode)
	}
	hire := current.HireDate
	if in.HireDate != "" {
		parsed, err := parseDate(in.HireDate)
		if err != nil {
			return domain.Employee{}, BadRequest("Tanggal mulai bekerja tidak valid")
		}
		hire = parsed
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Employee{}, err
	}
	defer tx.Rollback(ctx)
	deactivated := any(nil)
	if status == "inactive" {
		deactivated = time.Now()
	}
	_, err = tx.Exec(ctx, `
		UPDATE employees
		SET employee_code=$2, full_name=$3, position=$4, phone=$5, email=$6, hire_date=$7,
		    employment_status=$8, pay_method=$9, updated_at=now(), deactivated_at=$10
		WHERE id=$1
	`, id, code, name, position, in.Phone, in.Email, hire, status, method, deactivated)
	if err != nil {
		return domain.Employee{}, err
	}
	if in.BaseSalary != nil || in.DailyRate != nil || in.HourlyRate != nil || in.PayMethod != "" {
		base := int64(0)
		if current.BaseSalary != nil {
			base = *current.BaseSalary
		}
		if in.BaseSalary != nil {
			base = *in.BaseSalary
		}
		daily, hourly := current.DailyRate, current.HourlyRate
		if in.DailyRate != nil {
			daily = in.DailyRate
		}
		if in.HourlyRate != nil {
			hourly = in.HourlyRate
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO employee_salary_settings (employee_id, base_salary, daily_rate, hourly_rate, pay_method, updated_by, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6, now())
			ON CONFLICT (employee_id) DO UPDATE
			SET base_salary=EXCLUDED.base_salary, daily_rate=EXCLUDED.daily_rate, hourly_rate=EXCLUDED.hourly_rate,
			    pay_method=EXCLUDED.pay_method, updated_by=EXCLUDED.updated_by, updated_at=now()
		`, id, base, daily, hourly, method, actor.ID)
		if err != nil {
			return domain.Employee{}, err
		}
	}
	if in.ShiftID != nil && *in.ShiftID != "" {
		_, err = tx.Exec(ctx, `
			INSERT INTO employee_shift_assignments (id, employee_id, shift_id, effective_from)
			VALUES ($1,$2,$3, CURRENT_DATE)
		`, newID("esa-"), id, *in.ShiftID)
		if err != nil {
			return domain.Employee{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Employee{}, err
	}
	s.writeAudit(ctx, actor, "employee.update", "employee", id, in)
	return s.GetEmployee(ctx, id, true)
}

func (s *Store) ListShifts(ctx context.Context) ([]domain.WorkShift, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, to_char(start_time, 'HH24:MI'), to_char(end_time, 'HH24:MI'),
		       break_minutes, crosses_midnight, is_active
		FROM work_shifts ORDER BY start_time, name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkShift{}
	for rows.Next() {
		var item domain.WorkShift
		if err := rows.Scan(&item.ID, &item.Name, &item.StartTime, &item.EndTime, &item.BreakMinutes, &item.CrossesMidnight, &item.IsActive); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) SaveShift(ctx context.Context, actor Actor, id string, in domain.WorkShift) (domain.WorkShift, error) {
	if !hrAdmin(actor.Role) {
		return domain.WorkShift{}, Forbidden("Hanya Admin yang dapat mengatur shift")
	}
	if strings.TrimSpace(in.Name) == "" || in.StartTime == "" || in.EndTime == "" {
		return domain.WorkShift{}, BadRequest("Nama dan jam shift wajib diisi")
	}
	if in.EndTime <= in.StartTime {
		in.CrossesMidnight = true
	}
	if in.BreakMinutes < 0 {
		return domain.WorkShift{}, BadRequest("Jam istirahat tidak valid")
	}
	if id == "" {
		id = newID("shf-")
		_, err := s.pool.Exec(ctx, `
			INSERT INTO work_shifts (id, name, start_time, end_time, break_minutes, crosses_midnight, is_active)
			VALUES ($1,$2,$3,$4,$5,$6, TRUE)
		`, id, in.Name, in.StartTime, in.EndTime, in.BreakMinutes, in.CrossesMidnight)
		if err != nil {
			return domain.WorkShift{}, err
		}
	} else {
		_, err := s.pool.Exec(ctx, `
			UPDATE work_shifts SET name=$2, start_time=$3, end_time=$4, break_minutes=$5, crosses_midnight=$6, is_active=$7
			WHERE id=$1
		`, id, in.Name, in.StartTime, in.EndTime, in.BreakMinutes, in.CrossesMidnight, in.IsActive)
		if err != nil {
			return domain.WorkShift{}, err
		}
	}
	s.writeAudit(ctx, actor, "shift.save", "shift", id, in)
	shifts, err := s.ListShifts(ctx)
	if err != nil {
		return domain.WorkShift{}, err
	}
	for _, item := range shifts {
		if item.ID == id {
			return item, nil
		}
	}
	return domain.WorkShift{}, NotFound("Shift tidak ditemukan")
}

type resolvedSchedule struct {
	WorkDate        time.Time
	ShiftID         *string
	ShiftName       *string
	StartTime       string
	EndTime         string
	BreakMinutes    int32
	CrossesMidnight bool
	DayOff          bool
}

func (s *Store) resolveSchedule(ctx context.Context, employeeID string, at time.Time) (resolvedSchedule, error) {
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
	var override struct {
		shiftID                           *string
		start, end                        *string
		breakMin                          *int32
		dayOff                            bool
		shiftName, shiftStart, shiftEnd   *string
		shiftBreak                        *int32
		cross                             *bool
	}
	err := s.pool.QueryRow(ctx, `
		SELECT ws.shift_id, to_char(ws.start_time,'HH24:MI'), to_char(ws.end_time,'HH24:MI'), ws.break_minutes, ws.is_day_off,
		       sh.name, to_char(sh.start_time,'HH24:MI'), to_char(sh.end_time,'HH24:MI'), sh.break_minutes, sh.crosses_midnight
		FROM work_schedules ws
		LEFT JOIN work_shifts sh ON sh.id = ws.shift_id
		WHERE ws.employee_id=$1 AND ws.work_date=$2
	`, employeeID, dateKey(day)).Scan(&override.shiftID, &override.start, &override.end, &override.breakMin, &override.dayOff, &override.shiftName, &override.shiftStart, &override.shiftEnd, &override.shiftBreak, &override.cross)
	if err == nil {
		item := resolvedSchedule{WorkDate: day, ShiftID: override.shiftID, ShiftName: override.shiftName, DayOff: override.dayOff, StartTime: "08:00", EndTime: "17:00", BreakMinutes: 60}
		if override.shiftStart != nil {
			item.StartTime = *override.shiftStart
		}
		if override.shiftEnd != nil {
			item.EndTime = *override.shiftEnd
		}
		if override.start != nil {
			item.StartTime = *override.start
		}
		if override.end != nil {
			item.EndTime = *override.end
		}
		if override.shiftBreak != nil {
			item.BreakMinutes = *override.shiftBreak
		}
		if override.breakMin != nil {
			item.BreakMinutes = *override.breakMin
		}
		if override.cross != nil {
			item.CrossesMidnight = *override.cross
		}
		if item.EndTime <= item.StartTime {
			item.CrossesMidnight = true
		}
		return item, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return resolvedSchedule{}, err
	}

	var shiftID, shiftName, start, end *string
	var breakMin *int32
	var cross *bool
	var dayOff bool
	weekday := int(day.Weekday())
	err = s.pool.QueryRow(ctx, `
		SELECT a.shift_id, sh.name, to_char(sh.start_time,'HH24:MI'), to_char(sh.end_time,'HH24:MI'),
		       sh.break_minutes, sh.crosses_midnight, a.is_day_off
		FROM employee_shift_assignments a
		LEFT JOIN work_shifts sh ON sh.id = a.shift_id
		WHERE a.employee_id=$1
		  AND a.effective_from <= $2
		  AND (a.effective_to IS NULL OR a.effective_to >= $2)
		  AND (a.weekday IS NULL OR a.weekday = $3)
		ORDER BY a.weekday NULLS LAST, a.effective_from DESC
		LIMIT 1
	`, employeeID, dateKey(day), weekday).Scan(&shiftID, &shiftName, &start, &end, &breakMin, &cross, &dayOff)
	item := resolvedSchedule{WorkDate: day, StartTime: "08:00", EndTime: "17:00", BreakMinutes: 60}
	if errors.Is(err, pgx.ErrNoRows) {
		def := "shift-default-pagi"
		item.ShiftID = &def
		name := "Shift Pagi"
		item.ShiftName = &name
		return item, nil
	}
	if err != nil {
		return resolvedSchedule{}, err
	}
	item.ShiftID, item.ShiftName, item.DayOff = shiftID, shiftName, dayOff
	if start != nil {
		item.StartTime = *start
	}
	if end != nil {
		item.EndTime = *end
	}
	if breakMin != nil {
		item.BreakMinutes = *breakMin
	}
	if cross != nil {
		item.CrossesMidnight = *cross
	}
	if item.EndTime <= item.StartTime {
		item.CrossesMidnight = true
	}
	return item, nil
}

func workDateFor(now time.Time, sched resolvedSchedule) time.Time {
	if !sched.CrossesMidnight {
		return sched.WorkDate
	}
	end := combineMakassar(sched.WorkDate, sched.EndTime, true)
	if now.Before(end.Add(2 * time.Hour)) && now.Hour() < 12 {
		return sched.WorkDate.Add(-24 * time.Hour)
	}
	return sched.WorkDate
}

func scanAttendance(row pgx.Row) (domain.Attendance, error) {
	var item domain.Attendance
	var workDate time.Time
	err := row.Scan(
		&item.ID, &item.EmployeeID, &item.EmployeeName, &item.EmployeeCode, &workDate,
		&item.ShiftID, &item.ShiftName, &item.ScheduledStart, &item.ScheduledEnd,
		&item.CheckInAt, &item.CheckOutAt, &item.Status, &item.LateMinutes, &item.WorkMinutes,
		&item.PresenceMinutes, &item.BreakMinutes, &item.OvertimeMinutes, &item.OvertimeApproved,
	)
	item.WorkDate = dateKey(workDate)
	return item, err
}

const attendanceSelect = `
	SELECT a.id, a.employee_id, e.full_name, e.employee_code, a.work_date, a.shift_id, sh.name,
	       a.scheduled_start, a.scheduled_end, a.check_in_at, a.check_out_at, a.status, a.late_minutes,
	       a.work_minutes, a.presence_minutes, a.break_minutes, a.overtime_minutes, a.overtime_approved
	FROM attendance a
	JOIN employees e ON e.id = a.employee_id
	LEFT JOIN work_shifts sh ON sh.id = a.shift_id
`

func (s *Store) TodayAttendance(ctx context.Context, actor Actor) (map[string]any, error) {
	emp, err := s.EmployeeByUser(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	now := makassarNow()
	sched, err := s.resolveSchedule(ctx, emp.ID, now)
	if err != nil {
		return nil, err
	}
	workDate := workDateFor(now, sched)
	if dateKey(workDate) != dateKey(sched.WorkDate) {
		sched, err = s.resolveSchedule(ctx, emp.ID, workDate)
		if err != nil {
			return nil, err
		}
	}
	var att *domain.Attendance
	item, err := scanAttendance(s.pool.QueryRow(ctx, attendanceSelect+` WHERE a.employee_id=$1 AND a.work_date=$2`, emp.ID, dateKey(workDate)))
	if err == nil {
		att = &item
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return map[string]any{
		"serverTime": now.Format(time.RFC3339),
		"workDate":   dateKey(workDate),
		"employee":   emp,
		"schedule": map[string]any{
			"shiftId": sched.ShiftID, "shiftName": sched.ShiftName, "startTime": sched.StartTime,
			"endTime": sched.EndTime, "breakMinutes": sched.BreakMinutes, "dayOff": sched.DayOff,
			"crossesMidnight": sched.CrossesMidnight,
		},
		"attendance": att,
	}, nil
}

func (s *Store) CheckIn(ctx context.Context, actor Actor) (domain.Attendance, error) {
	emp, err := s.EmployeeByUser(ctx, actor.ID)
	if err != nil {
		return domain.Attendance{}, err
	}
	if emp.EmploymentStatus != "active" {
		return domain.Attendance{}, Forbidden("Karyawan nonaktif tidak dapat absen")
	}
	now := makassarNow()
	sched, err := s.resolveSchedule(ctx, emp.ID, now)
	if err != nil {
		return domain.Attendance{}, err
	}
	workDate := workDateFor(now, sched)
	if dateKey(workDate) != dateKey(sched.WorkDate) {
		sched, err = s.resolveSchedule(ctx, emp.ID, workDate)
		if err != nil {
			return domain.Attendance{}, err
		}
	}
	if sched.DayOff {
		return domain.Attendance{}, BadRequest("Hari ini adalah hari libur pada jadwal Anda")
	}
	start := combineMakassar(workDate, sched.StartTime, false)
	end := combineMakassar(workDate, sched.EndTime, sched.CrossesMidnight)
	policy, _ := s.GetPayrollPolicy(ctx)
	late := 0
	status := "working"
	if now.After(start.Add(time.Duration(policy.LateGraceMinutes) * time.Minute)) {
		late = int(now.Sub(start).Minutes())
		status = "late"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Attendance{}, err
	}
	defer tx.Rollback(ctx)
	var existing string
	err = tx.QueryRow(ctx, `SELECT id FROM attendance WHERE employee_id=$1 AND work_date=$2 FOR UPDATE`, emp.ID, dateKey(workDate)).Scan(&existing)
	if err == nil {
		return domain.Attendance{}, Conflict("Anda sudah check-in untuk jadwal ini")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.Attendance{}, err
	}
	id := newID("att-")
	_, err = tx.Exec(ctx, `
		INSERT INTO attendance (id, employee_id, work_date, shift_id, scheduled_start, scheduled_end, check_in_at, status, late_minutes, break_minutes, source)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'self')
	`, id, emp.ID, dateKey(workDate), sched.ShiftID, start, end, now, status, late, sched.BreakMinutes)
	if err != nil {
		if mapped := mapUnique(err); mapped != nil {
			return domain.Attendance{}, Conflict("Anda sudah check-in untuk jadwal ini")
		}
		return domain.Attendance{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Attendance{}, err
	}
	s.writeAudit(ctx, actor, "attendance.checkin", "attendance", id, map[string]any{"workDate": dateKey(workDate)})
	item, err := scanAttendance(s.pool.QueryRow(ctx, attendanceSelect+` WHERE a.id=$1`, id))
	return item, err
}

func (s *Store) CheckOut(ctx context.Context, actor Actor) (domain.Attendance, error) {
	emp, err := s.EmployeeByUser(ctx, actor.ID)
	if err != nil {
		return domain.Attendance{}, err
	}
	now := makassarNow()
	sched, err := s.resolveSchedule(ctx, emp.ID, now)
	if err != nil {
		return domain.Attendance{}, err
	}
	workDate := workDateFor(now, sched)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Attendance{}, err
	}
	defer tx.Rollback(ctx)
	var id string
	var checkIn *time.Time
	var checkOut *time.Time
	var breakMin int32
	var scheduledEnd *time.Time
	err = tx.QueryRow(ctx, `
		SELECT id, check_in_at, check_out_at, break_minutes, scheduled_end
		FROM attendance WHERE employee_id=$1 AND work_date=$2 FOR UPDATE
	`, emp.ID, dateKey(workDate)).Scan(&id, &checkIn, &checkOut, &breakMin, &scheduledEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Attendance{}, BadRequest("Check-out tidak dapat dilakukan sebelum check-in")
	}
	if err != nil {
		return domain.Attendance{}, err
	}
	if checkIn == nil {
		return domain.Attendance{}, BadRequest("Check-out tidak dapat dilakukan sebelum check-in")
	}
	if checkOut != nil {
		return domain.Attendance{}, Conflict("Anda sudah check-out untuk jadwal ini")
	}
	presence := int32(now.Sub(*checkIn).Minutes())
	if presence < 0 {
		presence = 0
	}
	work := presence - breakMin
	if work < 0 {
		work = 0
	}
	overtime := int32(0)
	if scheduledEnd != nil && now.After(*scheduledEnd) {
		overtime = int32(now.Sub(*scheduledEnd).Minutes())
	}
	_, err = tx.Exec(ctx, `
		UPDATE attendance
		SET check_out_at=$2, status='checked_out', presence_minutes=$3, work_minutes=$4, overtime_minutes=$5, updated_at=now()
		WHERE id=$1
	`, id, now, presence, work, overtime)
	if err != nil {
		return domain.Attendance{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Attendance{}, err
	}
	s.writeAudit(ctx, actor, "attendance.checkout", "attendance", id, map[string]any{"workMinutes": work})
	return scanAttendance(s.pool.QueryRow(ctx, attendanceSelect+` WHERE a.id=$1`, id))
}

func (s *Store) ListAttendance(ctx context.Context, actor Actor, start, end, search, status, employeeID string, mine bool) ([]domain.Attendance, error) {
	if mine {
		emp, err := s.EmployeeByUser(ctx, actor.ID)
		if err != nil {
			return nil, err
		}
		employeeID = emp.ID
	} else if !hrSupervisor(actor.Role) && actor.Role != "finance" {
		return nil, Forbidden("Tidak memiliki akses monitoring absensi")
	}
	if start == "" {
		start = dateKey(makassarNow())
	}
	if end == "" {
		end = start
	}
	rows, err := s.pool.Query(ctx, attendanceSelect+`
		WHERE a.work_date BETWEEN $1 AND $2
		  AND ($3 = '' OR e.full_name ILIKE '%' || $3 || '%' OR e.employee_code ILIKE '%' || $3 || '%')
		  AND ($4 = '' OR $4 = 'all' OR a.status = $4)
		  AND ($5 = '' OR a.employee_id = $5)
		ORDER BY a.work_date DESC, e.full_name
	`, start, end, search, status, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Attendance{}
	for rows.Next() {
		item, err := scanAttendance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) MonitoringSummary(ctx context.Context, actor Actor, day string) (map[string]any, error) {
	if !hrSupervisor(actor.Role) && actor.Role != "finance" {
		return nil, Forbidden("Tidak memiliki akses monitoring absensi")
	}
	if day == "" {
		day = dateKey(makassarNow())
	}
	var scheduled, checkedIn, late, working, checkedOut, leave, sick int64
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM employees WHERE employment_status='active'`).Scan(&scheduled)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM attendance WHERE work_date=$1 AND check_in_at IS NOT NULL`, day).Scan(&checkedIn)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM attendance WHERE work_date=$1 AND late_minutes > 0`, day).Scan(&late)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM attendance WHERE work_date=$1 AND check_in_at IS NOT NULL AND check_out_at IS NULL`, day).Scan(&working)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM attendance WHERE work_date=$1 AND check_out_at IS NOT NULL`, day).Scan(&checkedOut)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM attendance WHERE work_date=$1 AND status IN ('permit','leave','urgent','maternity','important','other')`, day).Scan(&leave)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM attendance WHERE work_date=$1 AND status='sick'`, day).Scan(&sick)
	notIn := scheduled - checkedIn
	if notIn < 0 {
		notIn = 0
	}
	return map[string]any{
		"date": day, "scheduled": scheduled, "checkedIn": checkedIn, "notCheckedIn": notIn,
		"late": late, "working": working, "checkedOut": checkedOut, "leave": leave, "sick": sick,
	}, nil
}

func (s *Store) AdjustAttendance(ctx context.Context, actor Actor, id, reason string, checkIn, checkOut *string, status string) (domain.Attendance, error) {
	if !hrSupervisor(actor.Role) {
		return domain.Attendance{}, Forbidden("Hanya Supervisor atau Admin yang dapat mengoreksi absensi")
	}
	if len(strings.TrimSpace(reason)) < 3 {
		return domain.Attendance{}, BadRequest("Alasan koreksi wajib diisi")
	}
	before, err := scanAttendance(s.pool.QueryRow(ctx, attendanceSelect+` WHERE a.id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Attendance{}, NotFound("Absensi tidak ditemukan")
	}
	if err != nil {
		return domain.Attendance{}, err
	}
	paid, _ := s.attendanceLockedByPaidPayroll(ctx, before.EmployeeID, before.WorkDate)
	if paid {
		return domain.Attendance{}, Conflict("Absensi tidak dapat diubah karena payroll periode ini sudah dibayar")
	}
	var inAt, outAt *time.Time
	if checkIn != nil && *checkIn != "" {
		t, err := time.Parse(time.RFC3339, *checkIn)
		if err != nil {
			return domain.Attendance{}, BadRequest("Jam check-in tidak valid")
		}
		inAt = &t
	} else {
		inAt = before.CheckInAt
	}
	if checkOut != nil && *checkOut != "" {
		t, err := time.Parse(time.RFC3339, *checkOut)
		if err != nil {
			return domain.Attendance{}, BadRequest("Jam check-out tidak valid")
		}
		outAt = &t
	} else {
		outAt = before.CheckOutAt
	}
	if status == "" {
		status = before.Status
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE attendance SET check_in_at=$2, check_out_at=$3, status=$4, updated_at=now() WHERE id=$1
	`, id, inAt, outAt, status)
	if err != nil {
		return domain.Attendance{}, err
	}
	after, err := scanAttendance(s.pool.QueryRow(ctx, attendanceSelect+` WHERE a.id=$1`, id))
	if err != nil {
		return domain.Attendance{}, err
	}
	beforeRaw, _ := json.Marshal(before)
	afterRaw, _ := json.Marshal(after)
	_, err = s.pool.Exec(ctx, `
		INSERT INTO attendance_adjustments (id, attendance_id, actor_id, actor_name, reason, before_data, after_data)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
	`, newID("adj-"), id, actor.ID, actor.Name, strings.TrimSpace(reason), beforeRaw, afterRaw)
	if err != nil {
		return domain.Attendance{}, err
	}
	s.writeAudit(ctx, actor, "attendance.adjust", "attendance", id, map[string]any{"reason": reason})
	return after, nil
}

func (s *Store) attendanceLockedByPaidPayroll(ctx context.Context, employeeID, workDate string) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM payroll_details d
		JOIN payroll_periods p ON p.id = d.period_id
		WHERE d.employee_id=$1 AND p.status='PAID' AND $2::date BETWEEN p.period_start AND p.period_end
	`, employeeID, workDate).Scan(&n)
	return n > 0, err
}

func (s *Store) ListAdjustments(ctx context.Context, actor Actor, attendanceID string) ([]map[string]any, error) {
	if !hrSupervisor(actor.Role) {
		return nil, Forbidden("Tidak memiliki akses riwayat koreksi")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor_name, reason, before_data, after_data, created_at
		FROM attendance_adjustments WHERE attendance_id=$1 ORDER BY created_at DESC
	`, attendanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, actorName, reason string
		var before, after []byte
		var created time.Time
		if err := rows.Scan(&id, &actorName, &reason, &before, &after, &created); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"id": id, "actorName": actorName, "reason": reason,
			"before": json.RawMessage(before), "after": json.RawMessage(after), "createdAt": created,
		})
	}
	return out, rows.Err()
}

func (s *Store) ListSchedules(ctx context.Context, actor Actor, start, end, employeeID string, mine bool) ([]map[string]any, error) {
	if mine {
		emp, err := s.EmployeeByUser(ctx, actor.ID)
		if err != nil {
			return nil, err
		}
		employeeID = emp.ID
	} else if !hrSupervisor(actor.Role) && actor.Role != "finance" {
		return nil, Forbidden("Tidak memiliki akses jadwal")
	}
	if start == "" {
		start = dateKey(makassarNow())
	}
	if end == "" {
		end = start
	}
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.full_name, d::date
		FROM employees e
		CROSS JOIN generate_series($1::date, $2::date, interval '1 day') d
		WHERE e.employment_status='active' AND ($3='' OR e.id=$3)
		ORDER BY d, e.full_name
	`, start, end, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var empID, name string
		var day time.Time
		if err := rows.Scan(&empID, &name, &day); err != nil {
			return nil, err
		}
		sched, err := s.resolveSchedule(ctx, empID, day)
		if err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"employeeId": empID, "employeeName": name, "workDate": dateKey(day),
			"shiftId": sched.ShiftID, "shiftName": sched.ShiftName, "startTime": sched.StartTime,
			"endTime": sched.EndTime, "breakMinutes": sched.BreakMinutes, "dayOff": sched.DayOff,
		})
	}
	return out, rows.Err()
}

func (s *Store) SaveSchedule(ctx context.Context, actor Actor, employeeID, workDate, shiftID string, dayOff bool, note string) error {
	if !hrAdmin(actor.Role) {
		return Forbidden("Hanya Admin yang dapat mengatur jadwal")
	}
	if _, err := parseDate(workDate); err != nil {
		return BadRequest("Tanggal jadwal tidak valid")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO work_schedules (id, employee_id, work_date, shift_id, is_day_off, note)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (employee_id, work_date) DO UPDATE
		SET shift_id=EXCLUDED.shift_id, is_day_off=EXCLUDED.is_day_off, note=EXCLUDED.note, updated_at=now()
	`, newID("sch-"), employeeID, workDate, blank(shiftID), dayOff, blank(note))
	if err != nil {
		return err
	}
	s.writeAudit(ctx, actor, "schedule.save", "schedule", employeeID+"/"+workDate, map[string]any{"shiftId": shiftID, "dayOff": dayOff})
	return nil
}

func (s *Store) CreateLeave(ctx context.Context, actor Actor, reqType, start, end, reason, attachment string) (domain.LeaveRequest, error) {
	emp, err := s.EmployeeByUser(ctx, actor.ID)
	if err != nil {
		return domain.LeaveRequest{}, err
	}
	if !validLeaveType(reqType) {
		return domain.LeaveRequest{}, BadRequest("Jenis pengajuan tidak valid")
	}
	startAt, err := parseDate(start)
	if err != nil {
		return domain.LeaveRequest{}, BadRequest("Tanggal mulai tidak valid")
	}
	endAt, err := parseDate(end)
	if err != nil {
		return domain.LeaveRequest{}, BadRequest("Tanggal selesai tidak valid")
	}
	if endAt.Before(startAt) {
		return domain.LeaveRequest{}, BadRequest("Tanggal selesai tidak boleh sebelum tanggal mulai")
	}
	if len(strings.TrimSpace(reason)) < 3 {
		return domain.LeaveRequest{}, BadRequest("Alasan wajib diisi")
	}
	var overlap int
	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM leave_requests
		WHERE employee_id=$1 AND status IN ('pending','approved')
		  AND start_date <= $3 AND end_date >= $2
	`, emp.ID, start, end).Scan(&overlap); err != nil {
		return domain.LeaveRequest{}, err
	}
	if overlap > 0 {
		return domain.LeaveRequest{}, Conflict("Sudah ada pengajuan izin atau cuti pada rentang tanggal ini")
	}
	if reqType == "leave" {
		balance, balErr := s.LeaveBalance(ctx, emp.ID)
		if balErr != nil {
			return domain.LeaveRequest{}, balErr
		}
		days, dayErr := s.countableLeaveDays(ctx, emp.ID, start, end)
		if dayErr != nil {
			return domain.LeaveRequest{}, dayErr
		}
		remaining, _ := balance["remaining"].(int)
		if days > remaining {
			return domain.LeaveRequest{}, BadRequest("Saldo cuti tahunan tidak mencukupi")
		}
	}
	id := newID("lv-")
	_, err = s.pool.Exec(ctx, `
		INSERT INTO leave_requests (id, employee_id, request_type, start_date, end_date, reason, attachment_url)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
	`, id, emp.ID, reqType, start, end, strings.TrimSpace(reason), blank(attachment))
	if err != nil {
		return domain.LeaveRequest{}, err
	}
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO leave_request_events (id, leave_request_id, actor_id, actor_name, action, note)
		VALUES ($1,$2,$3,$4,'submitted',$5)
	`, newID("lve-"), id, actor.ID, actor.Name, reason)
	s.writeAudit(ctx, actor, "leave.create", "leave", id, map[string]any{"type": reqType})
	return s.GetLeave(ctx, actor, id)
}

func scanLeave(row pgx.Row) (domain.LeaveRequest, error) {
	var item domain.LeaveRequest
	var start, end time.Time
	err := row.Scan(&item.ID, &item.EmployeeID, &item.EmployeeName, &item.RequestType, &start, &end, &item.Reason, &item.AttachmentURL, &item.Status, &item.ReviewedByName, &item.ReviewNote, &item.ReviewedAt, &item.CreatedAt)
	item.StartDate, item.EndDate = dateKey(start), dateKey(end)
	return item, err
}

const leaveSelect = `
	SELECT l.id, l.employee_id, e.full_name, l.request_type, l.start_date, l.end_date, l.reason, l.attachment_url,
	       l.status, l.reviewed_by_name, l.review_note, l.reviewed_at, l.created_at
	FROM leave_requests l JOIN employees e ON e.id = l.employee_id
`

func (s *Store) GetLeave(ctx context.Context, actor Actor, id string) (domain.LeaveRequest, error) {
	item, err := scanLeave(s.pool.QueryRow(ctx, leaveSelect+` WHERE l.id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.LeaveRequest{}, NotFound("Pengajuan tidak ditemukan")
	}
	if err != nil {
		return domain.LeaveRequest{}, err
	}
	if !hrSupervisor(actor.Role) {
		emp, err := s.EmployeeByUser(ctx, actor.ID)
		if err != nil || emp.ID != item.EmployeeID {
			return domain.LeaveRequest{}, Forbidden("Tidak dapat melihat pengajuan orang lain")
		}
	}
	days, err := s.countableLeaveDays(ctx, item.EmployeeID, item.StartDate, item.EndDate)
	if err != nil {
		return domain.LeaveRequest{}, err
	}
	item.DayCount = days
	item.PayClass = s.leavePayClass(ctx, item.RequestType)
	return item, nil
}

func (s *Store) ListLeave(ctx context.Context, actor Actor, status string, mine bool) ([]domain.LeaveRequest, error) {
	employeeID := ""
	if mine || !hrSupervisor(actor.Role) {
		emp, err := s.EmployeeByUser(ctx, actor.ID)
		if err != nil {
			return nil, err
		}
		employeeID = emp.ID
	}
	rows, err := s.pool.Query(ctx, leaveSelect+`
		WHERE ($1='' OR $1='all' OR l.status=$1) AND ($2='' OR l.employee_id=$2)
		ORDER BY l.created_at DESC
	`, status, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.LeaveRequest{}
	for rows.Next() {
		item, err := scanLeave(rows)
		if err != nil {
			return nil, err
		}
		days, dayErr := s.countableLeaveDays(ctx, item.EmployeeID, item.StartDate, item.EndDate)
		if dayErr != nil {
			return nil, dayErr
		}
		item.DayCount = days
		item.PayClass = s.leavePayClass(ctx, item.RequestType)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) ReviewLeave(ctx context.Context, actor Actor, id, status, note string) (domain.LeaveRequest, error) {
	if !hrSupervisor(actor.Role) {
		return domain.LeaveRequest{}, Forbidden("Hanya Supervisor atau Admin yang dapat meninjau pengajuan")
	}
	if status != "approved" && status != "rejected" {
		return domain.LeaveRequest{}, BadRequest("Status review tidak valid")
	}
	item, err := s.GetLeave(ctx, actor, id)
	if err != nil {
		return domain.LeaveRequest{}, err
	}
	if item.Status != "pending" {
		return domain.LeaveRequest{}, Conflict("Pengajuan ini sudah ditinjau")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.LeaveRequest{}, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		UPDATE leave_requests
		SET status=$2, reviewed_by=$3, reviewed_by_name=$4, review_note=$5, reviewed_at=now()
		WHERE id=$1
	`, id, status, actor.ID, actor.Name, blank(note))
	if err != nil {
		return domain.LeaveRequest{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO leave_request_events (id, leave_request_id, actor_id, actor_name, action, note)
		VALUES ($1,$2,$3,$4,$5,$6)
	`, newID("lve-"), id, actor.ID, actor.Name, status, blank(note))
	if err != nil {
		return domain.LeaveRequest{}, err
	}
	if status == "approved" {
		start, _ := parseDate(item.StartDate)
		end, _ := parseDate(item.EndDate)
		attStatus := item.RequestType
		for d := start; !d.After(end); d = d.Add(24 * time.Hour) {
			sched, schedErr := s.resolveSchedule(ctx, item.EmployeeID, d)
			if schedErr != nil {
				return domain.LeaveRequest{}, schedErr
			}
			if sched.DayOff {
				continue
			}
			_, err = tx.Exec(ctx, `
				INSERT INTO attendance (id, employee_id, work_date, status, source)
				VALUES ($1,$2,$3,$4,'leave')
				ON CONFLICT (employee_id, work_date) DO UPDATE
				SET status=EXCLUDED.status, updated_at=now()
				WHERE attendance.check_in_at IS NULL
			`, newID("att-"), item.EmployeeID, dateKey(d), attStatus)
			if err != nil {
				return domain.LeaveRequest{}, err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.LeaveRequest{}, err
	}
	s.writeAudit(ctx, actor, "leave.review", "leave", id, map[string]any{"status": status})
	return s.GetLeave(ctx, actor, id)
}

func (s *Store) AttendanceRecap(ctx context.Context, actor Actor, start, end, employeeID, position string) ([]map[string]any, error) {
	if !hrSupervisor(actor.Role) && actor.Role != "finance" {
		return nil, Forbidden("Tidak memiliki akses rekap absensi")
	}
	if start == "" || end == "" {
		now := makassarNow()
		start = dateKey(time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()))
		end = dateKey(now)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.full_name, e.position, e.employee_code,
		       COUNT(*) FILTER (WHERE a.status IN ('present','late','working','checked_out')) AS present_days,
		       COUNT(*) FILTER (WHERE a.late_minutes > 0) AS late_days,
		       COUNT(*) FILTER (WHERE a.status='permit') AS permit_days,
		       COUNT(*) FILTER (WHERE a.status='sick') AS sick_days,
		       COUNT(*) FILTER (WHERE a.status IN ('leave','urgent','maternity','important')) AS leave_days,
		       COUNT(*) FILTER (WHERE a.status='absent') AS absent_days,
		       COALESCE(SUM(a.work_minutes),0) AS work_minutes,
		       COALESCE(SUM(CASE WHEN a.overtime_approved THEN a.overtime_minutes ELSE 0 END),0) AS overtime_minutes
		FROM employees e
		LEFT JOIN attendance a ON a.employee_id=e.id AND a.work_date BETWEEN $1 AND $2
		WHERE e.employment_status='active'
		  AND ($3='' OR e.id=$3)
		  AND ($4='' OR $4='all' OR e.position=$4)
		GROUP BY e.id, e.full_name, e.position, e.employee_code
		ORDER BY e.full_name
	`, start, end, employeeID, position)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, pos, code string
		var present, late, permit, sick, leave, absent, work, ot int64
		if err := rows.Scan(&id, &name, &pos, &code, &present, &late, &permit, &sick, &leave, &absent, &work, &ot); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"employeeId": id, "fullName": name, "position": pos, "employeeCode": code,
			"presentDays": present, "lateDays": late, "permitDays": permit, "sickDays": sick,
			"leaveDays": leave, "absentDays": absent, "workMinutes": work, "overtimeMinutes": ot,
			"startDate": start, "endDate": end,
		})
	}
	return out, rows.Err()
}

func (s *Store) GetPayrollPolicy(ctx context.Context) (domain.PayrollPolicy, error) {
	var item domain.PayrollPolicy
	err := s.pool.QueryRow(ctx, `
		SELECT timezone, monthly_divisor, late_grace_minutes, overtime_requires_approval,
		       deduct_unpaid_absence, deduct_unpaid_leave, paid_leave_types
		FROM payroll_policies WHERE id='default'
	`).Scan(&item.Timezone, &item.MonthlyDivisor, &item.LateGraceMinutes, &item.OvertimeRequiresApproval, &item.DeductUnpaidAbsence, &item.DeductUnpaidLeave, &item.PaidLeaveTypes)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.PayrollPolicy{Timezone: "Asia/Makassar", MonthlyDivisor: 30, OvertimeRequiresApproval: true, PaidLeaveTypes: []string{"permit", "sick", "leave", "urgent", "maternity", "important"}}, nil
	}
	return item, err
}

func (s *Store) SavePayrollPolicy(ctx context.Context, actor Actor, in domain.PayrollPolicy) (domain.PayrollPolicy, error) {
	if !hrFinance(actor.Role) {
		return domain.PayrollPolicy{}, Forbidden("Hanya Admin atau Finance yang dapat mengubah kebijakan payroll")
	}
	if in.MonthlyDivisor <= 0 {
		in.MonthlyDivisor = 30
	}
	if strings.TrimSpace(in.Timezone) == "" {
		in.Timezone = "Asia/Makassar"
	}
	if in.PaidLeaveTypes == nil {
		in.PaidLeaveTypes = []string{"permit", "sick", "leave", "urgent", "maternity", "important"}
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO payroll_policies (id, timezone, monthly_divisor, late_grace_minutes, overtime_requires_approval, deduct_unpaid_absence, deduct_unpaid_leave, paid_leave_types, updated_at, updated_by)
		VALUES ('default',$1,$2,$3,$4,$5,$6,$7, now(), $8)
		ON CONFLICT (id) DO UPDATE SET
		  timezone=EXCLUDED.timezone, monthly_divisor=EXCLUDED.monthly_divisor, late_grace_minutes=EXCLUDED.late_grace_minutes,
		  overtime_requires_approval=EXCLUDED.overtime_requires_approval, deduct_unpaid_absence=EXCLUDED.deduct_unpaid_absence,
		  deduct_unpaid_leave=EXCLUDED.deduct_unpaid_leave, paid_leave_types=EXCLUDED.paid_leave_types, updated_at=now(), updated_by=EXCLUDED.updated_by
	`, in.Timezone, in.MonthlyDivisor, in.LateGraceMinutes, in.OvertimeRequiresApproval, in.DeductUnpaidAbsence, in.DeductUnpaidLeave, in.PaidLeaveTypes, actor.ID)
	if err != nil {
		return domain.PayrollPolicy{}, err
	}
	s.writeAudit(ctx, actor, "payroll.policy", "policy", "default", in)
	return s.GetPayrollPolicy(ctx)
}

func (s *Store) ListPayrollPeriods(ctx context.Context, actor Actor) ([]domain.PayrollPeriod, error) {
	if !hrFinance(actor.Role) {
		return nil, Forbidden("Tidak memiliki akses payroll")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, period_start, period_end, status, generated_at, approved_at, paid_at, notes
		FROM payroll_periods ORDER BY period_start DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.PayrollPeriod{}
	for rows.Next() {
		var item domain.PayrollPeriod
		var start, end time.Time
		if err := rows.Scan(&item.ID, &start, &end, &item.Status, &item.GeneratedAt, &item.ApprovedAt, &item.PaidAt, &item.Notes); err != nil {
			return nil, err
		}
		item.PeriodStart, item.PeriodEnd = dateKey(start), dateKey(end)
		out = append(out, item)
	}
	return out, rows.Err()
}

func payrollStatusLabel(status, source string) string {
	if source == "preview" || status == "" {
		return "Belum diproses"
	}
	switch status {
	case "DRAFT":
		return "Dalam perhitungan"
	case "REVIEW":
		return "Menunggu persetujuan"
	case "APPROVED":
		return "Siap dibayarkan"
	case "PAID":
		return "Sudah dibayarkan"
	default:
		return status
	}
}

func monthBounds(year, month int) (time.Time, time.Time, error) {
	if year < 2000 || year > 2100 || month < 1 || month > 12 {
		return time.Time{}, time.Time{}, BadRequest("Periode bulan atau tahun tidak valid")
	}
	loc, err := time.LoadLocation("Asia/Makassar")
	if err != nil {
		loc = time.FixedZone("WITA", 8*3600)
	}
	start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 1, -1)
	return start, end, nil
}

func monthLabelID(year, month int) string {
	names := []string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
	if month < 1 || month > 12 {
		return ""
	}
	return names[month] + " " + strconv.Itoa(year)
}

func (s *Store) computePayrollRows(ctx context.Context, start, end string, startAt, endAt time.Time, policy domain.PayrollPolicy) ([]domain.PayrollDetail, error) {
	emps, err := s.ListEmployees(ctx, "", "all", "active", true)
	if err != nil {
		return nil, err
	}
	type attendanceAgg struct {
		present, late, leaveDays, unpaidLeave, absent, workMin, otMin int32
	}
	attendanceByEmp := map[string]attendanceAgg{}
	attRows, err := s.pool.Query(ctx, `
		SELECT employee_id,
		       COUNT(*) FILTER (WHERE status IN ('present','late','working','checked_out')),
		       COUNT(*) FILTER (WHERE late_minutes > 0),
		       COUNT(*) FILTER (WHERE status IN ('permit','sick','leave','urgent','maternity','important','other')),
		       COUNT(*) FILTER (WHERE status='absent'),
		       COALESCE(SUM(work_minutes),0),
		       COALESCE(SUM(CASE WHEN overtime_approved OR $3 = FALSE THEN overtime_minutes ELSE 0 END),0)
		FROM attendance
		WHERE work_date BETWEEN $1 AND $2
		GROUP BY employee_id
	`, start, end, policy.OvertimeRequiresApproval)
	if err != nil {
		return nil, err
	}
	for attRows.Next() {
		var employeeID string
		var agg attendanceAgg
		if err := attRows.Scan(&employeeID, &agg.present, &agg.late, &agg.leaveDays, &agg.absent, &agg.workMin, &agg.otMin); err != nil {
			attRows.Close()
			return nil, err
		}
		attendanceByEmp[employeeID] = agg
	}
	attRows.Close()
	if err := attRows.Err(); err != nil {
		return nil, err
	}
	leaveRows, err := s.pool.Query(ctx, `
		SELECT employee_id, status, COUNT(*)
		FROM attendance
		WHERE work_date BETWEEN $1 AND $2
		  AND status IN ('permit','sick','leave','urgent','maternity','important','other')
		GROUP BY employee_id, status
	`, start, end)
	if err != nil {
		return nil, err
	}
	for leaveRows.Next() {
		var employeeID, status string
		var count int32
		if err := leaveRows.Scan(&employeeID, &status, &count); err != nil {
			leaveRows.Close()
			return nil, err
		}
		if !paidLeaveType(policy.PaidLeaveTypes, status) {
			agg := attendanceByEmp[employeeID]
			agg.unpaidLeave += count
			attendanceByEmp[employeeID] = agg
		}
	}
	leaveRows.Close()
	if err := leaveRows.Err(); err != nil {
		return nil, err
	}
	type componentAgg struct{ allowances, incentives, deductions int64 }
	componentByEmp := map[string]componentAgg{}
	compRows, err := s.pool.Query(ctx, `
		SELECT employee_id,
		       COALESCE(SUM(amount) FILTER (WHERE kind='allowance'),0),
		       COALESCE(SUM(amount) FILTER (WHERE kind='incentive'),0),
		       COALESCE(SUM(amount) FILTER (WHERE kind='deduction'),0)
		FROM salary_components
		WHERE is_active
		GROUP BY employee_id
	`)
	if err != nil {
		return nil, err
	}
	for compRows.Next() {
		var employeeID string
		var agg componentAgg
		if err := compRows.Scan(&employeeID, &agg.allowances, &agg.incentives, &agg.deductions); err != nil {
			compRows.Close()
			return nil, err
		}
		componentByEmp[employeeID] = agg
	}
	compRows.Close()
	if err := compRows.Err(); err != nil {
		return nil, err
	}
	calendarDays := int(endAt.Sub(startAt).Hours()/24) + 1
	out := make([]domain.PayrollDetail, 0, len(emps))
	for _, emp := range emps {
		agg := attendanceByEmp[emp.ID]
		present, late, leaveDays, unpaidLeave, absent, workMin, otMin := agg.present, agg.late, agg.leaveDays, agg.unpaidLeave, agg.absent, agg.workMin, agg.otMin
		base := int64(0)
		if emp.BaseSalary != nil {
			base = *emp.BaseSalary
		}
		method := emp.PayMethod
		grossBase := base
		switch method {
		case "daily":
			rate := base
			if emp.DailyRate != nil {
				rate = *emp.DailyRate
			}
			grossBase = rate * int64(present)
		case "hourly":
			rate := int64(0)
			if emp.HourlyRate != nil {
				rate = *emp.HourlyRate
			}
			grossBase = rate * int64(workMin) / 60
		default:
			if emp.HireDate.After(startAt) {
				eligible := int(endAt.Sub(emp.HireDate).Hours()/24) + 1
				if eligible < 0 {
					eligible = 0
				}
				if eligible > calendarDays {
					eligible = calendarDays
				}
				grossBase = base * int64(eligible) / int64(policy.MonthlyDivisor)
			}
			if policy.DeductUnpaidAbsence && absent > 0 {
				grossBase -= (base / int64(policy.MonthlyDivisor)) * int64(absent)
			}
		}
		if grossBase < 0 {
			grossBase = 0
		}
		comps := componentByEmp[emp.ID]
		allowances, incentives, deductions := comps.allowances, comps.incentives, comps.deductions
		if policy.DeductUnpaidLeave && unpaidLeave > 0 && policy.MonthlyDivisor > 0 && method != "daily" && method != "hourly" {
			deductions += (base / int64(policy.MonthlyDivisor)) * int64(unpaidLeave)
		}
		overtimePay := int64(0)
		if emp.HourlyRate != nil {
			overtimePay = (*emp.HourlyRate) * int64(otMin) / 60
		} else if policy.MonthlyDivisor > 0 {
			overtimePay = (base / int64(policy.MonthlyDivisor) / 8) * int64(otMin) / 60
		}
		gross := grossBase + allowances + incentives + overtimePay
		net := gross - deductions
		if net < 0 {
			net = 0
		}
		out = append(out, domain.PayrollDetail{
			EmployeeID: emp.ID, EmployeeName: emp.FullName, EmployeeCode: emp.EmployeeCode, Position: emp.Position,
			PayMethod: method, BaseSalary: grossBase, Allowances: allowances, Incentives: incentives, OvertimePay: overtimePay,
			Deductions: deductions, GrossPay: gross, NetPay: net, ScheduledDays: int32(calendarDays), PresentDays: present,
			LateDays: late, LeaveDays: leaveDays, AbsentDays: absent, WorkMinutes: workMin, OvertimeMinutes: otMin,
			PeriodStart: start, PeriodEnd: end, PaymentStatus: "Belum dibayar",
		})
	}
	return out, nil
}

func (s *Store) GeneratePayroll(ctx context.Context, actor Actor, start, end string) (domain.PayrollPeriod, error) {
	if !hrFinance(actor.Role) {
		return domain.PayrollPeriod{}, Forbidden("Hanya Admin atau Finance yang dapat menghitung payroll")
	}
	startAt, err := parseDate(start)
	if err != nil {
		return domain.PayrollPeriod{}, BadRequest("Tanggal mulai periode tidak valid")
	}
	endAt, err := parseDate(end)
	if err != nil {
		return domain.PayrollPeriod{}, BadRequest("Tanggal akhir periode tidak valid")
	}
	if endAt.Before(startAt) {
		return domain.PayrollPeriod{}, BadRequest("Tanggal akhir periode tidak boleh sebelum tanggal mulai")
	}
	var overlapID string
	err = s.pool.QueryRow(ctx, `
		SELECT id FROM payroll_periods
		WHERE period_start <= $2 AND period_end >= $1
		  AND NOT (period_start=$1 AND period_end=$2)
		LIMIT 1
	`, start, end).Scan(&overlapID)
	if err == nil {
		return domain.PayrollPeriod{}, Conflict("Periode ini bertumpang tindih dengan payroll yang sudah ada")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.PayrollPeriod{}, err
	}
	policy, err := s.GetPayrollPolicy(ctx)
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	defer tx.Rollback(ctx)
	var periodID, status string
	err = tx.QueryRow(ctx, `SELECT id, status FROM payroll_periods WHERE period_start=$1 AND period_end=$2 FOR UPDATE`, start, end).Scan(&periodID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		periodID = newID("pay-")
		_, err = tx.Exec(ctx, `
			INSERT INTO payroll_periods (id, period_start, period_end, status, generated_at, generated_by)
			VALUES ($1,$2,$3,'DRAFT', now(), $4)
		`, periodID, start, end, actor.ID)
		if err != nil {
			return domain.PayrollPeriod{}, err
		}
		status = "DRAFT"
	} else if err != nil {
		return domain.PayrollPeriod{}, err
	}
	if status == "APPROVED" || status == "PAID" {
		return domain.PayrollPeriod{}, Conflict("Payroll yang sudah disetujui atau dibayar tidak dapat dihitung ulang")
	}
	_, err = tx.Exec(ctx, `DELETE FROM payroll_details WHERE period_id=$1`, periodID)
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	rows, err := s.computePayrollRows(ctx, start, end, startAt, endAt, policy)
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	for _, row := range rows {
		snapshot, _ := json.Marshal(map[string]any{
			"calendarDays": row.ScheduledDays, "scheduledNote": "Hari kerja mengikuti jadwal karyawan, bukan asumsi 30 hari kerja",
			"policy": policy, "presentDays": row.PresentDays, "absentDays": row.AbsentDays,
			"lateDays": row.LateDays, "leaveDays": row.LeaveDays, "workMinutes": row.WorkMinutes, "overtimeMinutes": row.OvertimeMinutes,
		})
		_, err = tx.Exec(ctx, `
			INSERT INTO payroll_details (
			  id, period_id, employee_id, pay_method, base_salary, allowances, incentives, overtime_pay, deductions,
			  gross_pay, net_pay, scheduled_days, present_days, late_days, leave_days, absent_days, work_minutes, overtime_minutes, snapshot
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
		`, newID("pd-"), periodID, row.EmployeeID, row.PayMethod, row.BaseSalary, row.Allowances, row.Incentives, row.OvertimePay, row.Deductions, row.GrossPay, row.NetPay, row.ScheduledDays, row.PresentDays, row.LateDays, row.LeaveDays, row.AbsentDays, row.WorkMinutes, row.OvertimeMinutes, snapshot)
		if err != nil {
			return domain.PayrollPeriod{}, err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE payroll_periods SET status='REVIEW', generated_at=now(), generated_by=$2 WHERE id=$1`, periodID, actor.ID)
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.PayrollPeriod{}, err
	}
	s.writeAudit(ctx, actor, "payroll.generate", "payroll", periodID, map[string]any{"start": start, "end": end})
	return s.GetPayrollPeriod(ctx, actor, periodID)
}

func (s *Store) PayrollAccumulation(ctx context.Context, actor Actor, yearRaw, monthRaw string) (domain.PayrollAccumulation, error) {
	if !hrFinance(actor.Role) {
		return domain.PayrollAccumulation{}, Forbidden("Tidak memiliki akses payroll")
	}
	now := makassarNow()
	year, month := now.Year(), int(now.Month())
	if strings.TrimSpace(yearRaw) != "" {
		parsed, err := strconv.Atoi(yearRaw)
		if err != nil {
			return domain.PayrollAccumulation{}, BadRequest("Tahun periode tidak valid")
		}
		year = parsed
	}
	if strings.TrimSpace(monthRaw) != "" {
		parsed, err := strconv.Atoi(monthRaw)
		if err != nil {
			return domain.PayrollAccumulation{}, BadRequest("Bulan periode tidak valid")
		}
		month = parsed
	}
	startAt, endAt, err := monthBounds(year, month)
	if err != nil {
		return domain.PayrollAccumulation{}, err
	}
	calendarStart, calendarEnd := dateKey(startAt), dateKey(endAt)
	policy, err := s.GetPayrollPolicy(ctx)
	if err != nil {
		return domain.PayrollAccumulation{}, err
	}
	periods, err := s.ListPayrollPeriods(ctx, actor)
	if err != nil {
		return domain.PayrollAccumulation{}, err
	}
	monthPeriods := make([]domain.PayrollPeriod, 0)
	for _, period := range periods {
		if period.PeriodStart <= calendarEnd && period.PeriodEnd >= calendarStart {
			monthPeriods = append(monthPeriods, period)
		}
	}

	out := domain.PayrollAccumulation{
		Year: year, Month: month, PeriodLabel: monthLabelID(year, month),
		CalendarStart: calendarStart, CalendarEnd: calendarEnd,
		PeriodStart: calendarStart, PeriodEnd: calendarEnd,
		Source: "preview", StatusLabel: payrollStatusLabel("", "preview"),
		Policy: policy, Periods: monthPeriods, Employees: []domain.PayrollDetail{},
	}

	var chosen *domain.PayrollPeriod
	for i := range monthPeriods {
		period := monthPeriods[i]
		if period.PeriodStart == calendarStart && period.PeriodEnd == calendarEnd {
			chosen = &monthPeriods[i]
			break
		}
	}
	if chosen == nil && len(monthPeriods) > 0 {
		chosen = &monthPeriods[0]
		for i := range monthPeriods {
			if monthPeriods[i].PeriodEnd > chosen.PeriodEnd {
				chosen = &monthPeriods[i]
			}
		}
	}

	if chosen != nil {
		details, err := s.ListPayrollDetails(ctx, actor, chosen.ID)
		if err != nil {
			return domain.PayrollAccumulation{}, err
		}
		out.Source = "stored"
		out.PeriodID = chosen.ID
		out.PeriodStart = chosen.PeriodStart
		out.PeriodEnd = chosen.PeriodEnd
		out.Status = chosen.Status
		out.StatusLabel = payrollStatusLabel(chosen.Status, "stored")
		out.Employees = details
		var paid int64
		_ = s.pool.QueryRow(ctx, `SELECT COALESCE(SUM(amount),0) FROM payroll_payments WHERE period_id=$1`, chosen.ID).Scan(&paid)
		out.TotalPaid = paid
	} else {
		rows, err := s.computePayrollRows(ctx, calendarStart, calendarEnd, startAt, endAt, policy)
		if err != nil {
			return domain.PayrollAccumulation{}, err
		}
		out.Employees = rows
	}

	seen := map[string]struct{}{}
	unique := make([]domain.PayrollDetail, 0, len(out.Employees))
	for _, row := range out.Employees {
		if _, ok := seen[row.EmployeeID]; ok {
			continue
		}
		seen[row.EmployeeID] = struct{}{}
		if out.Status == "PAID" {
			row.PaymentStatus = "Dibayar"
		} else {
			row.PaymentStatus = "Belum dibayar"
		}
		unique = append(unique, row)
		out.TotalBaseSalary += row.BaseSalary
		out.TotalAllowances += row.Allowances
		out.TotalIncentives += row.Incentives
		out.TotalOvertime += row.OvertimePay
		out.TotalDeductions += row.Deductions
		out.TotalGross += row.GrossPay
		out.TotalNet += row.NetPay
	}
	out.Employees = unique
	out.EmployeeCount = len(unique)
	if out.Status == "PAID" && out.TotalPaid == 0 {
		out.TotalPaid = out.TotalNet
	}
	if out.TotalPaid > out.TotalNet {
		out.TotalPaid = out.TotalNet
	}
	out.TotalUnpaid = out.TotalNet - out.TotalPaid
	if out.TotalUnpaid < 0 {
		out.TotalUnpaid = 0
	}
	return out, nil
}

func (s *Store) GetPayrollPeriod(ctx context.Context, actor Actor, id string) (domain.PayrollPeriod, error) {
	if !hrFinance(actor.Role) {
		return domain.PayrollPeriod{}, Forbidden("Tidak memiliki akses payroll")
	}
	var item domain.PayrollPeriod
	var start, end time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id, period_start, period_end, status, generated_at, approved_at, paid_at, notes
		FROM payroll_periods WHERE id=$1
	`, id).Scan(&item.ID, &start, &end, &item.Status, &item.GeneratedAt, &item.ApprovedAt, &item.PaidAt, &item.Notes)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.PayrollPeriod{}, NotFound("Periode payroll tidak ditemukan")
	}
	item.PeriodStart, item.PeriodEnd = dateKey(start), dateKey(end)
	return item, err
}

func (s *Store) ListPayrollDetails(ctx context.Context, actor Actor, periodID string) ([]domain.PayrollDetail, error) {
	if !hrFinance(actor.Role) {
		return nil, Forbidden("Tidak memiliki akses payroll")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.period_id, d.employee_id, e.full_name, e.employee_code, e.position, d.pay_method, d.base_salary, d.allowances,
		       d.incentives, d.overtime_pay, d.deductions, d.gross_pay, d.net_pay, d.scheduled_days, d.present_days,
		       d.late_days, d.leave_days, d.absent_days, d.work_minutes, d.overtime_minutes, p.period_start, p.period_end, p.status
		FROM payroll_details d
		JOIN employees e ON e.id = d.employee_id
		JOIN payroll_periods p ON p.id = d.period_id
		WHERE d.period_id=$1
		ORDER BY e.full_name
	`, periodID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPayrollDetails(rows)
}

func scanPayrollDetails(rows pgx.Rows) ([]domain.PayrollDetail, error) {
	out := []domain.PayrollDetail{}
	for rows.Next() {
		var item domain.PayrollDetail
		var start, end time.Time
		if err := rows.Scan(&item.ID, &item.PeriodID, &item.EmployeeID, &item.EmployeeName, &item.EmployeeCode, &item.Position, &item.PayMethod, &item.BaseSalary, &item.Allowances, &item.Incentives, &item.OvertimePay, &item.Deductions, &item.GrossPay, &item.NetPay, &item.ScheduledDays, &item.PresentDays, &item.LateDays, &item.LeaveDays, &item.AbsentDays, &item.WorkMinutes, &item.OvertimeMinutes, &start, &end, &item.PeriodStatus); err != nil {
			return nil, err
		}
		item.PeriodStart, item.PeriodEnd = dateKey(start), dateKey(end)
		if item.PeriodStatus == "PAID" {
			item.PaymentStatus = "Dibayar"
		} else {
			item.PaymentStatus = "Belum dibayar"
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) ApprovePayroll(ctx context.Context, actor Actor, id string) (domain.PayrollPeriod, error) {
	if !hrAdmin(actor.Role) && actor.Role != "finance" {
		return domain.PayrollPeriod{}, Forbidden("Tidak berwenang menyetujui payroll")
	}
	period, err := s.GetPayrollPeriod(ctx, actor, id)
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	if period.Status != "REVIEW" && period.Status != "DRAFT" {
		return domain.PayrollPeriod{}, Conflict("Payroll hanya dapat disetujui dari status Draft atau Review")
	}
	_, err = s.pool.Exec(ctx, `UPDATE payroll_periods SET status='APPROVED', approved_at=now(), approved_by=$2 WHERE id=$1`, id, actor.ID)
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	s.writeAudit(ctx, actor, "payroll.approve", "payroll", id, nil)
	return s.GetPayrollPeriod(ctx, actor, id)
}

func (s *Store) PayPayroll(ctx context.Context, actor Actor, id, method, note string) (domain.PayrollPeriod, error) {
	if !hrFinance(actor.Role) {
		return domain.PayrollPeriod{}, Forbidden("Hanya Admin atau Finance yang dapat mencatat pembayaran")
	}
	period, err := s.GetPayrollPeriod(ctx, actor, id)
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	if period.Status != "APPROVED" {
		return domain.PayrollPeriod{}, Conflict("Pembayaran hanya dapat dicatat setelah payroll disetujui")
	}
	if method == "" {
		method = "transfer"
	}
	var total int64
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(SUM(net_pay),0) FROM payroll_details WHERE period_id=$1`, id).Scan(&total)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		INSERT INTO payroll_payments (id, period_id, amount, method, recorded_by, recorded_by_name, note)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
	`, newID("pp-"), id, total, method, actor.ID, actor.Name, blank(note))
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE payroll_periods SET status='PAID', paid_at=now() WHERE id=$1`, id)
	if err != nil {
		return domain.PayrollPeriod{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.PayrollPeriod{}, err
	}
	s.writeAudit(ctx, actor, "payroll.pay", "payroll", id, map[string]any{"amount": total, "method": method})
	return s.GetPayrollPeriod(ctx, actor, id)
}

func (s *Store) ListMyPayslips(ctx context.Context, actor Actor) ([]domain.PayrollDetail, error) {
	emp, err := s.EmployeeByUser(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.period_id, d.employee_id, e.full_name, e.employee_code, e.position, d.pay_method, d.base_salary, d.allowances,
		       d.incentives, d.overtime_pay, d.deductions, d.gross_pay, d.net_pay, d.scheduled_days, d.present_days,
		       d.late_days, d.leave_days, d.absent_days, d.work_minutes, d.overtime_minutes, p.period_start, p.period_end, p.status
		FROM payroll_details d
		JOIN employees e ON e.id = d.employee_id
		JOIN payroll_periods p ON p.id = d.period_id
		WHERE d.employee_id=$1 AND p.status IN ('APPROVED','PAID')
		ORDER BY p.period_start DESC
	`, emp.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPayrollDetails(rows)
}

func (s *Store) GetPayslip(ctx context.Context, actor Actor, id string) (domain.PayrollDetail, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.period_id, d.employee_id, e.full_name, e.employee_code, e.position, d.pay_method, d.base_salary, d.allowances,
		       d.incentives, d.overtime_pay, d.deductions, d.gross_pay, d.net_pay, d.scheduled_days, d.present_days,
		       d.late_days, d.leave_days, d.absent_days, d.work_minutes, d.overtime_minutes, p.period_start, p.period_end, p.status
		FROM payroll_details d
		JOIN employees e ON e.id = d.employee_id
		JOIN payroll_periods p ON p.id = d.period_id
		WHERE d.id=$1
	`, id)
	if err != nil {
		return domain.PayrollDetail{}, err
	}
	defer rows.Close()
	items, err := scanPayrollDetails(rows)
	if err != nil {
		return domain.PayrollDetail{}, err
	}
	if len(items) == 0 {
		return domain.PayrollDetail{}, NotFound("Slip gaji tidak ditemukan")
	}
	item := items[0]
	if hrFinance(actor.Role) {
		return item, nil
	}
	emp, err := s.EmployeeByUser(ctx, actor.ID)
	if err != nil || emp.ID != item.EmployeeID {
		return domain.PayrollDetail{}, Forbidden("Anda hanya dapat melihat slip gaji sendiri")
	}
	if item.PeriodStatus != "APPROVED" && item.PeriodStatus != "PAID" {
		return domain.PayrollDetail{}, Forbidden("Slip gaji belum diterbitkan")
	}
	return item, nil
}

func (s *Store) ApproveOvertime(ctx context.Context, actor Actor, attendanceID string) error {
	if !hrSupervisor(actor.Role) {
		return Forbidden("Tidak berwenang menyetujui lembur")
	}
	_, err := s.pool.Exec(ctx, `UPDATE attendance SET overtime_approved=TRUE, updated_at=now() WHERE id=$1`, attendanceID)
	if err != nil {
		return err
	}
	s.writeAudit(ctx, actor, "overtime.approve", "attendance", attendanceID, nil)
	return nil
}

func (s *Store) AddSalaryComponent(ctx context.Context, actor Actor, employeeID, name, kind string, amount int64) error {
	if !hrFinance(actor.Role) {
		return Forbidden("Tidak berwenang mengubah komponen gaji")
	}
	if kind != "allowance" && kind != "incentive" && kind != "deduction" {
		return BadRequest("Jenis komponen tidak valid")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO salary_components (id, employee_id, name, kind, amount)
		VALUES ($1,$2,$3,$4,$5)
	`, newID("sc-"), employeeID, name, kind, amount)
	if err != nil {
		return err
	}
	s.writeAudit(ctx, actor, "salary.component", "employee", employeeID, map[string]any{"name": name, "kind": kind, "amount": amount})
	return nil
}

func (s *Store) ListSalaryComponents(ctx context.Context, actor Actor, employeeID string) ([]map[string]any, error) {
	if !hrFinance(actor.Role) {
		return nil, Forbidden("Tidak memiliki akses komponen gaji")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, kind, amount, is_fixed, is_active FROM salary_components WHERE employee_id=$1 ORDER BY created_at
	`, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, kind string
		var amount int64
		var fixed, active bool
		if err := rows.Scan(&id, &name, &kind, &amount, &fixed, &active); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "name": name, "kind": kind, "amount": amount, "isFixed": fixed, "isActive": active})
	}
	return out, rows.Err()
}

func (s *Store) HRDashboard(ctx context.Context, actor Actor) (map[string]any, error) {
	if !hrSupervisor(actor.Role) && actor.Role != "finance" {
		return nil, Forbidden("Tidak memiliki akses dashboard HR")
	}
	day := dateKey(makassarNow())
	summary, err := s.MonitoringSummary(ctx, actor, day)
	if err != nil {
		return nil, err
	}
	var activeEmp, pendingLeave, pendingPayroll, paidPayroll int64
	var estimate, paidAmount int64
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM employees WHERE employment_status='active'`).Scan(&activeEmp)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM leave_requests WHERE status='pending'`).Scan(&pendingLeave)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM payroll_periods WHERE status IN ('DRAFT','REVIEW')`).Scan(&pendingPayroll)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM payroll_periods WHERE status='PAID'`).Scan(&paidPayroll)
	if hrFinance(actor.Role) {
		_ = s.pool.QueryRow(ctx, `SELECT COALESCE(SUM(base_salary),0) FROM employee_salary_settings`).Scan(&estimate)
		_ = s.pool.QueryRow(ctx, `
			SELECT COALESCE(SUM(d.net_pay),0) FROM payroll_details d
			JOIN payroll_periods p ON p.id=d.period_id WHERE p.status='PAID'
		`).Scan(&paidAmount)
	}
	recent, _ := s.ListAttendance(ctx, actor, day, day, "", "all", "", false)
	leaves, _ := s.ListLeave(ctx, actor, "pending", false)
	weekly := []map[string]any{}
	rows, err := s.pool.Query(ctx, `
		SELECT work_date, COUNT(*) FILTER (WHERE check_in_at IS NOT NULL), COUNT(*) FILTER (WHERE late_minutes>0)
		FROM attendance
		WHERE work_date >= $1::date - 6
		GROUP BY work_date ORDER BY work_date
	`, day)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var d time.Time
			var present, late int64
			if rows.Scan(&d, &present, &late) == nil {
				weekly = append(weekly, map[string]any{"date": dateKey(d), "present": present, "late": late})
			}
		}
	}
	audits := []map[string]any{}
	arows, err := s.pool.Query(ctx, `SELECT actor_name, action, entity_type, created_at FROM hr_audit_logs ORDER BY created_at DESC LIMIT 8`)
	if err == nil {
		defer arows.Close()
		for arows.Next() {
			var name, action, entity string
			var created time.Time
			if arows.Scan(&name, &action, &entity, &created) == nil {
				audits = append(audits, map[string]any{"actorName": name, "action": action, "entityType": entity, "createdAt": created})
			}
		}
	}
	out := map[string]any{
		"activeEmployees": activeEmp,
		"presentToday":    summary["checkedIn"],
		"lateToday":       summary["late"],
		"notCheckedIn":    summary["notCheckedIn"],
		"workingNow":      summary["working"],
		"pendingLeave":    pendingLeave,
		"pendingPayroll":  pendingPayroll,
		"paidPayroll":     paidPayroll,
		"weekly":          weekly,
		"recentAttendance": recent,
		"pendingLeaves":   leaves,
		"recentActivity":  audits,
	}
	if hrFinance(actor.Role) {
		out["estimatedPayroll"] = estimate
		out["paidPayrollAmount"] = paidAmount
	}
	return out, nil
}

func (s *Store) ListAudit(ctx context.Context, actor Actor) ([]map[string]any, error) {
	if !hrAdmin(actor.Role) && actor.Role != "finance" {
		return nil, Forbidden("Tidak memiliki akses laporan HR")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor_name, action, entity_type, entity_id, created_at
		FROM hr_audit_logs ORDER BY created_at DESC LIMIT 200
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, action, entity, entityID string
		var created time.Time
		if err := rows.Scan(&id, &name, &action, &entity, &entityID, &created); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "actorName": name, "action": action, "entityType": entity, "entityId": entityID, "createdAt": created})
	}
	return out, rows.Err()
}

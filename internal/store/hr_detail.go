package store

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"halfpos/internal/domain"

	"github.com/jackc/pgx/v5"
)

func validLeaveType(value string) bool {
	switch value {
	case "permit", "sick", "leave", "urgent", "maternity", "important", "other":
		return true
	default:
		return false
	}
}

func leaveTypeLabel(value string) string {
	switch value {
	case "permit":
		return "Izin pribadi"
	case "sick":
		return "Sakit"
	case "leave":
		return "Cuti tahunan"
	case "urgent":
		return "Mendesak"
	case "maternity":
		return "Cuti melahirkan"
	case "important":
		return "Cuti alasan penting"
	case "other":
		return "Lainnya"
	default:
		return value
	}
}

func attendanceStatusLabel(status string, lateMinutes int32) string {
	if lateMinutes > 0 && (status == "late" || status == "working" || status == "checked_out" || status == "present") {
		return "Terlambat"
	}
	switch status {
	case "present", "working", "checked_out":
		return "Hadir"
	case "late":
		return "Terlambat"
	case "permit":
		return "Izin"
	case "sick":
		return "Sakit"
	case "leave", "maternity", "important", "urgent":
		return "Cuti"
	case "other":
		return "Izin"
	case "absent":
		return "Tidak hadir"
	case "day_off":
		return "Libur"
	case "pending":
		return "Menunggu verifikasi"
	default:
		return status
	}
}

type shiftAssignment struct {
	shiftID, shiftName, start, end *string
	breakMin                       *int32
	cross                          *bool
	dayOff                         bool
	weekday                        *int32
	from, to                       time.Time
	hasTo                          bool
}

type scheduleIndex struct {
	overrides   map[string]resolvedSchedule
	assignments []shiftAssignment
}

func (s *Store) loadScheduleIndex(ctx context.Context, employeeID, start, end string) (*scheduleIndex, error) {
	idx := &scheduleIndex{overrides: map[string]resolvedSchedule{}}
	rows, err := s.pool.Query(ctx, `
		SELECT ws.work_date, ws.shift_id, to_char(ws.start_time,'HH24:MI'), to_char(ws.end_time,'HH24:MI'), ws.break_minutes, ws.is_day_off,
		       sh.name, to_char(sh.start_time,'HH24:MI'), to_char(sh.end_time,'HH24:MI'), sh.break_minutes, sh.crosses_midnight
		FROM work_schedules ws
		LEFT JOIN work_shifts sh ON sh.id = ws.shift_id
		WHERE ws.employee_id=$1 AND ws.work_date BETWEEN $2 AND $3
	`, employeeID, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var workDate time.Time
		var shiftID, startTime, endTime, shiftName, shiftStart, shiftEnd *string
		var breakMin, shiftBreak *int32
		var dayOff bool
		var cross *bool
		if err := rows.Scan(&workDate, &shiftID, &startTime, &endTime, &breakMin, &dayOff, &shiftName, &shiftStart, &shiftEnd, &shiftBreak, &cross); err != nil {
			return nil, err
		}
		item := resolvedSchedule{WorkDate: workDate, ShiftID: shiftID, ShiftName: shiftName, DayOff: dayOff, StartTime: "08:00", EndTime: "17:00", BreakMinutes: 60}
		if shiftStart != nil {
			item.StartTime = *shiftStart
		}
		if shiftEnd != nil {
			item.EndTime = *shiftEnd
		}
		if startTime != nil {
			item.StartTime = *startTime
		}
		if endTime != nil {
			item.EndTime = *endTime
		}
		if shiftBreak != nil {
			item.BreakMinutes = *shiftBreak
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
		idx.overrides[dateKey(workDate)] = item
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	asgRows, err := s.pool.Query(ctx, `
		SELECT a.shift_id, sh.name, to_char(sh.start_time,'HH24:MI'), to_char(sh.end_time,'HH24:MI'),
		       sh.break_minutes, sh.crosses_midnight, a.is_day_off, a.weekday, a.effective_from, a.effective_to
		FROM employee_shift_assignments a
		LEFT JOIN work_shifts sh ON sh.id = a.shift_id
		WHERE a.employee_id=$1
		ORDER BY a.weekday NULLS LAST, a.effective_from DESC
	`, employeeID)
	if err != nil {
		return nil, err
	}
	defer asgRows.Close()
	for asgRows.Next() {
		var item shiftAssignment
		var effectiveTo *time.Time
		if err := asgRows.Scan(&item.shiftID, &item.shiftName, &item.start, &item.end, &item.breakMin, &item.cross, &item.dayOff, &item.weekday, &item.from, &effectiveTo); err != nil {
			return nil, err
		}
		if effectiveTo != nil {
			item.to = *effectiveTo
			item.hasTo = true
		}
		idx.assignments = append(idx.assignments, item)
	}
	return idx, asgRows.Err()
}

func (idx *scheduleIndex) resolve(day time.Time) resolvedSchedule {
	key := dateKey(day)
	if item, ok := idx.overrides[key]; ok {
		item.WorkDate = day
		return item
	}
	weekday := int32(day.Weekday())
	item := resolvedSchedule{WorkDate: day, StartTime: "08:00", EndTime: "17:00", BreakMinutes: 60}
	dayKey := dateKey(day)
	for _, asg := range idx.assignments {
		if dateKey(asg.from) > dayKey {
			continue
		}
		if asg.hasTo && dateKey(asg.to) < dayKey {
			continue
		}
		if asg.weekday != nil && *asg.weekday != weekday {
			continue
		}
		item.ShiftID, item.ShiftName, item.DayOff = asg.shiftID, asg.shiftName, asg.dayOff
		if asg.start != nil {
			item.StartTime = *asg.start
		}
		if asg.end != nil {
			item.EndTime = *asg.end
		}
		if asg.breakMin != nil {
			item.BreakMinutes = *asg.breakMin
		}
		if asg.cross != nil {
			item.CrossesMidnight = *asg.cross
		}
		if item.EndTime <= item.StartTime {
			item.CrossesMidnight = true
		}
		return item
	}
	def := "shift-default-pagi"
	item.ShiftID = &def
	name := "Shift Pagi"
	item.ShiftName = &name
	return item
}

func paidLeaveType(paid []string, status string) bool {
	for _, item := range paid {
		if item == status {
			return true
		}
	}
	return false
}

func (s *Store) leavePayClass(ctx context.Context, requestType string) string {
	policy, err := s.GetPayrollPolicy(ctx)
	if err != nil {
		return "Tidak dibayar"
	}
	if paidLeaveType(policy.PaidLeaveTypes, requestType) {
		return "Dibayar"
	}
	return "Tidak dibayar"
}

func (s *Store) LeaveDayPreview(ctx context.Context, actor Actor, start, end, requestType string) (map[string]any, error) {
	emp, err := s.EmployeeByUser(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	if _, err := parseDate(start); err != nil {
		return nil, BadRequest("Tanggal mulai tidak valid")
	}
	if _, err := parseDate(end); err != nil {
		return nil, BadRequest("Tanggal selesai tidak valid")
	}
	days, err := s.countableLeaveDays(ctx, emp.ID, start, end)
	if err != nil {
		return nil, err
	}
	policy, err := s.GetPayrollPolicy(ctx)
	if err != nil {
		return nil, err
	}
	paid := paidLeaveType(policy.PaidLeaveTypes, requestType)
	payClass := "Tidak dibayar"
	if paid {
		payClass = "Dibayar"
	}
	return map[string]any{
		"dayCount": days, "payClass": payClass, "paid": paid,
		"deductUnpaidLeave": policy.DeductUnpaidLeave,
		"rule": "Jumlah hari mengikuti hari kerja terjadwal. Hari libur tidak dihitung.",
	}, nil
}

func (s *Store) countableLeaveDays(ctx context.Context, employeeID, start, end string) (int, error) {
	startAt, err := parseDate(start)
	if err != nil {
		return 0, err
	}
	endAt, err := parseDate(end)
	if err != nil {
		return 0, err
	}
	idx, err := s.loadScheduleIndex(ctx, employeeID, start, end)
	if err != nil {
		return 0, err
	}
	count := 0
	for d := startAt; !d.After(endAt); d = d.Add(24 * time.Hour) {
		if !idx.resolve(d).DayOff {
			count++
		}
	}
	return count, nil
}

func (s *Store) LeaveBalance(ctx context.Context, employeeID string) (map[string]any, error) {
	var hireDate time.Time
	var name, code string
	err := s.pool.QueryRow(ctx, `SELECT full_name, employee_code, hire_date FROM employees WHERE id=$1`, employeeID).Scan(&name, &code, &hireDate)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, NotFound("Karyawan tidak ditemukan")
	}
	if err != nil {
		return nil, err
	}
	quota := 0
	now := makassarNow()
	eligibleFrom := hireDate.AddDate(1, 0, 0)
	if !now.Before(eligibleFrom) {
		quota = int(policyAnnualLeaveDays(ctx, s))
	}
	rows, err := s.pool.Query(ctx, `
		SELECT start_date, end_date
		FROM leave_requests
		WHERE employee_id=$1 AND status='approved' AND request_type='leave'
	`, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type span struct{ start, end time.Time }
	spans := []span{}
	minStart, maxEnd := "", ""
	for rows.Next() {
		var start, end time.Time
		if err := rows.Scan(&start, &end); err != nil {
			return nil, err
		}
		spans = append(spans, span{start, end})
		if minStart == "" || dateKey(start) < minStart {
			minStart = dateKey(start)
		}
		if maxEnd == "" || dateKey(end) > maxEnd {
			maxEnd = dateKey(end)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	used := 0
	if len(spans) > 0 {
		idx, err := s.loadScheduleIndex(ctx, employeeID, minStart, maxEnd)
		if err != nil {
			return nil, err
		}
		for _, item := range spans {
			for d := item.start; !d.After(item.end); d = d.Add(24 * time.Hour) {
				if !idx.resolve(d).DayOff {
					used++
				}
			}
		}
	}
	remaining := quota - used
	if remaining < 0 {
		remaining = 0
	}
	return map[string]any{
		"employeeId": employeeID, "employeeName": name, "employeeCode": code,
		"entitlement": quota, "used": used, "remaining": remaining,
		"eligible": quota > 0, "rule": "Cuti tahunan 12 hari setelah 12 bulan masa kerja. Hari libur jadwal tidak mengurangi saldo.",
	}, rows.Err()
}

func policyAnnualLeaveDays(ctx context.Context, s *Store) int32 {
	var days int32
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(annual_leave_days, 12) FROM payroll_policies WHERE id='default'`).Scan(&days)
	if err != nil || days < 0 {
		return 12
	}
	return days
}

func (s *Store) LeaveSummary(ctx context.Context, actor Actor) (map[string]any, error) {
	if !hrSupervisor(actor.Role) && actor.Role != "finance" {
		return nil, Forbidden("Tidak memiliki akses ringkasan izin")
	}
	var pending, approvedPermit, approvedLeave, rejected int64
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE status='pending'),
			COUNT(*) FILTER (WHERE status='approved' AND request_type IN ('permit','sick','urgent','other')),
			COUNT(*) FILTER (WHERE status='approved' AND request_type IN ('leave','maternity','important')),
			COUNT(*) FILTER (WHERE status='rejected')
		FROM leave_requests
	`).Scan(&pending, &approvedPermit, &approvedLeave, &rejected)
	rows, err := s.pool.Query(ctx, `
		SELECT id, full_name, employee_code, hire_date
		FROM employees WHERE employment_status='active'
		ORDER BY full_name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type empRow struct {
		id, name, code string
		hire           time.Time
	}
	emps := []empRow{}
	for rows.Next() {
		var item empRow
		if err := rows.Scan(&item.id, &item.name, &item.code, &item.hire); err != nil {
			return nil, err
		}
		emps = append(emps, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	leaveRows, err := s.pool.Query(ctx, `
		SELECT employee_id, start_date, end_date
		FROM leave_requests
		WHERE status='approved' AND request_type='leave'
	`)
	if err != nil {
		return nil, err
	}
	defer leaveRows.Close()
	usedByEmp := map[string][][2]time.Time{}
	for leaveRows.Next() {
		var employeeID string
		var start, end time.Time
		if err := leaveRows.Scan(&employeeID, &start, &end); err != nil {
			return nil, err
		}
		usedByEmp[employeeID] = append(usedByEmp[employeeID], [2]time.Time{start, end})
	}
	if err := leaveRows.Err(); err != nil {
		return nil, err
	}
	quotaDays := int(policyAnnualLeaveDays(ctx, s))
	now := makassarNow()
	balances := make([]map[string]any, 0, len(emps))
	for _, emp := range emps {
		quota := 0
		if !now.Before(emp.hire.AddDate(1, 0, 0)) {
			quota = quotaDays
		}
		used := 0
		spans := usedByEmp[emp.id]
		if len(spans) > 0 {
			minStart, maxEnd := dateKey(spans[0][0]), dateKey(spans[0][1])
			for _, span := range spans {
				if dateKey(span[0]) < minStart {
					minStart = dateKey(span[0])
				}
				if dateKey(span[1]) > maxEnd {
					maxEnd = dateKey(span[1])
				}
			}
			idx, idxErr := s.loadScheduleIndex(ctx, emp.id, minStart, maxEnd)
			if idxErr != nil {
				return nil, idxErr
			}
			for _, span := range spans {
				for d := span[0]; !d.After(span[1]); d = d.Add(24 * time.Hour) {
					if !idx.resolve(d).DayOff {
						used++
					}
				}
			}
		}
		remaining := quota - used
		if remaining < 0 {
			remaining = 0
		}
		balances = append(balances, map[string]any{
			"employeeId": emp.id, "employeeName": emp.name, "employeeCode": emp.code,
			"entitlement": quota, "used": used, "remaining": remaining,
			"eligible": quota > 0, "rule": "Cuti tahunan 12 hari setelah 12 bulan masa kerja. Hari libur jadwal tidak mengurangi saldo.",
		})
	}
	return map[string]any{
		"pending": pending, "approvedPermit": approvedPermit, "approvedLeave": approvedLeave, "rejected": rejected, "balances": balances,
	}, nil
}

func (s *Store) canViewPayrollEmployee(ctx context.Context, actor Actor, employeeID string) (domain.Employee, error) {
	item, err := scanEmployee(s.pool.QueryRow(ctx, employeeSelect+` WHERE e.id=$1`, employeeID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Employee{}, NotFound("Karyawan tidak ditemukan")
	}
	if err != nil {
		return domain.Employee{}, err
	}
	if hrFinance(actor.Role) {
		return item, nil
	}
	self, err := s.EmployeeByUser(ctx, actor.ID)
	if err != nil || self.ID != employeeID {
		return domain.Employee{}, Forbidden("Anda hanya dapat melihat detail gaji sendiri")
	}
	return item, nil
}

func (s *Store) PayrollEmployeeDetail(ctx context.Context, actor Actor, employeeID, yearRaw, monthRaw string) (map[string]any, error) {
	if employeeID == "" || employeeID == "me" {
		self, err := s.EmployeeByUser(ctx, actor.ID)
		if err != nil {
			return nil, err
		}
		employeeID = self.ID
	}
	emp, err := s.canViewPayrollEmployee(ctx, actor, employeeID)
	if err != nil {
		return nil, err
	}
	acc, pay, err := s.payrollSliceForDetail(ctx, employeeID, yearRaw, monthRaw)
	if err != nil {
		return nil, err
	}
	var department *string
	_ = s.pool.QueryRow(ctx, `SELECT department FROM employees WHERE id=$1`, employeeID).Scan(&department)
	attendance, summary, err := s.periodAttendance(ctx, employeeID, acc.PeriodStart, acc.PeriodEnd)
	if err != nil {
		return nil, err
	}
	leaves, err := s.periodLeaves(ctx, employeeID, acc.PeriodStart, acc.PeriodEnd)
	if err != nil {
		return nil, err
	}
	balance, err := s.LeaveBalance(ctx, employeeID)
	if err != nil {
		return nil, err
	}
	components, err := s.salaryComponentsForDetail(ctx, employeeID)
	if err != nil {
		return nil, err
	}
	history, err := s.employeePayslipHistory(ctx, employeeID, hrFinance(actor.Role))
	if err != nil {
		return nil, err
	}
	issued := acc.Status == "APPROVED" || acc.Status == "PAID"
	dept := ""
	if department != nil {
		dept = *department
	}
	shiftLabel := ""
	if emp.ShiftName != nil {
		shiftLabel = *emp.ShiftName
		if emp.ShiftStartTime != nil && emp.ShiftEndTime != nil {
			shiftLabel += " — " + *emp.ShiftStartTime + "–" + *emp.ShiftEndTime
		}
	}
	return map[string]any{
		"employee": map[string]any{
			"id": emp.ID, "employeeCode": emp.EmployeeCode, "fullName": emp.FullName, "position": emp.Position,
			"department": dept, "shift": shiftLabel, "hireDate": dateKey(emp.HireDate),
		},
		"period": map[string]any{
			"year": acc.Year, "month": acc.Month, "label": acc.PeriodLabel,
			"start": acc.PeriodStart, "end": acc.PeriodEnd, "status": acc.Status, "statusLabel": acc.StatusLabel,
			"source": acc.Source, "periodId": acc.PeriodID,
		},
		"pay": pay, "issued": issued, "attendanceSummary": summary, "attendance": attendance,
		"leaves": leaves, "leaveBalance": balance, "components": components, "payslipHistory": history,
		"policy": acc.Policy,
	}, nil
}

func (s *Store) payrollSliceForDetail(ctx context.Context, employeeID, yearRaw, monthRaw string) (domain.PayrollAccumulation, *domain.PayrollDetail, error) {
	now := makassarNow()
	year, month := now.Year(), int(now.Month())
	if strings.TrimSpace(yearRaw) != "" {
		parsed, err := strconv.Atoi(yearRaw)
		if err != nil {
			return domain.PayrollAccumulation{}, nil, BadRequest("Tahun periode tidak valid")
		}
		year = parsed
	}
	if strings.TrimSpace(monthRaw) != "" {
		parsed, err := strconv.Atoi(monthRaw)
		if err != nil {
			return domain.PayrollAccumulation{}, nil, BadRequest("Bulan periode tidak valid")
		}
		month = parsed
	}
	startAt, endAt, err := monthBounds(year, month)
	if err != nil {
		return domain.PayrollAccumulation{}, nil, err
	}
	calendarStart, calendarEnd := dateKey(startAt), dateKey(endAt)
	policy, err := s.GetPayrollPolicy(ctx)
	if err != nil {
		return domain.PayrollAccumulation{}, nil, err
	}
	out := domain.PayrollAccumulation{
		Year: year, Month: month, PeriodLabel: monthLabelID(year, month),
		CalendarStart: calendarStart, CalendarEnd: calendarEnd,
		PeriodStart: calendarStart, PeriodEnd: calendarEnd,
		Source: "preview", StatusLabel: payrollStatusLabel("", "preview"),
		Policy: policy,
	}
	var periodID, status string
	var storedStart, storedEnd time.Time
	err = s.pool.QueryRow(ctx, `
		SELECT id, status, period_start, period_end
		FROM payroll_periods
		WHERE period_start <= $2 AND period_end >= $1
		ORDER BY CASE WHEN period_start=$1 AND period_end=$2 THEN 0 ELSE 1 END, period_end DESC
		LIMIT 1
	`, calendarStart, calendarEnd).Scan(&periodID, &status, &storedStart, &storedEnd)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.PayrollAccumulation{}, nil, err
	}
	var pay *domain.PayrollDetail
	if err == nil {
		periodStart, periodEnd := dateKey(storedStart), dateKey(storedEnd)
		out.Source = "stored"
		out.PeriodID = periodID
		out.PeriodStart = periodStart
		out.PeriodEnd = periodEnd
		out.Status = status
		out.StatusLabel = payrollStatusLabel(status, "stored")
		item, detailErr := s.payrollDetailForEmployee(ctx, periodID, employeeID)
		if detailErr != nil {
			return domain.PayrollAccumulation{}, nil, detailErr
		}
		if item != nil && status == "PAID" {
			item.PaymentStatus = "Dibayar"
		}
		return out, item, nil
	}
	rows, err := s.computePayrollRows(ctx, calendarStart, calendarEnd, startAt, endAt, policy)
	if err != nil {
		return domain.PayrollAccumulation{}, nil, err
	}
	for i := range rows {
		if rows[i].EmployeeID == employeeID {
			pay = &rows[i]
			break
		}
	}
	return out, pay, nil
}

func (s *Store) payrollDetailForEmployee(ctx context.Context, periodID, employeeID string) (*domain.PayrollDetail, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.period_id, d.employee_id, e.full_name, e.employee_code, e.position, d.pay_method, d.base_salary, d.allowances,
		       d.incentives, d.overtime_pay, d.deductions, d.gross_pay, d.net_pay, d.scheduled_days, d.present_days,
		       d.late_days, d.leave_days, d.absent_days, d.work_minutes, d.overtime_minutes, p.period_start, p.period_end, p.status
		FROM payroll_details d
		JOIN employees e ON e.id = d.employee_id
		JOIN payroll_periods p ON p.id = d.period_id
		WHERE d.period_id=$1 AND d.employee_id=$2
	`, periodID, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, err := scanPayrollDetails(rows)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	return &items[0], nil
}

func (s *Store) periodAttendance(ctx context.Context, employeeID, start, end string) ([]map[string]any, map[string]any, error) {
	rows, err := s.pool.Query(ctx, attendanceSelect+` WHERE a.employee_id=$1 AND a.work_date BETWEEN $2 AND $3 ORDER BY a.work_date`, employeeID, start, end)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	byDate := map[string]domain.Attendance{}
	for rows.Next() {
		item, err := scanAttendance(rows)
		if err != nil {
			return nil, nil, err
		}
		byDate[item.WorkDate] = item
	}
	startAt, _ := parseDate(start)
	endAt, _ := parseDate(end)
	idx, err := s.loadScheduleIndex(ctx, employeeID, start, end)
	if err != nil {
		return nil, nil, err
	}
	today := dateKey(makassarNow())
	out := []map[string]any{}
	var scheduled, present, late, absent, permit, leaveDays, workMin, otMin int
	for d := startAt; !d.After(endAt); d = d.Add(24 * time.Hour) {
		key := dateKey(d)
		sched := idx.resolve(d)
		shiftName := ""
		if sched.ShiftName != nil {
			shiftName = *sched.ShiftName
		}
		if sched.DayOff {
			out = append(out, map[string]any{
				"id": "", "workDate": key, "shiftName": shiftName, "checkInAt": nil, "checkOutAt": nil,
				"workMinutes": 0, "status": "day_off", "statusLabel": "Libur", "note": "Hari istirahat pada jadwal",
			})
			continue
		}
		scheduled++
		item, ok := byDate[key]
		if !ok {
			status, label, note := "scheduled", "Menunggu verifikasi", "Belum ada catatan absensi"
			if key <= today {
				status, label, note = "absent", "Tidak hadir", "Tidak ada check-in pada hari kerja terjadwal"
				absent++
			}
			out = append(out, map[string]any{
				"id": "", "workDate": key, "shiftName": shiftName, "checkInAt": nil, "checkOutAt": nil,
				"workMinutes": 0, "status": status, "statusLabel": label, "note": note,
			})
			continue
		}
		label := attendanceStatusLabel(item.Status, item.LateMinutes)
		note := ""
		if item.LateMinutes > 0 {
			note = "Terlambat " + itoa(int(item.LateMinutes)) + " menit"
			late++
		}
		switch item.Status {
		case "present", "late", "working", "checked_out":
			present++
		case "permit", "sick", "other":
			permit++
		case "leave", "maternity", "important", "urgent":
			leaveDays++
		case "absent":
			absent++
		}
		if item.WorkMinutes != nil {
			workMin += int(*item.WorkMinutes)
		}
		if item.OvertimeApproved {
			otMin += int(item.OvertimeMinutes)
		}
		out = append(out, map[string]any{
			"id": item.ID, "workDate": item.WorkDate, "shiftName": item.ShiftName, "checkInAt": timeOrNil(item.CheckInAt),
			"checkOutAt": timeOrNil(item.CheckOutAt), "workMinutes": item.WorkMinutes, "status": item.Status,
			"statusLabel": label, "lateMinutes": item.LateMinutes, "overtimeMinutes": item.OvertimeMinutes,
			"note": note,
		})
	}
	summary := map[string]any{
		"scheduledDays": scheduled, "presentDays": present, "lateDays": late, "absentDays": absent,
		"permitDays": permit, "leaveDays": leaveDays, "workMinutes": workMin, "overtimeMinutes": otMin,
	}
	return out, summary, rows.Err()
}

func timeOrNil(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.Format(time.RFC3339)
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	neg := value < 0
	if neg {
		value = -value
	}
	buf := [12]byte{}
	i := len(buf)
	for value > 0 {
		i--
		buf[i] = byte('0' + value%10)
		value /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (s *Store) periodLeaves(ctx context.Context, employeeID, start, end string) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, leaveSelect+`
		WHERE l.employee_id=$1 AND l.start_date <= $3 AND l.end_date >= $2
		ORDER BY l.start_date
	`, employeeID, start, end)
	if err != nil {
		return nil, err
	}
	items := []domain.LeaveRequest{}
	for rows.Next() {
		item, err := scanLeave(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	out := []map[string]any{}
	var idx *scheduleIndex
	if len(items) > 0 {
		minStart, maxEnd := items[0].StartDate, items[0].EndDate
		for _, item := range items {
			if item.StartDate < minStart {
				minStart = item.StartDate
			}
			if item.EndDate > maxEnd {
				maxEnd = item.EndDate
			}
		}
		loaded, err := s.loadScheduleIndex(ctx, employeeID, minStart, maxEnd)
		if err != nil {
			return nil, err
		}
		idx = loaded
	}
	for _, item := range items {
		days := 0
		startAt, _ := parseDate(item.StartDate)
		endAt, _ := parseDate(item.EndDate)
		for d := startAt; !d.After(endAt); d = d.Add(24 * time.Hour) {
			if idx != nil && !idx.resolve(d).DayOff {
				days++
			}
		}
		out = append(out, map[string]any{
			"id": item.ID, "requestType": item.RequestType, "requestTypeLabel": leaveTypeLabel(item.RequestType),
			"startDate": item.StartDate, "endDate": item.EndDate, "dayCount": days, "payClass": s.leavePayClass(ctx, item.RequestType), "reason": item.Reason,
			"status": item.Status, "reviewNote": item.ReviewNote,
		})
	}
	return out, nil
}

func (s *Store) salaryComponentsForDetail(ctx context.Context, employeeID string) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, kind, amount, is_fixed, is_active
		FROM salary_components WHERE employee_id=$1 AND is_active
		ORDER BY created_at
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

func (s *Store) employeePayslipHistory(ctx context.Context, employeeID string, includeDraft bool) ([]map[string]any, error) {
	query := `
		SELECT d.id, p.period_start, p.period_end, p.status, d.net_pay
		FROM payroll_details d
		JOIN payroll_periods p ON p.id = d.period_id
		WHERE d.employee_id=$1`
	if !includeDraft {
		query += ` AND p.status IN ('APPROVED','PAID')`
	} else {
		query += ` AND p.status IN ('APPROVED','PAID')`
	}
	query += ` ORDER BY p.period_start DESC`
	rows, err := s.pool.Query(ctx, query, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, status string
		var start, end time.Time
		var net int64
		if err := rows.Scan(&id, &start, &end, &status, &net); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "periodStart": dateKey(start), "periodEnd": dateKey(end), "status": status, "netPay": net})
	}
	return out, rows.Err()
}

func (s *Store) RequestAttendanceCorrection(ctx context.Context, actor Actor, attendanceID, reason string, checkIn, checkOut *string, status string) error {
	if len(strings.TrimSpace(reason)) < 3 {
		return BadRequest("Alasan koreksi wajib diisi")
	}
	item, err := scanAttendance(s.pool.QueryRow(ctx, attendanceSelect+` WHERE a.id=$1`, attendanceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return NotFound("Absensi tidak ditemukan")
	}
	if err != nil {
		return err
	}
	if !hrSupervisor(actor.Role) {
		emp, err := s.EmployeeByUser(ctx, actor.ID)
		if err != nil || emp.ID != item.EmployeeID {
			return Forbidden("Tidak dapat mengajukan koreksi absensi orang lain")
		}
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO attendance_correction_requests (id, attendance_id, employee_id, requested_by, requested_by_name, reason, check_in_at, check_out_at, status_value)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
	`, newID("acr-"), attendanceID, item.EmployeeID, actor.ID, actor.Name, strings.TrimSpace(reason), parseOptionalTime(checkIn), parseOptionalTime(checkOut), blank(status))
	if err != nil {
		return err
	}
	s.writeAudit(ctx, actor, "attendance.correction.request", "attendance", attendanceID, map[string]any{"reason": reason})
	return nil
}

func parseOptionalTime(value *string) any {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*value))
	if err != nil {
		return nil
	}
	return parsed
}

func (s *Store) ReviewAttendanceCorrection(ctx context.Context, actor Actor, id, status, note string) error {
	if actor.Role != "admin" && actor.Role != "manager" {
		return Forbidden("Hanya Admin yang dapat menyetujui koreksi absensi")
	}
	if status != "approved" && status != "rejected" {
		return BadRequest("Status review tidak valid")
	}
	var attendanceID, reason, review string
	var checkIn, checkOut *time.Time
	var statusValue *string
	err := s.pool.QueryRow(ctx, `
		SELECT attendance_id, reason, review_status, check_in_at, check_out_at, status_value
		FROM attendance_correction_requests WHERE id=$1
	`, id).Scan(&attendanceID, &reason, &review, &checkIn, &checkOut, &statusValue)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotFound("Pengajuan koreksi tidak ditemukan")
	}
	if err != nil {
		return err
	}
	if review != "pending" {
		return Conflict("Pengajuan koreksi sudah ditinjau")
	}
	if status == "approved" {
		var inText, outText *string
		if checkIn != nil {
			formatted := checkIn.Format(time.RFC3339)
			inText = &formatted
		}
		if checkOut != nil {
			formatted := checkOut.Format(time.RFC3339)
			outText = &formatted
		}
		nextStatus := ""
		if statusValue != nil {
			nextStatus = *statusValue
		}
		if _, err := s.AdjustAttendance(ctx, actor, attendanceID, reason, inText, outText, nextStatus); err != nil {
			return err
		}
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE attendance_correction_requests
		SET review_status=$2, reviewed_by=$3, reviewed_by_name=$4, review_note=$5, reviewed_at=now()
		WHERE id=$1
	`, id, status, actor.ID, actor.Name, blank(note))
	if err != nil {
		return err
	}
	s.writeAudit(ctx, actor, "attendance.correction.review", "attendance", attendanceID, map[string]any{"status": status})
	return nil
}

func (s *Store) ListAttendanceCorrections(ctx context.Context, actor Actor) ([]map[string]any, error) {
	if !hrSupervisor(actor.Role) && actor.Role != "admin" && actor.Role != "manager" {
		return nil, Forbidden("Tidak memiliki akses koreksi absensi")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.attendance_id, e.full_name, c.reason, c.review_status, c.requested_by_name, c.created_at
		FROM attendance_correction_requests c
		JOIN employees e ON e.id = c.employee_id
		ORDER BY c.created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, attendanceID, name, reason, status, requester string
		var created time.Time
		if err := rows.Scan(&id, &attendanceID, &name, &reason, &status, &requester, &created); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"id": id, "attendanceId": attendanceID, "employeeName": name, "reason": reason,
			"status": status, "requestedByName": requester, "createdAt": created.Format(time.RFC3339),
		})
	}
	return out, rows.Err()
}

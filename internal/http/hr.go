package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"halfpos/internal/domain"

	"github.com/go-chi/chi/v5"
)

func employeeJSON(item domain.Employee, includeSalary bool) map[string]any {
	out := map[string]any{
		"id": item.ID, "userId": item.UserID, "employeeCode": item.EmployeeCode, "fullName": item.FullName,
		"position": item.Position, "phone": item.Phone, "email": item.Email,
		"hireDate": item.HireDate.Format("2006-01-02"), "employmentStatus": item.EmploymentStatus,
		"payMethod": item.PayMethod, "userRole": item.UserRole, "username": item.Username,
		"shiftId": item.ShiftID, "shiftName": item.ShiftName,
		"shiftStartTime": item.ShiftStartTime, "shiftEndTime": item.ShiftEndTime, "shiftBreakMinutes": item.ShiftBreakMinutes,
		"createdAt": iso(item.CreatedAt), "updatedAt": iso(item.UpdatedAt),
	}
	if includeSalary {
		out["baseSalary"] = item.BaseSalary
		out["dailyRate"] = item.DailyRate
		out["hourlyRate"] = item.HourlyRate
	}
	return out
}

func attendanceJSON(item domain.Attendance) map[string]any {
	return map[string]any{
		"id": item.ID, "employeeId": item.EmployeeID, "employeeName": item.EmployeeName, "employeeCode": item.EmployeeCode,
		"workDate": item.WorkDate, "shiftId": item.ShiftID, "shiftName": item.ShiftName,
		"scheduledStart": timePtr(item.ScheduledStart), "scheduledEnd": timePtr(item.ScheduledEnd),
		"checkInAt": timePtr(item.CheckInAt), "checkOutAt": timePtr(item.CheckOutAt),
		"status": item.Status, "lateMinutes": item.LateMinutes, "workMinutes": item.WorkMinutes,
		"presenceMinutes": item.PresenceMinutes, "breakMinutes": item.BreakMinutes,
		"overtimeMinutes": item.OvertimeMinutes, "overtimeApproved": item.OvertimeApproved,
	}
}

func leaveJSON(item domain.LeaveRequest) map[string]any {
	return map[string]any{
		"id": item.ID, "employeeId": item.EmployeeID, "employeeName": item.EmployeeName, "requestType": item.RequestType,
		"startDate": item.StartDate, "endDate": item.EndDate, "dayCount": item.DayCount, "payClass": item.PayClass, "reason": item.Reason, "attachmentUrl": item.AttachmentURL,
		"status": item.Status, "reviewedByName": item.ReviewedByName, "reviewNote": item.ReviewNote,
		"reviewedAt": timePtr(item.ReviewedAt), "createdAt": iso(item.CreatedAt),
	}
}

func payrollDetailJSON(item domain.PayrollDetail) map[string]any {
	return map[string]any{
		"id": item.ID, "periodId": item.PeriodID, "employeeId": item.EmployeeID, "employeeName": item.EmployeeName,
		"employeeCode": item.EmployeeCode, "position": item.Position, "payMethod": item.PayMethod, "baseSalary": item.BaseSalary,
		"allowances": item.Allowances, "incentives": item.Incentives, "overtimePay": item.OvertimePay,
		"deductions": item.Deductions, "grossPay": item.GrossPay, "netPay": item.NetPay,
		"scheduledDays": item.ScheduledDays, "presentDays": item.PresentDays, "lateDays": item.LateDays,
		"leaveDays": item.LeaveDays, "absentDays": item.AbsentDays, "workMinutes": item.WorkMinutes,
		"overtimeMinutes": item.OvertimeMinutes, "periodStart": item.PeriodStart, "periodEnd": item.PeriodEnd,
		"periodStatus": item.PeriodStatus, "paymentStatus": item.PaymentStatus,
	}
}

func timePtr(value *time.Time) any {
	if value == nil {
		return nil
	}
	return iso(*value)
}

func canSeeSalary(role string) bool {
	return role == "admin" || role == "manager" || role == "finance"
}

func (s *Server) listEmployees(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	if actor.Role != "admin" && actor.Role != "manager" && actor.Role != "finance" && actor.Role != "supervisor" {
		writeError(w, forbiddenHR())
		return
	}
	items, err := s.Store.ListEmployees(r.Context(), r.URL.Query().Get("search"), r.URL.Query().Get("position"), r.URL.Query().Get("status"), canSeeSalary(actor.Role))
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, employeeJSON(item, canSeeSalary(actor.Role)))
	}
	writeJSON(w, http.StatusOK, out)
}

func forbiddenHR() error {
	return &simpleError{status: 403, message: "Tidak memiliki akses HR"}
}

type simpleError struct {
	status  int
	message string
}

func (e *simpleError) Error() string { return e.message }

func (s *Server) listUnlinkedUsers(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	if actor.Role != "admin" && actor.Role != "manager" {
		writeMessage(w, http.StatusForbidden, "Hanya Admin yang dapat melihat akun belum terhubung")
		return
	}
	items, err := s.Store.ListUnlinkedUsers(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) createEmployee(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body domain.EmployeeInput
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	item, err := s.Store.CreateEmployee(r.Context(), actor, body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, employeeJSON(item, true))
}

func (s *Server) getEmployee(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	item, err := s.Store.GetEmployee(r.Context(), chi.URLParam(r, "id"), canSeeSalary(actor.Role))
	if err != nil {
		writeError(w, err)
		return
	}
	if actor.Role != "admin" && actor.Role != "manager" && actor.Role != "finance" && actor.Role != "supervisor" && item.UserID != actor.ID {
		writeMessage(w, http.StatusForbidden, "Tidak dapat melihat data karyawan lain")
		return
	}
	writeJSON(w, http.StatusOK, employeeJSON(item, canSeeSalary(actor.Role)))
}

func (s *Server) patchEmployee(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body domain.EmployeeInput
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	item, err := s.Store.UpdateEmployee(r.Context(), actor, chi.URLParam(r, "id"), body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, employeeJSON(item, true))
}

func (s *Server) myAttendance(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	payload, err := s.Store.TodayAttendance(r.Context(), actor)
	if err != nil {
		writeError(w, err)
		return
	}
	if emp, ok := payload["employee"].(domain.Employee); ok {
		payload["employee"] = employeeJSON(emp, false)
	}
	if att, ok := payload["attendance"].(*domain.Attendance); ok && att != nil {
		payload["attendance"] = attendanceJSON(*att)
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) checkIn(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	item, err := s.Store.CheckIn(r.Context(), actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, attendanceJSON(item))
}

func (s *Server) checkOut(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	item, err := s.Store.CheckOut(r.Context(), actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, attendanceJSON(item))
}

func (s *Server) listAttendance(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	mine := r.URL.Query().Get("mine") == "1"
	items, err := s.Store.ListAttendance(r.Context(), actor, r.URL.Query().Get("startDate"), r.URL.Query().Get("endDate"), r.URL.Query().Get("search"), r.URL.Query().Get("status"), r.URL.Query().Get("employeeId"), mine)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, attendanceJSON(item))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) attendanceMonitoring(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	payload, err := s.Store.MonitoringSummary(r.Context(), actor, r.URL.Query().Get("date"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) adjustAttendance(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason    string  `json:"reason"`
		CheckInAt *string `json:"checkInAt"`
		CheckOutAt *string `json:"checkOutAt"`
		Status    string  `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	item, err := s.Store.AdjustAttendance(r.Context(), actor, chi.URLParam(r, "id"), body.Reason, body.CheckInAt, body.CheckOutAt, body.Status)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, attendanceJSON(item))
}

func (s *Server) listAdjustments(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListAdjustments(r.Context(), actor, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) approveOvertime(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	if err := s.Store.ApproveOvertime(r.Context(), actor, chi.URLParam(r, "id")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) listShifts(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSessionActor(w, r); !ok {
		return
	}
	items, err := s.Store.ListShifts(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) saveShift(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body domain.WorkShift
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	item, err := s.Store.SaveShift(r.Context(), actor, chi.URLParam(r, "id"), body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) listSchedules(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListSchedules(r.Context(), actor, r.URL.Query().Get("startDate"), r.URL.Query().Get("endDate"), r.URL.Query().Get("employeeId"), r.URL.Query().Get("mine") == "1")
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) saveSchedule(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body struct {
		EmployeeID string `json:"employeeId"`
		WorkDate   string `json:"workDate"`
		ShiftID    string `json:"shiftId"`
		DayOff     bool   `json:"dayOff"`
		Note       string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	if err := s.Store.SaveSchedule(r.Context(), actor, body.EmployeeID, body.WorkDate, body.ShiftID, body.DayOff, body.Note); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) leaveDayPreview(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	payload, err := s.Store.LeaveDayPreview(r.Context(), actor, r.URL.Query().Get("startDate"), r.URL.Query().Get("endDate"), r.URL.Query().Get("requestType"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) listLeave(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListLeave(r.Context(), actor, r.URL.Query().Get("status"), r.URL.Query().Get("mine") == "1")
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, leaveJSON(item))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createLeave(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body struct {
		RequestType   string `json:"requestType"`
		StartDate     string `json:"startDate"`
		EndDate       string `json:"endDate"`
		Reason        string `json:"reason"`
		AttachmentURL string `json:"attachmentUrl"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	item, err := s.Store.CreateLeave(r.Context(), actor, body.RequestType, body.StartDate, body.EndDate, body.Reason, body.AttachmentURL)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, leaveJSON(item))
}

func (s *Server) reviewLeave(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	item, err := s.Store.ReviewLeave(r.Context(), actor, chi.URLParam(r, "id"), body.Status, body.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, leaveJSON(item))
}

func (s *Server) attendanceRecap(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	items, err := s.Store.AttendanceRecap(r.Context(), actor, r.URL.Query().Get("startDate"), r.URL.Query().Get("endDate"), r.URL.Query().Get("employeeId"), r.URL.Query().Get("position"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) getPayrollPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	if !canSeeSalary(actor.Role) {
		writeMessage(w, http.StatusForbidden, "Tidak memiliki akses kebijakan payroll")
		return
	}
	item, err := s.Store.GetPayrollPolicy(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) savePayrollPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body domain.PayrollPolicy
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	item, err := s.Store.SavePayrollPolicy(r.Context(), actor, body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) payrollAccumulation(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	item, err := s.Store.PayrollAccumulation(r.Context(), actor, r.URL.Query().Get("year"), r.URL.Query().Get("month"))
	if err != nil {
		writeError(w, err)
		return
	}
	employees := make([]map[string]any, 0, len(item.Employees))
	for _, row := range item.Employees {
		employees = append(employees, payrollDetailJSON(row))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"year": item.Year, "month": item.Month, "periodLabel": item.PeriodLabel,
		"calendarStart": item.CalendarStart, "calendarEnd": item.CalendarEnd,
		"periodStart": item.PeriodStart, "periodEnd": item.PeriodEnd, "periodId": item.PeriodID,
		"source": item.Source, "status": item.Status, "statusLabel": item.StatusLabel,
		"employeeCount": item.EmployeeCount, "totalBaseSalary": item.TotalBaseSalary,
		"totalAllowances": item.TotalAllowances, "totalIncentives": item.TotalIncentives,
		"totalOvertimePay": item.TotalOvertime, "totalDeductions": item.TotalDeductions,
		"totalGross": item.TotalGross, "totalNet": item.TotalNet, "totalPaid": item.TotalPaid,
		"totalUnpaid": item.TotalUnpaid, "policy": item.Policy, "employees": employees, "periods": item.Periods,
	})
}

func (s *Server) listPayroll(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListPayrollPeriods(r.Context(), actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) generatePayroll(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body struct {
		PeriodStart string `json:"periodStart"`
		PeriodEnd   string `json:"periodEnd"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	item, err := s.Store.GeneratePayroll(r.Context(), actor, body.PeriodStart, body.PeriodEnd)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) getPayroll(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	period, err := s.Store.GetPayrollPeriod(r.Context(), actor, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, err)
		return
	}
	details, err := s.Store.ListPayrollDetails(r.Context(), actor, period.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(details))
	for _, item := range details {
		out = append(out, payrollDetailJSON(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{"period": period, "details": out})
}

func (s *Server) approvePayroll(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	item, err := s.Store.ApprovePayroll(r.Context(), actor, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) payPayroll(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body struct {
		Method string `json:"method"`
		Note   string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	item, err := s.Store.PayPayroll(r.Context(), actor, chi.URLParam(r, "id"), body.Method, body.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) myPayslips(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListMyPayslips(r.Context(), actor)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, payrollDetailJSON(item))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getPayslip(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	item, err := s.Store.GetPayslip(r.Context(), actor, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payrollDetailJSON(item))
}

func (s *Server) addSalaryComponent(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	var body struct {
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		Amount int64  `json:"amount"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeMessage(w, http.StatusBadRequest, "Body JSON tidak valid")
		return
	}
	if err := s.Store.AddSalaryComponent(r.Context(), actor, chi.URLParam(r, "id"), strings.TrimSpace(body.Name), body.Kind, body.Amount); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
}

func (s *Server) listSalaryComponents(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListSalaryComponents(r.Context(), actor, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) hrDashboard(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	payload, err := s.Store.HRDashboard(r.Context(), actor)
	if err != nil {
		writeError(w, err)
		return
	}
	if recent, ok := payload["recentAttendance"].([]domain.Attendance); ok {
		out := make([]map[string]any, 0, len(recent))
		for _, item := range recent {
			out = append(out, attendanceJSON(item))
		}
		payload["recentAttendance"] = out
	}
	if leaves, ok := payload["pendingLeaves"].([]domain.LeaveRequest); ok {
		out := make([]map[string]any, 0, len(leaves))
		for _, item := range leaves {
			out = append(out, leaveJSON(item))
		}
		payload["pendingLeaves"] = out
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) hrReports(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSessionActor(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListAudit(r.Context(), actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

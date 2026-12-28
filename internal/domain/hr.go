package domain

import "time"

type Employee struct {
	ID               string    `json:"id"`
	UserID           string    `json:"userId"`
	EmployeeCode     string    `json:"employeeCode"`
	FullName         string    `json:"fullName"`
	Position         string    `json:"position"`
	Phone            *string   `json:"phone"`
	Email            *string   `json:"email"`
	HireDate         time.Time `json:"hireDate"`
	EmploymentStatus string    `json:"employmentStatus"`
	PayMethod        string    `json:"payMethod"`
	UserRole         string    `json:"userRole"`
	Username         string    `json:"username"`
	BaseSalary       *int64    `json:"baseSalary,omitempty"`
	DailyRate        *int64    `json:"dailyRate,omitempty"`
	HourlyRate       *int64    `json:"hourlyRate,omitempty"`
	ShiftID           *string   `json:"shiftId"`
	ShiftName         *string   `json:"shiftName"`
	ShiftStartTime    *string   `json:"shiftStartTime"`
	ShiftEndTime      *string   `json:"shiftEndTime"`
	ShiftBreakMinutes *int32    `json:"shiftBreakMinutes"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

type EmployeeInput struct {
	UserID           string  `json:"userId"`
	EmployeeCode     string  `json:"employeeCode"`
	FullName         string  `json:"fullName"`
	Position         string  `json:"position"`
	Phone            *string `json:"phone"`
	Email            *string `json:"email"`
	HireDate         string  `json:"hireDate"`
	EmploymentStatus string  `json:"employmentStatus"`
	PayMethod        string  `json:"payMethod"`
	BaseSalary       *int64  `json:"baseSalary"`
	DailyRate        *int64  `json:"dailyRate"`
	HourlyRate       *int64  `json:"hourlyRate"`
	ShiftID          *string `json:"shiftId"`
}

type WorkShift struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	StartTime       string `json:"startTime"`
	EndTime         string `json:"endTime"`
	BreakMinutes    int32  `json:"breakMinutes"`
	CrossesMidnight bool   `json:"crossesMidnight"`
	IsActive        bool   `json:"isActive"`
}

type Attendance struct {
	ID               string     `json:"id"`
	EmployeeID       string     `json:"employeeId"`
	EmployeeName     string     `json:"employeeName"`
	EmployeeCode     string     `json:"employeeCode"`
	WorkDate         string     `json:"workDate"`
	ShiftID          *string    `json:"shiftId"`
	ShiftName        *string    `json:"shiftName"`
	ScheduledStart   *time.Time `json:"scheduledStart"`
	ScheduledEnd     *time.Time `json:"scheduledEnd"`
	CheckInAt        *time.Time `json:"checkInAt"`
	CheckOutAt       *time.Time `json:"checkOutAt"`
	Status           string     `json:"status"`
	LateMinutes      int32      `json:"lateMinutes"`
	WorkMinutes      *int32     `json:"workMinutes"`
	PresenceMinutes  *int32     `json:"presenceMinutes"`
	BreakMinutes     int32      `json:"breakMinutes"`
	OvertimeMinutes  int32      `json:"overtimeMinutes"`
	OvertimeApproved bool       `json:"overtimeApproved"`
}

type LeaveRequest struct {
	ID             string     `json:"id"`
	EmployeeID     string     `json:"employeeId"`
	EmployeeName   string     `json:"employeeName"`
	RequestType    string     `json:"requestType"`
	StartDate      string     `json:"startDate"`
	EndDate        string     `json:"endDate"`
	DayCount       int        `json:"dayCount"`
	PayClass       string     `json:"payClass"`
	Reason         string     `json:"reason"`
	AttachmentURL  *string    `json:"attachmentUrl"`
	Status         string     `json:"status"`
	ReviewedByName *string    `json:"reviewedByName"`
	ReviewNote     *string    `json:"reviewNote"`
	ReviewedAt     *time.Time `json:"reviewedAt"`
	CreatedAt      time.Time  `json:"createdAt"`
}

type PayrollPolicy struct {
	Timezone                 string   `json:"timezone"`
	MonthlyDivisor           int32    `json:"monthlyDivisor"`
	LateGraceMinutes         int32    `json:"lateGraceMinutes"`
	OvertimeRequiresApproval bool     `json:"overtimeRequiresApproval"`
	DeductUnpaidAbsence      bool     `json:"deductUnpaidAbsence"`
	DeductUnpaidLeave        bool     `json:"deductUnpaidLeave"`
	PaidLeaveTypes           []string `json:"paidLeaveTypes"`
}

type PayrollPeriod struct {
	ID          string     `json:"id"`
	PeriodStart string     `json:"periodStart"`
	PeriodEnd   string     `json:"periodEnd"`
	Status      string     `json:"status"`
	GeneratedAt *time.Time `json:"generatedAt"`
	ApprovedAt  *time.Time `json:"approvedAt"`
	PaidAt      *time.Time `json:"paidAt"`
	Notes       *string    `json:"notes"`
}

type PayrollDetail struct {
	ID              string `json:"id"`
	PeriodID        string `json:"periodId"`
	EmployeeID      string `json:"employeeId"`
	EmployeeName    string `json:"employeeName"`
	EmployeeCode    string `json:"employeeCode"`
	Position        string `json:"position"`
	PayMethod       string `json:"payMethod"`
	BaseSalary      int64  `json:"baseSalary"`
	Allowances      int64  `json:"allowances"`
	Incentives      int64  `json:"incentives"`
	OvertimePay     int64  `json:"overtimePay"`
	Deductions      int64  `json:"deductions"`
	GrossPay        int64  `json:"grossPay"`
	NetPay          int64  `json:"netPay"`
	ScheduledDays   int32  `json:"scheduledDays"`
	PresentDays     int32  `json:"presentDays"`
	LateDays        int32  `json:"lateDays"`
	LeaveDays       int32  `json:"leaveDays"`
	AbsentDays      int32  `json:"absentDays"`
	WorkMinutes     int32  `json:"workMinutes"`
	OvertimeMinutes int32  `json:"overtimeMinutes"`
	PeriodStart     string `json:"periodStart"`
	PeriodEnd       string `json:"periodEnd"`
	PeriodStatus    string `json:"periodStatus"`
	PaymentStatus   string `json:"paymentStatus,omitempty"`
}

type PayrollAccumulation struct {
	Year            int              `json:"year"`
	Month           int              `json:"month"`
	PeriodLabel     string           `json:"periodLabel"`
	CalendarStart   string           `json:"calendarStart"`
	CalendarEnd     string           `json:"calendarEnd"`
	PeriodStart     string           `json:"periodStart"`
	PeriodEnd       string           `json:"periodEnd"`
	PeriodID        string           `json:"periodId"`
	Source          string           `json:"source"`
	Status          string           `json:"status"`
	StatusLabel     string           `json:"statusLabel"`
	EmployeeCount   int              `json:"employeeCount"`
	TotalBaseSalary int64            `json:"totalBaseSalary"`
	TotalAllowances int64            `json:"totalAllowances"`
	TotalIncentives int64            `json:"totalIncentives"`
	TotalOvertime   int64            `json:"totalOvertimePay"`
	TotalDeductions int64            `json:"totalDeductions"`
	TotalGross      int64            `json:"totalGross"`
	TotalNet        int64            `json:"totalNet"`
	TotalPaid       int64            `json:"totalPaid"`
	TotalUnpaid     int64            `json:"totalUnpaid"`
	Policy          PayrollPolicy    `json:"policy"`
	Employees       []PayrollDetail  `json:"employees"`
	Periods         []PayrollPeriod  `json:"periods"`
}

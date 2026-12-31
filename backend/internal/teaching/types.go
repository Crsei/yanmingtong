package teaching

import "yanmingtong/backend/internal/finance"

type Receipt struct {
	ID      string `json:"id"`
	Version int64  `json:"version"`
}

type Count struct {
	Count int `json:"count"`
}

type WeeklyInput struct {
	OccurredOn      string `json:"occurredOn"`
	ContactResult   string `json:"contactResult"`
	Output          string `json:"output"`
	Feedback        string `json:"feedback"`
	TeacherProgress string `json:"teacherProgress"`
	Issue           string `json:"issue"`
	RiskLevel       string `json:"riskLevel"`
	Risk            string `json:"risk,omitempty"`
}

type Weekly struct {
	ID              string `json:"id"`
	ActorID         string `json:"actorId"`
	OccurredOn      string `json:"occurredOn"`
	WeekStart       string `json:"weekStart"`
	ContactResult   string `json:"contactResult"`
	Output          string `json:"output"`
	Feedback        string `json:"feedback"`
	TeacherProgress string `json:"teacherProgress"`
	Issue           string `json:"issue"`
	RiskLevel       string `json:"riskLevel"`
	Risk            string `json:"risk"`
}

type ProgressInput struct {
	Percent         int    `json:"percent"`
	Description     string `json:"description"`
	ServiceProgress string `json:"serviceProgress"`
}

type Progress struct {
	ID              string `json:"id"`
	TeacherID       string `json:"teacherId"`
	Percent         int    `json:"percent"`
	Description     string `json:"description"`
	ServiceProgress string `json:"serviceProgress"`
	CreatedAt       string `json:"createdAt"`
}

type ImportedLesson struct {
	ProgressID  string `json:"progressId"`
	OccurredOn  string `json:"occurredOn"`
	StartedAt   string `json:"startedAt"`
	EndedAt     string `json:"endedAt"`
	Units       string `json:"units"`
	Category    string `json:"category"`
	ProofFileID string `json:"proofFileId,omitempty"`
	ProofURL    string `json:"proofUrl,omitempty"`
}

type Lesson struct {
	ID               string               `json:"id"`
	ProgressID       string               `json:"progressId"`
	TeacherID        string               `json:"teacherId"`
	OccurredOn       string               `json:"occurredOn"`
	StartedAt        string               `json:"startedAt,omitempty"`
	EndedAt          string               `json:"endedAt,omitempty"`
	EntryCategory    string               `json:"entryCategory,omitempty"`
	HasProofPassword bool                 `json:"hasProofPassword,omitempty"`
	AdminEntered     bool                 `json:"adminEntered,omitempty"`
	Quote            *finance.LessonQuote `json:"quote,omitempty"`
	Remark           string               `json:"remark,omitempty"`
	AttendanceFileID string               `json:"attendanceFileId,omitempty"`
	Minutes          int                  `json:"minutes"`
	Units            string               `json:"units"`
	Category         string               `json:"category"`
	ProofFileID      string               `json:"proofFileId,omitempty"`
	ProofURL         string               `json:"proofUrl,omitempty"`
}

type MaterialInput struct {
	Title    string `json:"title"`
	Category string `json:"category"`
	FileID   string `json:"fileId"`
}

type Audience struct {
	ExpectedVersion int64    `json:"expectedVersion"`
	AdvisorBindings []string `json:"advisorBindings"`
	TeacherBindings []string `json:"teacherBindings"`
	Students        []string `json:"students"`
	NotifyStudents  bool     `json:"notifyStudents"`
}

type Material struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Category string `json:"category"`
	FileID   string `json:"fileId"`
	Version  int64  `json:"version"`
}

type Materials struct {
	Items []Material `json:"items"`
}

type MessageInput struct {
	StudentIDs  []string `json:"studentIds"`
	MaterialIDs []string `json:"materialIds"`
	Body        string   `json:"body"`
}

type Ticket struct {
	ID      string `json:"id"`
	Content string `json:"content"`
}

type Delivery struct {
	TemplatePriced bool    `json:"templatePriced,omitempty"`
	ProjectOnly    bool    `json:"projectOnly,omitempty"`
	Category       string  `json:"category,omitempty"`
	ID             string  `json:"id"`
	StudentID      string  `json:"studentId,omitempty"`
	StudentName    string  `json:"studentName,omitempty"`
	ClassType      *string `json:"classType,omitempty"`
	Kind           string  `json:"kind"`
	Content        string  `json:"content"`
	Target         string  `json:"target"`
	Status         string  `json:"status"`
	Deadline       string  `json:"deadline,omitempty"`
	TeacherID      string  `json:"teacherId,omitempty"`
	Alert          string  `json:"alert,omitempty"`
}

type Outcome struct {
	DeliveryID  string `json:"deliveryId"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	Percent     int    `json:"percent"`
	ResultURL   string `json:"resultUrl,omitempty"`
	Attribution string `json:"attribution"`
}

type Advisee struct {
	StudentID      string     `json:"studentId"`
	AssignedToMe   bool       `json:"assignedToMe"`
	LeadID         string     `json:"leadId"`
	Name           string     `json:"name"`
	SchoolMajor    string     `json:"schoolMajor"`
	Level          string     `json:"level"`
	TargetSchool   string     `json:"targetSchool"`
	Destination    string     `json:"destination"`
	EntryDate      string     `json:"entryDate,omitempty"`
	Cohort         string     `json:"cohort"`
	ClassType      string     `json:"classType"`
	Major          string     `json:"major"`
	Deliveries     []Delivery `json:"deliveries"`
	FollowUps      []Weekly   `json:"followUps"`
	Outcomes       []Outcome  `json:"outcomes"`
	Tickets        []Ticket   `json:"tickets"`
	LatestProgress *Progress  `json:"latestProgress,omitempty"`
}

type Roster struct {
	Items []Advisee `json:"items"`
}

type Category struct {
	Kind     string `json:"kind"`
	Students int    `json:"students"`
}

type Overview struct {
	Categories   []Category `json:"categories"`
	Assigned     []Delivery `json:"assigned"`
	Pending      []Delivery `json:"pending"`
	NearDeadline []Delivery `json:"nearDeadline"`
	Mentions     []Ticket   `json:"mentions"`
}

type TaskFile struct {
	FileID   string `json:"fileId"`
	Title    string `json:"title"`
	Category string `json:"category"`
}

type Task struct {
	Delivery     Delivery   `json:"delivery"`
	Major        string     `json:"major"`
	TargetSchool string     `json:"targetSchool"`
	Progress     []Progress `json:"progress"`
	Lessons      []Lesson   `json:"lessons"`
	Materials    []TaskFile `json:"materials"`
}

type CompetitionInput struct {
	ExpectedVersion int64    `json:"expectedVersion"`
	CompetitionType string   `json:"competitionType"`
	Registration    string   `json:"registration"`
	Award           string   `json:"award"`
	Authors         []string `json:"authors"`
	Percent         int      `json:"percent"`
	ResultURL       string   `json:"resultUrl,omitempty"`
}

type PatentInput struct {
	ExpectedVersion int64    `json:"expectedVersion"`
	PatentType      string   `json:"patentType"`
	Goal            string   `json:"goal"`
	Path            string   `json:"path"`
	Status          string   `json:"status"`
	Holders         []string `json:"holders"`
	Inventors       []string `json:"inventors"`
	Percent         int      `json:"percent"`
	ResultURL       string   `json:"resultUrl,omitempty"`
}

type Competition struct {
	Delivery        Delivery `json:"delivery"`
	StudentName     string   `json:"studentName"`
	ClassType       string   `json:"classType"`
	Version         int64    `json:"version"`
	CompetitionType string   `json:"competitionType"`
	Registration    string   `json:"registration"`
	Award           string   `json:"award"`
	Authors         []string `json:"authors"`
	Percent         int      `json:"percent"`
	ResultURL       string   `json:"resultUrl,omitempty"`
}

type Patent struct {
	Delivery    Delivery `json:"delivery"`
	StudentName string   `json:"studentName"`
	ClassType   string   `json:"classType"`
	Version     int64    `json:"version"`
	PatentType  string   `json:"patentType"`
	Goal        string   `json:"goal"`
	Path        string   `json:"path"`
	Status      string   `json:"status"`
	Holders     []string `json:"holders"`
	Inventors   []string `json:"inventors"`
	Percent     int      `json:"percent"`
	ResultURL   string   `json:"resultUrl,omitempty"`
}

type Reminder struct {
	Body string `json:"body"`
}

//go:build windows

// Пакет power відповідає за доступ до системного стану живлення:
// джерело живлення (AC/DC), батарея, Windows 11 Power Mode та активний Power Plan.
//
// Ключове обмеження ТЗ: пакет НІКОЛИ не змінює Power Plan. Для зміни режиму
// використовується лише механізм «overlay scheme» (PowerSetActiveOverlayScheme),
// той самий, що використовує сторінка «Живлення» в параметрах Windows 11.
package power

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/vgrebenetsky/powermode-tray/internal/winapi"
)

// Mode — режим живлення Windows 11 (Power Mode).
type Mode int

// Підтримувані режими.
const (
	ModeUnknown Mode = iota
	ModeBestPerformance
	ModeBalanced
	ModeBestEfficiency
)

// AllModes — порядок відображення режимів в інтерфейсі (згідно з макетом ТЗ).
var AllModes = []Mode{ModeBestPerformance, ModeBalanced, ModeBestEfficiency}

// GUID режимів (overlay schemes) Windows 11.
var (
	guidBalanced        = syscall.GUID{}
	guidBestPerformance = mustGUID("ded574b5-45a0-4f42-8737-46345c09c238")
	guidBestEfficiency  = mustGUID("961cc777-2547-4f9d-8174-7d86181b8a7a")
	// Застарілий режим «Краща автономність» Windows 10; показуємо як енергоефективність.
	guidBetterBattery = mustGUID("3af9b8d9-7c97-431d-ad78-34a8bfea439f")
)

// Key повертає ключ режиму, який використовується в конфігурації та локалізації.
func (m Mode) Key() string {
	switch m {
	case ModeBestPerformance:
		return "BestPerformance"
	case ModeBalanced:
		return "Balanced"
	case ModeBestEfficiency:
		return "BestPowerEfficiency"
	}
	return "Unknown"
}

// UkName повертає українську назву режиму для журналу та консольного виводу.
func (m Mode) UkName() string {
	switch m {
	case ModeBestPerformance:
		return "Максимальна продуктивність"
	case ModeBalanced:
		return "Збалансований"
	case ModeBestEfficiency:
		return "Найкраща енергоефективність"
	}
	return "Невідомий режим"
}

// ParseMode розбирає назву режиму з конфігурації або командного рядка.
func ParseMode(s string) (Mode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "bestperformance", "performance", "продуктивність":
		return ModeBestPerformance, true
	case "balanced", "збалансований":
		return ModeBalanced, true
	case "bestpowerefficiency", "bestefficiency", "efficiency", "енергоефективність":
		return ModeBestEfficiency, true
	}
	return ModeUnknown, false
}

func (m Mode) guid() syscall.GUID {
	switch m {
	case ModeBestPerformance:
		return guidBestPerformance
	case ModeBestEfficiency:
		return guidBestEfficiency
	}
	return guidBalanced
}

func modeFromGUID(g syscall.GUID) Mode {
	switch g {
	case guidBalanced:
		return ModeBalanced
	case guidBestPerformance:
		return ModeBestPerformance
	case guidBestEfficiency, guidBetterBattery:
		return ModeBestEfficiency
	}
	return ModeUnknown
}

// Source — джерело живлення.
type Source int

// Можливі джерела живлення.
const (
	SourceUnknown Source = iota
	SourceAC
	SourceDC
)

// UkName повертає українську назву джерела живлення.
func (s Source) UkName() string {
	switch s {
	case SourceAC:
		return "від мережі (AC)"
	case SourceDC:
		return "від батареї (DC)"
	}
	return "не вдалося визначити"
}

// Status — стан джерела живлення та батареї.
type Status struct {
	Source         Source
	HasBattery     bool
	BatteryKnown   bool
	BatteryPercent int
	Charging       bool
}

// EffectiveSource повертає джерело для бізнес-логіки: пристрій без батареї працює як AC.
func (s Status) EffectiveSource() Source {
	if !s.HasBattery {
		return SourceAC
	}
	if s.Source == SourceUnknown {
		return SourceAC
	}
	return s.Source
}

// State — повний знімок стану, який показує віджет.
type State struct {
	Status
	StatusErr error
	Mode      Mode
	ModeGUID  syscall.GUID
	ModeErr   error
	PlanGUID  syscall.GUID
	PlanName  string
	PlanErr   error
}

// APIError описує помилку системного виклику з кодом повернення.
type APIError struct {
	Op   string
	Code uint32
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: код %d (0x%X)", e.Op, e.Code, e.Code)
}

// ErrAPIUnavailable — механізм Power Mode відсутній у цій версії Windows.
var ErrAPIUnavailable = errors.New("механізм Power Mode (overlay scheme) недоступний у цій версії Windows")

// ErrNotConfirmed — система прийняла запит, але фактичний режим не змінився.
var ErrNotConfirmed = errors.New("фактичний режим після зміни не підтверджено")

// ErrPlanChanged — під час зміни режиму змінився активний Power Plan (порушення ТЗ).
var ErrPlanChanged = errors.New("під час зміни режиму змінився активний Power Plan")

// IsUnsupported повідомляє, чи свідчить помилка про те, що режим не підтримується пристроєм.
func IsUnsupported(err error) bool {
	if errors.Is(err, ErrAPIUnavailable) {
		return true
	}
	var ae *APIError
	if errors.As(err, &ae) {
		// ERROR_INVALID_PARAMETER (87), ERROR_NOT_SUPPORTED (50), ERROR_INVALID_FUNCTION (1).
		return ae.Code == 87 || ae.Code == 50 || ae.Code == 1
	}
	return false
}

// IsAccessDenied повідомляє, чи відмовлено в доступі (код 5) — типово для обмежень політики
// або недостатніх прав облікового запису.
func IsAccessDenied(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Code == 5
}

// OverlayAPIAvailable перевіряє наявність потрібних функцій у powrprof.dll.
func OverlayAPIAvailable() bool {
	return winapi.ProcPowerSetActiveOverlayScheme.Find() == nil &&
		(winapi.ProcPowerGetEffectiveOverlayScheme.Find() == nil ||
			winapi.ProcPowerGetActualOverlayScheme.Find() == nil)
}

// ReadStatus читає джерело живлення та стан батареї.
func ReadStatus() (Status, error) {
	ps, err := winapi.GetPowerStatus()
	if err != nil {
		return Status{Source: SourceUnknown, HasBattery: false}, fmt.Errorf("GetSystemPowerStatus: %w", err)
	}
	st := Status{}
	switch ps.ACLineStatus {
	case 0:
		st.Source = SourceDC
	case 1:
		st.Source = SourceAC
	default:
		st.Source = SourceUnknown
	}
	// BatteryFlag: 128 — батарея відсутня, 255 — стан невідомий, 8 — заряджається.
	switch {
	case ps.BatteryFlag == 255:
		st.HasBattery = true
		st.BatteryKnown = false
	case ps.BatteryFlag&128 != 0:
		st.HasBattery = false
	default:
		st.HasBattery = true
		st.Charging = ps.BatteryFlag&8 != 0
		if ps.BatteryLifePercent <= 100 {
			st.BatteryKnown = true
			st.BatteryPercent = int(ps.BatteryLifePercent)
		}
	}
	return st, nil
}

// ReadMode читає фактичний Power Mode.
func ReadMode() (Mode, syscall.GUID, error) {
	var g syscall.GUID
	proc := winapi.ProcPowerGetEffectiveOverlayScheme
	if proc.Find() != nil {
		proc = winapi.ProcPowerGetActualOverlayScheme
		if proc.Find() != nil {
			return ModeUnknown, g, ErrAPIUnavailable
		}
	}
	r, _, _ := proc.Call(uintptr(unsafe.Pointer(&g)))
	if r != 0 {
		return ModeUnknown, g, &APIError{Op: proc.Name, Code: uint32(r)}
	}
	return modeFromGUID(g), g, nil
}

// ActivePlan читає GUID та назву активного Power Plan (лише для відображення).
func ActivePlan() (syscall.GUID, string, error) {
	var p *syscall.GUID
	r, _, _ := winapi.ProcPowerGetActiveScheme.Call(0, uintptr(unsafe.Pointer(&p)))
	if r != 0 || p == nil {
		return syscall.GUID{}, "", &APIError{Op: "PowerGetActiveScheme", Code: uint32(r)}
	}
	g := *p
	winapi.ProcLocalFree.Call(uintptr(unsafe.Pointer(p)))

	// Перший виклик повертає потрібний розмір буфера.
	var size uint32
	r, _, _ = winapi.ProcPowerReadFriendlyName.Call(0, uintptr(unsafe.Pointer(&g)), 0, 0, 0,
		uintptr(unsafe.Pointer(&size)))
	if r != 0 || size == 0 {
		return g, "", &APIError{Op: "PowerReadFriendlyName", Code: uint32(r)}
	}
	buf := make([]uint16, size/2+1)
	r, _, _ = winapi.ProcPowerReadFriendlyName.Call(0, uintptr(unsafe.Pointer(&g)), 0, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 {
		return g, "", &APIError{Op: "PowerReadFriendlyName", Code: uint32(r)}
	}
	return g, syscall.UTF16ToString(buf), nil
}

// ReadState збирає повний знімок стану. Помилка одного параметра не перериває інші (NFR-08).
func ReadState() State {
	var s State
	s.Status, s.StatusErr = ReadStatus()
	s.Mode, s.ModeGUID, s.ModeErr = ReadMode()
	s.PlanGUID, s.PlanName, s.PlanErr = ActivePlan()
	return s
}

// setOverlay викликає PowerSetActiveOverlayScheme.
func setOverlay(g syscall.GUID) error {
	proc := winapi.ProcPowerSetActiveOverlayScheme
	if proc.Find() != nil {
		return ErrAPIUnavailable
	}
	var r uintptr
	if runtime.GOARCH == "arm64" {
		// На ARM64 структура розміром 16 байт передається за значенням у двох регістрах.
		lo := *(*uint64)(unsafe.Pointer(&g))
		hi := *(*uint64)(unsafe.Add(unsafe.Pointer(&g), 8))
		r, _, _ = proc.Call(uintptr(lo), uintptr(hi))
	} else {
		// На x64 структура GUID (16 байт) за угодою виклику передається
		// як вказівник на копію, тому передаємо адресу.
		r, _, _ = proc.Call(uintptr(unsafe.Pointer(&g)))
	}
	if r != 0 {
		return &APIError{Op: "PowerSetActiveOverlayScheme", Code: uint32(r)}
	}
	return nil
}

// SetMode змінює Power Mode та підтверджує результат повторним читанням стану (FR-07, AC-06).
// Додатково перевіряє, що активний Power Plan залишився незмінним (AC-07).
func SetMode(m Mode, confirmTimeout time.Duration) error {
	if m == ModeUnknown {
		return errors.New("не вказано режим для застосування")
	}
	planBefore, _, planErrBefore := ActivePlan()

	if err := setOverlay(m.guid()); err != nil {
		return err
	}

	// Опитуємо фактичний стан, доки система не підтвердить зміну (цільово до 2 секунд).
	deadline := time.Now().Add(confirmTimeout)
	confirmed := false
	for {
		cur, _, err := ReadMode()
		if err == nil && cur == m {
			confirmed = true
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if planErrBefore == nil {
		planAfter, _, err := ActivePlan()
		if err == nil && planAfter != planBefore {
			return ErrPlanChanged
		}
	}
	if !confirmed {
		return ErrNotConfirmed
	}
	return nil
}

// GUIDString форматує GUID у стандартному вигляді.
func GUIDString(g syscall.GUID) string {
	return fmt.Sprintf("%08x-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x",
		g.Data1, g.Data2, g.Data3, g.Data4[0], g.Data4[1],
		g.Data4[2], g.Data4[3], g.Data4[4], g.Data4[5], g.Data4[6], g.Data4[7])
}

// mustGUID розбирає рядок GUID; використовується лише для вбудованих констант.
func mustGUID(s string) syscall.GUID {
	var g syscall.GUID
	var d4 [8]uint32
	n, err := fmt.Sscanf(s, "%08x-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x",
		&g.Data1, &g.Data2, &g.Data3, &d4[0], &d4[1], &d4[2], &d4[3], &d4[4], &d4[5], &d4[6], &d4[7])
	if err != nil || n != 11 {
		panic("некоректний вбудований GUID: " + s)
	}
	for i := range d4 {
		g.Data4[i] = byte(d4[i])
	}
	return g
}

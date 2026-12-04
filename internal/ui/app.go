//go:build windows

// Пакет ui реалізує фоновий застосунок із піктограмою в системній області (System Tray):
// компактне меню стану та вибору режиму, контекстне меню, сповіщення та обробку
// системних подій (AC/DC, сон/пробудження, перезапуск Провідника Windows).
package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/vgrebenetsky/powermode-tray/internal/config"
	"github.com/vgrebenetsky/powermode-tray/internal/i18n"
	"github.com/vgrebenetsky/powermode-tray/internal/logging"
	"github.com/vgrebenetsky/powermode-tray/internal/power"
	"github.com/vgrebenetsky/powermode-tray/internal/service"
	"github.com/vgrebenetsky/powermode-tray/internal/winapi"
)

// Ідентифікатори таймерів.
const (
	timerRefresh   = 1 // періодична перевірка стану (зміни з параметрів Windows тощо)
	timerIconRetry = 2 // повторна спроба додати піктограму, якщо Провідник ще не готовий
)

// Інтервали таймерів.
const (
	refreshInterval   = 15 * time.Second
	iconRetryInterval = 3 * time.Second
	// ConfirmTimeout — час очікування підтвердження зміни режиму (NFR-02: до 2 секунд).
	ConfirmTimeout    = 2 * time.Second
)

// Повідомлення від піктограми в системній області.
const trayCallbackMsg = winapi.WM_APP + 1

// Ідентифікатори команд меню.
const (
	cmdNone = iota
	cmdInfo
	cmdHeader
	cmdOpenSettings
	cmdHelp
	cmdSupport
	cmdAbout
	cmdRefresh
	cmdLangAuto
	cmdLangUk
	cmdLangEn
	cmdExit
	cmdModeBase = 100 // 100, 101, 102 — режими в порядку power.AllModes
)

// Options — параметри запуску застосунку.
type Options struct {
	Version   string
	Publisher string
	Log       *logging.Logger
}

// App — стан застосунку.
type App struct {
	opts Options
	log  *logging.Logger

	hwnd              syscall.Handle
	taskbarCreatedMsg uint32

	cfg         config.Config
	cfgSummary  string
	cfgWarnings string
	tr          *i18n.Translator
	localesDir  string

	state       power.State
	stateReady  bool
	lastSource  power.Source
	lastErrText string

	icon      syscall.Handle
	iconKey   string
	iconAdded bool

	unsupported   map[power.Mode]bool
	busy          bool
	lastMenuClose time.Time
}

// current — єдиний екземпляр застосунку для віконної процедури.
var current *App

// Run запускає застосунок і цикл обробки повідомлень. Повертає код завершення.
func Run(opts Options) int {
	// Усі виклики вікон мають виконуватися в одному потоці ОС.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Підтримка високої роздільної здатності (Per-Monitor v2). Помилка не критична.
	if winapi.ProcSetProcessDpiAwarenessContext.Find() == nil {
		winapi.ProcSetProcessDpiAwarenessContext.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
	}

	a := &App{
		opts:        opts,
		log:         opts.Log,
		unsupported: map[power.Mode]bool{},
	}
	if exe, err := os.Executable(); err == nil {
		a.localesDir = filepath.Join(filepath.Dir(exe), "locales")
	}
	current = a

	a.reloadConfig()
	a.log.Info("Механізм Power Mode (overlay scheme) доступний: %s", yesNo(power.OverlayAPIAvailable()))

	if err := a.createWindow(); err != nil {
		a.log.Error("Не вдалося створити службове вікно: %v", err)
		return 1
	}

	a.refresh("запуск")
	a.addIcon()
	winapi.ProcSetTimer.Call(uintptr(a.hwnd), timerRefresh, uintptr(refreshInterval/time.Millisecond), 0)

	var msg winapi.Msg
	for {
		r, _, _ := winapi.ProcGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		winapi.ProcTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		winapi.ProcDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	a.log.Info("Застосунок завершує роботу")
	return 0
}

// createWindow створює приховане вікно верхнього рівня. Саме такі вікна отримують
// широкомовні повідомлення WM_POWERBROADCAST і TaskbarCreated.
func (a *App) createWindow() error {
	hInst, _, _ := winapi.ProcGetModuleHandleW.Call(0)
	className := winapi.Str("PowerModeSwitch.Window")
	wc := winapi.WndClassEx{
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     syscall.Handle(hInst),
		LpszClassName: className,
	}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if r, _, err := winapi.ProcRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("RegisterClassExW: %v", err)
	}
	h, _, err := winapi.ProcCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(winapi.Str("Power Mode Switch"))), 0, 0, 0, 0, 0, 0, 0, hInst, 0)
	if h == 0 {
		return fmt.Errorf("CreateWindowExW: %v", err)
	}
	a.hwnd = syscall.Handle(h)
	m, _, _ := winapi.ProcRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(winapi.Str("TaskbarCreated"))))
	a.taskbarCreatedMsg = uint32(m)
	return nil
}

// wndProc — віконна процедура службового вікна.
func wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	a := current
	if a == nil {
		r, _, _ := winapi.ProcDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return r
	}
	m := uint32(msg)

	// Перезапуск Провідника Windows: піктограму потрібно додати повторно (NFR-03).
	if a.taskbarCreatedMsg != 0 && m == a.taskbarCreatedMsg {
		a.log.Info("Провідник Windows перезапущено, відновлюємо піктограму")
		a.iconAdded = false
		a.iconKey = ""
		a.updateIcon()
		a.addIcon()
		return 0
	}

	switch m {
	case trayCallbackMsg:
		a.onTray(wParam, lParam)
		return 0
	case winapi.WM_POWERBROADCAST:
		a.onPowerBroadcast(wParam)
		return 1
	case winapi.WM_TIMER:
		switch wParam {
		case timerRefresh:
			a.refresh("")
		case timerIconRetry:
			a.addIcon()
		}
		return 0
	case winapi.WM_QUERYENDSESSION:
		return 1
	case winapi.WM_ENDSESSION:
		if wParam != 0 {
			a.log.Info("Завершення сеансу Windows")
			a.removeIcon()
		}
		return 0
	case winapi.WM_CLOSE:
		winapi.ProcDestroyWindow.Call(hwnd)
		return 0
	case winapi.WM_DESTROY:
		a.removeIcon()
		winapi.ProcPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := winapi.ProcDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

// onPowerBroadcast обробляє події живлення без перезапуску застосунку (FR-09, AC-08, AC-09).
func (a *App) onPowerBroadcast(event uintptr) {
	switch event {
	case winapi.PBT_APMPOWERSTATUSCHANGE:
		a.refresh("зміна стану живлення")
	case winapi.PBT_APMSUSPEND:
		a.log.Info("Система переходить у режим сну")
	case winapi.PBT_APMRESUMEAUTOMATIC, winapi.PBT_APMRESUMESUSPEND:
		a.log.Info("Система вийшла з режиму сну, перечитуємо стан")
		a.refresh("пробудження")
	}
}

// reloadConfig перечитує конфігурацію; зміни застосовуються без перезапуску.
func (a *App) reloadConfig() {
	cfg := config.Load()
	a.cfg = cfg
	a.log.SetLevel(logging.ParseLevel(cfg.LogLevel))

	summary := strings.Join(cfg.Describe(), "; ")
	if summary != a.cfgSummary {
		a.cfgSummary = summary
		a.log.Info("Ефективна конфігурація: %s", summary)
	}
	warnings := strings.Join(cfg.Warnings, "; ")
	if warnings != a.cfgWarnings {
		a.cfgWarnings = warnings
		for _, w := range cfg.Warnings {
			a.log.Warning("Конфігурація: %s", w)
		}
	}

	lang := ResolveLanguage(cfg.Language)
	if a.tr == nil || a.tr.Lang() != lang {
		a.tr = i18n.New(lang, a.localesDir)
		for _, w := range a.tr.Warnings {
			a.log.Warning("Локалізація: %s", w)
		}
		a.log.Info("Мова інтерфейсу: %s", langName(lang))
		a.iconKey = "" // оновити підказку новою мовою
	}
}

// ResolveLanguage визначає мову інтерфейсу з урахуванням параметра «auto».
func ResolveLanguage(setting string) string {
	switch setting {
	case i18n.English:
		return i18n.English
	case i18n.Ukrainian:
		return i18n.Ukrainian
	}
	// Автоматично: англійська лише для англомовного інтерфейсу Windows, інакше українська.
	if winapi.UserUILanguage()&0x3FF == 0x09 {
		return i18n.English
	}
	return i18n.Ukrainian
}

// refresh перечитує системний стан і реагує на зміни.
func (a *App) refresh(reason string) {
	a.reloadConfig()
	prev := a.state
	st := power.ReadState()
	a.state = st

	// Помилки читання журналюються лише при зміні, щоб не переповнювати журнал.
	errText := errString("джерело живлення", st.StatusErr) + errString("режим", st.ModeErr) +
		errString("план живлення", st.PlanErr)
	if errText != a.lastErrText {
		a.lastErrText = errText
		if errText != "" {
			a.log.Error("Помилки читання стану:%s", errText)
		}
	}
	if reason != "" {
		a.log.Debug("Оновлення стану (%s)", reason)
	}
	if st.ModeErr == nil && st.Mode == power.ModeUnknown {
		a.log.Warning("Невідомий Power Mode, GUID %s", power.GUIDString(st.ModeGUID))
	}

	src := st.EffectiveSource()
	if !a.stateReady {
		a.stateReady = true
		a.lastSource = src
		a.log.Info("Початковий стан: живлення %s, батарея %s, режим «%s», план «%s»",
			st.Source.UkName(), batteryUk(st.Status), st.Mode.UkName(), st.PlanName)
	} else {
		if st.Mode != prev.Mode {
			a.log.Info("Режим змінено: «%s» → «%s»", prev.Mode.UkName(), st.Mode.UkName())
		}
		if prev.PlanGUID != st.PlanGUID && st.PlanErr == nil && prev.PlanErr == nil {
			a.log.Info("Активний Power Plan змінено поза застосунком: «%s» → «%s»", prev.PlanName, st.PlanName)
		}
		if src != a.lastSource {
			a.log.Info("Змінено джерело живлення: %s → %s", a.lastSource.UkName(), src.UkName())
			a.lastSource = src
			if src == power.SourceAC {
				a.onACConnected()
			}
		}
	}
	a.updateIcon()
}

// onACConnected виконує корпоративну логіку при підключенні до мережі (FR-10, FR-12).
func (a *App) onACConnected() {
	if a.cfg.ForceBestPerformanceOnAC {
		target := power.ModeBestPerformance
		if a.state.Mode == target {
			return
		}
		a.log.Info("Діє політика ForceBestPerformanceOnAC, застосовуємо «%s»", target.UkName())
		if a.applyMode(target, "політика ForceBestPerformanceOnAC", false) {
			a.notify(a.tr.T("notify.ac_title"), a.tr.T("notify.ac_forced", a.modeName(target)), winapi.NIIF_INFO)
		}
		return
	}
	rec := a.cfg.RecommendedACMode
	if a.state.Mode != rec && a.state.Mode != power.ModeUnknown {
		a.log.Info("Показано рекомендацію для роботи від мережі: «%s»", rec.UkName())
		a.notify(a.tr.T("notify.ac_title"), a.tr.T("notify.ac_recommend", a.modeName(rec)), winapi.NIIF_INFO)
	}
}

// changeAllowed повідомляє, чи дозволяє політика ручну зміну режиму для поточного джерела.
func (a *App) changeAllowed() bool {
	if a.state.EffectiveSource() == power.SourceAC {
		return a.cfg.AllowUserChangeOnAC
	}
	return a.cfg.AllowUserChangeOnBattery
}

// applyMode змінює режим і підтверджує фактичний стан. interactive — дія користувача:
// у разі помилки показується зрозуміле повідомлення з кнопкою повтору (FR-08).
func (a *App) applyMode(m power.Mode, initiator string, interactive bool) bool {
	if a.busy {
		// Повторні кліки під час застосування блокуються (розділ 6.2 ТЗ).
		return false
	}
	if !power.OverlayAPIAvailable() {
		a.log.Error("Неможливо змінити режим: %v", power.ErrAPIUnavailable)
		if interactive {
			a.message(a.tr.T("api.unavailable"), winapi.MB_ICONWARNING)
		}
		return false
	}
	if interactive && !a.changeAllowed() {
		a.log.Warning("Спробу змінити режим на «%s» відхилено: заборонено політикою", m.UkName())
		a.message(a.tr.T("err.policy"), winapi.MB_ICONINFORMATION)
		return false
	}

	a.busy = true
	defer func() { a.busy = false }()

	for {
		a.log.Info("Спроба змінити режим: «%s» → «%s» (ініціатор: %s)", a.state.Mode.UkName(), m.UkName(), initiator)
		winapi.SetCursorWait(true)
		start := time.Now()
		viaService, err := service.SetMode(m, ConfirmTimeout)
		elapsed := time.Since(start).Milliseconds()
		winapi.SetCursorWait(false)
		a.refresh("")
		how := "напряму"
		if viaService {
			how = "через службу"
		}

		if err == nil {
			delete(a.unsupported, m)
			a.log.Info("Режим «%s» застосовано (%s) та підтверджено повторним читанням за %d мс", m.UkName(), how, elapsed)
			return true
		}
		a.log.Error("Не вдалося змінити режим на «%s» (%s) за %d мс: %v", m.UkName(), how, elapsed, err)
		if errors.Is(err, power.ErrPlanChanged) {
			a.log.Error("УВАГА: під час зміни режиму змінився активний Power Plan, необхідна перевірка")
		}
		if errors.Is(err, service.ErrPolicy) {
			if interactive {
				a.message(a.tr.T("err.policy"), winapi.MB_ICONINFORMATION)
			}
			return false
		}
		if !viaService && power.IsAccessDenied(err) {
			a.log.Warning("Відмовлено в доступі. Стан служби: %s", service.QueryState().UkName())
			if interactive {
				a.message(a.tr.T("err.access"), winapi.MB_ICONWARNING)
			}
			return false
		}
		if power.IsUnsupported(err) {
			a.unsupported[m] = true
			a.log.Warning("Режим «%s» позначено як недоступний на цьому пристрої до перезапуску", m.UkName())
			if interactive {
				a.message(a.tr.T("err.unsupported", a.modeName(m)), winapi.MB_ICONWARNING)
			}
			return false
		}
		if !interactive {
			return false
		}
		if a.messageRetry(a.tr.T("err.apply")) != winapi.IDRETRY {
			return false
		}
		a.log.Info("Користувач обрав повторну спробу")
	}
}

// modeName повертає локалізовану назву режиму.
func (a *App) modeName(m power.Mode) string {
	return a.tr.T("mode." + m.Key())
}

// sourceName повертає локалізовану назву джерела живлення.
func (a *App) sourceName(st power.State) string {
	if !st.HasBattery || st.Source == power.SourceAC {
		return a.tr.T("power.ac")
	}
	if st.Source == power.SourceDC {
		return a.tr.T("power.dc")
	}
	return a.tr.T("power.unknown")
}

// batteryLine повертає рядок стану батареї або порожній рядок, якщо поле приховане (FR-04).
func (a *App) batteryLine(st power.State) string {
	if !a.cfg.ShowBatteryLevel {
		return ""
	}
	if !st.HasBattery {
		if a.cfg.HideMissingBattery {
			return ""
		}
		return a.tr.T("battery.absent")
	}
	if !st.BatteryKnown {
		return a.tr.T("battery.unknown")
	}
	if st.Charging {
		return a.tr.T("battery.line_charging", st.BatteryPercent)
	}
	return a.tr.T("battery.line", st.BatteryPercent)
}

// message показує інформаційне повідомлення.
func (a *App) message(text string, icon uint32) {
	winapi.MessageBox(a.hwnd, text, a.tr.T("app.name"), icon|winapi.MB_SETFOREGROUND|winapi.MB_TOPMOST)
}

// messageRetry показує повідомлення про помилку з кнопками «Повторити» та «Скасувати».
func (a *App) messageRetry(text string) int {
	return winapi.MessageBox(a.hwnd, text, a.tr.T("app.name"),
		winapi.MB_RETRYCANCEL|winapi.MB_ICONWARNING|winapi.MB_SETFOREGROUND|winapi.MB_TOPMOST)
}

// openSupport відкриває корпоративне посилання на підтримку. Дозволені лише
// протоколи https, http та mailto, щоб параметр не міг запустити довільну програму.
func (a *App) openSupport() {
	u := strings.TrimSpace(a.cfg.SupportUrl)
	lower := strings.ToLower(u)
	if u == "" || !(strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "mailto:")) {
		if u != "" {
			a.log.Warning("SupportUrl має недозволений формат і не буде відкрито")
		}
		a.message(a.tr.T("err.support_missing"), winapi.MB_ICONINFORMATION)
		return
	}
	if !winapi.ShellOpen(u) {
		a.log.Error("Не вдалося відкрити посилання на підтримку")
		a.message(a.tr.T("err.support_missing"), winapi.MB_ICONINFORMATION)
	}
}

func errString(what string, err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf(" %s: %v;", what, err)
}

func yesNo(v bool) string {
	if v {
		return "так"
	}
	return "ні"
}

func langName(lang string) string {
	if lang == i18n.English {
		return "англійська"
	}
	return "українська"
}

// batteryUk повертає опис батареї українською для журналу.
func batteryUk(s power.Status) string {
	switch {
	case !s.HasBattery:
		return "відсутня"
	case !s.BatteryKnown:
		return "дані недоступні"
	case s.Charging:
		return fmt.Sprintf("%d%% (заряджається)", s.BatteryPercent)
	}
	return fmt.Sprintf("%d%%", s.BatteryPercent)
}

//go:build windows

// Power Mode Tray — корпоративний віджет керування режимами енергоспоживання Windows 11.
//
// Без параметрів запускається фоновий застосунок із піктограмою в системній області.
// З параметрами працює як консольна утиліта діагностики (для Service Desk та Gate 0 / PoC).
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"github.com/vgrebenetsky/powermode-tray/internal/config"
	"github.com/vgrebenetsky/powermode-tray/internal/logging"
	"github.com/vgrebenetsky/powermode-tray/internal/power"
	"github.com/vgrebenetsky/powermode-tray/internal/ui"
	"github.com/vgrebenetsky/powermode-tray/internal/winapi"
)

// Версія та видавець. Під час збірки версію можна задати через
// -ldflags "-X main.Version=1.0.1" (Semantic Versioning, NFR-06).
var (
	Version   = "1.0.0"
	Publisher = "MODUS X"
)

// Коди завершення консольних команд.
const (
	exitOK          = 0
	exitError       = 1
	exitUsage       = 2
	exitPolicy      = 3
	exitUnsupported = 4
)

// Службові назви.
const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "PowerModeTray"
	mutexName    = `Local\PowerModeTray.SingleInstance`
)

func main() {
	os.Exit(run())
}

func run() int {
	cfg := config.Load()
	log := logging.New(logging.DefaultDir(), logging.ParseLevel(cfg.LogLevel))
	defer log.Close()

	if len(os.Args) > 1 {
		return runCLI(os.Args[1:], log)
	}

	// Лише один екземпляр у сеансі користувача (запобігає дублюванню піктограм
	// під час оновлення або повторного запуску). Дескриптор утримується до завершення процесу.
	_, _, err := winapi.ProcCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(winapi.Str(mutexName))))
	if errno, ok := err.(syscall.Errno); ok && errno == winapi.ERROR_ALREADY_EXISTS {
		log.Info("Застосунок уже запущено в цьому сеансі, повторний запуск завершено")
		return exitOK
	}

	log.Info("Запуск Power Mode Tray, версія %s", Version)
	code := ui.Run(ui.Options{Version: Version, Publisher: Publisher, Log: log})
	log.Info("Застосунок завершено з кодом %d", code)
	return code
}

// runCLI виконує консольні команди. Увесь вивід — українською мовою.
func runCLI(args []string, log *logging.Logger) int {
	out := attachConsole()
	switch strings.ToLower(args[0]) {
	case "--status", "-s", "/status":
		return cliStatus(out)
	case "--set", "/set":
		if len(args) < 2 {
			fmt.Fprintln(out, "Помилка: не вказано режим. Приклад: --set balanced")
			return exitUsage
		}
		return cliSet(out, args[1], log)
	case "--autostart", "/autostart":
		if len(args) < 2 {
			fmt.Fprintln(out, "Помилка: вкажіть on або off. Приклад: --autostart on")
			return exitUsage
		}
		return cliAutostart(out, args[1], log)
	case "--version", "-v", "/version":
		fmt.Fprintf(out, "Power Mode Tray %s\nВидавець: %s\n", Version, Publisher)
		return exitOK
	case "--help", "-h", "/?", "/help":
		printUsage(out)
		return exitOK
	}
	fmt.Fprintf(out, "Невідомий параметр: %s\n\n", args[0])
	printUsage(out)
	return exitUsage
}

func printUsage(out io.Writer) {
	fmt.Fprint(out, `Power Mode Tray — керування режимом живлення Windows 11

Використання:
  PowerModeTray.exe                    запуск віджета в системній області
  PowerModeTray.exe --status           показати поточний стан і конфігурацію
  PowerModeTray.exe --set <режим>      змінити режим і перевірити результат
                                       режими: performance, balanced, efficiency
  PowerModeTray.exe --autostart on|off увімкнути або вимкнути автозапуск для користувача
  PowerModeTray.exe --version          показати версію
  PowerModeTray.exe --help             показати цю довідку

Коди завершення: 0 — успіх, 1 — помилка, 2 — неправильні параметри,
3 — заборонено політикою, 4 — режим недоступний на пристрої.
`)
}

// attachConsole підключається до консолі батьківського процесу (cmd, PowerShell),
// оскільки програму зібрано як графічний застосунок. Вивід — у кодуванні UTF-8.
func attachConsole() io.Writer {
	r, _, _ := winapi.ProcAttachConsole.Call(uintptr(winapi.ATTACH_PARENT_PROCESS))
	winapi.ProcSetConsoleOutputCP.Call(winapi.CP_UTF8)
	if r != 0 {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			return f
		}
	}
	return os.Stdout
}

// cliStatus виводить повний стан — використовується для діагностики та PoC (Gate 0).
func cliStatus(out io.Writer) int {
	cfg := config.Load()
	st := power.ReadState()
	fmt.Fprintf(out, "Power Mode Tray, версія %s\n\n", Version)

	if st.StatusErr != nil {
		fmt.Fprintf(out, "Джерело живлення: помилка читання (%v)\n", st.StatusErr)
	} else {
		fmt.Fprintf(out, "Джерело живлення: %s\n", st.Source.UkName())
	}
	switch {
	case !st.HasBattery:
		fmt.Fprintln(out, "Батарея: відсутня")
	case !st.BatteryKnown:
		fmt.Fprintln(out, "Батарея: дані недоступні")
	case st.Charging:
		fmt.Fprintf(out, "Батарея: %d%% (заряджається)\n", st.BatteryPercent)
	default:
		fmt.Fprintf(out, "Батарея: %d%%\n", st.BatteryPercent)
	}
	if st.ModeErr != nil {
		fmt.Fprintf(out, "Power Mode: помилка читання (%v)\n", st.ModeErr)
	} else {
		fmt.Fprintf(out, "Power Mode: %s {%s}\n", st.Mode.UkName(), power.GUIDString(st.ModeGUID))
	}
	if st.PlanErr != nil {
		fmt.Fprintf(out, "Power Plan: помилка читання (%v)\n", st.PlanErr)
	} else {
		fmt.Fprintf(out, "Power Plan: %s {%s}\n", st.PlanName, power.GUIDString(st.PlanGUID))
	}
	avail := "недоступний"
	if power.OverlayAPIAvailable() {
		avail = "доступний"
	}
	lang := "українська"
	if ui.ResolveLanguage(cfg.Language) == "en" {
		lang = "англійська"
	}
	fmt.Fprintf(out, "Механізм зміни Power Mode: %s\n", avail)
	fmt.Fprintf(out, "Мова інтерфейсу: %s\n", lang)
	fmt.Fprintf(out, "Каталог журналів: %s\n\n", logging.DefaultDir())

	fmt.Fprintln(out, "Ефективна конфігурація:")
	for _, line := range cfg.Describe() {
		fmt.Fprintf(out, "  %s\n", line)
	}
	for _, w := range cfg.Warnings {
		fmt.Fprintf(out, "  Попередження: %s\n", w)
	}
	return exitOK
}

// cliSet змінює режим із перевіркою політики та підтвердженням фактичного стану.
func cliSet(out io.Writer, arg string, log *logging.Logger) int {
	m, ok := power.ParseMode(arg)
	if !ok {
		fmt.Fprintf(out, "Помилка: невідомий режим «%s». Допустимі: performance, balanced, efficiency\n", arg)
		return exitUsage
	}
	cfg := config.Load()
	status, _ := power.ReadStatus()
	allowed := cfg.AllowUserChangeOnBattery
	if status.EffectiveSource() == power.SourceAC {
		allowed = cfg.AllowUserChangeOnAC
	}
	if !allowed {
		log.Warning("Командний рядок: зміну режиму на «%s» відхилено політикою", m.UkName())
		fmt.Fprintln(out, "Зміну режиму заборонено політикою організації.")
		return exitPolicy
	}

	log.Info("Командний рядок: спроба змінити режим на «%s»", m.UkName())
	if err := power.SetMode(m, ui.ConfirmTimeout); err != nil {
		log.Error("Командний рядок: не вдалося змінити режим на «%s»: %v", m.UkName(), err)
		if power.IsUnsupported(err) {
			fmt.Fprintf(out, "Режим «%s» недоступний на цьому пристрої (%v).\n", m.UkName(), err)
			return exitUnsupported
		}
		fmt.Fprintf(out, "Не вдалося змінити режим: %v\n", err)
		return exitError
	}
	log.Info("Командний рядок: режим «%s» застосовано та підтверджено", m.UkName())
	fmt.Fprintf(out, "Режим «%s» застосовано та підтверджено повторним читанням.\n", m.UkName())
	if g, name, err := power.ActivePlan(); err == nil {
		fmt.Fprintf(out, "Power Plan не змінився: %s {%s}\n", name, power.GUIDString(g))
	}
	return exitOK
}

// cliAutostart вмикає або вимикає автозапуск для поточного користувача (HKCU\...\Run).
// Для промислового розгортання автозапуск налаштовує інсталяційний пакет.
func cliAutostart(out io.Writer, arg string, log *logging.Logger) int {
	k, code := winapi.RegCreate(winapi.HKEY_CURRENT_USER, runKeyPath)
	if code != 0 {
		fmt.Fprintf(out, "Не вдалося відкрити розділ автозапуску (код %d).\n", code)
		return exitError
	}
	defer k.Close()

	switch strings.ToLower(arg) {
	case "on":
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintf(out, "Не вдалося визначити шлях до програми: %v\n", err)
			return exitError
		}
		if c := k.WriteString(runValueName, `"`+exe+`"`); c != 0 {
			fmt.Fprintf(out, "Не вдалося увімкнути автозапуск (код %d).\n", c)
			return exitError
		}
		log.Info("Автозапуск для користувача увімкнено")
		fmt.Fprintln(out, "Автозапуск увімкнено.")
	case "off":
		if c := k.DeleteValue(runValueName); c != 0 && c != winapi.ERROR_FILE_NOT_FOUND {
			fmt.Fprintf(out, "Не вдалося вимкнути автозапуск (код %d).\n", c)
			return exitError
		}
		log.Info("Автозапуск для користувача вимкнено")
		fmt.Fprintln(out, "Автозапуск вимкнено.")
	default:
		fmt.Fprintln(out, "Помилка: вкажіть on або off.")
		return exitUsage
	}
	return exitOK
}

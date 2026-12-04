//go:build windows

// Power Mode Switch — корпоративний віджет керування режимами енергоспоживання Windows 11.
//
// Режими запуску одного й того самого файлу:
//   - без параметрів — піктограма в системній області (у сеансі користувача);
//   - --service — служба Windows від імені SYSTEM, яка змінює режим за запитом
//     піктограми, щоб користувачі без прав адміністратора могли керувати режимом;
//   - інші параметри — консольні команди встановлення та діагностики.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/vgrebenetsky/powermode-tray/internal/config"
	"github.com/vgrebenetsky/powermode-tray/internal/logging"
	"github.com/vgrebenetsky/powermode-tray/internal/power"
	"github.com/vgrebenetsky/powermode-tray/internal/service"
	"github.com/vgrebenetsky/powermode-tray/internal/ui"
	"github.com/vgrebenetsky/powermode-tray/internal/winapi"
)

// Версія та видавець. Під час збірки версію можна задати через
// -ldflags "-X main.Version=1.0.1" (Semantic Versioning, NFR-06).
var (
	Version   = "1.1.0"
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
	runValueName = service.RunValueName
	mutexName    = `Local\PowerModeSwitch.SingleInstance`
)

func main() {
	os.Exit(run())
}

func run() int {
	cfg := config.Load()
	if len(os.Args) > 1 && strings.EqualFold(os.Args[1], "--service") {
		return runService(cfg.LogLevel)
	}

	log := logging.New(logging.DefaultDir(), logging.ParseLevel(cfg.LogLevel))
	defer log.Close()
	if len(os.Args) > 1 {
		return runCLI(os.Args[1:], log)
	}

	// Якщо програму зібрано як консольну, ховаємо чорне вікно консолі.
	winapi.HideOwnConsole()

	// Лише один екземпляр у сеансі користувача (запобігає дублюванню піктограм
	// під час оновлення або повторного запуску). Дескриптор утримується до завершення процесу.
	_, _, err := winapi.ProcCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(winapi.Str(mutexName))))
	if errno, ok := err.(syscall.Errno); ok && errno == winapi.ERROR_ALREADY_EXISTS {
		log.Info("Застосунок уже запущено в цьому сеансі, повторний запуск завершено")
		return exitOK
	}

	log.Info("Запуск Power Mode Switch, версія %s", Version)
	code := ui.Run(ui.Options{Version: Version, Publisher: Publisher, Log: log})
	log.Info("Застосунок завершено з кодом %d", code)
	return code
}

// runService запускає службу Windows. Журнал служби ведеться в каталозі програми
// (Program Files\...\Logs), куди звичайні користувачі не можуть записувати.
func runService(level string) int {
	dir := logging.DefaultDir()
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Join(filepath.Dir(exe), "Logs")
	}
	log := logging.New(dir, logging.ParseLevel(level))
	defer log.Close()
	log.Info("Запуск служби Power Mode Switch, версія %s", Version)
	if err := service.RunService(log, ui.ConfirmTimeout); err != nil {
		if errors.Is(err, service.ErrNotService) {
			out := attachConsole()
			fmt.Fprintln(out, "Параметр --service використовується лише службою Windows. Для встановлення служби виконайте --install від імені адміністратора.")
			return exitUsage
		}
		log.Error("Служба завершилася з помилкою: %v", err)
		return exitError
	}
	return exitOK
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
	case "--install", "/install":
		return cliInstall(out, log)
	case "--uninstall", "/uninstall":
		return cliUninstall(out, log)
	case "--autostart", "/autostart":
		if len(args) < 2 {
			fmt.Fprintln(out, "Помилка: вкажіть on або off. Приклад: --autostart on")
			return exitUsage
		}
		return cliAutostart(out, args[1], log)
	case "--version", "-v", "/version":
		fmt.Fprintf(out, "Power Mode Switch %s\nВидавець: %s\n", Version, Publisher)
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
	fmt.Fprint(out, `Power Mode Switch — керування режимом живлення Windows 11

Використання:
  PowerModeSwitch.exe                    запуск віджета в системній області
  PowerModeSwitch.exe --status           показати поточний стан і конфігурацію
  PowerModeSwitch.exe --set <режим>      змінити режим і перевірити результат
                                       режими: performance, balanced, efficiency
  PowerModeSwitch.exe --install          встановити службу та автозапуск для всіх користувачів
                                         (від імені адміністратора, файл має бути в Program Files)
  PowerModeSwitch.exe --uninstall        видалити службу та автозапуск
  PowerModeSwitch.exe --autostart on|off увімкнути або вимкнути автозапуск лише для себе
  PowerModeSwitch.exe --version          показати версію
  PowerModeSwitch.exe --help             показати цю довідку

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
	fmt.Fprintf(out, "Power Mode Switch, версія %s\n\n", Version)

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
	fmt.Fprintf(out, "Служба %s: %s\n", service.Name, service.QueryState().UkName())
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
	viaService, err := service.SetMode(m, ui.ConfirmTimeout)
	how := "напряму"
	if viaService {
		how = "через службу"
	}
	if err != nil {
		log.Error("Командний рядок: не вдалося змінити режим на «%s» (%s): %v", m.UkName(), how, err)
		if errors.Is(err, service.ErrPolicy) {
			fmt.Fprintln(out, "Зміну режиму заборонено політикою організації.")
			return exitPolicy
		}
		if !viaService && power.IsAccessDenied(err) {
			fmt.Fprintln(out, "Відмовлено в доступі. Встановіть службу командою --install (від імені адміністратора).")
			return exitError
		}
		if power.IsUnsupported(err) {
			fmt.Fprintf(out, "Режим «%s» недоступний на цьому пристрої (%v).\n", m.UkName(), err)
			return exitUnsupported
		}
		fmt.Fprintf(out, "Не вдалося змінити режим: %v\n", err)
		return exitError
	}
	log.Info("Командний рядок: режим «%s» застосовано (%s) та підтверджено", m.UkName(), how)
	fmt.Fprintf(out, "Режим «%s» застосовано (%s) та підтверджено повторним читанням.\n", m.UkName(), how)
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

// cliInstall встановлює службу та автозапуск піктограми для всіх користувачів.
func cliInstall(out io.Writer, log *logging.Logger) int {
	if err := service.Install(); err != nil {
		log.Error("Встановлення служби: %v", err)
		fmt.Fprintf(out, "Не вдалося встановити службу: %v\n", err)
		return exitError
	}
	log.Info("Службу %s встановлено та запущено, автозапуск для всіх користувачів налаштовано", service.Name)
	fmt.Fprintf(out, "Службу %s встановлено та запущено.\nПіктограма запускатиметься автоматично після входу кожного користувача.\n", service.Name)
	return exitOK
}

// cliUninstall видаляє службу та автозапуск.
func cliUninstall(out io.Writer, log *logging.Logger) int {
	if err := service.Uninstall(); err != nil {
		log.Error("Видалення служби: %v", err)
		fmt.Fprintf(out, "Не вдалося видалити службу: %v\n", err)
		return exitError
	}
	log.Info("Службу %s та автозапуск видалено", service.Name)
	fmt.Fprintln(out, "Службу та автозапуск видалено.")
	return exitOK
}

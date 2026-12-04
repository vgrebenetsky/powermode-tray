//go:build windows

// Пакет service реалізує службу Windows, яка працює від імені SYSTEM і змінює
// Power Mode за запитом піктограми в сеансі користувача. Це дозволяє звичайним
// користувачам без прав адміністратора змінювати режим навіть тоді, коли
// пряма зміна з їхнього облікового запису заборонена (помилка «Відмовлено в доступі»).
//
// Обмін даними — через локальний іменований канал із простим текстовим протоколом:
//
//	запит:   SET <BestPerformance|Balanced|BestPowerEfficiency>\n
//	відповідь: OK\n  або  ERR <тип> <код>\n
//
// Служба сама перевіряє корпоративні політики, тому обійти їх, надіславши
// запит напряму, неможливо.
package service

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vgrebenetsky/powermode-tray/internal/power"
)

// Службові назви.
const (
	Name        = "PowerModeSwitchSvc"
	DisplayName = "Power Mode Switch Service"
	Description = "Змінює режим живлення Windows 11 (Power Mode) за запитом користувача без прав адміністратора. План живлення не змінюється."
	PipeName    = `\\.\pipe\PowerModeSwitch`
)

// Помилки, які повертає клієнт служби.
var (
	// ErrUnavailable — служба не встановлена або не запущена.
	ErrUnavailable = errors.New("служба Power Mode Switch недоступна")
	// ErrPolicy — зміну заборонено корпоративною політикою.
	ErrPolicy = errors.New("зміну режиму заборонено політикою організації")
	// ErrTimeout — служба не відповіла вчасно.
	ErrTimeout = errors.New("служба не відповіла вчасно")
)

const requestTimeout = 10 * time.Second

// encodeError перетворює помилку на рядок відповіді протоколу.
func encodeError(err error) string {
	var ae *power.APIError
	switch {
	case err == nil:
		return "OK"
	case errors.Is(err, ErrPolicy):
		return "ERR policy 0"
	case errors.Is(err, power.ErrNotConfirmed):
		return "ERR notconfirmed 0"
	case errors.Is(err, power.ErrPlanChanged):
		return "ERR planchanged 0"
	case errors.Is(err, power.ErrAPIUnavailable):
		return "ERR noapi 0"
	case errors.As(err, &ae):
		return fmt.Sprintf("ERR api %d", ae.Code)
	}
	return "ERR other 0"
}

// decodeResponse перетворює рядок відповіді служби на помилку.
func decodeResponse(line string) error {
	f := strings.Fields(line)
	if len(f) == 0 {
		return errors.New("порожня відповідь служби")
	}
	if f[0] == "OK" {
		return nil
	}
	if f[0] != "ERR" || len(f) < 3 {
		return fmt.Errorf("некоректна відповідь служби: %q", line)
	}
	code, _ := strconv.ParseUint(f[2], 10, 32)
	switch f[1] {
	case "policy":
		return ErrPolicy
	case "notconfirmed":
		return power.ErrNotConfirmed
	case "planchanged":
		return power.ErrPlanChanged
	case "noapi":
		return power.ErrAPIUnavailable
	case "api":
		return &power.APIError{Op: "служба: PowerSetActiveOverlayScheme", Code: uint32(code)}
	case "bad":
		return errors.New("служба відхилила некоректний запит")
	}
	return errors.New("служба повідомила про невідому помилку")
}

// openPipe відкриває канал служби лише з правами читання та запису даних
// (GENERIC_WRITE містить право створення екземпляра каналу, якого користувачі не мають).
func openPipe() (*os.File, error) {
	const fileWriteData = 0x2
	path, err := syscall.UTF16PtrFromString(PipeName)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ|fileWriteData, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), PipeName), nil
}

// requestViaService надсилає службі запит на зміну режиму.
func requestViaService(m power.Mode) error {
	f, err := openPipe()
	if err != nil {
		return ErrUnavailable
	}
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		if _, err := io.WriteString(f, "SET "+m.Key()+"\n"); err != nil {
			ch <- result{err: err}
			return
		}
		line, err := bufio.NewReader(io.LimitReader(f, 256)).ReadString('\n')
		if err != nil && line == "" {
			ch <- result{err: err}
			return
		}
		ch <- result{line: strings.TrimSpace(line)}
	}()
	select {
	case r := <-ch:
		f.Close()
		if r.err != nil {
			return fmt.Errorf("обмін зі службою: %w", r.err)
		}
		return decodeResponse(r.line)
	case <-time.After(requestTimeout):
		f.Close()
		return ErrTimeout
	}
}

// SetMode змінює режим: спочатку через службу (якщо вона працює), інакше напряму
// від імені поточного користувача. Другий результат — ознака використання служби.
func SetMode(m power.Mode, confirmTimeout time.Duration) (bool, error) {
	err := requestViaService(m)
	if !errors.Is(err, ErrUnavailable) {
		return true, err
	}
	return false, power.SetMode(m, confirmTimeout)
}

//go:build windows

package ui

import (
	"fmt"
	"time"
	"unsafe"

	"github.com/vgrebenetsky/powermode-tray/internal/config"
	"github.com/vgrebenetsky/powermode-tray/internal/i18n"
	"github.com/vgrebenetsky/powermode-tray/internal/power"
	"github.com/vgrebenetsky/powermode-tray/internal/winapi"
)

// baseNID повертає заготовку структури NOTIFYICONDATA для нашої піктограми.
func (a *App) baseNID() winapi.NotifyIconData {
	var nid winapi.NotifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.hwnd
	nid.UID = 1
	return nid
}

func shellNotify(op uintptr, nid *winapi.NotifyIconData) bool {
	r, _, _ := winapi.ProcShellNotifyIconW.Call(op, uintptr(unsafe.Pointer(nid)))
	return r != 0
}

// tooltip формує підказку піктограми.
func (a *App) tooltip() string {
	return a.tr.T("app.name") + "\n" + a.tr.T("tip.state", a.modeName(a.state.Mode), a.sourceName(a.state))
}

// addIcon додає піктограму в системну область. Якщо Провідник ще не готовий
// (наприклад, одразу після входу в систему), спроба повторюється за таймером.
func (a *App) addIcon() {
	if a.iconAdded {
		return
	}
	if a.icon == 0 {
		a.updateIcon()
	}
	nid := a.baseNID()
	nid.UFlags = winapi.NIF_MESSAGE | winapi.NIF_ICON | winapi.NIF_TIP | winapi.NIF_SHOWTIP
	nid.UCallbackMessage = trayCallbackMsg
	nid.HIcon = a.icon
	winapi.CopyToUTF16(nid.SzTip[:], a.tooltip())
	if !shellNotify(winapi.NIM_ADD, &nid) {
		// Можливо, піктограма залишилася після збою Провідника — видаляємо й пробуємо ще раз.
		shellNotify(winapi.NIM_DELETE, &nid)
		if !shellNotify(winapi.NIM_ADD, &nid) {
			a.log.Warning("Не вдалося додати піктограму в системну область, повтор через %v", iconRetryInterval)
			winapi.ProcSetTimer.Call(uintptr(a.hwnd), timerIconRetry, uintptr(iconRetryInterval/time.Millisecond), 0)
			return
		}
	}
	nid.UVersion = winapi.NOTIFYICON_VERSION_4
	shellNotify(winapi.NIM_SETVERSION, &nid)
	a.iconAdded = true
	winapi.ProcKillTimer.Call(uintptr(a.hwnd), timerIconRetry)
	a.log.Info("Піктограму додано в системну область")
}

// removeIcon прибирає піктограму з системної області.
func (a *App) removeIcon() {
	if !a.iconAdded {
		return
	}
	nid := a.baseNID()
	shellNotify(winapi.NIM_DELETE, &nid)
	a.iconAdded = false
}

// updateIcon перемальовує піктограму та підказку відповідно до поточного стану.
func (a *App) updateIcon() {
	ac := a.state.EffectiveSource() == power.SourceAC
	key := fmt.Sprintf("%d|%v|%s", a.state.Mode, ac, a.tooltip())
	if key == a.iconKey && a.icon != 0 {
		return
	}
	size, _, _ := winapi.ProcGetSystemMetrics.Call(winapi.SM_CXSMICON)
	h, err := createIcon(int(size), a.state.Mode, ac)
	if err != nil || h == 0 {
		a.log.Error("Не вдалося створити піктограму: %v", err)
		return
	}
	old := a.icon
	a.icon = h
	a.iconKey = key
	if a.iconAdded {
		nid := a.baseNID()
		nid.UFlags = winapi.NIF_ICON | winapi.NIF_TIP | winapi.NIF_SHOWTIP
		nid.HIcon = a.icon
		winapi.CopyToUTF16(nid.SzTip[:], a.tooltip())
		if !shellNotify(winapi.NIM_MODIFY, &nid) {
			a.log.Warning("Не вдалося оновити піктограму в системній області")
		}
	}
	if old != 0 {
		winapi.ProcDestroyIcon.Call(uintptr(old))
	}
}

// notify показує коротке системне сповіщення біля піктограми.
func (a *App) notify(title, text string, flags uint32) {
	if !a.iconAdded {
		return
	}
	nid := a.baseNID()
	nid.UFlags = winapi.NIF_INFO
	nid.DwInfoFlags = flags | winapi.NIIF_NOSOUND
	winapi.CopyToUTF16(nid.SzInfoTitle[:], title)
	winapi.CopyToUTF16(nid.SzInfo[:], text)
	shellNotify(winapi.NIM_MODIFY, &nid)
}

// onTray обробляє події піктограми. Підтримується миша та клавіатура (NFR-05):
// NIN_SELECT — клік лівою кнопкою, NIN_KEYSELECT — Enter/пробіл,
// WM_CONTEXTMENU — права кнопка або Shift+F10.
func (a *App) onTray(wParam, lParam uintptr) {
	event := uint32(winapi.LoWord(lParam))
	x, y := winapi.GetXParam(wParam), winapi.GetYParam(wParam)
	switch event {
	case winapi.NIN_SELECT, winapi.NIN_KEYSELECT:
		// Windows інколи надсилає NIN_KEYSELECT двічі — ігноруємо дубль одразу після закриття меню.
		if time.Since(a.lastMenuClose) < 300*time.Millisecond {
			return
		}
		a.showMainMenu(x, y)
	case winapi.WM_CONTEXTMENU:
		a.showContextMenu(x, y)
	}
}

// appendItem додає пункт меню.
func appendItem(menu uintptr, flags uint32, id uintptr, text string) {
	winapi.ProcAppendMenuW.Call(menu, uintptr(flags), id, uintptr(unsafe.Pointer(winapi.Str(text))))
}

func appendSeparator(menu uintptr) {
	winapi.ProcAppendMenuW.Call(menu, winapi.MF_SEPARATOR, 0, 0)
}

// trackMenu показує меню біля піктограми та повертає вибрану команду.
func (a *App) trackMenu(menu uintptr, x, y int32) int {
	if x == 0 && y == 0 {
		var pt winapi.Point
		winapi.ProcGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		x, y = pt.X, pt.Y
	}
	// Без SetForegroundWindow меню не закривається при клацанні поза ним.
	winapi.ProcSetForegroundWindow.Call(uintptr(a.hwnd))
	cmd, _, _ := winapi.ProcTrackPopupMenu.Call(menu,
		winapi.TPM_RETURNCMD|winapi.TPM_NONOTIFY|winapi.TPM_RIGHTBUTTON|winapi.TPM_RIGHTALIGN|winapi.TPM_BOTTOMALIGN,
		uintptr(x), uintptr(y), 0, uintptr(a.hwnd), 0)
	winapi.ProcPostMessageW.Call(uintptr(a.hwnd), winapi.WM_NULL, 0, 0)
	winapi.ProcDestroyMenu.Call(menu)
	a.lastMenuClose = time.Now()
	return int(cmd)
}

// showMainMenu — компактне вікно стану та вибору режиму (розділ 6.1 ТЗ).
// Зміна режиму виконується за два кліки: піктограма → режим.
func (a *App) showMainMenu(x, y int32) {
	if a.busy {
		return
	}
	a.refresh("")
	st := a.state
	tr := a.tr
	apiOK := power.OverlayAPIAvailable()
	allowed := a.changeAllowed()
	ac := st.EffectiveSource() == power.SourceAC

	menu, _, _ := winapi.ProcCreatePopupMenu.Call()
	if menu == 0 {
		a.log.Error("Не вдалося створити меню")
		return
	}

	// Заголовок (виділений жирним) та інформаційні рядки.
	// Інформаційні рядки залишаються активними, щоб зберегти достатню контрастність тексту.
	appendItem(menu, winapi.MF_STRING, cmdHeader, tr.T("app.name"))
	winapi.ProcSetMenuDefaultItem.Call(menu, cmdHeader, 0)
	appendSeparator(menu)
	appendItem(menu, winapi.MF_STRING, cmdInfo, tr.T("power.line", a.sourceName(st)))
	if line := a.batteryLine(st); line != "" {
		appendItem(menu, winapi.MF_STRING, cmdInfo, line)
	}
	if a.cfg.ShowPowerPlan {
		name := st.PlanName
		if st.PlanErr != nil || name == "" {
			name = tr.T("plan.unknown")
		}
		appendItem(menu, winapi.MF_STRING, cmdInfo, tr.T("plan.line", name))
	}
	appendSeparator(menu)

	// Вибір режиму з однозначним виділенням активного.
	if st.Mode == power.ModeUnknown {
		appendItem(menu, winapi.MF_STRING, cmdSupport, tr.T("mode.Unknown"))
	} else {
		appendItem(menu, winapi.MF_STRING, cmdInfo, tr.T("mode.header"))
	}
	checked := -1
	for i, m := range power.AllModes {
		flags := uint32(winapi.MF_STRING)
		label := a.modeName(m)
		if a.unsupported[m] {
			label += tr.T("mode.unavailable_suffix")
			flags |= winapi.MF_GRAYED
		}
		if !apiOK || !allowed {
			flags |= winapi.MF_GRAYED
		}
		appendItem(menu, flags, uintptr(cmdModeBase+i), label)
		if m == st.Mode {
			checked = i
		}
	}
	if checked >= 0 {
		winapi.ProcCheckMenuRadioItem.Call(menu, cmdModeBase, uintptr(cmdModeBase+len(power.AllModes)-1),
			uintptr(cmdModeBase+checked), winapi.MF_BYCOMMAND)
	}
	appendSeparator(menu)

	// Рекомендація та стан політики.
	switch {
	case !apiOK:
		appendItem(menu, winapi.MF_STRING, cmdInfo, tr.T("api.unavailable"))
	case ac:
		rec := a.cfg.RecommendedACMode
		if st.Mode == rec {
			appendItem(menu, winapi.MF_STRING, cmdInfo, tr.T("rec.ac_ok"))
		} else {
			appendItem(menu, winapi.MF_STRING, cmdInfo, tr.T("rec.ac_suggest", a.modeName(rec)))
			if allowed && !a.unsupported[rec] {
				appendItem(menu, winapi.MF_STRING, cmdApplyRec, tr.T("rec.apply"))
			}
		}
	default:
		appendItem(menu, winapi.MF_STRING, cmdInfo, tr.T("rec.dc"))
		if rec := a.cfg.RecommendedDCMode; st.Mode != rec {
			appendItem(menu, winapi.MF_STRING, cmdInfo, tr.T("rec.dc_hint", a.modeName(rec)))
		}
	}
	if apiOK && !allowed {
		appendItem(menu, winapi.MF_STRING, cmdInfo, tr.T("policy.managed"))
	}
	appendSeparator(menu)
	appendItem(menu, winapi.MF_STRING, cmdOpenSettings, tr.T("menu.open_settings"))
	appendItem(menu, winapi.MF_STRING, cmdHelp, tr.T("menu.help"))

	a.handleCommand(a.trackMenu(menu, x, y))
}

// showContextMenu — контекстне меню: налаштування, довідка, вихід (FR-02).
func (a *App) showContextMenu(x, y int32) {
	if a.busy {
		return
	}
	a.reloadConfig()
	tr := a.tr

	menu, _, _ := winapi.ProcCreatePopupMenu.Call()
	if menu == 0 {
		a.log.Error("Не вдалося створити контекстне меню")
		return
	}
	appendItem(menu, winapi.MF_STRING, cmdOpenSettings, tr.T("menu.open_settings"))

	// Підменю вибору мови інтерфейсу.
	sub, _, _ := winapi.ProcCreatePopupMenu.Call()
	if sub != 0 {
		langFlags := uint32(winapi.MF_STRING)
		if a.cfg.IsPolicy("Language") {
			langFlags |= winapi.MF_GRAYED
		}
		appendItem(sub, langFlags, cmdLangAuto, tr.T("menu.lang_auto"))
		appendItem(sub, langFlags, cmdLangUk, tr.T("menu.lang_uk"))
		appendItem(sub, langFlags, cmdLangEn, tr.T("menu.lang_en"))
		sel := cmdLangAuto
		switch a.cfg.Language {
		case i18n.Ukrainian:
			sel = cmdLangUk
		case i18n.English:
			sel = cmdLangEn
		}
		winapi.ProcCheckMenuRadioItem.Call(sub, cmdLangAuto, cmdLangEn, uintptr(sel), winapi.MF_BYCOMMAND)
		label := tr.T("menu.language")
		if a.cfg.IsPolicy("Language") {
			label += " — " + tr.T("policy.managed")
		}
		appendItem(menu, winapi.MF_POPUP, sub, label)
	}
	appendItem(menu, winapi.MF_STRING, cmdRefresh, tr.T("menu.refresh"))
	appendSeparator(menu)
	appendItem(menu, winapi.MF_STRING, cmdHelp, tr.T("menu.help"))
	if a.cfg.SupportUrl != "" {
		appendItem(menu, winapi.MF_STRING, cmdSupport, tr.T("menu.support"))
	}
	appendItem(menu, winapi.MF_STRING, cmdAbout, tr.T("menu.about"))
	appendSeparator(menu)
	if a.cfg.AllowExit {
		appendItem(menu, winapi.MF_STRING, cmdExit, tr.T("menu.exit"))
	} else {
		appendItem(menu, winapi.MF_STRING|winapi.MF_GRAYED, cmdExit, tr.T("menu.exit")+" — "+tr.T("policy.managed"))
	}

	a.handleCommand(a.trackMenu(menu, x, y))
}

// handleCommand виконує вибрану команду меню.
func (a *App) handleCommand(cmd int) {
	switch {
	case cmd == cmdNone || cmd == cmdInfo:
		return
	case cmd >= cmdModeBase && cmd < cmdModeBase+len(power.AllModes):
		m := power.AllModes[cmd-cmdModeBase]
		if m == a.state.Mode {
			return
		}
		a.applyMode(m, "користувач", true)
	case cmd == cmdApplyRec:
		a.applyMode(a.cfg.RecommendedACMode, "користувач (рекомендація)", true)
	case cmd == cmdOpenSettings:
		a.log.Info("Відкрито параметри живлення Windows")
		if !winapi.ShellOpen("ms-settings:powersleep") {
			a.log.Error("Не вдалося відкрити ms-settings:powersleep")
			a.message(a.tr.T("err.open_settings"), winapi.MB_ICONWARNING)
		}
	case cmd == cmdHelp:
		a.message(a.tr.T("help.text", a.tr.T("desc.BestPerformance"), a.tr.T("desc.Balanced"),
			a.tr.T("desc.BestPowerEfficiency")), winapi.MB_ICONINFORMATION)
	case cmd == cmdSupport:
		a.openSupport()
	case cmd == cmdHeader || cmd == cmdAbout:
		support := a.cfg.SupportUrl
		if support == "" {
			support = a.tr.T("about.no_support")
		}
		a.message(a.tr.T("about.text", a.tr.T("app.name"), a.opts.Version, a.opts.Publisher, support),
			winapi.MB_ICONINFORMATION)
	case cmd == cmdRefresh:
		a.unsupported = map[power.Mode]bool{}
		a.refresh("запит користувача")
	case cmd == cmdLangAuto || cmd == cmdLangUk || cmd == cmdLangEn:
		a.setLanguage(map[int]string{cmdLangAuto: "auto", cmdLangUk: i18n.Ukrainian, cmdLangEn: i18n.English}[cmd])
	case cmd == cmdExit:
		if !a.cfg.AllowExit {
			a.message(a.tr.T("policy.managed"), winapi.MB_ICONINFORMATION)
			return
		}
		a.log.Info("Завершення роботи за командою користувача")
		winapi.ProcDestroyWindow.Call(uintptr(a.hwnd))
	}
}

// setLanguage зберігає вибір мови користувача та одразу застосовує його.
func (a *App) setLanguage(lang string) {
	if a.cfg.IsPolicy("Language") {
		return
	}
	if err := config.SaveLanguage(lang); err != nil {
		a.log.Error("Не вдалося зберегти мову інтерфейсу: %v", err)
	}
	a.reloadConfig()
	a.updateIcon()
}

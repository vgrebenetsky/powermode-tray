//go:build windows

// Пакет config завантажує централізовану конфігурацію застосунку.
//
// Пріоритет джерел (розділ 8 ТЗ):
//  1. корпоративна політика HKLM\Software\PowerModeSwitch;
//  2. локальна конфігурація продукту HKCU\Software\PowerModeSwitch;
//  3. вбудовані типові значення.
//
// Зміна конфігурації не потребує перекомпіляції: параметри перечитуються під час роботи.
package config

import (
	"fmt"
	"strings"

	"github.com/vgrebenetsky/powermode-tray/internal/power"
	"github.com/vgrebenetsky/powermode-tray/internal/winapi"
)

// RegistryPath — шлях до розділу параметрів у HKLM та HKCU.
const RegistryPath = `Software\PowerModeSwitch`

// Origin — джерело, з якого отримано значення параметра.
type Origin int

// Можливі джерела значень.
const (
	OriginDefault Origin = iota
	OriginLocal
	OriginPolicy
)

// UkName повертає українську назву джерела для журналу.
func (o Origin) UkName() string {
	switch o {
	case OriginPolicy:
		return "політика HKLM"
	case OriginLocal:
		return "локальна конфігурація HKCU"
	}
	return "типове значення"
}

// Config — ефективні параметри роботи застосунку.
type Config struct {
	AllowUserChangeOnBattery bool
	AllowUserChangeOnAC      bool
	RecommendedACMode        power.Mode
	RecommendedDCMode        power.Mode
	ForceBestPerformanceOnAC bool
	ShowBatteryLevel         bool
	HideMissingBattery       bool
	ShowPowerPlan            bool
	AllowExit                bool
	LogLevel                 string
	SupportUrl               string
	Language                 string // auto, uk, en

	// Origins містить джерело кожного параметра (для діагностики та блокування в UI).
	Origins map[string]Origin
	// Warnings містить повідомлення про пошкоджені або некоректні значення.
	Warnings []string
}

// Defaults повертає вбудовані типові значення (таблиця розділу 8 ТЗ).
func Defaults() Config {
	return Config{
		AllowUserChangeOnBattery: true,
		AllowUserChangeOnAC:      true,
		RecommendedACMode:        power.ModeBestPerformance,
		RecommendedDCMode:        power.ModeBalanced,
		ForceBestPerformanceOnAC: false,
		ShowBatteryLevel:         true,
		HideMissingBattery:       false,
		ShowPowerPlan:            true,
		AllowExit:                true,
		LogLevel:                 "Info",
		SupportUrl:               "",
		Language:                 "auto",
		Origins:                  map[string]Origin{},
	}
}

// IsPolicy повідомляє, чи задано параметр корпоративною політикою.
func (c Config) IsPolicy(name string) bool {
	return c.Origins[name] == OriginPolicy
}

// sources — відкриті розділи реєстру в порядку пріоритету.
type sources struct {
	policy winapi.RegKey
	local  winapi.RegKey
}

func (s sources) close() {
	s.policy.Close()
	s.local.Close()
}

// Load читає конфігурацію з реєстру. Відсутні або пошкоджені параметри
// замінюються типовими значеннями без аварійного завершення (NFR-08).
func Load() Config {
	c := Defaults()
	var s sources
	if k, code := winapi.RegOpen(winapi.HKEY_LOCAL_MACHINE, RegistryPath, winapi.KEY_READ); code == 0 {
		s.policy = k
	}
	if k, code := winapi.RegOpen(winapi.HKEY_CURRENT_USER, RegistryPath, winapi.KEY_READ); code == 0 {
		s.local = k
	}
	defer s.close()

	c.AllowUserChangeOnBattery = s.boolParam(&c, "AllowUserChangeOnBattery", c.AllowUserChangeOnBattery)
	c.AllowUserChangeOnAC = s.boolParam(&c, "AllowUserChangeOnAC", c.AllowUserChangeOnAC)
	c.RecommendedACMode = s.modeParam(&c, "RecommendedACMode", c.RecommendedACMode)
	c.RecommendedDCMode = s.modeParam(&c, "RecommendedDCMode", c.RecommendedDCMode)
	c.ForceBestPerformanceOnAC = s.boolParam(&c, "ForceBestPerformanceOnAC", c.ForceBestPerformanceOnAC)
	c.ShowBatteryLevel = s.boolParam(&c, "ShowBatteryLevel", c.ShowBatteryLevel)
	c.HideMissingBattery = s.boolParam(&c, "HideMissingBattery", c.HideMissingBattery)
	c.ShowPowerPlan = s.boolParam(&c, "ShowPowerPlan", c.ShowPowerPlan)
	c.AllowExit = s.boolParam(&c, "AllowExit", c.AllowExit)
	c.SupportUrl = s.stringParam(&c, "SupportUrl", c.SupportUrl)

	lvl := s.stringParam(&c, "LogLevel", c.LogLevel)
	switch strings.ToLower(lvl) {
	case "error", "warning", "info", "debug":
		c.LogLevel = lvl
	default:
		c.Warnings = append(c.Warnings, fmt.Sprintf("некоректне значення LogLevel «%s», застосовано Info", lvl))
		c.LogLevel = "Info"
	}

	lang := strings.ToLower(s.stringParam(&c, "Language", c.Language))
	switch lang {
	case "auto", "uk", "en":
		c.Language = lang
	default:
		c.Warnings = append(c.Warnings, fmt.Sprintf("некоректне значення Language «%s», застосовано auto", lang))
		c.Language = "auto"
	}
	return c
}

// boolParam читає параметр DWORD (0 — вимкнено, будь-яке інше значення — увімкнено).
func (s sources) boolParam(c *Config, name string, def bool) bool {
	for _, src := range []struct {
		key    winapi.RegKey
		origin Origin
	}{{s.policy, OriginPolicy}, {s.local, OriginLocal}} {
		if src.key == 0 {
			continue
		}
		v, ok, code := src.key.ReadDWORD(name)
		if ok {
			c.Origins[name] = src.origin
			return v != 0
		}
		if code != winapi.ERROR_FILE_NOT_FOUND {
			c.Warnings = append(c.Warnings,
				fmt.Sprintf("параметр %s (%s) не прочитано, код %d", name, src.origin.UkName(), code))
		}
	}
	c.Origins[name] = OriginDefault
	return def
}

// stringParam читає рядковий параметр.
func (s sources) stringParam(c *Config, name, def string) string {
	for _, src := range []struct {
		key    winapi.RegKey
		origin Origin
	}{{s.policy, OriginPolicy}, {s.local, OriginLocal}} {
		if src.key == 0 {
			continue
		}
		v, ok, code := src.key.ReadString(name)
		if ok {
			c.Origins[name] = src.origin
			return strings.TrimSpace(v)
		}
		if code != winapi.ERROR_FILE_NOT_FOUND {
			c.Warnings = append(c.Warnings,
				fmt.Sprintf("параметр %s (%s) не прочитано, код %d", name, src.origin.UkName(), code))
		}
	}
	c.Origins[name] = OriginDefault
	return def
}

// modeParam читає назву режиму та перевіряє її коректність.
func (s sources) modeParam(c *Config, name string, def power.Mode) power.Mode {
	raw := s.stringParam(c, name, def.Key())
	m, ok := power.ParseMode(raw)
	if !ok {
		c.Warnings = append(c.Warnings,
			fmt.Sprintf("некоректне значення %s «%s», застосовано %s", name, raw, def.Key()))
		return def
	}
	return m
}

// SaveLanguage зберігає вибір мови користувача в локальній конфігурації (HKCU).
// Запис у захищені області (HKLM) під час щоденної роботи не виконується (NFR-04).
func SaveLanguage(lang string) error {
	k, code := winapi.RegCreate(winapi.HKEY_CURRENT_USER, RegistryPath)
	if code != 0 {
		return fmt.Errorf("не вдалося відкрити HKCU\\%s, код %d", RegistryPath, code)
	}
	defer k.Close()
	if code := k.WriteString("Language", lang); code != 0 {
		return fmt.Errorf("не вдалося записати параметр Language, код %d", code)
	}
	return nil
}

// Describe повертає опис ефективної конфігурації для журналу та діагностики.
func (c Config) Describe() []string {
	b := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	items := []struct{ name, val string }{
		{"AllowUserChangeOnBattery", b(c.AllowUserChangeOnBattery)},
		{"AllowUserChangeOnAC", b(c.AllowUserChangeOnAC)},
		{"RecommendedACMode", c.RecommendedACMode.Key()},
		{"RecommendedDCMode", c.RecommendedDCMode.Key()},
		{"ForceBestPerformanceOnAC", b(c.ForceBestPerformanceOnAC)},
		{"ShowBatteryLevel", b(c.ShowBatteryLevel)},
		{"HideMissingBattery", b(c.HideMissingBattery)},
		{"ShowPowerPlan", b(c.ShowPowerPlan)},
		{"AllowExit", b(c.AllowExit)},
		{"LogLevel", c.LogLevel},
		{"SupportUrl", c.SupportUrl},
		{"Language", c.Language},
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, fmt.Sprintf("%s = %s (%s)", it.name, it.val, c.Origins[it.name].UkName()))
	}
	return out
}

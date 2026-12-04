// Пакет i18n забезпечує двомовний інтерфейс (українська та англійська).
//
// Ресурси локалізації винесені в окремі файли locales/uk.json та locales/en.json
// (вимога розділу 3 ТЗ). Вони вбудовуються у виконуваний файл, але можуть бути
// перевизначені файлами з каталогу «locales» поруч із EXE без перекомпіляції.
// Українська мова є основною: якщо ключ відсутній в англійських ресурсах,
// використовується український текст.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed locales/*.json
var embedded embed.FS

// Підтримувані мови.
const (
	Ukrainian = "uk"
	English   = "en"
)

// Translator повертає локалізовані рядки для вибраної мови.
type Translator struct {
	lang     string
	strings  map[string]string
	fallback map[string]string
	// Warnings містить проблеми завантаження ресурсів (для журналу).
	Warnings []string
}

// New створює перекладач для мови lang. overrideDir — необов'язковий каталог
// із зовнішніми файлами ресурсів (порожній рядок — лише вбудовані ресурси).
func New(lang, overrideDir string) *Translator {
	if lang != English {
		lang = Ukrainian
	}
	t := &Translator{lang: lang}
	t.fallback = t.load(Ukrainian, overrideDir)
	if lang == Ukrainian {
		t.strings = t.fallback
	} else {
		t.strings = t.load(lang, overrideDir)
	}
	return t
}

// Lang повертає код поточної мови.
func (t *Translator) Lang() string { return t.lang }

func (t *Translator) load(lang, overrideDir string) map[string]string {
	m := map[string]string{}
	if data, err := embedded.ReadFile("locales/" + lang + ".json"); err == nil {
		if err := json.Unmarshal(data, &m); err != nil {
			t.Warnings = append(t.Warnings, fmt.Sprintf("пошкоджено вбудований ресурс %s.json: %v", lang, err))
		}
	}
	if overrideDir != "" {
		p := filepath.Join(overrideDir, lang+".json")
		if data, err := os.ReadFile(p); err == nil {
			ext := map[string]string{}
			if err := json.Unmarshal(data, &ext); err != nil {
				t.Warnings = append(t.Warnings, fmt.Sprintf("пошкоджено зовнішній ресурс %s: %v", p, err))
			} else {
				for k, v := range ext {
					m[k] = v
				}
			}
		}
	}
	return m
}

// T повертає рядок за ключем; за наявності аргументів форматує його як fmt.Sprintf.
func (t *Translator) T(key string, args ...any) string {
	s, ok := t.strings[key]
	if !ok {
		s, ok = t.fallback[key]
	}
	if !ok {
		s = key
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

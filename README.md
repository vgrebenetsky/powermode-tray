# Power Mode Tray

Віджет у системній області Windows 11 для перегляду та зміни режиму живлення (Power Mode) без зміни корпоративного плану живлення (Power Plan).

## Можливості

| Вимога ТЗ | Реалізація |
|---|---|
| FR-01 Автозапуск | Запис у `Run` (пакет інсталяції або `--autostart on`), один екземпляр на сеанс |
| FR-02 System Tray | Клік лівою кнопкою — компактне меню; права кнопка — налаштування, мова, довідка, про програму, вихід |
| FR-03, FR-09 AC/DC | `GetSystemPowerStatus` + подія `WM_POWERBROADCAST`, без перезапуску |
| FR-04 Батарея | Відсоток і стан заряджання; «Батарея: відсутня» або приховування (`HideMissingBattery`) |
| FR-05, FR-07 Power Mode | Читання `PowerGetEffectiveOverlayScheme`, зміна `PowerSetActiveOverlayScheme`, підтвердження повторним читанням (до 2 с) |
| FR-06 Power Plan | Лише відображення назви; після кожної зміни режиму перевіряється, що GUID плану не змінився |
| FR-08 Помилки | Зрозуміле повідомлення з кнопкою «Повторити»; коди помилок — лише в журналі |
| FR-10, FR-12 Логіка AC | Рекомендація при підключенні до мережі; `ForceBestPerformanceOnAC` автоматично вмикає максимальну продуктивність |
| FR-13 – FR-15 | «Відкрити параметри Windows», «Про програму», «Вихід» (з урахуванням `AllowExit`) |
| NFR-03 | Відновлення піктограми після перезапуску Провідника та після сну |
| NFR-05 | Стандартні меню Windows: клавіатура (Win+B, Enter, Shift+F10), екранні диктори, контрастні теми |
| NFR-07, NFR-08 | Мережа не потрібна; помилка читання параметра не зупиняє програму |

Мова інтерфейсу: українська (основна) та англійська. Вибір — у контекстному меню «Мова інтерфейсу» або параметром `Language` (`auto`, `uk`, `en`). Журнал, коментарі в коді та консольний вивід — українською.

## Структура проєкту

```
main.go                     точка входу, консольні команди діагностики
internal/winapi/            мінімальні виклики Win32 API (лише стандартна бібліотека Go)
internal/power/             стан живлення, читання та зміна Power Mode
internal/config/            політики HKLM → HKCU → типові значення
internal/logging/           журнал із ротацією 5 × 2 МБ
internal/i18n/locales/      ресурси локалізації uk.json, en.json
internal/ui/                піктограма, меню, сповіщення, обробка подій
deploy/                     приклад політики та автозапуску (.reg)
```

Сторонніх залежностей немає — лише стандартна бібліотека Go, що спрощує перевірку ліцензій та ІБ.

## Збірка

Потрібен Go 1.22 або новіший.

```
git clone https://github.com/vgrebenetsky/powermode-tray.git
cd powermode-tray
```

```
build.cmd 1.0.0
```

або вручну:

```
set GOOS=windows
set GOARCH=amd64
go build -trimpath -ldflags "-H windowsgui -s -w -X main.Version=1.0.0" -o dist\PowerModeTray.exe .
```

Після збірки файл підписується корпоративним сертифікатом Code Signing (NFR-04).

## Консольні команди (Service Desk, Gate 0 / PoC)

```
PowerModeTray.exe --status            стан живлення, режим, план, конфігурація
PowerModeTray.exe --set balanced      зміна режиму з підтвердженням (performance, balanced, efficiency)
PowerModeTray.exe --autostart on|off  автозапуск для поточного користувача
PowerModeTray.exe --version           версія
```

Коди завершення: 0 — успіх, 1 — помилка, 2 — неправильні параметри, 3 — заборонено політикою, 4 — режим недоступний.

Оскільки програму зібрано як графічну, у `cmd` результат з'являється після повернення запрошення; у PowerShell зручніше запускати так: `Start-Process .\PowerModeTray.exe -ArgumentList '--status' -Wait -NoNewWindow`.

## Конфігурація

Розділ `HKLM\Software\PowerModeTray` (політика) має пріоритет над `HKCU\Software\PowerModeTray` (локальні налаштування). Параметри перечитуються під час роботи, перезапуск не потрібен.

| Параметр | Тип / типове значення | Призначення |
|---|---|---|
| AllowUserChangeOnBattery | DWORD / 1 | Ручна зміна режиму на батареї |
| AllowUserChangeOnAC | DWORD / 1 | Ручна зміна режиму від мережі |
| RecommendedACMode | REG_SZ / BestPerformance | Рекомендований режим від мережі |
| RecommendedDCMode | REG_SZ / Balanced | Порада для роботи від батареї |
| ForceBestPerformanceOnAC | DWORD / 0 | Автоматична максимальна продуктивність при підключенні до мережі |
| ShowBatteryLevel | DWORD / 1 | Показувати відсоток батареї |
| HideMissingBattery | DWORD / 0 | Приховувати поле батареї на пристроях без неї (додатковий параметр, FR-04) |
| ShowPowerPlan | DWORD / 1 | Показувати назву Power Plan |
| AllowExit | DWORD / 1 | Дозволити вихід із програми |
| LogLevel | REG_SZ / Info | Error, Warning, Info, Debug |
| SupportUrl | REG_SZ | Посилання на підтримку (лише https, http або mailto) |
| Language | REG_SZ / auto | Мова інтерфейсу: auto, uk, en (додатковий параметр) |

Приклад — `deploy/policy-example.reg`.

Тексти інтерфейсу можна змінити без перекомпіляції: покладіть змінені `uk.json` / `en.json` у каталог `locales` поруч із EXE.

## Журнали

`%LOCALAPPDATA%\PowerModeTray\Logs\powermode.log` (+ `powermode.1.log` … `powermode.4.log`). Записуються запуск і завершення, версія, джерело живлення та його зміни, режим і результат спроби зміни, конфігурація, коди помилок системних викликів. Назви програм, документів, облікові дані та ім'я користувача не записуються.

## Розгортання (SCCM/MECM)

1. Підписаний `PowerModeTray.exe` вкладається в MSI/MSIX (наприклад, WiX Toolset) у `C:\Program Files\PowerModeTray\`.
2. Пакет створює автозапуск (`deploy/autostart-hklm.reg` як зразок) і запис у «Встановлені програми»; Power Plan не змінюється.
3. Detection Method: ProductCode MSI або версія файлу.
4. Видалення: пакет прибирає файли та запис автозапуску.

## Обмеження та Gate 0

Функції `PowerGetEffectiveOverlayScheme` / `PowerSetActiveOverlayScheme` використовуються сторінкою «Живлення» в параметрах Windows 11, але офіційно не задокументовані Microsoft. Тому перед пілотом обов'язковий PoC (розділ 7.1 ТЗ): команди `--status` і `--set` дозволяють перевірити читання та зміну режиму від стандартного користувача на матриці Dell / HP / Lenovo, Intel / AMD, з Modern Standby і без нього, а також після перезавантаження, сну та гібернації. Якщо режим не підтримується пристроєм, пункт меню блокується, а причина записується в журнал.

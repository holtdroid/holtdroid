---
title: AI-агенти (MCP)
description: Підключення Claude Code, Cursor і Codex до Holtdroid через компактний MCP-сервер із лінивим розкриттям, локальний міст ADB/DevTools та інстальований скіл для агентів.
sidebar:
  order: 3
---

Holtdroid надає MCP-сервер на `/api/v1/mcp` та локальний stdio-міст `holtdroid mcp`, щоб AI-агенти могли запускати пристрої, керувати нативними застосунками та WebView/браузерами, налагоджувати трафік/логи/Frida та досліджувати застосунки для написання автотестів.

## 3 інструменти замість перевантаження контексту

Замість десятків схем інструментів у кожному запиті Holtdroid MCP використовує **ліниве розкриття (progressive discovery)** через три ручки (~500 токенів разом):

| Інструмент           | Режим        | Призначення                                                                                                                                                                                                                                                                                           |
| -------------------- | ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `holtdroid_discover` | Лише читання | Список груп (`builds`, `sessions`, `ui`, `web`, `logs`, `mitm`, `dns`, `scripts`, `device`, `recording`, `connect`, `adb`), точні схеми `params` і плейбуки (`use-android`, `debug-app`, `investigate-for-tests`).                                                                                    |
| `holtdroid_inspect`  | Лише читання | Збірки, сесії, компактне UI-дерево (`e1..eN`), зменшені JPEG-скріншоти, перевірка Appium/Selenide-локаторів (`ui.selectors`), DOM WebView (`w<id>`), logcat/crash, консоль/мережа WebView, потоки MITM, DNS, стан пристрою та записи.                                                                 |
| `holtdroid_act`      | Зміна        | Запуск/зупинка/інсталяція, батчі кроків UI/WebView (`observe: "diff"`), життєвий цикл застосунку (`clear-webview`, `clear-data`, `open`), прямі `adb.run`-команди, зміна VPN/мережі/GPS/буфера, живі правила MITM/DNS, живі Frida-скрипти, маркери запису та тунелі ADB/портів/`chrome-devtools-mcp`. |

## Підключення та скіли

MCP-сервер та прямі команди `adb.run` **увімкнені за замовчуванням** (`mcp.enabled: true`, `mcp.allowADB: true`). У режимі `users` відкрийте вкладку **MCP** (`/mcp`) — там можна скопіювати готові конфіги (Claude Code, Cursor, Codex, Antigravity/Gemini, VS Code/Copilot, Windsurf/Cline, Claude Desktop) і створити токен зі скоупом **`mcp`** (керування токенами також доступне в профілі).

```sh
# HTTP (Claude Code)
claude mcp add --transport http holtdroid https://android.example.com/api/v1/mcp \
  --header "Authorization: Bearer ${HOLTDROID_TOKEN}"

# Локальний міст (ADB, порти, релей chrome-devtools-mcp)
curl -fsSL https://android.example.com/tunnel.sh | sh -s -- --install-only
claude mcp add holtdroid -- ~/.cache/holtdroid/holtdroid mcp --portal https://android.example.com

# Встановлення скіла агентів
~/.cache/holtdroid/holtdroid skill install --portal https://android.example.com
```

Вбудовані MCP-ресурси (`holtdroid://skill`, `holtdroid://guides/...`) та промпти (`use-android`, `debug-app`, `investigate-for-tests`) описують повсякденне використання Android/браузера, налагодження через `logcat`/MITM/Frida та дослідження переходів Native → WebView (`ui.selectors`, `clear-webview`) для написання тестів під [`/wd/hub`](/uk/tools/webdriver/).

`sessions.launch`, `sessions.status` і кнопка **Share** у сесії повертають посилання `watchUrl` (`/watch/<token>`), яке відкриває звичайну інтерактивну сторінку сесії для будь-кого, включно з гостями без входу в портал: у вузькому вікні (`< 960px`) показується лише екран телефону з ненав'язливою підказкою розширити вікно, а на широкому екрані — усі інструменти сесії.

---
title: AI-агенты (MCP)
description: Подключение Claude Code, Cursor и Codex к Holtdroid через компактный MCP-сервер с ленивым раскрытием, локальный мост для ADB/DevTools и готовый скилл для агентов.
sidebar:
  order: 3
---

Holtdroid предоставляет MCP-сервер по адресу `/api/v1/mcp` и локальный stdio-мост `holtdroid mcp`, чтобы AI-агенты могли запускать устройства, управлять нативными приложениями и WebView/браузерами, отлаживать трафик/логи/Frida и исследовать экраны для написания автотестов.

## 3 ручки вместо перегрузки контекста

Вместо загрузки десятков определений инструментов в каждый промпт Holtdroid MCP использует **ленивое раскрытие (progressive discovery)** через три ручки (~500 токенов суммарно):

| Инструмент           | Режим         | Назначение                                                                                                                                                                                                                                                                                                                                                                                                                |
| -------------------- | ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `holtdroid_discover` | Только чтение | Отдаёт оглавление групп (`builds`, `sessions`, `ui`, `web`, `logs`, `mitm`, `dns`, `scripts`, `device`, `recording`, `connect`, `adb`), точные схемы `params` и плейбуки (`use-android`, `debug-app`, `investigate-for-tests`).                                                                                                                                                                                           |
| `holtdroid_inspect`  | Только чтение | Сборки, сессии, библиотека/логи скриптов (`scripts.list`, `scripts.get`, `scripts.log`), сжатое UI-дерево (`e1..eN`), JPEG-скриншоты, ранжирование Appium/Selenide-локаторов (`ui.selectors`), DOM WebView (`w<id>`), logcat/crash, консоль/сеть WebView, MITM-потоки, DNS, состояние устройства и записи.                                                                                                                |
| `holtdroid_act`      | Изменение     | Запуск/остановка/установка, батчи шагов UI/WebView (`observe: "diff"`), управление приложением (`clear-webview`, `clear-data`, `open`), прямые `adb.run`-команды, смена VPN/сети/GPS/буфера, живые правила MITM/DNS, создание/редактирование/запуск Frida-хуков и JS-скриптов автоматизации с наблюдателями (`scripts.save`, `scripts.run`, `scripts.delete`), маркеры записи и туннели ADB/портов/`chrome-devtools-mcp`. |

Если агент вызвал неизвестный `action` или перепутал ручку, сервер сам подскажет верную сигнатуру за один шаг.

## Подключение

MCP-сервер и прямые команды `adb.run` **включены по умолчанию** (`mcp.enabled: true`, `mcp.allowADB: true`). При необходимости скорректируйте права в конфиге `api`:

```yaml
mcp:
  enabled: true
  allowEval: true # разрешить eval в web.run
  allowFrida: true # разрешить живые Frida-скрипты scripts.run
  allowADB: true # разрешить прямые adb shell команды через adb.run
  maxOutputBytes: 24576
```

В режиме `users` откройте отдельную вкладку **MCP** (`/mcp`) в нижней панели — на ней собраны готовые конфиги для клиентов (Claude Code, Cursor, Codex, Antigravity/Gemini, VS Code/Copilot, Windsurf/Cline, Claude Desktop), загрузка скилла и создание/отзыв [токенов доступа](/configuration/authentication/#access-tokens) со скоупом **`mcp`** (управление токенами также продублировано в профиле **Аккаунт и ключи доступа**).

### По HTTP (Claude Code, Cursor, Codex)

```sh
claude mcp add --transport http holtdroid https://android.example.com/api/v1/mcp \
  --header "Authorization: Bearer ${HOLTDROID_TOKEN}"
```

### Локальный мост (`holtdroid mcp`)

Нужен, если агенту требуется локальный `adb`, публикация портов на устройство, локальный Bearer-relay `--browserUrl` для `chrome-devtools-mcp` или авторизация через enrollment без PAT:

```sh
curl -fsSL https://android.example.com/tunnel.sh | sh -s -- --install-only
claude mcp add holtdroid -- ~/.cache/holtdroid/holtdroid mcp --portal https://android.example.com
```

## Скилл, промпты и ресурсы для агентов

Holtdroid отдаёт актуальные скиллы прямо с портала и из MCP-сервера — клонировать репозиторий вручную не нужно:

- **Получение и синхронизация прямо через MCP (работает и по чистому HTTP):**
  - `holtdroid_inspect {action: "skills.list"}` — список всех гайдов (`SKILL`, `interactive-and-device`, `webview-devtools`, `automation-scripts`, `debugging-recipes`, `test-authoring`), хеш-версия бандла и команды установки.
  - `holtdroid_inspect {action: "skills.get", params: {name: "automation-scripts"}}` (или `name: "all"` / `format: "bundle"`) — получить полный Markdown нужного гайда или JSON-бандл `{path, content}` прямо в контекст.
  - `holtdroid_act {action: "skills.sync", params: {target: "agents"}}` — обновляет локальную папку скиллов при подключении через stdio-мост `holtdroid mcp` (кроме того, при каждом запуске мост сам в фоне сверяет хеш и обновляет уже установленные `~/.claude/skills/holtdroid` / `~/.agents/skills/holtdroid`).
- **Установка скилла через CLI** (`SKILL.md` + 5 тематических справочников):
  ```sh
  ~/.cache/holtdroid/holtdroid skill install --portal https://android.example.com
  # для .agents/skills: --target agents
  ```
- **MCP Resources:** `holtdroid://skill`, `holtdroid://skill/bundle`, `holtdroid://guides/use-android`, `holtdroid://guides/webview-devtools`, `holtdroid://guides/automation-scripts`, `holtdroid://guides/debug-app`, `holtdroid://guides/test-authoring`.
- **MCP Prompts:** `use-android`, `debug-webview`, `automate-session`, `debug-app`, `investigate-for-tests`.

## Основные сценарии работы агента

1. **Обычное использование Android и браузера:** `builds.list` → `sessions.launch` → `ui.tree` / `web.targets` + `web.dom` → батчи `ui.run` / `web.run` → `sessions.stop`.
2. **Отладка, автоматизация и QA-проверка:** запуск с `inspectHttps: true`, сбор `logs.crash`, `logs.logcat` (`packageOnly: true`), `mitm.flows` и `logs.console`; живая проверка гипотез через `mitm.set` (`mock`/`block`/`replace`/`delay`), `device.set` (`networkProfile: "subway"`, VPN `location`), живые Frida-хуки и отладка JS-скриптов автоматизации / наблюдателей прямо на активной сессии (`scripts.run` → `scripts.log` → `scripts.save`).
3. **Исследование приложения под автотесты:** обход экранов входа и его вариаций через `ui.tree`, подбор уникальных локаторов через `ui.selectors`, переход в WebView (`web.targets` + `web.dom`), проверка `app.control {op: "clear-webview"}` (сброс WebView без потери нативной авторизации) и генерация тестов под [`/wd/hub`](/ru/tools/webdriver/).

## Безопасность

- Все операции с сессией доступны только её владельцу или администратору (`ownedSession`).
- Токен только со скоупом `mcp` видит `/api/v1/mcp` и DevTools собственных сессий (плюс `adb.run`, отключаемый через `mcp.allowADB: false`) — доступ к `/api/v1/account`, админке, кодам enrollment и браузерному `/adb` заблокирован.
- Текст с экрана, DOM, тела MITM и logcat помечаются как недоверенные данные и ограничиваются по размеру.

## Шеринг сессии по ссылке без авторизации (`/watch/<token>`)

`sessions.launch`, `sessions.status` и кнопка **Share** в шапке сессии возвращают ссылку `watchUrl`, которая открывает **ту же интерактивную страницу сессии** без необходимости входа в портал (включая гостей):

- В узком окне (`< 960px`) показывается только экран телефона и ненавязчивая подсказка **Widen window to see all tools** — удобно держать рядом с CLI или окном агента.
- Если расширить окно, открываются все инструменты сессии (экран, панель устройства, DevTools, Inspector, MITM, DNS, Routes и др.), с которыми можно свободно взаимодействовать.
- Личные данные аккаунта и управление слотом (`Stop`, `Extend`, записи, SSH-туннели, медиабиблиотека) при этом остаются доступны только владельцу.

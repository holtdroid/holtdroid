---
title: WebDriver (Selenium)
description: Selenium- и Selenide-тесты на устройствах Holtdroid — Chrome, Holtdroid WebView или WebView любого приложения — с DevTools, VPN-локациями, плохой сетью, DNS, соединениями, записями и маркерами тестов.
sidebar:
  order: 2
---

Holtdroid понимает протокол W3C WebDriver по адресу `/wd/hub`, как Selenium
Grid, Selenoid или облачная ферма устройств. Набор тестов, который уже
работает через `RemoteWebDriver`, получает Android-устройство сменой адреса
хаба: каждая WebDriver-сессия запускает устройство, управляет его браузером
или WebView через chromedriver внутри сессии и останавливает устройство по
`quit`.

Сверх обычного WebDriver тест может:

- пользоваться Selenium DevTools (`getDevTools()`), как с локальным Chrome;
- стартовать в VPN-локации и сменить её посреди теста;
- эмулировать плохую сеть для всего устройства — от медленного канала до
  поездки в метро;
- читать DNS-запросы и соединения устройства и подменять ответы DNS;
- менять настройки устройства (тема, язык, часовой пояс, GPS…);
- смотреть прогон вживую в портале, сохранить его запись, поделиться ей по
  ссылке и ставить на ней маркеры, когда тест начался, упал или прошёл.

## Перед началом

- На сервере нужен `webdriver.enabled: true`
  ([настройка](/configuration/overview/#webdriver)) и режим входа `users`.
- Тесты входят по **токену доступа** со scope `webdriver`: в разделе
  **Account and passkeys → Access tokens** создайте токен и положите его в
  секреты CI ([токены доступа](/configuration/authentication/#access-tokens)).
  Отдельный аккаунт для CI с лимитом устройств под параллельность прогона
  не даёт тестам занимать устройства людей.
- Устройство стартует около полуминуты — заметно дольше десктопного
  браузера. Дайте клиенту read timeout в несколько минут; запуски сверх
  свободных устройств ждут в очереди в пределах `webdriver.startTimeout`
  (5 минут по умолчанию).

## Первая сессия

```java
var options = new ChromeOptions();
options.setCapability("holtdroid:options", Map.of("build", "stable", "location", "pl"));

var driver = RemoteWebDriver.builder()
    .oneOf(options)
    .config(ClientConfig.defaultConfig()
        .baseUrl(new URL("https://android.example.com/wd/hub"))
        .authenticateAs(new UsernameAndPassword("ci", System.getenv("HOLTDROID_TOKEN")))
        .readTimeout(Duration.ofMinutes(5)))
    .build();

driver.get("https://example.com/");
System.out.println(driver.getTitle());
driver.quit(); // stops the device
```

Токен — это пароль HTTP Basic с любым именем пользователя; заголовок
`Authorization: Bearer` тоже подходит. Не вписывайте токен прямо в адрес
хаба: клиенты любят писать его в логи.

То же через `curl`:

```sh
H=https://android.example.com/wd/hub
curl -u "ci:$HOLTDROID_TOKEN" -d '{"capabilities":{"alwaysMatch":{"browserName":"chrome"}}}' $H/session
```

## Что запускается: target

`holtdroid:options.target` выбирает, чем управляет тест.

| `target`                | Что запускается                                                                                                                                                                                                                                                                                                       |
| ----------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `chrome` (по умолчанию) | Сборка Chromium; тест управляет браузером. Её выбирает `build`: майлстоун (`158`), канал (`stable`, `beta`) или `latest`; по умолчанию `stable`                                                                                                                                                                       |
| `webview`               | [Holtdroid WebView](/tools/webview/) открывает `url` с пресетом `preset` (`browse`, `unlocked`, `kiosk`, …) и настройками `webviewSettings` ([настройки adb](/tools/webview/#control-from-adb)); тест управляет этим WebView. `webview` выбирает сборку WebView для установки                                         |
| `app`                   | Любое приложение из источника по `source` и `artifact`; тест управляет его WebView. `url` открывает в приложении deep link, `process` называет процесс, если WebView не в основном                                                                                                                                    |
| `native`                | Любое приложение из источника (`source`, `artifact`); тест управляет нативным Android UI через `appium-uiautomator2-server` (совместимо с `io.appium:java-client` и `selenide-appium`). Выбирается автоматически, если передан `appium:automationName: UiAutomator2`, а `target` не указан; `url` открывает deep link |

Для `app` приложение должно показать WebView-страницу в течение минуты
после старта. Приложениям с нативным первым экраном нужен deep link
(`url`), который ведёт на страницу; сам APK не меняется, его WebView
становятся отлаживаемыми во время работы.

Для `native` стандартные клиенты Appium (`AndroidDriver`,
`UiAutomator2Options`, `selenide-appium`) работают с `/wd/hub` без
самописной клиентской библиотеки. `waitForIdleTimeout` и
`waitForSelectorTimeout` по умолчанию равны `0`, чтобы анимации на экране
загрузки не подвешивали поиск элементов (переопределяется через
`appium:settings[…]` или `POST /appium/settings`); поддерживаются локаторы
`id`, `accessibility id`, `xpath`, `class name`, `-android uiautomator` и
CSS `#id` из Selenium, implicit waits, жесты, переключение контекста
`NATIVE_APP` ↔ `WEBVIEW_<process>` (`getContextHandles()` / `context(...)`)
и основные команды `mobile:*`:

```java
var options = new UiAutomator2Options()
    .setCapability("holtdroid:options", Map.of(
        "target", "native",
        "source", "slack",
        "artifact", artifactId,
        "location", "pl"
    ));

var driver = new AndroidDriver(
    ClientConfig.defaultConfig()
        .baseUrl(new URL("https://android.example.com/wd/hub"))
        .authenticateAs(new UsernameAndPassword("ci", System.getenv("HOLTDROID_TOKEN")))
        .readTimeout(Duration.ofMinutes(5)),
    options
);
```

Найти и проверить селекторы прямо по снимку экрана можно на вкладке
[**Inspector**](/ru/session-tools/inspector/) (там же приведён полный пример
Spring Boot + JUnit 5 теста с проверкой авторизации и переходом в раздел).

## `holtdroid:options`

Все ключи необязательны.

| Ключ                               | Что                                                                                                                                                                                                                                                                                                                            |
| ---------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `target`                           | `chrome`, `webview`, `app` или `native`, см. выше                                                                                                                                                                                                                                                                              |
| `build`                            | Только `chrome`: майлстоун, канал или `latest`                                                                                                                                                                                                                                                                                 |
| `source`, `artifact`               | Своя сборка: имя источника и id артефакта, как их отдаёт API портала                                                                                                                                                                                                                                                           |
| `url`, `preset`, `webviewSettings` | `webview`: первая страница и настройка Holtdroid WebView; `app` и `native`: `url` — это deep link                                                                                                                                                                                                                              |
| `process`                          | `app`: процесс с WebView, например `com.example:web`                                                                                                                                                                                                                                                                           |
| `webview`                          | Сборка WebView из каталога портала, которую установить перед тестом                                                                                                                                                                                                                                                            |
| `provider`, `android`, `screen`    | Где и на чём работает устройство, как в диалоге запуска                                                                                                                                                                                                                                                                        |
| `location`                         | VPN-локация, в которой стартует устройство                                                                                                                                                                                                                                                                                     |
| `network`                          | Эмуляция сети с самого старта: сеть вроде `lte-good` или сценарий вроде `subway` ([условия сети](/configuration/emulator/#network-conditions))                                                                                                                                                                                 |
| `region`                           | `{"region": "…", "server": "…", "backends": ["api.example.com"]}`: пути региона до CDN и серверов поверх `network`                                                                                                                                                                                                             |
| `device`                           | Любые настройки устройства до первой загрузки страницы: `{"darkMode": true, "locales": ["de-DE"], "timeZone": "Europe/Berlin"}`                                                                                                                                                                                                |
| `dns`                              | Подмены DNS с самого старта, как на [вкладке DNS](/session-tools/dns/): `{"ttlMode": "keep", "rewrites": [{"pattern": "*.example.com", "kind": "address", "addresses": ["10.0.0.5"], "ttl": 60, "enabled": true}]}`                                                                                                            |
| `darkMode`, `record`               | Как в диалоге запуска; `record: true` просит запись там, где записи необязательны                                                                                                                                                                                                                                              |
| `inspectHttps`                     | `true` расшифровывает HTTPS в [MITM](/session-tools/mitm/)-прокси сессии с самого начала                                                                                                                                                                                                                                       |
| `name`                             | Подпись прогона: пишется в журнал аудита и ставится первым маркером записи                                                                                                                                                                                                                                                     |
| `scripts`                          | [Скрипты](/concepts/frida-scripts/), применяемые с самого старта (можно несколько сразу): сохранённые по `slug` или `id` (`[{"slug": "auto-login", "params": {"HOST": "…"}}]`) либо inline — Frida-код `{"source": "…"}`, JS-автоматизация `{"automation": "…"}`, правила трафика `{"rules": […]}`, DNS-подмены `{"dns": […]}` |
| `queue`                            | `true` по умолчанию: ждать свободное устройство в пределах `webdriver.startTimeout`, а не падать                                                                                                                                                                                                                               |

Остальные capabilities (аргументы `goog:chromeOptions`, таймауты, …) уходят в
chromedriver без изменений.

В capabilities новой сессии есть ещё три записи:

| Capability            | Что                                                                             |
| --------------------- | ------------------------------------------------------------------------------- |
| `holtdroid:session`   | `{provider, id, url}`; `url` открывает сессию в портале, где экран видно вживую |
| `holtdroid:recording` | `{id, url}`, если сессия записывается; `url` открывает запись в портале         |
| `se:cdp`              | Ссылка на DevTools браузера, подписанная для этой сессии (см. ниже)             |

## DevTools

Selenium DevTools работают как с локальным Chrome. `se:cdp` подписан для
сессии, поэтому Selenium подключается к нему без токена:

```java
var devTools = ((HasDevTools) new Augmenter().augment(driver)).getDevTools();
devTools.createSession();
devTools.send(Network.enable(Optional.empty(), Optional.empty(), Optional.empty(), Optional.empty(), Optional.empty()));
devTools.addListener(Network.responseReceived(), r -> System.out.println(r.getResponse().getUrl()));
```

`Network.emulateNetworkConditions` через DevTools замедляет один браузер, а
опция `network` и расширение `device` ниже меняют трафик всего устройства,
включая WebSocket и видео.

## Расширения для устройства

По адресу `/wd/hub/session/{sessionId}/holtdroid/` тест обращается к
устройству с тем же токеном. Вызовы принимают и возвращают обычный JSON (без
обёртки `value`); ошибка выглядит как `{"status": …, "detail": "…"}`.

| Вызов                                                                                         | Что                                                                                                                                            |
| --------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET network`                                                                                 | VPN-локация, внешний IP и страна                                                                                                               |
| `PUT network/location` `{"location": "pl"}`                                                   | Сменить VPN-локацию                                                                                                                            |
| `GET`, `PATCH device`                                                                         | Настройки устройства. `{"networkProfile": "subway"}` эмулирует плохую сеть, `"full"` выключает её; `{"networkRegion": {…}}` — регион           |
| `GET`, `PUT dns`                                                                              | Подмены DNS и ограничение TTL                                                                                                                  |
| `POST dns/flush`                                                                              | Сбросить DNS-кэш Android                                                                                                                       |
| `GET dns/log?after={id}`                                                                      | DNS-запросы новее курсора: `{"items": […], "last": 42}`; передайте `last` как следующий `after`                                                |
| `GET connections?since={время RFC 3339}`                                                      | Соединения, открытые сейчас или закрытые после этого времени: хост, адрес, порт, VPN-локация, CDN-edge, байты; `addresses` — где каждый сервер |
| `GET screenshot`                                                                              | Весь экран в PNG, включая системные диалоги                                                                                                    |
| `GET ui`                                                                                      | Нативные view на экране                                                                                                                        |
| `GET`, `POST clipboard`                                                                       | Буфер обмена устройства, `{"text": "…"}`                                                                                                       |
| `POST markers` `{"kind": "start", "label": "…"}`                                              | Маркер на записи; в ответе ссылки, открывающие запись на нём, см. ниже                                                                         |
| `POST app/clear-data`, `app/clear-cache`, `app/clear-webview`, `app/restart`, `app/reinstall` | Очистить данные, кэш или WebView приложения, перезапустить или переустановить его; WebDriver-сессия остаётся открытой, см. ниже                |
| `GET recording`, `POST recording` `{"share": true}`                                           | Запись сессии: `{active, id, url, share}`; POST создаёт публичную ссылку                                                                       |

DNS и соединения требуют VPN-сайдкара сессии. Типичная проверка того, с кем
общалось приложение:

```sh
X=https://android.example.com/wd/hub/session/$SESSION_ID/holtdroid
CURSOR=$(curl -s -u "ci:$HOLTDROID_TOKEN" "$X/dns/log" | jq .last)
SINCE=$(date -u +%Y-%m-%dT%H:%M:%SZ)
# … the test logs in …
curl -s -u "ci:$HOLTDROID_TOKEN" "$X/dns/log?after=$CURSOR" | jq -r '.items[].name'
curl -s -u "ci:$HOLTDROID_TOKEN" "$X/connections?since=$SINCE" | jq -r '.items[] | "\(.host) \(.outbound)"'
```

## Записи и маркеры

Если сервер записывает сессии, WebDriver-сессия записывается как любая
другая: экран, logcat, трафик DevTools, DNS и соединения на одной временной
шкале. Ссылка на запись приходит в `holtdroid:recording` и из
`GET recording`; `POST recording {"share": true}` добавляет ссылку, которая
открывает запись без входа, — для баг-репорта или сводки CI.

Маркеры отмечают моменты на этой шкале. `kind` задаёт их иконку в плеере;
подпись — до 120 символов.

| `kind`  | Иконка | Когда                                        |
| ------- | ------ | -------------------------------------------- |
| `start` | флаг   | тест начался, с его именем                   |
| `pass`  | галка  | он прошёл                                    |
| `fail`  | жук    | он упал, с сообщением проверки               |
| `skip`  | alert  | он пропущен или прерван                      |
| `end`   | пин    | он закончился, когда pass и fail не подходят |
| `note`  | звезда | что-то ещё, к чему стоит вернуться           |

Ответ на `POST markers` ведёт прямо в этот момент:

```json
{
  "recording": "20261201T101500Z-…",
  "marker": { "id": "b3556e5f", "t": 84200, "label": "CheckoutTest.paysInPoland: expected PLN", "icon": "bug" },
  "url": "https://android.example.com/recordings/20261201T101500Z-…#t=84.2&marker=b3556e5f",
  "share": "https://android.example.com/r/a592cd8e…#t=84.2&marker=b3556e5f"
}
```

Плеер открывается на маркере и подсвечивает его на шкале. Для `url` нужен
аккаунт в портале; `share` появляется, когда запись расшарена
(`POST recording {"share": true}`), и открывается у любого со ссылкой — это
удобно для панели автотестов. Положите ссылку маркера падения в отчёт, и
упавший тест в одном клике от момента, где он упал.

В записи помещается до 200 маркеров.

## Несколько тестов на одном устройстве

Устройство стартует около полуминуты, поэтому тестовый класс (или весь
прогон) может пользоваться одной WebDriver-сессией вместо устройства на
каждый тест:

- держите один драйвер открытым на весь класс и закрывайте после
  последнего теста;
- давайте каждому тесту чистое приложение через `POST app/clear-data`;
- обрамляйте каждый тест маркером `start` и маркером `pass` или `fail`, тогда
  запись читается как список тестов.

`app/clear-data` останавливает приложение, очищает его данные (`pm clear`) и
запускает заново с тем же инструментированием, что при старте, так что
DevTools продолжают работать. `app/clear-cache` очищает только кэш и
скомпилированный код (нужно устройство с root), `app/clear-webview` очищает
куки/кэш WebView (`app_webview/` и `cache/`), сохраняя авторизацию и данные
самого приложения (нужен root), `app/restart` запускает приложение с нуля,
`app/reinstall` ставит сборку заново. Каждое действие ждёт, пока приложение поднимется, и переподключает WebDriver-сессию к нему с тем же
id сессии: Chrome заново запускает chromedriver, Holtdroid WebView снова
открывает первую страницу, WebView приложения дожидаемся. Открытые раньше
страницы пропадают, поэтому вызывайте его до того, как тест откроет первую
страницу. Соединение Selenium DevTools, открытое раньше, нужно открыть
заново. Те же действия есть в карточке App на странице сессии, а для
скриптов — `POST /s/{provider}/{id}/v1/app/{action}` с токеном со scope
`api`; там приложение перезапускается, а WebDriver-сессия не трогается.

Если браузеру нужно сохранить приложение, но стереть следы теста, сброс
полегче — `driver.manage().deleteAllCookies()`, очистка `localStorage` и
`sessionStorage` или `Storage.clearDataForOrigin` в DevTools.

Сессия живёт не дольше, чем позволяет лимит аккаунта, и останавливается
после простоя; каждая команда WebDriver и каждый вызов расширения считаются
активностью.

## Интеграция с JUnit 5 и Selenide

Пример держит одно устройство на тестовый класс, даёт каждому тесту чистое
приложение, отмечает каждый тест на записи и кладёт в отчёт Allure ссылки на
начало теста и на его падение. Нужны Selenide 7, Selenium 4, JUnit 5 и
Allure — больше ничего.

Провайдер драйвера Selenide, который открывает сессии Holtdroid:

```java
public class HoltdroidDriverProvider implements WebDriverProvider {
    static final String HUB = System.getenv().getOrDefault("HOLTDROID_HUB", "https://android.example.com/wd/hub");
    static final String TOKEN = System.getenv("HOLTDROID_TOKEN");

    @Override
    public WebDriver createDriver(Capabilities capabilities) {
        var options = new ChromeOptions().merge(capabilities);
        options.setCapability("holtdroid:options", Map.of(
            "target", "chrome",
            "build", "stable",
            "location", System.getenv().getOrDefault("HOLTDROID_LOCATION", ""),
            "record", true,
            "name", System.getProperty("holtdroid.name", "autotests")));
        try {
            return RemoteWebDriver.builder()
                .oneOf(options)
                .config(ClientConfig.defaultConfig()
                    .baseUrl(new URL(HUB))
                    .authenticateAs(new UsernameAndPassword("ci", TOKEN))
                    .readTimeout(Duration.ofMinutes(5)))
                .build();
        } catch (MalformedURLException e) {
            throw new IllegalStateException(e);
        }
    }
}
```

Небольшой клиент для расширений:

```java
public final class Holtdroid {
    private static final HttpClient HTTP = HttpClient.newHttpClient();
    private static final String AUTH = "Basic " + Base64.getEncoder()
        .encodeToString(("ci:" + HoltdroidDriverProvider.TOKEN).getBytes(StandardCharsets.UTF_8));
    private static final Pattern URL = Pattern.compile("\"url\":\"([^\"]+)\"");
    private static final Pattern SHARE = Pattern.compile("\"share\":\"([^\"]+)\"");

    public static String call(String method, String path, String json) {
        var id = ((RemoteWebDriver) WebDriverRunner.getWebDriver()).getSessionId();
        var request = HttpRequest.newBuilder(URI.create(HoltdroidDriverProvider.HUB + "/session/" + id + "/holtdroid/" + path))
            .header("Authorization", AUTH)
            .header("Content-Type", "application/json")
            .timeout(Duration.ofMinutes(3))
            .method(method, json == null ? HttpRequest.BodyPublishers.noBody() : HttpRequest.BodyPublishers.ofString(json))
            .build();
        try {
            return HTTP.send(request, HttpResponse.BodyHandlers.ofString()).body();
        } catch (IOException | InterruptedException e) {
            throw new IllegalStateException(e);
        }
    }

    /** Pins a marker now and returns the link that opens the recording at it (the public one once shared). */
    public static String marker(String kind, String label) {
        var answer = call("POST", "markers", "{\"kind\":\"" + kind + "\",\"label\":" + quote(label) + "}");
        var share = SHARE.matcher(answer);
        if (share.find()) return share.group(1);
        var url = URL.matcher(answer);
        return url.find() ? url.group(1) : null;
    }

    /** Clears the app's data and starts it again; the WebDriver session stays open. */
    public static void clearApp() {
        call("POST", "app/clear-data", null);
    }

    /** Makes the recording viewable without signing in, so marker links open from any dashboard. */
    public static void shareRecording() {
        call("POST", "recording", "{\"share\":true}");
    }

    public static void location(String location) {
        call("PUT", "network/location", "{\"location\":" + quote(location) + "}");
    }

    private static String quote(String s) {
        return "\"" + (s == null ? "" : s.replace("\\", "\\\\").replace("\"", "\\\"").replace("\n", " ")) + "\"";
    }
}
```

Расширение JUnit 5, которое отмечает каждый тест и прикладывает ссылку на
запись:

```java
public class HoltdroidMarkers implements BeforeAllCallback, BeforeEachCallback, TestWatcher, AfterAllCallback {
    @Override
    public void beforeAll(ExtensionContext context) {
        WebDriverRunner.getAndCheckWebDriver();
        Holtdroid.shareRecording();
    }

    @Override
    public void beforeEach(ExtensionContext context) {
        Holtdroid.clearApp();
        var start = Holtdroid.marker("start", testName(context));
        if (start != null) {
            Allure.link("Recording: test start", start);
        }
    }

    @Override
    public void testSuccessful(ExtensionContext context) {
        Holtdroid.marker("pass", testName(context));
    }

    @Override
    public void testFailed(ExtensionContext context, Throwable cause) {
        var failure = Holtdroid.marker("fail", testName(context) + ": " + cause.getMessage());
        if (failure != null) {
            Allure.link("Recording: failure", failure);
            Allure.addAttachment("Holtdroid recording", "text/uri-list", failure);
            System.out.println("Holtdroid recording at the failure: " + failure);
        }
    }

    @Override
    public void testAborted(ExtensionContext context, Throwable cause) {
        Holtdroid.marker("skip", testName(context));
    }

    @Override
    public void afterAll(ExtensionContext context) {
        Selenide.closeWebDriver(); // quit: the device stops
    }

    private static String testName(ExtensionContext context) {
        return context.getRequiredTestClass().getSimpleName() + "." + context.getDisplayName();
    }
}
```

И тестовый класс:

```java
@ExtendWith(HoltdroidMarkers.class)
class CheckoutTest {
    @BeforeAll
    static void setUp() {
        Configuration.browser = HoltdroidDriverProvider.class.getName();
        Configuration.timeout = 10_000;
    }

    @Test
    void paysInPoland() {
        Holtdroid.location("pl");
        open("https://shop.example.com/");
        $("#pay").click();
        $(".receipt").shouldHave(text("PLN"));
    }

    @Test
    void paysOnASlowNetwork() {
        Holtdroid.call("PATCH", "device", "{\"networkProfile\":\"gprs\"}");
        open("https://shop.example.com/");
        $("#pay").click();
        $(".receipt").shouldBe(visible);
    }
}
```

`TestWatcher` срабатывает после `@AfterEach` теста, пока драйвер ещё открыт,
так что маркер результата ложится сразу после теста. В отчёте у упавшего
теста есть **Recording: failure** — ссылка, которая открывает плеер на
падении; она же лежит вложением `text/uri-list` и в выводе консоли для
раннеров без Allure. Запись шарится один раз на класс, чтобы ссылки
открывались из панели автотестов без аккаунта в портале; уберите
`shareRecording()`, чтобы они открывались только после входа. При параллельном
запуске JUnit у каждого потока свой драйвер и значит своё устройство;
сколько их работает одновременно, ограничивает лимит устройств аккаунта.

## Кросс-таргетные и гибридные тесты (`chrome` + `native` WebView)

Частый сценарий — прогон одного и того же веб-теста как в мобильном **Chromium**
(`target: chrome`), так и внутри **нативного Android-контейнера** (`target: native`),
переиспользуя одно устройство между тестами без пересборки APK.

### Динамический выбор сборки APK и совместимого WebView

Вместо захардкоженных ID в тестах выбирайте артефакт и WebView через API
портала перед открытием `/wd/hub/session` (токеном со scope `api`):

- `GET /api/v1/artifacts` — фильтр по `source` и префиксу/версии сборки, с выбором
  самой свежей по `uploadedAt`.
- `GET /api/v1/providers` — получить `abis` и `webviewPackages` нужного провайдера.
- `GET /api/v1/webviews` — подобрать нужный milestone (например `159`) или канал
  (`stable`) под `abis` провайдера и передать `id` в `holtdroid:options.webview`.
- Для стендов с HTTP/тестовыми доменами в Chromium можно добавить
  `"--disable-features=HttpsUpgrades"` в `goog:chromeOptions.args`.

### Сохранение входа в приложение через `app/clear-webview`

Если веб-тест запускается внутри авторизованного нативного приложения, полный
сброс через `app/clear-data` заставляет каждый тест заново проходить вход и
онбординг. Вместо этого вызывайте между тестами `app/clear-webview`: он очищает
только `app_webview/`, `cache/` и `code_cache/` с перезапуском приложения, но
оставляет `shared_prefs/` и `databases/` (сессию входа в приложение) нетронутыми:

```java
// Вызывается в BeforeEach при переиспользовании нативного устройства между тестами
Holtdroid.call("POST", "app/clear-webview", null);
```

Надёжная схема: войти **один раз** при старте свежей сессии и явно проверить
успех авторизации (например, ID аккаунта в профиле) до запуска тестов самой
фичи — тогда сбой логина упадёт сразу на предусловии. В следующих тестах после
`app/clear-webview` достаточно убедиться, что сессия активна, без повторного входа.

### Подмена URL через Frida и переключение в `WEBVIEW_*`

Если нативный экран открывает нужный URL только по клику на карточку, а deep link
не подходит, подгрузите Frida-хук через Scripts API перед открытием раздела
(`POST /s/{provider}/{id}/v1/scripts/run`):

```js
Java.perform(function () {
  var WebView = Java.use("android.webkit.WebView")
  try {
    WebView.setWebContentsDebuggingEnabled(true)
  } catch (e) {}

  var oneArg = WebView.loadUrl.overload("java.lang.String")
  oneArg.implementation = function (url) {
    if (url && /^https?:/i.test(url) && typeof params !== "undefined" && params && params.WEBVIEW_URL) {
      return oneArg.call(this, params.WEBVIEW_URL)
    }
    return oneArg.call(this, url)
  }

  var twoArg = WebView.loadUrl.overload("java.lang.String", "java.util.Map")
  twoArg.implementation = function (url, headers) {
    if (url && /^https?:/i.test(url) && typeof params !== "undefined" && params && params.WEBVIEW_URL) {
      return twoArg.call(this, params.WEBVIEW_URL, headers)
    }
    return twoArg.call(this, url, headers)
  }
})
```

Важно перехватывать **оба** overload'а (`loadUrl(String)` и `loadUrl(String, Map)`),
так как разные экраны и SDK внутри приложения вызывают разные перегрузки. Передавайте
`keep: false` и `params: {"WEBVIEW_URL": targetUrl}`, чтобы каждый тест после
`app/clear-webview` задавал свой свежий URL (например, со своим токеном).

При поиске подходящей карточки в списке (например, с кнопкой **Demo** / **Free play**
без авторизации):

- Промо-баннеры и неподходящие диалоги удобно закрывать через `driver.navigate().back()`.
- Для прокрутки списков (включая Jetpack Compose и RecyclerView) используйте
  `mobile: scrollGesture` (`area`, `direction: "down"`, `percent: 0.8`) с учётом
  уже проверенных карточек.

Когда WebView открылся, переключение контекста работает прямо из обычного
Selenium `RemoteWebDriver` + Selenide (через `/contexts` и `/context`):

```java
// 1. Опрос GET /wd/hub/session/{sid}/contexts до появления "WEBVIEW_..."
String webViewContext = pollForWebViewContext(sessionId);

// 2. Переключение через POST /wd/hub/session/{sid}/context {"name": webViewContext}
Holtdroid.switchContext(sessionId, webViewContext);

// 3. Обычные веб-проверки Selenide / Selenium внутри WebView приложения
$(".balance").shouldHave(text("100.00"));
assertThat(WebDriverRunner.getWebDriver().getTitle()).isNotBlank();

// 4. При необходимости — возврат в нативный интерфейс
Holtdroid.switchContext(sessionId, "NATIVE_APP");
```

Если дополнительно нужно проверять HTTPS-запросы самого нативного контейнера до
открытия WebView, включите `"inspectHttps": true` в `holtdroid:options` и читайте
`GET /s/{provider}/{id}/v1/mitm/flows`.

## Переход с BrowserStack, Moon или Selenoid

Наборы тестов, написанные под BrowserStack App Automate / Automate, Moon
или Selenoid, запускаются на Android-устройствах Holtdroid с теми же
capabilities: меняются только адрес hub и учётные данные. Holtdroid читает
перечисленные ниже опции вендоров и молча пропускает те, что ему не нужны
(`local`, `projectName`, `appiumVersion`, `enableVNC`, `screenResolution`, …).
Если одно и то же задано и там, и в `holtdroid:options`, побеждает
`holtdroid:options`.

```java
// было: https://USER:KEY@hub-cloud.browserstack.com/wd/hub
var hub = new URL("https://ci:" + System.getenv("HOLTDROID_TOKEN") + "@android.example.com/wd/hub");
```

Токен доступа — это пароль HTTP Basic, как ключ у BrowserStack. Учётные
данные в `bstack:options.userName` / `accessKey` не читаются: передайте их
в адресе hub или в настройках клиента. BrowserStack SDK
(`browserstack.yml`) всегда отправляет тесты в BrowserStack, поэтому его
нужно убрать и создавать драйвер через `RemoteWebDriver` или
`AndroidDriver`.

| Capability                                                    | В Holtdroid                                                                                                                 |
| ------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| `bstack:options.buildName`, `sessionName`                     | `name` (`build · session`): журнал аудита и первый маркер записи                                                            |
| `bstack:options.video`                                        | `record`                                                                                                                    |
| `bstack:options.geoLocation` (`DE`)                           | `location`, если у провайдера есть VPN-локация с таким ID (`de`); иначе локация по умолчанию                                |
| `bstack:options.gpsLocation` (`52.52,13.40`)                  | `device.geo`                                                                                                                |
| `bstack:options.timezone` (`New_York` или `America/New_York`) | `device.timeZone`                                                                                                           |
| `bstack:options.deviceOrientation: landscape`                 | `device.rotation: 1`                                                                                                        |
| `bstack:options.networkLogs`                                  | `inspectHttps`: [MITM](/session-tools/mitm/)-прокси сессии расшифровывает HTTPS                                             |
| `bstack:options.osVersion`, `appium:platformVersion` (`14.0`) | `android` (`14`), если провайдер его запускает                                                                              |
| `bstack:options.deviceName`, `appium:deviceName`              | `screen`: экран реального устройства, модель которого есть в имени (`Samsung Galaxy S23` → Galaxy S23); иначе обычный экран |
| `appium:app` (`bs://…`, `custom_id` или `user/custom_id`)     | загрузка с этим id, `target: native`                                                                                        |
| `moon:options` / `selenoid:options`: `name`, `enableVideo`    | `name`, `record`                                                                                                            |
| `moon:options` / `selenoid:options`: `timeZone`               | `device.timeZone`                                                                                                           |
| `moon:options` / `selenoid:options`: `hosts` (`name:IPv4`)    | правила подмены `dns`                                                                                                       |
| `platformName` не `Android`                                   | `session not created`: Holtdroid запускает только Android                                                                   |

### Загрузка приложения

API загрузки BrowserStack доступен по `/wd/app-automate/` с тем же токеном,
так что в CI-скриптах меняется только хост:

```sh
# было: https://api-cloud.browserstack.com/app-automate/upload
curl -u "ci:$HOLTDROID_TOKEN" -F "file=@app-release.apk" -F "custom_id=ShopApp" \
  https://android.example.com/wd/app-automate/upload
# {"app_url":"bs://…","custom_id":"ShopApp","shareable_id":"ci/ShopApp"}
```

- `appium:app` принимает `app_url`, `custom_id` (берётся самая свежая
  загрузка с ним) или `shareable_id`.
- `GET /wd/app-automate/recent_apps` — ваши загрузки, новые первыми;
  `/recent_apps/{custom_id}` — только с этим id.
- Загрузки приватны для загрузившего и временные, как остальные
  [загрузки](/sources/overview/#uploads). `url` вместо `file` не поддерживается.

### Статус теста и аннотации

`executeScript` с `browserstack_executor:` работает для команд, которыми тест
сообщает о себе:

| Action              | В Holtdroid                                                                                                 |
| ------------------- | ----------------------------------------------------------------------------------------------------------- |
| `setSessionStatus`  | маркер `pass` или `fail` на записи с `reason`                                                               |
| `annotate`          | маркер `note` с `data`                                                                                      |
| `getSessionDetails` | JSON-строка с `hashed_id`, `browser_url` (сессия в портале) и, если идёт запись, `video_url` и `public_url` |

Остальные action отвечают `unsupported operation`.

## Ошибки

| Что видно                                               | Почему                                                                                     |
| ------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| `401` на `/wd/hub`                                      | Нет токена, он отозван или истёк, либо у него нет scope `webdriver` (`403`)                |
| `session not created` … `no free slot`                  | Все устройства заняты, а `queue` выключен, или ожидание превысило `webdriver.startTimeout` |
| `session not created` … `unable to discover open pages` | `app`: приложение не показало WebView-страницу; откройте её deep link'ом в `url`           |
| `invalid session id` через какое-то время               | Сессию остановили: `quit`, простой, лимит сессии или кто-то остановил её в портале         |
| `400` от `dns/log` или `connections`                    | Сессия работает без VPN-сайдкара                                                           |

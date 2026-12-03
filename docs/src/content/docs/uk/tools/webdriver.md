---
title: WebDriver (Selenium)
description: Selenium- і Selenide-тести на пристроях Holtdroid — Chrome, Holtdroid WebView або WebView будь-якого застосунку — з DevTools, VPN-локаціями, поганою мережею, DNS, з'єднаннями, записами та маркерами тестів.
sidebar:
  order: 2
---

Holtdroid розуміє протокол W3C WebDriver за адресою `/wd/hub`, як Selenium
Grid, Selenoid або хмарна ферма пристроїв. Набір тестів, що вже працює через
`RemoteWebDriver`, отримує Android-пристрій зміною адреси хаба: кожна
WebDriver-сесія запускає пристрій, керує його браузером або WebView через
chromedriver усередині сесії й зупиняє пристрій за `quit`.

Понад звичайний WebDriver тест може:

- користуватися Selenium DevTools (`getDevTools()`), як із локальним Chrome;
- стартувати у VPN-локації та змінити її посеред тесту;
- емулювати погану мережу для всього пристрою — від повільного каналу до
  поїздки в метро;
- читати DNS-запити та з'єднання пристрою й підміняти відповіді DNS;
- змінювати налаштування пристрою (тема, мова, часовий пояс, GPS…);
- дивитися прогін наживо в порталі, зберегти його запис, поділитися ним за
  посиланням і ставити на ньому маркери, коли тест почався, упав або пройшов.

## Перед початком

- На сервері потрібен `webdriver.enabled: true`
  ([налаштування](/configuration/overview/#webdriver)) і режим входу `users`.
- Тести входять за **токеном доступу** зі scope `webdriver`: у розділі
  **Account and passkeys → Access tokens** створіть токен і покладіть його в
  секрети CI ([токени доступу](/configuration/authentication/#access-tokens)).
  Окремий акаунт для CI з лімітом пристроїв під паралельність прогону не дає
  тестам займати пристрої людей.
- Пристрій стартує близько пів хвилини — помітно довше за десктопний
  браузер. Дайте клієнту read timeout у кілька хвилин; запуски понад вільні
  пристрої чекають у черзі в межах `webdriver.startTimeout` (5 хвилин
  типово).

## Перша сесія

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

Токен — це пароль HTTP Basic з будь-яким ім'ям користувача; заголовок
`Authorization: Bearer` теж підходить. Не вписуйте токен просто в адресу
хаба: клієнти люблять писати його в логи.

Те саме через `curl`:

```sh
H=https://android.example.com/wd/hub
curl -u "ci:$HOLTDROID_TOKEN" -d '{"capabilities":{"alwaysMatch":{"browserName":"chrome"}}}' $H/session
```

## Що запускається: target

`holtdroid:options.target` обирає, чим керує тест.

| `target`          | Що запускається                                                                                                                                                                                                                                                                                                  |
| ----------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `chrome` (типово) | Збірка Chromium; тест керує браузером. Її обирає `build`: майлстоун (`158`), канал (`stable`, `beta`) або `latest`; типово `stable`                                                                                                                                                                              |
| `webview`         | [Holtdroid WebView](/tools/webview/) відкриває `url` з пресетом `preset` (`browse`, `unlocked`, `kiosk`, …) і налаштуваннями `webviewSettings` ([налаштування adb](/tools/webview/#control-from-adb)); тест керує цим WebView. `webview` обирає збірку WebView для встановлення                                  |
| `app`             | Будь-який застосунок із джерела за `source` і `artifact`; тест керує його WebView. `url` відкриває в застосунку deep link, `process` називає процес, якщо WebView не в основному                                                                                                                                 |
| `native`          | Будь-який застосунок із джерела (`source`, `artifact`); тест керує нативним Android UI через `appium-uiautomator2-server` (сумісно з `io.appium:java-client` і `selenide-appium`). Обирається автоматично, якщо передано `appium:automationName: UiAutomator2`, а `target` не вказано; `url` відкриває deep link |

Для `app` застосунок має показати WebView-сторінку протягом хвилини після
старту. Застосункам із нативним першим екраном потрібен deep link (`url`),
що веде на сторінку; сам APK не змінюється, його WebView стають
налагоджуваними під час роботи.

Для `native` стандартні клієнти Appium (`AndroidDriver`,
`UiAutomator2Options`, `selenide-appium`) працюють із `/wd/hub` без власної
клієнтської бібліотеки. `waitForIdleTimeout` і `waitForSelectorTimeout`
типово дорівнюють `0`, щоб анімації на екрані завантаження не блокували
пошук елементів (перевизначається через `appium:settings[…]` або
`POST /appium/settings`); підтримуються локатори `id`, `accessibility id`,
`xpath`, `class name`, `-android uiautomator` і CSS `#id` із Selenium,
implicit waits, жести, перемикання контексту
`NATIVE_APP` ↔ `WEBVIEW_<process>` (`getContextHandles()` / `context(...)`)
та основні команди `mobile:*`:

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

Знайти й перевірити селектори просто за знімком екрана можна на вкладці
[**Inspector**](/uk/session-tools/inspector/) (там же наведено повний приклад
Spring Boot + JUnit 5 тесту з перевіркою авторизації та переходом у розділ).

## `holtdroid:options`

Усі ключі необов'язкові.

| Ключ                               | Що                                                                                                                                                                                                                                                                                                                               |
| ---------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `target`                           | `chrome`, `webview`, `app` або `native`, див. вище                                                                                                                                                                                                                                                                               |
| `build`                            | Лише `chrome`: майлстоун, канал або `latest`                                                                                                                                                                                                                                                                                     |
| `source`, `artifact`               | Власна збірка: ім'я джерела та id артефакту, як їх віддає API порталу                                                                                                                                                                                                                                                            |
| `url`, `preset`, `webviewSettings` | `webview`: перша сторінка й налаштування Holtdroid WebView; `app` і `native`: `url` — це deep link                                                                                                                                                                                                                               |
| `process`                          | `app`: процес із WebView, наприклад `com.example:web`                                                                                                                                                                                                                                                                            |
| `webview`                          | Збірка WebView із каталогу порталу, яку встановити перед тестом                                                                                                                                                                                                                                                                  |
| `provider`, `android`, `screen`    | Де й на чому працює пристрій, як у діалозі запуску                                                                                                                                                                                                                                                                               |
| `location`                         | VPN-локація, у якій стартує пристрій                                                                                                                                                                                                                                                                                             |
| `network`                          | Емуляція мережі від самого старту: мережа на кшталт `lte-good` або сценарій на кшталт `subway` ([умови мережі](/configuration/emulator/#network-conditions))                                                                                                                                                                     |
| `region`                           | `{"region": "…", "server": "…", "backends": ["api.example.com"]}`: шляхи регіону до CDN і серверів поверх `network`                                                                                                                                                                                                              |
| `device`                           | Будь-які налаштування пристрою до першого завантаження сторінки: `{"darkMode": true, "locales": ["de-DE"], "timeZone": "Europe/Berlin"}`                                                                                                                                                                                         |
| `dns`                              | Підміни DNS від самого старту, як на [вкладці DNS](/session-tools/dns/): `{"ttlMode": "keep", "rewrites": [{"pattern": "*.example.com", "kind": "address", "addresses": ["10.0.0.5"], "ttl": 60, "enabled": true}]}`                                                                                                             |
| `darkMode`, `record`               | Як у діалозі запуску; `record: true` просить запис там, де записи необов'язкові                                                                                                                                                                                                                                                  |
| `inspectHttps`                     | `true` розшифровує HTTPS у [MITM](/session-tools/mitm/)-проксі сесії від самого початку                                                                                                                                                                                                                                          |
| `name`                             | Підпис прогону: пишеться в журнал аудиту й ставиться першим маркером запису                                                                                                                                                                                                                                                      |
| `scripts`                          | [Скрипти](/concepts/frida-scripts/), що застосовуються від самого старту (можна кілька одразу): збережені за `slug` чи `id` (`[{"slug": "auto-login", "params": {"HOST": "…"}}]`) або inline — Frida-код `{"source": "…"}`, JS-автоматизація `{"automation": "…"}`, правила трафіку `{"rules": […]}`, DNS-підміни `{"dns": […]}` |
| `queue`                            | `true` типово: чекати вільний пристрій у межах `webdriver.startTimeout`, а не падати                                                                                                                                                                                                                                             |

Решта capabilities (аргументи `goog:chromeOptions`, таймаути, …) іде в
chromedriver без змін.

У capabilities нової сесії є ще три записи:

| Capability            | Що                                                                            |
| --------------------- | ----------------------------------------------------------------------------- |
| `holtdroid:session`   | `{provider, id, url}`; `url` відкриває сесію в порталі, де екран видно наживо |
| `holtdroid:recording` | `{id, url}`, якщо сесія записується; `url` відкриває запис у порталі          |
| `se:cdp`              | Посилання на DevTools браузера, підписане для цієї сесії (див. нижче)         |

## DevTools

Selenium DevTools працюють як із локальним Chrome. `se:cdp` підписаний для
сесії, тож Selenium під'єднується до нього без токена:

```java
var devTools = ((HasDevTools) new Augmenter().augment(driver)).getDevTools();
devTools.createSession();
devTools.send(Network.enable(Optional.empty(), Optional.empty(), Optional.empty(), Optional.empty(), Optional.empty()));
devTools.addListener(Network.responseReceived(), r -> System.out.println(r.getResponse().getUrl()));
```

`Network.emulateNetworkConditions` через DevTools сповільнює один браузер, а
опція `network` і розширення `device` нижче змінюють трафік усього пристрою,
зокрема WebSocket і відео.

## Розширення для пристрою

За адресою `/wd/hub/session/{sessionId}/holtdroid/` тест звертається до
пристрою з тим самим токеном. Виклики приймають і повертають звичайний JSON
(без обгортки `value`); помилка має вигляд `{"status": …, "detail": "…"}`.

| Виклик                                                                                        | Що                                                                                                                                      |
| --------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| `GET network`                                                                                 | VPN-локація, зовнішній IP і країна                                                                                                      |
| `PUT network/location` `{"location": "pl"}`                                                   | Змінити VPN-локацію                                                                                                                     |
| `GET`, `PATCH device`                                                                         | Налаштування пристрою. `{"networkProfile": "subway"}` емулює погану мережу, `"full"` вимикає її; `{"networkRegion": {…}}` — регіон      |
| `GET`, `PUT dns`                                                                              | Підміни DNS і обмеження TTL                                                                                                             |
| `POST dns/flush`                                                                              | Скинути DNS-кеш Android                                                                                                                 |
| `GET dns/log?after={id}`                                                                      | DNS-запити, новіші за курсор: `{"items": […], "last": 42}`; передайте `last` як наступний `after`                                       |
| `GET connections?since={час RFC 3339}`                                                        | З'єднання, відкриті зараз або закриті після цього часу: хост, адреса, порт, VPN-локація, CDN-edge, байти; `addresses` — де кожен сервер |
| `GET screenshot`                                                                              | Увесь екран у PNG, разом із системними діалогами                                                                                        |
| `GET ui`                                                                                      | Нативні view на екрані                                                                                                                  |
| `GET`, `POST clipboard`                                                                       | Буфер обміну пристрою, `{"text": "…"}`                                                                                                  |
| `POST markers` `{"kind": "start", "label": "…"}`                                              | Маркер на записі; у відповіді посилання, що відкривають запис на ньому, див. нижче                                                      |
| `POST app/clear-data`, `app/clear-cache`, `app/clear-webview`, `app/restart`, `app/reinstall` | Очистити дані, кеш чи WebView застосунку, перезапустити або перевстановити його; WebDriver-сесія лишається відкритою, див. нижче        |
| `GET recording`, `POST recording` `{"share": true}`                                           | Запис сесії: `{active, id, url, share}`; POST створює публічне посилання                                                                |

DNS і з'єднання потребують VPN-сайдкара сесії. Типова перевірка того, з ким
спілкувався застосунок:

```sh
X=https://android.example.com/wd/hub/session/$SESSION_ID/holtdroid
CURSOR=$(curl -s -u "ci:$HOLTDROID_TOKEN" "$X/dns/log" | jq .last)
SINCE=$(date -u +%Y-%m-%dT%H:%M:%SZ)
# … the test logs in …
curl -s -u "ci:$HOLTDROID_TOKEN" "$X/dns/log?after=$CURSOR" | jq -r '.items[].name'
curl -s -u "ci:$HOLTDROID_TOKEN" "$X/connections?since=$SINCE" | jq -r '.items[] | "\(.host) \(.outbound)"'
```

## Записи та маркери

Якщо сервер записує сесії, WebDriver-сесія записується як будь-яка інша:
екран, logcat, трафік DevTools, DNS і з'єднання на одній шкалі часу.
Посилання на запис приходить у `holtdroid:recording` і з `GET recording`;
`POST recording {"share": true}` додає посилання, що відкриває запис без
входу, — для баг-репорту чи зведення CI.

Маркери позначають моменти на цій шкалі. `kind` задає їхню іконку в
плеєрі; підпис — до 120 символів.

| `kind`  | Іконка  | Коли                                        |
| ------- | ------- | ------------------------------------------- |
| `start` | прапор  | тест почався, з його назвою                 |
| `pass`  | галочка | він пройшов                                 |
| `fail`  | жук     | він упав, із повідомленням перевірки        |
| `skip`  | alert   | його пропущено або перервано                |
| `end`   | пін     | він закінчився, коли pass і fail не пасують |
| `note`  | зірка   | щось інше, до чого варто повернутися        |

Відповідь на `POST markers` веде просто в цей момент:

```json
{
  "recording": "20261201T101500Z-…",
  "marker": { "id": "b3556e5f", "t": 84200, "label": "CheckoutTest.paysInPoland: expected PLN", "icon": "bug" },
  "url": "https://android.example.com/recordings/20261201T101500Z-…#t=84.2&marker=b3556e5f",
  "share": "https://android.example.com/r/a592cd8e…#t=84.2&marker=b3556e5f"
}
```

Плеєр відкривається на маркері й підсвічує його на шкалі. Для `url`
потрібен акаунт у порталі; `share` з'являється, коли запис поширено
(`POST recording {"share": true}`), і відкривається в будь-кого з
посиланням — це зручно для панелі автотестів. Покладіть посилання маркера
падіння у звіт, і тест, що впав, в одному кліку від моменту, де він упав.

Запис вміщує до 200 маркерів.

## Кілька тестів на одному пристрої

Пристрій стартує близько пів хвилини, тож тестовий клас (або весь прогін)
може користуватися однією WebDriver-сесією замість пристрою на кожен тест:

- тримайте один драйвер відкритим на весь клас і закривайте після
  останнього тесту;
- давайте кожному тесту чистий застосунок через `POST app/clear-data`;
- обрамлюйте кожен тест маркером `start` і маркером `pass` або `fail`, тоді
  запис читається як список тестів.

`app/clear-data` зупиняє застосунок, очищає його дані (`pm clear`) і запускає
знову з тим самим інструментуванням, що й на старті, тож DevTools працюють
далі. `app/clear-cache` очищає лише кеш і скомпільований код (потрібен
пристрій із root), `app/clear-webview` очищає куки/кеш WebView (`app_webview/`
та `cache/`), зберігаючи авторизацію й дані самого застосунку (потрібен
root), `app/restart` запускає застосунок з нуля, `app/reinstall` ставить збірку знову. Кожна дія чекає, поки застосунок підніметься, і
перепідключає WebDriver-сесію до нього з тим самим id сесії: Chrome знову
запускає chromedriver, Holtdroid WebView знову відкриває першу сторінку,
WebView застосунку дочікуємося. Відкриті раніше сторінки зникають, тож
викликайте її до того, як тест відкриє першу сторінку. З'єднання Selenium
DevTools, відкрите раніше, треба відкрити знову. Ті самі дії є в картці App
на сторінці сесії, а для скриптів — `POST /s/{provider}/{id}/v1/app/{action}`
з токеном зі scope `api`; там застосунок перезапускається, а WebDriver-сесія
не зачіпається.

Якщо браузеру треба зберегти застосунок, але стерти сліди тесту, легше
скидання — `driver.manage().deleteAllCookies()`, очищення `localStorage` і
`sessionStorage` або `Storage.clearDataForOrigin` у DevTools.

Сесія живе не довше, ніж дозволяє ліміт акаунта, і зупиняється після
простою; кожна команда WebDriver і кожен виклик розширення вважаються
активністю.

## Інтеграція з JUnit 5 і Selenide

Приклад тримає один пристрій на тестовий клас, дає кожному тесту чистий
застосунок, позначає кожен тест на записі й кладе у звіт Allure посилання на
початок тесту та на його падіння. Потрібні Selenide 7, Selenium 4, JUnit 5 і
Allure — більше нічого.

Провайдер драйвера Selenide, що відкриває сесії Holtdroid:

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

Невеликий клієнт для розширень:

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

Розширення JUnit 5, що позначає кожен тест і додає посилання на запис:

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

І тестовий клас:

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

`TestWatcher` спрацьовує після `@AfterEach` тесту, поки драйвер ще
відкритий, тож маркер результату лягає одразу після тесту. У звіті тест, що
впав, має **Recording: failure** — посилання, що відкриває плеер на падінні;
воно ж лежить вкладенням `text/uri-list` і у виводі консолі для раннерів без
Allure. Запис поширюється раз на клас, щоб посилання відкривалися з панелі
автотестів без акаунта в порталі; приберіть `shareRecording()`, щоб вони
відкривалися лише після входу. При паралельному
запуску JUnit у кожного потоку свій драйвер, а отже свій пристрій; скільки
їх працює одночасно, обмежує ліміт пристроїв акаунта.

## Крос-таргетні та гібридні тести (`chrome` + `native` WebView)

Поширений сценарій — запуск одного й того самого веб-тесту як у мобільному **Chromium**
(`target: chrome`), так і всередині **нативного Android-застосунку** (`target: native`),
перевикористовуючи один пристрій між тестами без перезбирання APK.

### Динамічний вибір збірки APK і сумісного WebView

Замість жорстких ID у тестах обирайте артефакт і WebView через API порталу
перед відкриттям `/wd/hub/session` (токеном зі scope `api`):

- `GET /api/v1/artifacts` — фільтр за `source` і префіксом/версією збірки, з вибором
  найсвіжішої за `uploadedAt`.
- `GET /api/v1/providers` — отримати `abis` і `webviewPackages` потрібного провайдера.
- `GET /api/v1/webviews` — підібрати потрібний milestone (наприклад `159`) або канал
  (`stable`) під `abis` провайдера та передати `id` у `holtdroid:options.webview`.
- Для тестових HTTP-доменів у Chromium можна додати `"--disable-features=HttpsUpgrades"`
  у `goog:chromeOptions.args`.

### Збереження входу в застосунок через `app/clear-webview`

Якщо веб-тест виконується всередині авторизованого нативного застосунку, повне
скидання через `app/clear-data` змушує кожен тест заново проходити вхід і онбординг.
Натомість викликайте між тестами `app/clear-webview`: він очищає лише
`app_webview/`, `cache/` та `code_cache/` з перезапуском застосунку, але зберігає
`shared_prefs/` та `databases/` (сесію входу):

```java
// Викликається в BeforeEach при перевикористанні нативного пристрою між тестами
Holtdroid.call("POST", "app/clear-webview", null);
```

Надійний підхід: увійти **один раз** на старті свіжої сесії та явно перевірити
авторизацію (наприклад, ID акаунта в профілі) до запуску тестів цільової фічі —
тоді збій входу впаде саме на передумові. У наступних тестах після `app/clear-webview`
достатньо переконатися, що сесія активна, без повторного логіну.

### Підміна URL через Frida і перемикання в `WEBVIEW_*`

Якщо нативний екран відкриває потрібний URL лише після кліку по картці, а deep link
не працює, завантажте Frida-хук через Scripts API перед відкриттям розділу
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

Важливо перехоплювати **обидва** overload'и (`loadUrl(String)` і `loadUrl(String, Map)`),
оскільки різні екрани та SDK викликають різні перевантаження. Передавайте `keep: false`
та `params: {"WEBVIEW_URL": targetUrl}`, щоб кожен тест після `app/clear-webview`
підставляв власний свіжий URL.

Під час пошуку картки в списку (наприклад, з кнопкою **Demo** / **Free play** без
авторизації):

- Промо-банери та непідходящі діалоги зручно закривати через `driver.navigate().back()`.
- Для прокрутки списків (зокрема Jetpack Compose та RecyclerView) використовуйте
  `mobile: scrollGesture` (`area`, `direction: "down"`, `percent: 0.8`) з обліком
  уже перевірених карток.

Коли WebView відкрився, перемикання контексту працює безпосередньо зі звичайного
Selenium `RemoteWebDriver` + Selenide (через `/contexts` та `/context`):

```java
// 1. Опитування GET /wd/hub/session/{sid}/contexts до появи "WEBVIEW_..."
String webViewContext = pollForWebViewContext(sessionId);

// 2. Перемикання через POST /wd/hub/session/{sid}/context {"name": webViewContext}
Holtdroid.switchContext(sessionId, webViewContext);

// 3. Звичайні веб-перевірки Selenide / Selenium усередині WebView застосунку
$(".balance").shouldHave(text("100.00"));
assertThat(WebDriverRunner.getWebDriver().getTitle()).isNotBlank();

// 4. За потреби — повернення до нативного інтерфейсу
Holtdroid.switchContext(sessionId, "NATIVE_APP");
```

Якщо додатково потрібно перевіряти HTTPS-запити самого нативного контейнера до
відкриття WebView, увімкніть `"inspectHttps": true` в `holtdroid:options` та читайте
`GET /s/{provider}/{id}/v1/mitm/flows`.

## Перехід із BrowserStack, Moon або Selenoid

Набори тестів, написані під BrowserStack App Automate / Automate, Moon або
Selenoid, запускаються на Android-пристроях Holtdroid з тими самими
capabilities: змінюються лише адреса hub і облікові дані. Holtdroid читає
наведені нижче опції вендорів і мовчки пропускає ті, що йому не потрібні
(`local`, `projectName`, `appiumVersion`, `enableVNC`, `screenResolution`, …).
Якщо те саме задано і там, і в `holtdroid:options`, перемагає
`holtdroid:options`.

```java
// було: https://USER:KEY@hub-cloud.browserstack.com/wd/hub
var hub = new URL("https://ci:" + System.getenv("HOLTDROID_TOKEN") + "@android.example.com/wd/hub");
```

Токен доступу — це пароль HTTP Basic, як ключ у BrowserStack. Облікові дані
в `bstack:options.userName` / `accessKey` не читаються: передайте їх в
адресі hub або в налаштуваннях клієнта. BrowserStack SDK
(`browserstack.yml`) завжди надсилає тести в BrowserStack, тож його треба
прибрати й створювати драйвер через `RemoteWebDriver` або `AndroidDriver`.

| Capability                                                    | У Holtdroid                                                                                                            |
| ------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| `bstack:options.buildName`, `sessionName`                     | `name` (`build · session`): журнал аудиту і перший маркер запису                                                       |
| `bstack:options.video`                                        | `record`                                                                                                               |
| `bstack:options.geoLocation` (`DE`)                           | `location`, якщо в провайдера є VPN-локація з таким ID (`de`); інакше локація за замовчуванням                         |
| `bstack:options.gpsLocation` (`52.52,13.40`)                  | `device.geo`                                                                                                           |
| `bstack:options.timezone` (`New_York` або `America/New_York`) | `device.timeZone`                                                                                                      |
| `bstack:options.deviceOrientation: landscape`                 | `device.rotation: 1`                                                                                                   |
| `bstack:options.networkLogs`                                  | `inspectHttps`: [MITM](/session-tools/mitm/)-проксі сесії розшифровує HTTPS                                            |
| `bstack:options.osVersion`, `appium:platformVersion` (`14.0`) | `android` (`14`), якщо провайдер його запускає                                                                         |
| `bstack:options.deviceName`, `appium:deviceName`              | `screen`: екран реального пристрою, модель якого є в назві (`Samsung Galaxy S23` → Galaxy S23); інакше звичайний екран |
| `appium:app` (`bs://…`, `custom_id` або `user/custom_id`)     | завантаження з цим id, `target: native`                                                                                |
| `moon:options` / `selenoid:options`: `name`, `enableVideo`    | `name`, `record`                                                                                                       |
| `moon:options` / `selenoid:options`: `timeZone`               | `device.timeZone`                                                                                                      |
| `moon:options` / `selenoid:options`: `hosts` (`name:IPv4`)    | правила підміни `dns`                                                                                                  |
| `platformName` не `Android`                                   | `session not created`: Holtdroid запускає лише Android                                                                 |

### Завантаження застосунку

API завантаження BrowserStack доступний за `/wd/app-automate/` з тим самим
токеном, тож у CI-скриптах змінюється лише хост:

```sh
# було: https://api-cloud.browserstack.com/app-automate/upload
curl -u "ci:$HOLTDROID_TOKEN" -F "file=@app-release.apk" -F "custom_id=ShopApp" \
  https://android.example.com/wd/app-automate/upload
# {"app_url":"bs://…","custom_id":"ShopApp","shareable_id":"ci/ShopApp"}
```

- `appium:app` приймає `app_url`, `custom_id` (береться найсвіжіше
  завантаження з ним) або `shareable_id`.
- `GET /wd/app-automate/recent_apps` — ваші завантаження, нові першими;
  `/recent_apps/{custom_id}` — лише з цим id.
- Завантаження приватні для того, хто завантажив, і тимчасові, як інші
  [завантаження](/sources/overview/#uploads). `url` замість `file` не підтримується.

### Статус тесту й анотації

`executeScript` з `browserstack_executor:` працює для команд, якими тест
повідомляє про себе:

| Action              | У Holtdroid                                                                                             |
| ------------------- | ------------------------------------------------------------------------------------------------------- |
| `setSessionStatus`  | маркер `pass` або `fail` на записі з `reason`                                                           |
| `annotate`          | маркер `note` з `data`                                                                                  |
| `getSessionDetails` | JSON-рядок з `hashed_id`, `browser_url` (сесія в порталі) і, якщо йде запис, `video_url` і `public_url` |

Інші action відповідають `unsupported operation`.

## Помилки

| Що видно                                                | Чому                                                                                         |
| ------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| `401` на `/wd/hub`                                      | Немає токена, його відкликано чи він сплив, або в нього немає scope `webdriver` (`403`)      |
| `session not created` … `no free slot`                  | Усі пристрої зайняті, а `queue` вимкнено, або очікування перевищило `webdriver.startTimeout` |
| `session not created` … `unable to discover open pages` | `app`: застосунок не показав WebView-сторінку; відкрийте її deep link'ом в `url`             |
| `invalid session id` через якийсь час                   | Сесію зупинено: `quit`, простій, ліміт сесії або хтось зупинив її в порталі                  |
| `400` від `dns/log` або `connections`                   | Сесія працює без VPN-сайдкара                                                                |

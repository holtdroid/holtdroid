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

| `target`          | Що запускається                                                                                                                                                                                                                                                                 |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `chrome` (типово) | Збірка Chromium; тест керує браузером. Її обирає `build`: майлстоун (`158`), канал (`stable`, `beta`) або `latest`; типово `stable`                                                                                                                                             |
| `webview`         | [Holtdroid WebView](/tools/webview/) відкриває `url` з пресетом `preset` (`browse`, `unlocked`, `kiosk`, …) і налаштуваннями `webviewSettings` ([налаштування adb](/tools/webview/#control-from-adb)); тест керує цим WebView. `webview` обирає збірку WebView для встановлення |
| `app`             | Будь-який застосунок із джерела за `source` і `artifact`; тест керує його WebView. `url` відкриває в застосунку deep link, `process` називає процес, якщо WebView не в основному                                                                                                |

Для `app` застосунок має показати WebView-сторінку протягом хвилини після
старту. Застосункам із нативним першим екраном потрібен deep link (`url`),
що веде на сторінку; сам APK не змінюється, його WebView стають
налагоджуваними під час роботи.

## `holtdroid:options`

Усі ключі необов'язкові.

| Ключ                               | Що                                                                                                                                                                                                                   |
| ---------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `target`                           | `chrome`, `webview` або `app`, див. вище                                                                                                                                                                             |
| `build`                            | Лише `chrome`: майлстоун, канал або `latest`                                                                                                                                                                         |
| `source`, `artifact`               | Власна збірка: ім'я джерела та id артефакту, як їх віддає API порталу                                                                                                                                                |
| `url`, `preset`, `webviewSettings` | `webview`: перша сторінка й налаштування Holtdroid WebView; `app`: `url` — це deep link                                                                                                                              |
| `process`                          | `app`: процес із WebView, наприклад `com.example:web`                                                                                                                                                                |
| `webview`                          | Збірка WebView із каталогу порталу, яку встановити перед тестом                                                                                                                                                      |
| `provider`, `android`, `screen`    | Де й на чому працює пристрій, як у діалозі запуску                                                                                                                                                                   |
| `location`                         | VPN-локація, у якій стартує пристрій                                                                                                                                                                                 |
| `network`                          | Емуляція мережі від самого старту: мережа на кшталт `lte-good` або сценарій на кшталт `subway` ([умови мережі](/configuration/emulator/#network-conditions))                                                         |
| `region`                           | `{"region": "…", "server": "…", "backends": ["api.example.com"]}`: шляхи регіону до CDN і серверів поверх `network`                                                                                                  |
| `device`                           | Будь-які налаштування пристрою до першого завантаження сторінки: `{"darkMode": true, "locales": ["de-DE"], "timeZone": "Europe/Berlin"}`                                                                             |
| `dns`                              | Підміни DNS від самого старту, як на [вкладці DNS](/session-tools/dns/): `{"ttlMode": "keep", "rewrites": [{"pattern": "*.example.com", "kind": "address", "addresses": ["10.0.0.5"], "ttl": 60, "enabled": true}]}` |
| `darkMode`, `record`               | Як у діалозі запуску; `record: true` просить запис там, де записи необов'язкові                                                                                                                                      |
| `inspectHttps`                     | `true` розшифровує HTTPS у [MITM](/session-tools/mitm/)-проксі сесії від самого початку                                                                                                                              |
| `name`                             | Підпис прогону: пишеться в журнал аудиту й ставиться першим маркером запису                                                                                                                                          |
| `scripts`                          | [Frida-скрипти](/concepts/frida-scripts/), які завантажуються в застосунок від самого старту: `[{"id": "…", "params": {"MY_URL": "…"}}]` або код рядком `{"source": "…"}`                                            |
| `queue`                            | `true` типово: чекати вільний пристрій у межах `webdriver.startTimeout`, а не падати                                                                                                                                 |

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

| Виклик                                              | Що                                                                                                                                      |
| --------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| `GET network`                                       | VPN-локація, зовнішній IP і країна                                                                                                      |
| `PUT network/location` `{"location": "pl"}`         | Змінити VPN-локацію                                                                                                                     |
| `GET`, `PATCH device`                               | Налаштування пристрою. `{"networkProfile": "subway"}` емулює погану мережу, `"full"` вимикає її; `{"networkRegion": {…}}` — регіон      |
| `GET`, `PUT dns`                                    | Підміни DNS і обмеження TTL                                                                                                             |
| `POST dns/flush`                                    | Скинути DNS-кеш Android                                                                                                                 |
| `GET dns/log?after={id}`                            | DNS-запити, новіші за курсор: `{"items": […], "last": 42}`; передайте `last` як наступний `after`                                       |
| `GET connections?since={час RFC 3339}`              | З'єднання, відкриті зараз або закриті після цього часу: хост, адреса, порт, VPN-локація, CDN-edge, байти; `addresses` — де кожен сервер |
| `GET screenshot`                                    | Увесь екран у PNG, разом із системними діалогами                                                                                        |
| `GET ui`                                            | Нативні view на екрані                                                                                                                  |
| `GET`, `POST clipboard`                             | Буфер обміну пристрою, `{"text": "…"}`                                                                                                  |
| `POST markers` `{"kind": "start", "label": "…"}`    | Маркер на записі, див. нижче                                                                                                            |
| `GET recording`, `POST recording` `{"share": true}` | Запис сесії: `{active, id, url, share}`; POST створює публічне посилання                                                                |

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

Запис вміщує до 200 маркерів.

## Кілька тестів на одному пристрої

Пристрій стартує близько пів хвилини, тож тестовий клас (або весь прогін)
може користуватися однією WebDriver-сесією замість пристрою на кожен тест:

- тримайте один драйвер відкритим на весь клас і закривайте після
  останнього тесту;
- обрамлюйте кожен тест маркером `start` і маркером `pass` або `fail`, тоді
  запис читається як список тестів;
- скидайте те, що лишив тест, перед наступним: для браузера
  `driver.manage().deleteAllCookies()`, очищення `localStorage` і
  `sessionStorage` або `Storage.clearDataForOrigin` у DevTools.

Сесія живе не довше, ніж дозволяє ліміт акаунта, і зупиняється після
простою; кожна команда WebDriver і кожен виклик розширення вважаються
активністю. Перезапуск або перевстановлення застосунку завершують
WebDriver-сесію, тож тесту з чистим застосунком потрібна нова сесія.

## Інтеграція з JUnit 5 і Selenide

Приклад тримає один пристрій на тестовий клас, позначає кожен тест на
записі й додає посилання на запис у звіт Allure. Потрібні Selenide 7,
Selenium 4, JUnit 5 і Allure — більше нічого.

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

    public static String call(String method, String path, String json) {
        var id = ((RemoteWebDriver) WebDriverRunner.getWebDriver()).getSessionId();
        var request = HttpRequest.newBuilder(URI.create(HoltdroidDriverProvider.HUB + "/session/" + id + "/holtdroid/" + path))
            .header("Authorization", AUTH)
            .header("Content-Type", "application/json")
            .method(method, json == null ? HttpRequest.BodyPublishers.noBody() : HttpRequest.BodyPublishers.ofString(json))
            .build();
        try {
            return HTTP.send(request, HttpResponse.BodyHandlers.ofString()).body();
        } catch (IOException | InterruptedException e) {
            throw new IllegalStateException(e);
        }
    }

    public static void marker(String kind, String label) {
        call("POST", "markers", "{\"kind\":\"" + kind + "\",\"label\":" + quote(label) + "}");
    }

    public static void location(String location) {
        call("PUT", "network/location", "{\"location\":" + quote(location) + "}");
    }

    public static String recordingUrl() {
        var recording = ((HasCapabilities) WebDriverRunner.getWebDriver()).getCapabilities().getCapability("holtdroid:recording");
        return recording instanceof Map<?, ?> m ? String.valueOf(m.get("url")) : null;
    }

    private static String quote(String s) {
        return "\"" + (s == null ? "" : s.replace("\\", "\\\\").replace("\"", "\\\"").replace("\n", " ")) + "\"";
    }
}
```

Розширення JUnit 5, що позначає кожен тест і додає посилання на запис:

```java
public class HoltdroidMarkers implements BeforeEachCallback, TestWatcher, AfterAllCallback {
    @Override
    public void beforeEach(ExtensionContext context) {
        WebDriverRunner.getAndCheckWebDriver();
        Holtdroid.marker("start", testName(context));
        var url = Holtdroid.recordingUrl();
        if (url != null) {
            Allure.link("Holtdroid recording", url);
        }
    }

    @Override
    public void testSuccessful(ExtensionContext context) {
        Holtdroid.marker("pass", testName(context));
    }

    @Override
    public void testFailed(ExtensionContext context, Throwable cause) {
        Holtdroid.marker("fail", testName(context) + ": " + cause.getMessage());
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

    @AfterEach
    void cleanUp() {
        Selenide.clearBrowserCookies();
        Selenide.clearBrowserLocalStorage();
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
відкритий, тож маркер результату лягає одразу після тесту. При паралельному
запуску JUnit у кожного потоку свій драйвер, а отже свій пристрій; скільки
їх працює одночасно, обмежує ліміт пристроїв акаунта.

## Помилки

| Що видно                                                | Чому                                                                                         |
| ------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| `401` на `/wd/hub`                                      | Немає токена, його відкликано чи він сплив, або в нього немає scope `webdriver` (`403`)      |
| `session not created` … `no free slot`                  | Усі пристрої зайняті, а `queue` вимкнено, або очікування перевищило `webdriver.startTimeout` |
| `session not created` … `unable to discover open pages` | `app`: застосунок не показав WebView-сторінку; відкрийте її deep link'ом в `url`             |
| `invalid session id` через якийсь час                   | Сесію зупинено: `quit`, простій, ліміт сесії або хтось зупинив її в порталі                  |
| `400` від `dns/log` або `connections`                   | Сесія працює без VPN-сайдкара                                                                |

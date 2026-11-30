import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1, tab: "devtools" },
  steps: [
    {
      target: "tab-pixel-perfect",
      set: { tab: "pixel-perfect" },
      text: {
        en: "Open the Pixel perfect tab. It takes a picture of the phone screen every second and lays the designer's mockup over it.",
        ru: "Откройте вкладку Pixel perfect. Она каждую секунду делает снимок экрана телефона и накладывает на него макет дизайнера.",
        uk: "Відкрийте вкладку Pixel perfect. Вона щосекунди робить знімок екрана телефона й накладає на нього макет дизайнера.",
      },
    },
    {
      target: "pp-drop",
      action: "look",
      set: { ppReference: true },
      text: {
        en: "Add the mockup: paste it with Cmd+V, drop a file or pick one you added before. SVG stays sharp at any size.",
        ru: "Добавьте макет: вставьте через Cmd+V, перетащите файл или выберите добавленный раньше. SVG остаётся чётким при любом размере.",
        uk: "Додайте макет: вставте через Cmd+V, перетягніть файл або оберіть доданий раніше. SVG лишається чітким за будь-якого розміру.",
      },
    },
    {
      target: "pp-ref",
      action: "look",
      text: {
        en: "The mockup is now a reference. It belongs to you, not to this session, so it is there next time too.",
        ru: "Макет стал референсом. Он принадлежит вам, а не этой сессии, так что в следующий раз он тоже будет здесь.",
        uk: "Макет став референсом. Він належить вам, а не цій сесії, тож наступного разу він теж буде тут.",
      },
    },
    {
      target: "pp-view",
      action: "look",
      text: {
        en: "The mockup fills the screen without stretching, centred between the status bar and the navigation bar. The bars are hatched.",
        ru: "Макет занимает экран без растягивания, по центру между статус-баром и панелью навигации. Сами панели заштрихованы.",
        uk: "Макет займає екран без розтягування, по центру між рядком стану й панеллю навігації. Самі панелі заштриховано.",
      },
    },
    {
      target: "pp-padding",
      action: "look",
      text: {
        en: "Padding is read from the phone's system bars. Change any edge; the link keeps left and right the same. Where the mockup doesn't reach, violet hatching shows.",
        ru: "Отступы берутся из системных панелей телефона. Меняйте любой край; связка держит левый и правый одинаковыми. Где макета не хватает, видна фиолетовая штриховка.",
        uk: "Відступи беруться із системних панелей телефона. Змінюйте будь-який край; зв'язка тримає лівий і правий однаковими. Де макета бракує, видно фіолетове штрихування.",
      },
    },
    {
      target: "pp-opacity",
      action: "look",
      set: { ppOpacity: 25 },
      text: {
        en: "Opacity sets how strongly the mockup shows. Next to it, Difference turns matching pixels black and lights up what is off.",
        ru: "Opacity задаёт, насколько заметен макет. Рядом режим Difference: совпадающие пиксели чернеют, а расхождения светятся.",
        uk: "Opacity задає, наскільки помітний макет. Поруч режим Difference: однакові пікселі чорніють, а розбіжності світяться.",
      },
    },
    {
      target: "pp-pause",
      set: { ppPaused: true },
      text: {
        en: "Pause keeps the current picture, so a toast or an animation doesn't slip away while you look.",
        ru: "Пауза оставляет текущий снимок, чтобы тост или анимация не исчезли, пока вы смотрите.",
        uk: "Пауза лишає поточний знімок, щоб тост чи анімація не зникли, поки ви дивитеся.",
      },
    },
    {
      target: "pp-view",
      action: "look",
      set: { ppMarked: true },
      text: {
        en: "Drag over the picture to mark a problem, and write what is wrong. Marks can be moved, resized and deleted.",
        ru: "Проведите мышью по снимку, чтобы отметить проблему, и подпишите её. Отметки можно двигать, менять размер и удалять.",
        uk: "Проведіть мишею по знімку, щоб позначити проблему, і підпишіть її. Позначки можна рухати, змінювати їхній розмір і видаляти.",
      },
    },
    {
      target: "pp-loupe",
      action: "look",
      text: {
        en: "A loupe follows the pointer and shows every pixel with its coordinates and colour.",
        ru: "За указателем следует лупа: в ней видно каждый пиксель с координатами и цветом.",
        uk: "За вказівником рухається лупа: у ній видно кожен піксель із координатами й кольором.",
      },
    },
    {
      target: "pp-save",
      action: "look",
      text: {
        en: "While the session records, Save to recording keeps this comparison with the recording, on its Pixel perfect tab.",
        ru: "Пока сессия записывается, Save to recording сохраняет это сравнение в запись, на её вкладку Pixel perfect.",
        uk: "Поки сесія записується, Save to recording зберігає це порівняння в запис, на його вкладку Pixel perfect.",
      },
    },
    {
      target: "pp-export",
      action: "look",
      text: {
        en: "Export draws one large picture: the screen, the mockup, the difference, overlays and differences at 25, 50, 75 and 100%, and each mark magnified pixel by pixel.",
        ru: "Export рисует одну большую картинку: экран, макет, разницу, наложения и разницу на 25, 50, 75 и 100% и каждую отметку с увеличением до пикселя.",
        uk: "Export малює одне велике зображення: екран, макет, різницю, накладання й різницю на 25, 50, 75 і 100% і кожну позначку зі збільшенням до пікселя.",
      },
    },
  ],
} satisfies Scenario

import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1, tab: "devtools", recording: true },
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
        en: "Add the mockup: paste it with Cmd+V, drop a file or pick one you added before. From Figma, Copy as SVG stays sharp at any size.",
        ru: "Добавьте макет: вставьте через Cmd+V, перетащите файл или выберите добавленный раньше. Из Figma лучше Copy as SVG — он чёткий при любом размере.",
        uk: "Додайте макет: вставте через Cmd+V, перетягніть файл або оберіть доданий раніше. З Figma краще Copy as SVG — він чіткий за будь-якого розміру.",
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
        en: "Here the shop screen is under the mockup (shown pink). It is fitted without stretching between the status and navigation bars, which are hatched blue.",
        ru: "Здесь под макетом (он розовый) экран магазина. Макет вписан без растягивания между статус-баром и панелью навигации — они заштрихованы синим.",
        uk: "Тут під макетом (він рожевий) екран магазину. Макет вписано без розтягування між рядком стану й панеллю навігації — вони заштриховані синім.",
      },
    },
    {
      target: "pp-padding",
      action: "look",
      text: {
        en: "Padding comes from the phone's system bars. Change any edge; the link keeps left and right equal. Where the mockup doesn't reach, violet hatching shows.",
        ru: "Отступы берутся из системных панелей телефона. Меняйте любой край; связка держит левый и правый равными. Где макета не хватает, видна фиолетовая штриховка.",
        uk: "Відступи беруться із системних панелей телефона. Змінюйте будь-який край; зв'язка тримає лівий і правий рівними. Де макета бракує, видно фіолетове штрихування.",
      },
    },
    {
      target: "pp-opacity",
      action: "look",
      set: { ppOpacity: 35 },
      text: {
        en: "Opacity sets how strongly the mockup shows. Lower it to see the app, raise it to see the design.",
        ru: "Opacity задаёт, насколько заметен макет. Уменьшите, чтобы видеть приложение, увеличьте, чтобы видеть дизайн.",
        uk: "Opacity задає, наскільки помітний макет. Зменште, щоб бачити застосунок, збільште, щоб бачити дизайн.",
      },
    },
    {
      target: "pp-blend",
      set: { ppBlend: "difference" },
      text: {
        en: "Switch the blend to Difference for a quick check by eye.",
        ru: "Переключите режим наложения на Difference, чтобы быстро проверить на глаз.",
        uk: "Перемкніть режим накладання на Difference, щоб швидко перевірити на око.",
      },
    },
    {
      target: "pp-view",
      action: "look",
      text: {
        en: "Matching pixels turn black and only what is off glows: here the divider the app lacks, the price in another shade and the edges of the shifted Buy button.",
        ru: "Совпадающие пиксели чернеют, светится только то, что не совпало: тут разделитель, которого нет в приложении, цена другого оттенка и края сдвинутой кнопки Buy.",
        uk: "Однакові пікселі чорніють, світиться лише те, що не збіглося: тут роздільник, якого немає в застосунку, ціна іншого відтінку й краї зсунутої кнопки Buy.",
      },
    },
    {
      target: "pp-pause",
      set: { ppPaused: true, ppBlend: "normal" },
      text: {
        en: "Pause keeps the current picture, so a toast or an animation doesn't slip away while you mark what you found.",
        ru: "Пауза оставляет текущий снимок, чтобы тост или анимация не исчезли, пока вы отмечаете найденное.",
        uk: "Пауза лишає поточний знімок, щоб тост чи анімація не зникли, поки ви позначаєте знайдене.",
      },
    },
    {
      target: "pp-view",
      action: "look",
      set: { ppMarks: 1 },
      text: {
        en: "Drag over the Buy button to mark it. The cursor shows what a drag does: move inside a mark, resize on its edges and corners.",
        ru: "Обведите кнопку Buy, чтобы отметить её. Курсор подсказывает, что сделает перетаскивание: внутри отметки — сдвиг, на краях и углах — изменение размера.",
        uk: "Обведіть кнопку Buy, щоб позначити її. Курсор підказує, що зробить перетягування: усередині позначки — зсув, на краях і кутах — зміну розміру.",
      },
    },
    {
      target: "pp-mark-0",
      action: "look",
      set: { ppMarks: 3 },
      text: {
        en: "Mark the price and the missing divider the same way. Delete removes the selected mark, the arrow keys nudge it by a pixel.",
        ru: "Так же отметьте цену и пропавший разделитель. Delete удаляет выбранную отметку, стрелки сдвигают её на пиксель.",
        uk: "Так само позначте ціну й зниклий роздільник. Delete видаляє вибрану позначку, стрілки зсувають її на піксель.",
      },
    },
    {
      target: "pp-marks",
      action: "look",
      text: {
        en: "Each mark is numbered and listed with a note of what is wrong. The notes go into the export and the recording.",
        ru: "Каждая отметка пронумерована и в списке подписана: что не так. Подписи попадут в экспорт и в запись.",
        uk: "Кожну позначку пронумеровано й у списку підписано: що не так. Підписи потраплять в експорт і в запис.",
      },
    },
    {
      target: "pp-ruler-btn",
      set: { ppRuler: true },
      text: {
        en: "Turn on the ruler (R) and drag from the mockup's button edge to the app's. Shift keeps the line straight.",
        ru: "Включите рулетку (R) и протяните от края кнопки в макете до края в приложении. Shift держит линию ровной.",
        uk: "Увімкніть рулетку (R) і протягніть від краю кнопки в макеті до краю в застосунку. Shift тримає лінію рівною.",
      },
    },
    {
      target: "pp-ruler",
      action: "look",
      text: {
        en: "The ruler snaps to pixels: the button is 4 px lower, 1.3 dp on this phone. That number goes into the note.",
        ru: "Рулетка цепляется за пиксели: кнопка ниже на 4 px, на этом телефоне это 1,3 dp. Это число и стоит вписать в подпись.",
        uk: "Рулетка чіпляється за пікселі: кнопка нижче на 4 px, на цьому телефоні це 1,3 dp. Це число й варто вписати в підпис.",
      },
    },
    {
      target: "pp-zoom",
      action: "look",
      text: {
        en: "Cmd + wheel zooms around the pointer down to single pixels, Space + drag pans, and G shows the pixel grid from 600%.",
        ru: "Cmd + колесо приближает вокруг курсора до отдельных пикселей, пробел + перетаскивание двигает картинку, а G включает сетку пикселей от 600%.",
        uk: "Cmd + колесо наближає навколо курсора до окремих пікселів, пробіл + перетягування рухає картинку, а G вмикає сітку пікселів від 600%.",
      },
    },
    {
      target: "pp-save",
      set: { ppSaved: 1 },
      text: {
        en: "The session is recording, so Save to recording keeps this comparison, with its marks, at this moment of the recording.",
        ru: "Сессия записывается, поэтому Save to recording сохраняет это сравнение вместе с отметками в этот момент записи.",
        uk: "Сесія записується, тож Save to recording зберігає це порівняння разом із позначками в цей момент запису.",
      },
    },
    {
      target: "pp-export",
      set: { ppExport: true },
      text: {
        en: "Export draws everything into one large picture to attach to the task.",
        ru: "Export рисует всё в одну большую картинку, которую можно приложить к задаче.",
        uk: "Export малює все в одне велике зображення, яке можна додати до задачі.",
      },
    },
    {
      target: "pp-sheet",
      action: "look",
      text: {
        en: "Rows of four: the device, the mockup, the difference and the inverted mockup; the mockup over the device at 25–100%; the difference at the same steps; then each mark magnified with its pixel grid.",
        ru: "Ряды по четыре: устройство, макет, разница и инвертированный макет; макет поверх устройства на 25–100%; разница с тем же шагом; потом каждая отметка с увеличением и сеткой пикселей.",
        uk: "Ряди по чотири: пристрій, макет, різниця й інвертований макет; макет поверх пристрою на 25–100%; різниця з тим самим кроком; далі кожна позначка зі збільшенням і сіткою пікселів.",
      },
    },
    {
      target: "nav-recordings",
      set: { page: "recordings", ppExport: false },
      text: {
        en: "Later, anyone you share the recording with can see the saved comparison. Open Recordings.",
        ru: "Потом сохранённое сравнение увидит любой, с кем вы поделитесь записью. Откройте Recordings.",
        uk: "Згодом збережене порівняння побачить кожен, з ким ви поділитеся записом. Відкрийте Recordings.",
      },
    },
    {
      target: "recording-row",
      set: { page: "recording", recTab: "pixel-perfect" },
      text: {
        en: "Open the recording and its Pixel perfect tab.",
        ru: "Откройте запись и её вкладку Pixel perfect.",
        uk: "Відкрийте запис і його вкладку Pixel perfect.",
      },
    },
    {
      target: "rec-pp-card-0",
      set: { ppFrame: true },
      text: {
        en: "Saved comparisons lie here as a stack of cards. Open one: playback jumps to its moment.",
        ru: "Сохранённые сравнения лежат здесь стопкой карточек. Откройте одну — воспроизведение перейдёт к её моменту.",
        uk: "Збережені порівняння лежать тут стосом карток. Відкрийте одну — відтворення перейде до її моменту.",
      },
    },
    {
      target: "rec-pp-frame",
      action: "look",
      text: {
        en: "It looks the same as in the session, with opacity, blend, zoom, the ruler and the loupe, but nothing can be moved.",
        ru: "Оно выглядит так же, как в сессии: прозрачность, режим наложения, зум, рулетка и лупа, но двигать ничего нельзя.",
        uk: "Воно виглядає так само, як у сесії: прозорість, режим накладання, зум, рулетка й лупа, але рухати нічого не можна.",
      },
    },
    {
      target: "rec-pp-image",
      action: "look",
      text: {
        en: "Save as image exports the same large picture as in the session.",
        ru: "Save as image выгружает ту же большую картинку, что и в сессии.",
        uk: "Save as image вивантажує те саме велике зображення, що й у сесії.",
      },
    },
  ],
} satisfies Scenario

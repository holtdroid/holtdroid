/** @param {string} label @param {string} directory */
const guides = (label, directory) => ({
  label,
  collapsed: true,
  items: [{ autogenerate: { directory: `guides/${directory}` } }],
})

/** @param {string} label @param {string} directory */
const section = (label, directory) => ({
  label,
  collapsed: true,
  items: [{ autogenerate: { directory } }],
})

export const topics = [
  {
    label: "Documentation",
    link: "/start/introduction/",
    icon: "open-book",
    groupIcons: [
      "rocket",
      "star",
      "laptop",
      "information",
      "setting",
      "cloud-download",
      "random",
      "server",
      "list-format",
      "approve-check-circle",
      "puzzle",
    ],
    items: [
      section("Start here", "start"),
      section("Use cases", "use-cases"),
      section("Session tools", "session-tools"),
      section("Concepts", "concepts"),
      section("Configuration", "configuration"),
      section("APK sources", "sources"),
      section("Automation", "tools"),
      section("Operations", "operations"),
      {
        label: "Reference",
        collapsed: true,
        items: [
          { autogenerate: { directory: "reference" } },
          { label: "Portal API reference", link: "/api/" },
          { label: "Device agent API reference", link: "/api/agent/" },
        ],
      },
      section("Compare", "compare"),
      section("Extending", "extending"),
    ],
  },
  {
    label: "Guides",
    link: "/guides/first-steps/launch-app/",
    icon: "approve-check-circle",
    groupIcons: ["rocket", "chrome", "signal", "mobile-android", "pencil", "notes", "code-branch"],
    items: [
      guides("First steps", "first-steps"),
      guides("Debugging web content", "web"),
      guides("Real-world conditions", "conditions"),
      guides("Working with the app", "app"),
      guides("Design", "design"),
      guides("Recordings and bug reports", "recordings"),
      guides("For developers", "developers"),
    ],
  },
]

/** @param {string} link */
export const localized = (link) => `${import.meta.env.BASE_URL.replace(/\/$/, "")}${link}`

/** @type {{ label: string, href: string, icon: "github" | "puzzle" }[]} */
export const externalLinks = [
  { label: "GitHub", href: "https://github.com/holtdroid", icon: "github" },
  { label: "Repositories", href: localized("/#repositories"), icon: "puzzle" },
]
